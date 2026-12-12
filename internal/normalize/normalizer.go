package normalize

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"

	"ffmcp/internal/config"
)

// Normalizer transforms Bronze payloads in raw_sleeper_payloads into the normalized
// Silver relational tables completely offline (zero live HTTP calls).
type Normalizer struct {
	db     *sql.DB
	cfg    *config.Config
	logger *slog.Logger
	now    func() time.Time
}

// Option configures a Normalizer.
type Option func(*Normalizer)

// WithLogger sets the structured logger used during normalization.
func WithLogger(logger *slog.Logger) Option {
	return func(n *Normalizer) {
		if logger != nil {
			n.logger = logger
		}
	}
}

// New creates a new offline Silver Normalizer backed by db and cfg.
func New(db *sql.DB, cfg *config.Config, opts ...Option) (*Normalizer, error) {
	if db == nil {
		return nil, errors.New("database connection is required")
	}
	if cfg == nil {
		cfg = &config.Config{ManagerAliases: map[string]string{}}
	}

	n := &Normalizer{
		db:     db,
		cfg:    cfg,
		logger: slog.Default(),
		now:    func() time.Time { return time.Now().UTC() },
	}
	for _, opt := range opts {
		if opt != nil {
			opt(n)
		}
	}
	return n, nil
}

// NormalizeAll deterministically rebuilds the Silver tables exclusively from raw_sleeper_payloads.
// Each season's normalization executes inside its own SQLite transaction, and repeated runs
// are 100% idempotent.
func (n *Normalizer) NormalizeAll(ctx context.Context) (*Result, error) {
	startedAt := n.now()
	res := &Result{}

	// 1. Normalize /players/nfl dictionary first so player positions are available in memory.
	playersIdx, playersCount, err := n.normalizePlayers(ctx)
	if err != nil {
		return res, fmt.Errorf("normalize players: %w", err)
	}
	res.PlayersNormalized = playersCount

	// 2. Discover all leagues in raw_sleeper_payloads and order chronologically.
	leagues, err := n.discoverLeagues(ctx)
	if err != nil {
		return res, fmt.Errorf("discover leagues from raw_sleeper_payloads: %w", err)
	}

	// 3. Resolve managers and Sleeper user aliases across all leagues chronologically.
	mgrCount, aliasCount, err := n.normalizeIdentity(ctx, leagues)
	if err != nil {
		return res, fmt.Errorf("normalize managers and aliases: %w", err)
	}
	res.ManagersNormalized = mgrCount
	res.AliasesNormalized = aliasCount

	// 4. Normalize each season inside its own SQLite transaction.
	for _, lm := range leagues {
		stats, err := n.normalizeSeason(ctx, lm, playersIdx)
		if err != nil {
			return res, fmt.Errorf("normalize league %s (season %d): %w", lm.raw.LeagueID, lm.seasonInt, err)
		}
		res.LeaguesNormalized++
		res.NormalizedLeagueIDs = append(res.NormalizedLeagueIDs, lm.raw.LeagueID)
		res.SeasonTeamsNormalized += stats.seasonTeams
		res.BracketMatches += stats.bracketMatches
		res.MatchupsNormalized += stats.matchups
		res.TeamWeeksNormalized += stats.teamWeeks
		res.TeamWeekPlayers += stats.teamWeekPlayers
		res.DraftsNormalized += stats.drafts
		res.DraftPicksNormalized += stats.draftPicks
		res.TransactionsNormalized += stats.transactions
		res.TransactionAssets += stats.transactionAssets
		res.TradedPicksNormalized += stats.tradedPicks

		n.logger.Info("normalized season",
			"season", lm.seasonInt,
			"league_id", lm.raw.LeagueID,
			"status", lm.raw.Status,
			"teams", stats.seasonTeams,
			"matchups", stats.matchups,
			"team_weeks", stats.teamWeeks,
			"draft_picks", stats.draftPicks,
			"transactions", stats.transactions,
		)
	}

	// 5. Remove any orphaned manager rows left over if ManagerAliases changed between runs.
	if err := n.pruneOrphanManagers(ctx); err != nil {
		return res, fmt.Errorf("prune orphan managers: %w", err)
	}

	res.Duration = n.now().Sub(startedAt)
	if res.Duration < 0 {
		res.Duration = 0
	}
	return res, nil
}

