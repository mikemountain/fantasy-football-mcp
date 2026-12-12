package sleeper

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"ffmcp/internal/config"
)

// SyncMode controls which leagues and resources are refreshed during a sync run.
type SyncMode string

const (
	// SyncFull syncs all discovered seasons (respecting the immutability cache unless Force is true).
	SyncFull SyncMode = "full"
	// SyncCurrent refreshes only non-complete / active leagues plus /state/nfl and stale /players/nfl.
	SyncCurrent SyncMode = "current"

	DefaultPlayersTTL = 24 * time.Hour

	EndpointNFLState   = "/state/nfl"
	EndpointPlayersNFL = "/players/nfl"

	ResourceKeyNFLState   = "/state/nfl"
	ResourceKeyPlayersNFL = "/players/nfl"
)

// SyncOptions controls the behavior of a sync execution.
type SyncOptions struct {
	Mode  SyncMode
	Force bool
}

// SyncResult summarizes the outcome of a sync execution.
type SyncResult struct {
	Mode              SyncMode
	Force             bool
	NFLState          *NFLState
	DiscoveredLeagues []LeagueSummary
	SyncedLeagues     []string
	SkippedLeagues    []string
	HTTPCalls         int
	CacheHits         int
	PlayersFetched    bool
	Duration          time.Duration
}

// Syncer fetches raw Sleeper API payloads and stores them in the Bronze SQLite tables.
type Syncer struct {
	client     *Client
	db         *sql.DB
	cfg        *config.Config
	logger     *slog.Logger
	playersTTL time.Duration
	now        func() time.Time
}

// SyncerOption configures a Syncer.
type SyncerOption func(*Syncer)

// WithLogger sets the structured logger used for sync progress reporting.
func WithLogger(logger *slog.Logger) SyncerOption {
	return func(s *Syncer) {
		if logger != nil {
			s.logger = logger
		}
	}
}

// WithPlayersTTL overrides the cache TTL for /players/nfl (default 24h).
func WithPlayersTTL(ttl time.Duration) SyncerOption {
	return func(s *Syncer) {
		if ttl > 0 {
			s.playersTTL = ttl
		}
	}
}

// WithClock overrides the time source used for timestamps and TTL checks (useful in tests).
func WithClock(now func() time.Time) SyncerOption {
	return func(s *Syncer) {
		if now != nil {
			s.now = now
		}
	}
}

