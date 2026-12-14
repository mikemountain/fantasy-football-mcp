package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"

	"ffmcp/internal/config"
	"ffmcp/internal/db"
	"ffmcp/internal/normalize"
	"ffmcp/internal/sleeper"
	"ffmcp/internal/verify"
)

type cliOptions struct {
	overrides  config.Overrides
	full       bool
	current    bool
	rebuild    bool
	force      bool
	verify     bool
	verifyJSON bool
	rateLimit  float64
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func parseArgs(args []string, stderr io.Writer) (cliOptions, error) {
	var opts cliOptions

	// Support optional leading subcommand aliases (full, current, rebuild, verify)
	// in addition to --full, --current, --rebuild, --verify flags.
	filteredArgs := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch strings.ToLower(strings.TrimSpace(args[0])) {
		case "full":
			opts.full = true
			filteredArgs = args[1:]
		case "current":
			opts.current = true
			filteredArgs = args[1:]
		case "rebuild":
			opts.rebuild = true
			filteredArgs = args[1:]
		case "verify":
			opts.verify = true
			filteredArgs = args[1:]
		default:
			return opts, fmt.Errorf("unknown subcommand %q (expected full, current, rebuild, or verify)", args[0])
		}
	}

	fs := flag.NewFlagSet("sync", flag.ContinueOnError)
	fs.SetOutput(stderr)

	config.BindFlags(fs, &opts.overrides)

	var (
		flagFull    bool
		flagCurrent bool
		flagRebuild bool
		flagVerify  bool
	)
	fs.BoolVar(&flagFull, "full", false, "extract all seasons honoring immutability cache and normalize")
	fs.BoolVar(&flagCurrent, "current", false, "refresh active in_season league and stale players, then normalize")
	fs.BoolVar(&flagRebuild, "rebuild", false, "re-run normalizer from raw_sleeper_payloads only (offline)")
	fs.BoolVar(&opts.force, "force", false, "bypass immutability cache and re-download everything")
	fs.BoolVar(&flagVerify, "verify", false, "run verification audit suite and exit non-zero on failure")
	fs.BoolVar(&opts.verifyJSON, "verify-json", false, "print verification report as JSON")
	fs.Float64Var(&opts.rateLimit, "rate-limit", sleeper.DefaultRateLimitPerSec, "maximum Sleeper API requests per second")

	if err := fs.Parse(filteredArgs); err != nil {
		return opts, err
	}
	if fs.NArg() > 0 {
		return opts, fmt.Errorf("unexpected positional argument(s): %s", strings.Join(fs.Args(), " "))
	}

	opts.full = opts.full || flagFull
	opts.current = opts.current || flagCurrent
	opts.rebuild = opts.rebuild || flagRebuild
	opts.verify = opts.verify || flagVerify

	modeCount := 0
	if opts.full {
		modeCount++
	}
	if opts.current {
		modeCount++
	}
	if opts.rebuild {
		modeCount++
	}
	if modeCount > 1 {
		return opts, errors.New("--full, --current, and --rebuild are mutually exclusive")
	}
	if opts.rebuild && opts.force {
		return opts, errors.New("--force cannot be combined with --rebuild (offline mode)")
	}
	if opts.force && !opts.full && !opts.current {
		opts.full = true
	}
	if !opts.full && !opts.current && !opts.rebuild && !opts.verify {
		return opts, errors.New("specify an action: --full, --current, --rebuild, --force, or --verify")
	}

	return opts, nil
}