// NormalizeLeague re-normalizes a single league_id from raw_sleeper_payloads inside a transaction.
func (n *Normalizer) NormalizeLeague(ctx context.Context, leagueID string) (*Result, error) {
	leagueID = strings.TrimSpace(leagueID)
	if leagueID == "" {
		return nil, errors.New("league_id is required")
	}

	startedAt := n.now()
	res := &Result{}

	playersIdx, playersCount, err := n.normalizePlayers(ctx)
	if err != nil {
		return res, fmt.Errorf("normalize players: %w", err)
	}
	res.PlayersNormalized = playersCount

	allLeagues, err := n.discoverLeagues(ctx)
	if err != nil {
		return res, err
	}
	var target *leagueMeta
	for i := range allLeagues {
		if allLeagues[i].raw.LeagueID == leagueID {
			target = &allLeagues[i]
			break
		}
	}
	if target == nil {
		return res, fmt.Errorf("league %q not found in raw_sleeper_payloads", leagueID)
	}

	mgrCount, aliasCount, err := n.normalizeIdentity(ctx, []leagueMeta{*target})
	if err != nil {
		return res, err
	}
	res.ManagersNormalized = mgrCount
	res.AliasesNormalized = aliasCount

	stats, err := n.normalizeSeason(ctx, *target, playersIdx)
	if err != nil {
		return res, err
	}
	res.LeaguesNormalized = 1
	res.NormalizedLeagueIDs = []string{leagueID}
	res.SeasonTeamsNormalized = stats.seasonTeams
	res.BracketMatches = stats.bracketMatches
	res.MatchupsNormalized = stats.matchups
	res.TeamWeeksNormalized = stats.teamWeeks
	res.TeamWeekPlayers = stats.teamWeekPlayers
	res.DraftsNormalized = stats.drafts
	res.DraftPicksNormalized = stats.draftPicks
	res.TransactionsNormalized = stats.transactions
	res.TransactionAssets = stats.transactionAssets
	res.TradedPicksNormalized = stats.tradedPicks

	res.Duration = n.now().Sub(startedAt)
	if res.Duration < 0 {
		res.Duration = 0
	}
	return res, nil
}