// NewSyncer creates a Bronze-layer Sleeper syncer backed by the provided client, DB, and config.
func NewSyncer(client *Client, db *sql.DB, cfg *config.Config, opts ...SyncerOption) (*Syncer, error) {
	if client == nil {
		return nil, errors.New("sleeper client is required")
	}
	if db == nil {
		return nil, errors.New("database connection is required")
	}
	if cfg == nil {
		return nil, errors.New("config is required")
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	s := &Syncer{
		client:     client,
		db:         db,
		cfg:        cfg,
		logger:     slog.Default(),
		playersTTL: DefaultPlayersTTL,
		now:        func() time.Time { return time.Now().UTC() },
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s, nil
}

// SyncFull runs a full-history sync across all discovered seasons, respecting immutable cache entries unless force is true.
func (s *Syncer) SyncFull(ctx context.Context, force bool) (*SyncResult, error) {
	return s.Sync(ctx, SyncOptions{Mode: SyncFull, Force: force})
}

// SyncCurrent refreshes only active (non-complete) leagues, /state/nfl, and stale /players/nfl.
func (s *Syncer) SyncCurrent(ctx context.Context, force bool) (*SyncResult, error) {
	return s.Sync(ctx, SyncOptions{Mode: SyncCurrent, Force: force})
}

// Sync executes a Bronze-layer sync according to opts.
func (s *Syncer) Sync(ctx context.Context, opts SyncOptions) (*SyncResult, error) {
	if opts.Mode == "" {
		opts.Mode = SyncFull
	}
	if opts.Mode != SyncFull && opts.Mode != SyncCurrent {
		return nil, fmt.Errorf("unsupported sync mode %q (expected %q or %q)", opts.Mode, SyncFull, SyncCurrent)
	}

	startedAt := s.now()
	result := &SyncResult{
		Mode:  opts.Mode,
		Force: opts.Force,
	}

	s.logger.Info("starting sleeper bronze sync",
		"mode", opts.Mode,
		"force", opts.Force,
		"root_league_id", s.cfg.RootLeagueID,
		"supplemental_league_ids", s.cfg.SupplementalLeagueIDs,
	)

	// 1. Fetch and store /state/nfl.
	nflState, err := s.syncNFLState(ctx, result)
	if err != nil {
		return result, fmt.Errorf("sync nfl state: %w", err)
	}
	result.NFLState = nflState

	// 2. Discover league history chain + supplemental IDs.
	discovered, err := s.discoverLeagues(ctx, opts, result)
	if err != nil {
		return result, fmt.Errorf("discover leagues: %w", err)
	}
	result.DiscoveredLeagues = make([]LeagueSummary, 0, len(discovered))
	for _, dl := range discovered {
		result.DiscoveredLeagues = append(result.DiscoveredLeagues, *dl.summary)
	}

	seasons := make([]string, 0, len(discovered))
	for _, dl := range discovered {
		seasons = append(seasons, fmt.Sprintf("%s(%s:%s)", dl.summary.Season, dl.summary.LeagueID, dl.summary.Status))
	}
	s.logger.Info("discovered league history",
		"count", len(discovered),
		"leagues", seasons,
	)

	// 3. Sync endpoints for each eligible league.
	for _, dl := range discovered {
		league := dl.summary
		isComplete := league.Status == "complete"

		if opts.Mode == SyncCurrent && isComplete && !dl.transitionedToComplete {
			result.SkippedLeagues = append(result.SkippedLeagues, league.LeagueID)
			s.logger.Info("skipping completed league in current sync mode",
				"season", league.Season,
				"league_id", league.LeagueID,
				"status", league.Status,
			)
			continue
		}

		if err := s.syncLeague(ctx, league, nflState, opts, result); err != nil {
			return result, fmt.Errorf("sync league %s (season %s): %w", league.LeagueID, league.Season, err)
		}
		result.SyncedLeagues = append(result.SyncedLeagues, league.LeagueID)
	}

	// 4. Sync /players/nfl with 24-hour TTL tracked via sync_state.
	playersFetched, err := s.syncPlayers(ctx, opts.Force, result)
	if err != nil {
		return result, fmt.Errorf("sync players dictionary: %w", err)
	}
	result.PlayersFetched = playersFetched

	result.Duration = s.now().Sub(startedAt)
	if result.Duration < 0 {
		result.Duration = 0
	}

	s.logger.Info("sleeper bronze sync complete",
		"mode", result.Mode,
		"force", result.Force,
		"leagues_discovered", len(result.DiscoveredLeagues),
		"leagues_synced", len(result.SyncedLeagues),
		"leagues_skipped", len(result.SkippedLeagues),
		"http_calls", result.HTTPCalls,
		"cache_hits", result.CacheHits,
		"players_fetched", result.PlayersFetched,
		"duration", result.Duration.Round(time.Millisecond),
	)

	return result, nil
}

type discoveredLeague struct {
	summary                *LeagueSummary
	transitionedToComplete bool
}

func (s *Syncer) syncNFLState(ctx context.Context, result *SyncResult) (*NFLState, error) {
	raw, state, err := s.client.GetNFLState(ctx)
	if err != nil {
		return nil, err
	}
	result.HTTPCalls++

	hash, err := s.upsertRawPayload(ctx, EndpointNFLState, raw, false)
	if err != nil {
		return nil, err
	}
	if err := s.upsertSyncState(ctx, ResourceKeyNFLState, "ok", hash); err != nil {
		return nil, err
	}

	s.logger.Info("endpoint fetched",
		"endpoint", EndpointNFLState,
		"nfl_season", state.Season,
		"nfl_leg", state.Leg,
		"season_type", state.SeasonType,
		"bytes", len(raw),
	)
	return state, nil
}

func (s *Syncer) discoverLeagues(ctx context.Context, opts SyncOptions, result *SyncResult) ([]discoveredLeague, error) {
	seeds := make([]string, 0, 1+len(s.cfg.SupplementalLeagueIDs))
	seeds = append(seeds, s.cfg.RootLeagueID)
	seeds = append(seeds, s.cfg.SupplementalLeagueIDs...)

	seen := make(map[string]struct{}, len(seeds))
	var discovered []discoveredLeague

	// In SyncCurrent mode, only force-refresh mutable leagues/players; keep immutable historical league metadata cached.
	forceLeagueMetadata := opts.Force && opts.Mode == SyncFull

	for _, seed := range seeds {
		curr := strings.TrimSpace(seed)
		for curr != "" && curr != "0" {
			if _, ok := seen[curr]; ok {
				break
			}
			seen[curr] = struct{}{}

			endpoint := fmt.Sprintf("/league/%s", curr)
			cached, found, err := s.getCachedPayload(ctx, endpoint)
			if err != nil {
				return nil, fmt.Errorf("lookup cached %s: %w", endpoint, err)
			}

			var summary *LeagueSummary
			var transitioned bool

			if found && cached.isImmutable && !forceLeagueMetadata {
				summary, err = UnmarshalLeagueSummary(cached.payloadJSON)
				if err != nil {
					return nil, fmt.Errorf("parse cached %s: %w", endpoint, err)
				}
				result.CacheHits++
				s.logger.Info("endpoint cache hit",
					"season", summary.Season,
					"league_id", summary.LeagueID,
					"endpoint", endpoint,
				)
			} else {
				var raw []byte
				raw, summary, err = s.client.GetLeague(ctx, curr)
				if err != nil {
					return nil, fmt.Errorf("fetch %s: %w", endpoint, err)
				}
				result.HTTPCalls++

				isComplete := summary.Status == "complete"
				if _, err := s.upsertRawPayload(ctx, endpoint, raw, isComplete); err != nil {
					return nil, err
				}
				if found && !cached.isImmutable && isComplete {
					transitioned = true
				}

				s.logger.Info("endpoint fetched",
					"season", summary.Season,
					"league_id", summary.LeagueID,
					"endpoint", endpoint,
					"status", summary.Status,
					"immutable", isComplete,
					"bytes", len(raw),
				)
			}

			discovered = append(discovered, discoveredLeague{
				summary:                summary,
				transitionedToComplete: transitioned,
			})

			prev := strings.TrimSpace(summary.PreviousLeagueID)
			if prev == "" || prev == "0" {
				break
			}
			curr = prev
		}
	}

	return discovered, nil
}

func (s *Syncer) syncLeague(ctx context.Context, league *LeagueSummary, nflState *NFLState, opts SyncOptions, result *SyncResult) error {
	isImmutable := league.Status == "complete"
	startWeek, maxWeek := computeWeekRange(league, nflState)

	httpBefore := result.HTTPCalls
	cacheBefore := result.CacheHits

	s.logger.Info("syncing league",
		"season", league.Season,
		"league_id", league.LeagueID,
		"status", league.Status,
		"immutable", isImmutable,
		"start_week", startWeek,
		"max_week", maxWeek,
	)

	// Static per-league endpoints (/league/{id} was already fetched/cached during discovery).
	leagueEndpoints := []string{
		fmt.Sprintf("/league/%s/users", league.LeagueID),
		fmt.Sprintf("/league/%s/rosters", league.LeagueID),
	}
	for _, ep := range leagueEndpoints {
		if _, err := s.fetchOrCache(ctx, league.Season, league.LeagueID, ep, isImmutable, opts.Force, result); err != nil {
			return err
		}
	}

	// Drafts + per-draft detail and picks.
	draftsEndpoint := fmt.Sprintf("/league/%s/drafts", league.LeagueID)
	draftsRaw, err := s.fetchOrCache(ctx, league.Season, league.LeagueID, draftsEndpoint, isImmutable, opts.Force, result)
	if err != nil {
		return err
	}
	drafts, err := UnmarshalDraftSummaries(draftsRaw)
	if err != nil {
		return fmt.Errorf("parse %s: %w", draftsEndpoint, err)
	}
	seenDrafts := make(map[string]struct{}, len(drafts))
	for _, d := range drafts {
		if _, dup := seenDrafts[d.DraftID]; dup {
			continue
		}
		seenDrafts[d.DraftID] = struct{}{}

		draftEndpoint := fmt.Sprintf("/draft/%s", d.DraftID)
		if _, err := s.fetchOrCache(ctx, league.Season, league.LeagueID, draftEndpoint, isImmutable, opts.Force, result); err != nil {
			return err
		}
		picksEndpoint := fmt.Sprintf("/draft/%s/picks", d.DraftID)
		if _, err := s.fetchOrCache(ctx, league.Season, league.LeagueID, picksEndpoint, isImmutable, opts.Force, result); err != nil {
			return err
		}
	}

	// Playoff brackets & traded picks.
	bracketEndpoints := []string{
		fmt.Sprintf("/league/%s/winners_bracket", league.LeagueID),
		fmt.Sprintf("/league/%s/losers_bracket", league.LeagueID),
		fmt.Sprintf("/league/%s/traded_picks", league.LeagueID),
	}
	for _, ep := range bracketEndpoints {
		if _, err := s.fetchOrCache(ctx, league.Season, league.LeagueID, ep, isImmutable, opts.Force, result); err != nil {
			return err
		}
	}

	// Offseason / pre-week-1 transactions (week 0).
	txWeek0 := fmt.Sprintf("/league/%s/transactions/0", league.LeagueID)
	if _, err := s.fetchOrCache(ctx, league.Season, league.LeagueID, txWeek0, isImmutable, opts.Force, result); err != nil {
		return err
	}

	// Weekly matchups and transactions for start_week..max_week.
	for week := startWeek; week <= maxWeek; week++ {
		matchupEP := fmt.Sprintf("/league/%s/matchups/%d", league.LeagueID, week)
		if _, err := s.fetchOrCache(ctx, league.Season, league.LeagueID, matchupEP, isImmutable, opts.Force, result); err != nil {
			return err
		}

		txEP := fmt.Sprintf("/league/%s/transactions/%d", league.LeagueID, week)
		if _, err := s.fetchOrCache(ctx, league.Season, league.LeagueID, txEP, isImmutable, opts.Force, result); err != nil {
			return err
		}
	}

	// Record league-level sync_state.
	leagueResourceKey := fmt.Sprintf("league:%s", league.LeagueID)
	if err := s.upsertSyncState(ctx, leagueResourceKey, "ok", ""); err != nil {
		return err
	}

	s.logger.Info("league sync complete",
		"season", league.Season,
		"league_id", league.LeagueID,
		"drafts", len(seenDrafts),
		"weeks_synced", max(0, maxWeek-startWeek+1),
		"http_calls", result.HTTPCalls-httpBefore,
		"cache_hits", result.CacheHits-cacheBefore,
	)

	return nil
}

func (s *Syncer) syncPlayers(ctx context.Context, force bool, result *SyncResult) (bool, error) {
	if !force {
		fresh, age, err := s.isPlayersCacheFresh(ctx)
		if err != nil {
			return false, err
		}
		if fresh {
			result.CacheHits++
			s.logger.Info("endpoint cache hit",
				"endpoint", EndpointPlayersNFL,
				"age", age.Round(time.Second),
				"ttl", s.playersTTL,
			)
			return false, nil
		}
	}

	raw, err := s.client.Get(ctx, EndpointPlayersNFL)
	if err != nil {
		return false, err
	}
	result.HTTPCalls++

	hash, err := s.upsertRawPayload(ctx, EndpointPlayersNFL, raw, false)
	if err != nil {
		return false, err
	}
	if err := s.upsertSyncState(ctx, ResourceKeyPlayersNFL, "ok", hash); err != nil {
		return false, err
	}

	s.logger.Info("endpoint fetched",
		"endpoint", EndpointPlayersNFL,
		"bytes", len(raw),
		"ttl", s.playersTTL,
	)
	return true, nil
}

func (s *Syncer) isPlayersCacheFresh(ctx context.Context) (bool, time.Duration, error) {
	_, foundPayload, err := s.getCachedPayload(ctx, EndpointPlayersNFL)
	if err != nil {
		return false, 0, fmt.Errorf("check cached %s: %w", EndpointPlayersNFL, err)
	}
	if !foundPayload {
		return false, 0, nil
	}

	var lastSyncedStr, status string
	err = s.db.QueryRowContext(ctx,
		`SELECT last_synced_at, status FROM sync_state WHERE resource_key = ?`,
		ResourceKeyPlayersNFL,
	).Scan(&lastSyncedStr, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return false, 0, nil
	}
	if err != nil {
		return false, 0, fmt.Errorf("query sync_state for %s: %w", ResourceKeyPlayersNFL, err)
	}
	if status != "ok" {
		return false, 0, nil
	}

	lastSynced, err := time.Parse(time.RFC3339, lastSyncedStr)
	if err != nil {
		// Fall back to RFC3339Nano in case fractional seconds were stored.
		lastSynced, err = time.Parse(time.RFC3339Nano, lastSyncedStr)
		if err != nil {
			return false, 0, nil
		}
	}

	age := s.now().Sub(lastSynced)
	if age < 0 {
		age = 0
	}
	return age < s.playersTTL, age, nil
}

func (s *Syncer) fetchOrCache(
	ctx context.Context,
	season string,
	leagueID string,
	endpoint string,
	isImmutable bool,
	force bool,
	result *SyncResult,
) ([]byte, error) {
	if !force {
		cached, found, err := s.getCachedPayload(ctx, endpoint)
		if err != nil {
			return nil, fmt.Errorf("lookup cached %s: %w", endpoint, err)
		}
		if found && cached.isImmutable {
			result.CacheHits++
			s.logger.Info("endpoint cache hit",
				"season", season,
				"league_id", leagueID,
				"endpoint", endpoint,
			)
			return cached.payloadJSON, nil
		}
	}

	raw, err := s.client.Get(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	result.HTTPCalls++

	if _, err := s.upsertRawPayload(ctx, endpoint, raw, isImmutable); err != nil {
		return nil, err
	}

	s.logger.Info("endpoint fetched",
		"season", season,
		"league_id", leagueID,
		"endpoint", endpoint,
		"immutable", isImmutable,
		"bytes", len(raw),
	)
	return raw, nil
}

type cachedPayload struct {
	payloadJSON []byte
	sha256      string
	isImmutable bool
	fetchedAt   string
}

func (s *Syncer) getCachedPayload(ctx context.Context, endpoint string) (*cachedPayload, bool, error) {
	var payloadStr, hash, fetchedAt string
	var immutableInt int
	err := s.db.QueryRowContext(ctx,
		`SELECT payload_json, sha256, is_immutable, fetched_at FROM raw_sleeper_payloads WHERE endpoint = ?`,
		endpoint,
	).Scan(&payloadStr, &hash, &immutableInt, &fetchedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &cachedPayload{
		payloadJSON: []byte(payloadStr),
		sha256:      hash,
		isImmutable: immutableInt != 0,
		fetchedAt:   fetchedAt,
	}, true, nil
}

func (s *Syncer) upsertRawPayload(ctx context.Context, endpoint string, raw []byte, isImmutable bool) (string, error) {
	hash := sha256Hex(raw)
	immutableInt := 0
	if isImmutable {
		immutableInt = 1
	}
	fetchedAt := s.now().UTC().Format(time.RFC3339)

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO raw_sleeper_payloads (endpoint, payload_json, sha256, is_immutable, fetched_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(endpoint) DO UPDATE SET
			payload_json = excluded.payload_json,
			sha256       = excluded.sha256,
			is_immutable = excluded.is_immutable,
			fetched_at   = excluded.fetched_at
	`, endpoint, string(raw), hash, immutableInt, fetchedAt)
	if err != nil {
		return "", fmt.Errorf("upsert raw_sleeper_payloads(%s): %w", endpoint, err)
	}
	return hash, nil
}

func (s *Syncer) upsertSyncState(ctx context.Context, resourceKey, status, payloadHash string) error {
	lastSyncedAt := s.now().UTC().Format(time.RFC3339)
	var hashArg any
	if payloadHash != "" {
		hashArg = payloadHash
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO sync_state (resource_key, last_synced_at, status, payload_hash)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(resource_key) DO UPDATE SET
			last_synced_at = excluded.last_synced_at,
			status         = excluded.status,
			payload_hash   = excluded.payload_hash
	`, resourceKey, lastSyncedAt, status, hashArg)
	if err != nil {
		return fmt.Errorf("upsert sync_state(%s): %w", resourceKey, err)
	}
	return nil
}

// computeWeekRange determines the inclusive [startWeek, maxWeek] range of regular/playoff
// weeks to sync for matchups and transactions. If maxWeek < startWeek, no numbered weeks
// beyond week 0 are synced.
//
// We always start at week 1 rather than trusting league.Settings.StartWeek because
// historical Sleeper leagues (e.g., 2019 and 2020) can report settings.start_week > 1
// even when earlier weeks have played matchups and transactions.
func computeWeekRange(league *LeagueSummary, nflState *NFLState) (startWeek, maxWeek int) {
	startWeek = 1

	switch league.Status {
	case "complete":
		maxWeek = league.Settings.Leg
	case "in_season":
		maxWeek = league.Settings.Leg
		if nflState != nil && nflState.Leg < maxWeek {
			maxWeek = nflState.Leg
		}
	default:
		// pre_draft, drafting, or unknown pre-season status.
		if nflState != nil && nflState.Season == league.Season {
			maxWeek = min(league.Settings.Leg, nflState.Leg)
		} else {
			maxWeek = 0
		}
	}

	if maxWeek < 0 {
		maxWeek = 0
	}
	return startWeek, maxWeek
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