func run(args []string, stdout, stderr io.Writer) error {
	opts, err := parseArgs(args, stderr)
	if err != nil {
		return err
	}

	cfg, err := config.Load(opts.overrides)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	verifyOnly := opts.verify && !opts.full && !opts.current && !opts.rebuild
	var conn *sql.DB
	if verifyOnly {
		conn, err = db.OpenReadOnly(ctx, cfg.DBPath)
		if err != nil {
			return err
		}
	} else {
		conn, err = db.Open(ctx, cfg.DBPath)
		if err != nil {
			return err
		}
	}
	defer conn.Close()

	if !verifyOnly {
		if err := db.Migrate(ctx, conn); err != nil {
			return err
		}
	}

	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	// 1. Online extraction (--full / --current / --force).
	if opts.full || opts.current {
		mode := sleeper.SyncFull
		if opts.current {
			mode = sleeper.SyncCurrent
		}

		client := sleeper.NewClient(sleeper.WithRateLimit(opts.rateLimit))
		syncer, err := sleeper.NewSyncer(client, conn, cfg, sleeper.WithLogger(logger))
		if err != nil {
			return err
		}

		res, err := syncer.Sync(ctx, sleeper.SyncOptions{
			Mode:  mode,
			Force: opts.force,
		})
		if err != nil {
			return err
		}

		var totalRows, immutableRows int
		if err := conn.QueryRowContext(ctx, countRawPayloadsSQL).Scan(&totalRows, &immutableRows); err != nil {
			return fmt.Errorf("count raw_sleeper_payloads: %w", err)
		}

		leagues := append([]sleeper.LeagueSummary(nil), res.DiscoveredLeagues...)
		sort.Slice(leagues, func(i, j int) bool {
			if leagues[i].Season != leagues[j].Season {
				return leagues[i].Season < leagues[j].Season
			}
			return leagues[i].LeagueID < leagues[j].LeagueID
		})

		fmt.Fprintf(stdout, "Sync complete: mode=%s force=%v db=%s duration=%s\n", res.Mode, res.Force, cfg.DBPath, res.Duration.Round(1e6))
		if res.NFLState != nil {
			fmt.Fprintf(stdout, "NFL state: season=%s leg=%d season_type=%s\n", res.NFLState.Season, res.NFLState.Leg, res.NFLState.SeasonType)
		}
		fmt.Fprintf(stdout, "Stats: http_calls=%d cache_hits=%d players_fetched=%v raw_payloads=%d (immutable=%d)\n",
			res.HTTPCalls, res.CacheHits, res.PlayersFetched, totalRows, immutableRows)
		fmt.Fprintf(stdout, "Discovered seasons (%d):\n", len(leagues))
		for _, l := range leagues {
			fmt.Fprintf(stdout, "  - season=%s league_id=%s status=%s start_week=%d leg=%d prev=%q\n",
				l.Season, l.LeagueID, l.Status, l.Settings.StartWeek, l.Settings.Leg, l.PreviousLeagueID)
		}
	}

	// 2. Normalization (--full, --current, --rebuild).
	if opts.full || opts.current || opts.rebuild {
		norm, err := normalize.New(conn, cfg, normalize.WithLogger(logger))
		if err != nil {
			return err
		}
		nres, err := norm.NormalizeAll(ctx)
		if err != nil {
			return fmt.Errorf("normalize: %w", err)
		}
		fmt.Fprintf(stdout, "Normalize complete: leagues=%d players=%d managers=%d aliases=%d matchups=%d team_weeks=%d draft_picks=%d transactions=%d duration=%s\n",
			nres.LeaguesNormalized, nres.PlayersNormalized, nres.ManagersNormalized, nres.AliasesNormalized,
			nres.MatchupsNormalized, nres.TeamWeeksNormalized, nres.DraftPicksNormalized, nres.TransactionsNormalized,
			nres.Duration.Round(1e6))
	}

	// 3. Verification (--verify).
	if opts.verify {
		v, err := verify.New(conn, cfg)
		if err != nil {
			return err
		}
		rep, err := v.VerifyAll(ctx)
		if err != nil {
			return fmt.Errorf("verify: %w", err)
		}
		if opts.verifyJSON {
			b, err := json.MarshalIndent(rep, "", "  ")
			if err != nil {
				return err
			}
			fmt.Fprintln(stdout, string(b))
		} else {
			fmt.Fprint(stdout, rep.FormatText())
		}
		if rep.HasFailures() {
			return fmt.Errorf("verification failed with %d failing check(s)", rep.FailCount)
		}
	}

	return nil
}