func (n *Normalizer) discoverLeagues(ctx context.Context) ([]leagueMeta, error) {
	rows, err := n.db.QueryContext(ctx, `
		SELECT endpoint, payload_json
		FROM raw_sleeper_payloads
		WHERE endpoint LIKE '/league/%'
		ORDER BY endpoint ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("query league payloads: %w", err)
	}
	defer rows.Close()

	byID := make(map[string]leagueMeta)
	for rows.Next() {
		var ep, payload string
		if err := rows.Scan(&ep, &payload); err != nil {
			return nil, fmt.Errorf("scan league payload: %w", err)
		}
		trimmed := strings.TrimPrefix(ep, "/league/")
		if trimmed == "" || strings.Contains(trimmed, "/") {
			continue
		}
		if isNullOrEmptyJSON([]byte(payload)) {
			continue
		}

		var rl rawLeague
		if err := json.Unmarshal([]byte(payload), &rl); err != nil {
			return nil, fmt.Errorf("unmarshal %s: %w", ep, err)
		}
		rl.LeagueID = strings.TrimSpace(rl.LeagueID)
		if rl.LeagueID == "" {
			rl.LeagueID = trimmed
		}

		var settings rawLeagueSettings
		if !isNullOrEmptyJSON(rl.Settings) {
			if err := json.Unmarshal(rl.Settings, &settings); err != nil {
				return nil, fmt.Errorf("unmarshal settings for %s: %w", ep, err)
			}
		}

		seasonInt := parseSeasonInt(rl.Season, 0)
		byID[rl.LeagueID] = leagueMeta{
			raw:       rl,
			settings:  settings,
			seasonInt: seasonInt,
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate league payloads: %w", err)
	}

	// Mark supplemental leagues: explicit SupplementalLeagueIDs (and any leagues reachable only via supplemental chains).
	primaryChain := make(map[string]bool)
	if root := strings.TrimSpace(n.cfg.RootLeagueID); root != "" {
		curr := root
		for curr != "" && curr != "0" && !primaryChain[curr] {
			lm, ok := byID[curr]
			if !ok {
				break
			}
			primaryChain[curr] = true
			curr = strings.TrimSpace(lm.raw.PreviousLeagueID)
		}
	}

	suppSet := make(map[string]bool)
	for _, sID := range n.cfg.SupplementalLeagueIDs {
		curr := strings.TrimSpace(sID)
		for curr != "" && curr != "0" && !suppSet[curr] {
			if primaryChain[curr] {
				break
			}
			suppSet[curr] = true
			lm, ok := byID[curr]
			if !ok {
				break
			}
			curr = strings.TrimSpace(lm.raw.PreviousLeagueID)
		}
	}

	leagues := make([]leagueMeta, 0, len(byID))
	for id, lm := range byID {
		if suppSet[id] {
			lm.isSupplemental = true
		}
		leagues = append(leagues, lm)
	}

	sort.Slice(leagues, func(i, j int) bool {
		if leagues[i].seasonInt != leagues[j].seasonInt {
			return leagues[i].seasonInt < leagues[j].seasonInt
		}
		return leagues[i].raw.LeagueID < leagues[j].raw.LeagueID
	})

	return leagues, nil
}

type aliasRecord struct {
	sleeperUserID string
	managerID     string
	displayName   string
	username      string
	avatar        string
	fromUsers     bool
}

func (n *Normalizer) normalizeIdentity(ctx context.Context, leagues []leagueMeta) (int, int, error) {
	aliases := make(map[string]*aliasRecord)
	managerCanonName := make(map[string]string)
	managerCanonDirect := make(map[string]bool) // true when canonical_name came from sleeper_user_id == manager_id

	recordUser := func(uid, displayName, username, avatar string, fromUsers bool) {
		uid = strings.TrimSpace(uid)
		if uid == "" {
			return
		}
		mgrID := n.cfg.CanonicalManagerID(uid)
		displayName = strings.TrimSpace(displayName)
		username = strings.TrimSpace(username)
		avatar = strings.TrimSpace(avatar)

		rec, exists := aliases[uid]
		if !exists {
			rec = &aliasRecord{
				sleeperUserID: uid,
				managerID:     mgrID,
				displayName:   uid,
			}
			aliases[uid] = rec
		}
		rec.managerID = mgrID

		if fromUsers {
			rec.fromUsers = true
			if displayName != "" {
				rec.displayName = displayName
			}
			if username != "" {
				rec.username = username
			}
			if avatar != "" {
				rec.avatar = avatar
			}
		} else if !rec.fromUsers && displayName != "" {
			rec.displayName = displayName
		}

		// Pick canonical_name: latest season's display_name for the canonical user_id wins;
		// otherwise fall back to latest alias display_name, then manager_id.
		candidateName := displayName
		if candidateName == "" {
			candidateName = username
		}
		if candidateName != "" {
			if uid == mgrID {
				managerCanonName[mgrID] = candidateName
				managerCanonDirect[mgrID] = true
			} else if !managerCanonDirect[mgrID] {
				managerCanonName[mgrID] = candidateName
			}
		}
		if _, ok := managerCanonName[mgrID]; !ok {
			managerCanonName[mgrID] = mgrID
		}
	}

	// Scan leagues chronologically (oldest -> newest) so the latest display_name/avatar wins.
	for _, lm := range leagues {
		lid := lm.raw.LeagueID

		if raw, ok, err := n.loadRawPayload(ctx, fmt.Sprintf("/league/%s/users", lid)); err != nil {
			return 0, 0, err
		} else if ok && !isNullOrEmptyJSON(raw) {
			var users []rawUser
			if err := json.Unmarshal(raw, &users); err != nil {
				return 0, 0, fmt.Errorf("unmarshal /league/%s/users: %w", lid, err)
			}
			for _, u := range users {
				recordUser(u.UserID, u.DisplayName, u.Username, u.Avatar, true)
			}
		}

		if raw, ok, err := n.loadRawPayload(ctx, fmt.Sprintf("/league/%s/rosters", lid)); err != nil {
			return 0, 0, err
		} else if ok && !isNullOrEmptyJSON(raw) {
			var rosters []rawRoster
			if err := json.Unmarshal(raw, &rosters); err != nil {
				return 0, 0, fmt.Errorf("unmarshal /league/%s/rosters: %w", lid, err)
			}
			for _, r := range rosters {
				recordUser(r.OwnerID, "", "", "", false)
				for _, co := range r.CoOwners {
					recordUser(co, "", "", "", false)
				}
			}
		}
	}

	if len(aliases) == 0 {
		return 0, 0, nil
	}

	tx, err := n.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, fmt.Errorf("begin identity tx: %w", err)
	}
	defer tx.Rollback()

	mgrIDs := make([]string, 0, len(managerCanonName))
	for mid := range managerCanonName {
		mgrIDs = append(mgrIDs, mid)
	}
	sort.Strings(mgrIDs)

	for _, mid := range mgrIDs {
		cname := managerCanonName[mid]
		if strings.TrimSpace(cname) == "" {
			cname = mid
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO managers (manager_id, canonical_name, notes)
			VALUES (?, ?, NULL)
			ON CONFLICT(manager_id) DO UPDATE SET
				canonical_name = excluded.canonical_name
		`, mid, cname); err != nil {
			return 0, 0, fmt.Errorf("upsert manager %s: %w", mid, err)
		}
	}

	aliasIDs := make([]string, 0, len(aliases))
	for uid := range aliases {
		aliasIDs = append(aliasIDs, uid)
	}
	sort.Strings(aliasIDs)

	for _, uid := range aliasIDs {
		a := aliases[uid]
		dname := a.displayName
		if strings.TrimSpace(dname) == "" {
			dname = a.sleeperUserID
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO manager_sleeper_aliases (sleeper_user_id, manager_id, display_name, username, avatar)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(sleeper_user_id) DO UPDATE SET
				manager_id   = excluded.manager_id,
				display_name = excluded.display_name,
				username     = excluded.username,
				avatar       = excluded.avatar
		`, a.sleeperUserID, a.managerID, dname, nullIfEmpty(a.username), nullIfEmpty(a.avatar)); err != nil {
			return 0, 0, fmt.Errorf("upsert alias %s: %w", uid, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, 0, fmt.Errorf("commit identity tx: %w", err)
	}

	return len(mgrIDs), len(aliasIDs), nil
}

func (n *Normalizer) ensureUserInTx(ctx context.Context, tx *sql.Tx, userID string, u rawUser) error {
	uid := strings.TrimSpace(userID)
	if uid == "" {
		return nil
	}
	mgrID := n.cfg.CanonicalManagerID(uid)
	displayName := strings.TrimSpace(u.DisplayName)
	if displayName == "" {
		displayName = uid
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO managers (manager_id, canonical_name, notes)
		VALUES (?, ?, NULL)
		ON CONFLICT(manager_id) DO NOTHING
	`, mgrID, displayName); err != nil {
		return fmt.Errorf("ensure manager %s: %w", mgrID, err)
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO manager_sleeper_aliases (sleeper_user_id, manager_id, display_name, username, avatar)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(sleeper_user_id) DO NOTHING
	`, uid, mgrID, displayName, nullIfEmpty(u.Username), nullIfEmpty(u.Avatar)); err != nil {
		return fmt.Errorf("ensure alias %s: %w", uid, err)
	}

	return nil
}

func (n *Normalizer) pruneOrphanManagers(ctx context.Context) error {
	_, err := n.db.ExecContext(ctx, `
		DELETE FROM managers
		WHERE manager_id NOT IN (SELECT DISTINCT manager_id FROM manager_sleeper_aliases)
		  AND manager_id NOT IN (SELECT DISTINCT manager_id FROM season_teams WHERE manager_id IS NOT NULL)
		  AND manager_id NOT IN (SELECT DISTINCT manager_id FROM season_team_co_owners)
		  AND manager_id NOT IN (SELECT DISTINCT team1_manager_id FROM matchups WHERE team1_manager_id IS NOT NULL)
		  AND manager_id NOT IN (SELECT DISTINCT team2_manager_id FROM matchups WHERE team2_manager_id IS NOT NULL)
		  AND manager_id NOT IN (SELECT DISTINCT manager_id FROM team_weeks WHERE manager_id IS NOT NULL)
		  AND manager_id NOT IN (SELECT DISTINCT opponent_manager_id FROM team_weeks WHERE opponent_manager_id IS NOT NULL)
		  AND manager_id NOT IN (SELECT DISTINCT manager_id FROM draft_slots WHERE manager_id IS NOT NULL)
		  AND manager_id NOT IN (SELECT DISTINCT manager_id FROM draft_picks WHERE manager_id IS NOT NULL)
		  AND manager_id NOT IN (SELECT DISTINCT creator_manager_id FROM transactions WHERE creator_manager_id IS NOT NULL)
		  AND manager_id NOT IN (SELECT DISTINCT owner_manager_id FROM traded_picks WHERE owner_manager_id IS NOT NULL)
		  AND manager_id NOT IN (SELECT DISTINCT original_manager_id FROM traded_picks WHERE original_manager_id IS NOT NULL)
	`)
	return err
}

func (n *Normalizer) loadRawPayload(ctx context.Context, endpoint string) ([]byte, bool, error) {
	var payload string
	err := n.db.QueryRowContext(ctx,
		`SELECT payload_json FROM raw_sleeper_payloads WHERE endpoint = ?`,
		endpoint,
	).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return []byte(payload), true, nil
}

type numberedPayload struct {
	num     int
	payload []byte
}

func (n *Normalizer) loadNumberedEndpoints(ctx context.Context, prefix string) ([]numberedPayload, error) {
	rows, err := n.db.QueryContext(ctx,
		`SELECT endpoint, payload_json FROM raw_sleeper_payloads WHERE endpoint LIKE ? ORDER BY endpoint ASC`,
		prefix+"%",
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []numberedPayload
	for rows.Next() {
		var ep, payload string
		if err := rows.Scan(&ep, &payload); err != nil {
			return nil, err
		}
		if !strings.HasPrefix(ep, prefix) {
			continue
		}
		suffix := strings.TrimPrefix(ep, prefix)
		if strings.Contains(suffix, "/") {
			continue
		}
		num, err := strconv.Atoi(suffix)
		if err != nil {
			continue
		}
		out = append(out, numberedPayload{num: num, payload: []byte(payload)})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].num < out[j].num
	})
	return out, nil
}

func isNullOrEmptyJSON(raw []byte) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}
