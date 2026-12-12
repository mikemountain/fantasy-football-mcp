package verify

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

type leagueRow struct {
	leagueID         string
	season           int
	name             string
	status           string
	previousLeagueID sql.NullString
	isSupplemental   int
	totalRosters     int
	startWeek        int
	playoffWeekStart sql.NullInt64
	finalLeg         sql.NullInt64
	playoffTeams     sql.NullInt64
	playoffType      sql.NullInt64
}

func (v *Verifier) loadLeagues(ctx context.Context) ([]leagueRow, error) {
	rows, err := v.db.QueryContext(ctx, `
		SELECT
			league_id, season, name, status, previous_league_id,
			is_supplemental, total_rosters, start_week,
			playoff_week_start, final_leg, playoff_teams, playoff_type
		FROM leagues
		ORDER BY season ASC, league_id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []leagueRow
	for rows.Next() {
		var l leagueRow
		if err := rows.Scan(
			&l.leagueID, &l.season, &l.name, &l.status, &l.previousLeagueID,
			&l.isSupplemental, &l.totalRosters, &l.startWeek,
			&l.playoffWeekStart, &l.finalLeg, &l.playoffTeams, &l.playoffType,
		); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (v *Verifier) loadRawPayload(ctx context.Context, endpoint string) ([]byte, bool, error) {
	var payload string
	err := v.db.QueryRowContext(ctx,
		`SELECT payload_json FROM raw_sleeper_payloads WHERE endpoint = ?`,
		endpoint,
	).Scan(&payload)
	if err == sql.ErrNoRows {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return []byte(payload), true, nil
}

func isNullOrEmptyJSON(raw []byte) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

// ============================================================================
// Check 1: Season Coverage
// ============================================================================

func (v *Verifier) checkSeasonCoverage(ctx context.Context) (CheckResult, error) {
	res := CheckResult{
		ID:     "season_coverage",
		Name:   "Season Coverage",
		Status: StatusPass,
	}

	leagues, err := v.loadLeagues(ctx)
	if err != nil {
		return res, fmt.Errorf("load leagues: %w", err)
	}

	// Count raw /league/{id} endpoints in Bronze table.
	rawLeagueIDs := make(map[string]bool)
	rows, err := v.db.QueryContext(ctx, `
		SELECT endpoint FROM raw_sleeper_payloads WHERE endpoint LIKE '/league/%'
	`)
	if err != nil {
		return res, fmt.Errorf("query raw leagues: %w", err)
	}
	for rows.Next() {
		var ep string
		if err := rows.Scan(&ep); err != nil {
			rows.Close()
			return res, err
		}
		trimmed := strings.TrimPrefix(ep, "/league/")
		if trimmed != "" && !strings.Contains(trimmed, "/") {
			rawLeagueIDs[trimmed] = true
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return res, err
	}
	rows.Close()

	// Load season_teams counts per league.
	teamCounts := make(map[string]int)
	tcRows, err := v.db.QueryContext(ctx, `
		SELECT league_id, COUNT(*) FROM season_teams GROUP BY league_id
	`)
	if err != nil {
		return res, fmt.Errorf("count season_teams: %w", err)
	}
	for tcRows.Next() {
		var lid string
		var cnt int
		if err := tcRows.Scan(&lid, &cnt); err != nil {
			tcRows.Close()
			return res, err
		}
		teamCounts[lid] = cnt
	}
	if err := tcRows.Err(); err != nil {
		tcRows.Close()
		return res, err
	}
	tcRows.Close()

	bySeason := make(map[int][]leagueRow)
	byID := make(map[string]leagueRow)
	for _, l := range leagues {
		bySeason[l.season] = append(bySeason[l.season], l)
		byID[l.leagueID] = l
		if !rawLeagueIDs[l.leagueID] {
			res.addFinding(Finding{
				Status:   StatusFail,
				Code:     "MISSING_RAW_LEAGUE_PAYLOAD",
				Season:   l.season,
				LeagueID: l.leagueID,
				Message:  fmt.Sprintf("normalized league %s has no raw /league/%s payload", l.leagueID, l.leagueID),
			})
		}
	}
	for rawID := range rawLeagueIDs {
		if _, ok := byID[rawID]; !ok {
			res.addFinding(Finding{
				Status:   StatusFail,
				Code:     "UNNORMALIZED_RAW_LEAGUE",
				LeagueID: rawID,
				Message:  fmt.Sprintf("raw payload /league/%s was not normalized into leagues table", rawID),
			})
		}
	}

	expectedSeasons := make(map[int]int) // season -> expected is_supplemental (0 or 1)
	for _, s := range v.opts.ExpectedLinkedSeasons {
		expectedSeasons[s] = 0
	}
	for _, s := range v.opts.ExpectedSupplementalSeasons {
		expectedSeasons[s] = 1
	}

	sortedExpected := make([]int, 0, len(expectedSeasons))
	for s := range expectedSeasons {
		sortedExpected = append(sortedExpected, s)
	}
	sort.Ints(sortedExpected)

	for _, season := range sortedExpected {
		wantSupp := expectedSeasons[season]
		list := bySeason[season]
		if len(list) == 0 {
			res.addFinding(Finding{
				Status:  StatusFail,
				Code:    "MISSING_SEASON",
				Season:  season,
				Message: fmt.Sprintf("expected season %d (is_supplemental=%d) is missing from leagues table", season, wantSupp),
			})
			continue
		}
		if len(list) > 1 {
			res.addFinding(Finding{
				Status:  StatusWarn,
				Code:    "DUPLICATE_SEASON",
				Season:  season,
				Message: fmt.Sprintf("found %d leagues for season %d (expected 1)", len(list), season),
			})
		}
		for _, l := range list {
			if l.isSupplemental != wantSupp {
				res.addFinding(Finding{
					Status:   StatusFail,
					Code:     "WRONG_SUPPLEMENTAL_TAG",
					Season:   l.season,
					LeagueID: l.leagueID,
					Message:  fmt.Sprintf("season %d league %s has is_supplemental=%d, want %d", l.season, l.leagueID, l.isSupplemental, wantSupp),
				})
			}
		}
	}

	// Warn if unexpected seasons exist beyond expected list (only if expected list is configured).
	if len(expectedSeasons) > 0 {
		for _, l := range leagues {
			if _, ok := expectedSeasons[l.season]; !ok {
				res.addFinding(Finding{
					Status:   StatusWarn,
					Code:     "UNEXPECTED_SEASON",
					Season:   l.season,
					LeagueID: l.leagueID,
					Message:  fmt.Sprintf("unexpected season %d (league %s, is_supplemental=%d) present in DB", l.season, l.leagueID, l.isSupplemental),
				})
			}
		}
	}

	// Verify linked chain reachability from RootLeagueID when configured.
	if root := strings.TrimSpace(v.cfg.RootLeagueID); root != "" && len(v.opts.ExpectedLinkedSeasons) > 0 {
		chainSeasons := make(map[int]bool)
		visited := make(map[string]bool)
		curr := root
		for curr != "" && curr != "0" && !visited[curr] {
			visited[curr] = true
			l, ok := byID[curr]
			if !ok {
				res.addFinding(Finding{
					Status:   StatusFail,
					Code:     "BROKEN_LEAGUE_CHAIN",
					LeagueID: curr,
					Message:  fmt.Sprintf("league chain referenced missing league_id %s", curr),
				})
				break
			}
			chainSeasons[l.season] = true
			if l.previousLeagueID.Valid {
				curr = strings.TrimSpace(l.previousLeagueID.String)
			} else {
				curr = ""
			}
		}
		for _, s := range v.opts.ExpectedLinkedSeasons {
			if !chainSeasons[s] {
				res.addFinding(Finding{
					Status:  StatusFail,
					Code:    "SEASON_NOT_IN_LINKED_CHAIN",
					Season:  s,
					Message: fmt.Sprintf("expected linked season %d is not reachable from root_league_id %s via previous_league_id", s, root),
				})
			}
		}
	}

	// Verify each league has ExpectedTeamsPerSeason season_teams and matches raw rosters payload.
	for _, l := range leagues {
		cnt := teamCounts[l.leagueID]
		wantTeams := v.opts.ExpectedTeamsPerSeason
		if wantTeams <= 0 {
			wantTeams = l.totalRosters
		}
		if cnt != wantTeams {
			res.addFinding(Finding{
				Status:   StatusFail,
				Code:     "WRONG_SEASON_TEAM_COUNT",
				Season:   l.season,
				LeagueID: l.leagueID,
				Message:  fmt.Sprintf("season %d has %d season_teams, expected %d", l.season, cnt, wantTeams),
			})
		}
		if l.totalRosters != wantTeams {
			res.addFinding(Finding{
				Status:   StatusFail,
				Code:     "WRONG_TOTAL_ROSTERS",
				Season:   l.season,
				LeagueID: l.leagueID,
				Message:  fmt.Sprintf("season %d leagues.total_rosters=%d, expected %d", l.season, l.totalRosters, wantTeams),
			})
		}
		// Cross-check against raw /league/{id}/rosters.
		raw, ok, err := v.loadRawPayload(ctx, fmt.Sprintf("/league/%s/rosters", l.leagueID))
		if err != nil {
			return res, err
		}
		if !ok || isNullOrEmptyJSON(raw) {
			res.addFinding(Finding{
				Status:   StatusFail,
				Code:     "MISSING_RAW_ROSTERS",
				Season:   l.season,
				LeagueID: l.leagueID,
				Message:  fmt.Sprintf("raw payload /league/%s/rosters is missing or empty", l.leagueID),
			})
		} else {
			var rawRosters []json.RawMessage
			if err := json.Unmarshal(raw, &rawRosters); err != nil {
				res.addFinding(Finding{
					Status:   StatusFail,
					Code:     "INVALID_RAW_ROSTERS_JSON",
					Season:   l.season,
					LeagueID: l.leagueID,
					Message:  fmt.Sprintf("failed to parse /league/%s/rosters: %v", l.leagueID, err),
				})
			} else if len(rawRosters) != cnt {
				res.addFinding(Finding{
					Status:   StatusFail,
					Code:     "ROSTER_COUNT_MISMATCH_RAW",
					Season:   l.season,
					LeagueID: l.leagueID,
					Message:  fmt.Sprintf("season_teams count (%d) != raw rosters payload count (%d)", cnt, len(rawRosters)),
				})
			}
		}
	}

	linkedCount := 0
	suppCount := 0
	for _, l := range leagues {
		if l.isSupplemental == 1 {
			suppCount++
		} else {
			linkedCount++
		}
	}
	res.Summary = fmt.Sprintf("checked %d seasons (%d linked, %d supplemental), %d findings",
		len(leagues), linkedCount, suppCount, len(res.Findings))
	return res, nil
}

// ============================================================================
// Check 2: Identity & Continuity
// ============================================================================

func (v *Verifier) checkIdentityContinuity(ctx context.Context) (CheckResult, error) {
	res := CheckResult{
		ID:     "identity_continuity",
		Name:   "Identity & Continuity",
		Status: StatusPass,
	}

	// 2a. Check missing or dangling manager_ids across core tables.
	danglingChecks := []struct {
		code  string
		desc  string
		query string
	}{
		{
			code: "SEASON_TEAMS_MISSING_MANAGER",
			desc: "season_teams row with NULL or dangling manager_id",
			query: `
				SELECT l.season, st.league_id, 0, st.roster_id, COALESCE(st.owner_user_id, ''), COALESCE(st.manager_id, '')
				FROM season_teams st
				JOIN leagues l ON l.league_id = st.league_id
				LEFT JOIN managers m ON m.manager_id = st.manager_id
				WHERE st.manager_id IS NULL OR m.manager_id IS NULL
				ORDER BY l.season, st.roster_id
			`,
		},
		{
			code: "SEASON_TEAMS_ALIAS_MISMATCH",
			desc: "season_teams manager_id does not match manager_sleeper_aliases for owner_user_id",
			query: `
				SELECT l.season, st.league_id, 0, st.roster_id, st.owner_user_id, COALESCE(st.manager_id, '')
				FROM season_teams st
				JOIN leagues l ON l.league_id = st.league_id
				LEFT JOIN manager_sleeper_aliases a ON a.sleeper_user_id = st.owner_user_id
				WHERE st.owner_user_id IS NOT NULL
				  AND (a.manager_id IS NULL OR a.manager_id != st.manager_id)
				ORDER BY l.season, st.roster_id
			`,
		},
		{
			code: "TEAM_WEEKS_MISSING_MANAGER",
			desc: "team_weeks row with NULL or dangling manager_id",
			query: `
				SELECT l.season, tw.league_id, tw.week, tw.roster_id, '', COALESCE(tw.manager_id, '')
				FROM team_weeks tw
				JOIN leagues l ON l.league_id = tw.league_id
				LEFT JOIN managers m ON m.manager_id = tw.manager_id
				WHERE tw.manager_id IS NULL OR m.manager_id IS NULL
				ORDER BY l.season, tw.week, tw.roster_id
			`,
		},
		{
			code: "TEAM_WEEKS_OPPONENT_MISSING_MANAGER",
			desc: "team_weeks row with opponent_roster_id set but NULL/dangling opponent_manager_id",
			query: `
				SELECT l.season, tw.league_id, tw.week, tw.roster_id, '', COALESCE(tw.opponent_manager_id, '')
				FROM team_weeks tw
				JOIN leagues l ON l.league_id = tw.league_id
				LEFT JOIN managers m ON m.manager_id = tw.opponent_manager_id
				WHERE tw.opponent_roster_id IS NOT NULL
				  AND (tw.opponent_manager_id IS NULL OR m.manager_id IS NULL)
				ORDER BY l.season, tw.week, tw.roster_id
			`,
		},
		{
			code: "DRAFT_PICKS_MISSING_MANAGER",
			desc: "draft_picks row with NULL or dangling manager_id",
			query: `
				SELECT l.season, dp.league_id, dp.pick_no, dp.roster_id, COALESCE(dp.picked_by_user_id, ''), COALESCE(dp.manager_id, '')
				FROM draft_picks dp
				JOIN leagues l ON l.league_id = dp.league_id
				LEFT JOIN managers m ON m.manager_id = dp.manager_id
				WHERE dp.manager_id IS NULL OR m.manager_id IS NULL
				ORDER BY l.season, dp.pick_no
			`,
		},
		{
			code: "DRAFT_PICKS_ALIAS_MISMATCH",
			desc: "draft_picks manager_id does not match manager_sleeper_aliases for picked_by_user_id",
			query: `
				SELECT l.season, dp.league_id, dp.pick_no, dp.roster_id, dp.picked_by_user_id, COALESCE(dp.manager_id, '')
				FROM draft_picks dp
				JOIN leagues l ON l.league_id = dp.league_id
				LEFT JOIN manager_sleeper_aliases a ON a.sleeper_user_id = dp.picked_by_user_id
				WHERE dp.picked_by_user_id IS NOT NULL
				  AND (a.manager_id IS NULL OR a.manager_id != dp.manager_id)
				ORDER BY l.season, dp.pick_no
			`,
		},
		{
			code: "TRANSACTIONS_MISSING_CREATOR_MANAGER",
			desc: "transactions row with NULL or dangling creator_manager_id",
			query: `
				SELECT l.season, t.league_id, t.week, 0, COALESCE(t.creator_user_id, ''), COALESCE(t.creator_manager_id, '')
				FROM transactions t
				JOIN leagues l ON l.league_id = t.league_id
				LEFT JOIN managers m ON m.manager_id = t.creator_manager_id
				WHERE t.creator_manager_id IS NULL OR m.manager_id IS NULL
				ORDER BY l.season, t.week, t.transaction_id
			`,
		},
		{
			code: "TRANSACTIONS_ALIAS_MISMATCH",
			desc: "transactions creator_manager_id does not match manager_sleeper_aliases for creator_user_id",
			query: `
				SELECT l.season, t.league_id, t.week, 0, t.creator_user_id, COALESCE(t.creator_manager_id, '')
				FROM transactions t
				JOIN leagues l ON l.league_id = t.league_id
				LEFT JOIN manager_sleeper_aliases a ON a.sleeper_user_id = t.creator_user_id
				WHERE t.creator_user_id IS NOT NULL
				  AND (a.manager_id IS NULL OR a.manager_id != t.creator_manager_id)
				ORDER BY l.season, t.week, t.transaction_id
			`,
		},
	}

	for _, dc := range danglingChecks {
		rows, err := v.db.QueryContext(ctx, dc.query)
		if err != nil {
			return res, fmt.Errorf("%s query: %w", dc.code, err)
		}
		count := 0
		for rows.Next() {
			var season, weekOrPick, rosterID int
			var leagueID, userID, mgrID string
			if err := rows.Scan(&season, &leagueID, &weekOrPick, &rosterID, &userID, &mgrID); err != nil {
				rows.Close()
				return res, err
			}
			count++
			if count <= 10 {
				res.addFinding(Finding{
					Status:   StatusFail,
					Code:     dc.code,
					Season:   season,
					LeagueID: leagueID,
					Week:     weekOrPick,
					RosterID: rosterID,
					Message:  fmt.Sprintf("%s (user_id=%q, manager_id=%q)", dc.desc, userID, mgrID),
				})
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return res, err
		}
		rows.Close()
		if count > 10 {
			res.addFinding(Finding{
				Status:  StatusFail,
				Code:    dc.code + "_OVERFLOW",
				Message: fmt.Sprintf("%s: %d total violations (showing first 10)", dc.desc, count),
			})
		}
	}

	// 2b. Verify expected alias merges (e.g. raviraj1 + raviraaaj -> single manager_id across 2019-2026).
	for _, ae := range v.opts.ExpectedAliasMerges {
		resolvedMgrs := make(map[string]string) // userID -> managerID
		uniqueMgrs := make(map[string]bool)

		for _, uid := range ae.UserIDs {
			var mgrID, displayName string
			var username sql.NullString
			err := v.db.QueryRowContext(ctx, `
				SELECT a.manager_id, a.display_name, a.username
				FROM manager_sleeper_aliases a
				JOIN managers m ON m.manager_id = a.manager_id
				WHERE a.sleeper_user_id = ?
			`, uid).Scan(&mgrID, &displayName, &username)
			if err == sql.ErrNoRows {
				res.addFinding(Finding{
					Status:  StatusFail,
					Code:    "ALIAS_USER_MISSING",
					Message: fmt.Sprintf("%s: sleeper_user_id %s missing from manager_sleeper_aliases or managers", ae.Name, uid),
				})
				continue
			}
			if err != nil {
				return res, err
			}
			resolvedMgrs[uid] = mgrID
			uniqueMgrs[mgrID] = true

			if wantName, ok := ae.DisplayNames[uid]; ok && wantName != "" {
				if !strings.EqualFold(displayName, wantName) && !strings.EqualFold(username.String, wantName) {
					res.addFinding(Finding{
						Status:  StatusWarn,
						Code:    "ALIAS_DISPLAY_NAME_DIFFERS",
						Message: fmt.Sprintf("%s: sleeper_user_id %s has display_name=%q username=%q (expected %q)", ae.Name, uid, displayName, username.String, wantName),
					})
				}
			}
		}

		if len(uniqueMgrs) != 1 {
			res.addFinding(Finding{
				Status:  StatusFail,
				Code:    "ALIAS_MERGE_MISMATCH",
				Message: fmt.Sprintf("%s: expected all user IDs %v to resolve to 1 manager_id, got %v", ae.Name, ae.UserIDs, resolvedMgrs),
			})
			continue
		}

		var canonicalMgrID string
		for m := range uniqueMgrs {
			canonicalMgrID = m
		}

		// Verify this canonical manager_id appears across expected season range in season_teams.
		if ae.StartSeason > 0 && ae.EndSeason >= ae.StartSeason {
			seasonPresent := make(map[int]bool)
			sRows, err := v.db.QueryContext(ctx, `
				SELECT DISTINCT l.season
				FROM season_teams st
				JOIN leagues l ON l.league_id = st.league_id
				WHERE st.manager_id = ?
				  AND l.season BETWEEN ? AND ?
			`, canonicalMgrID, ae.StartSeason, ae.EndSeason)
			if err != nil {
				return res, err
			}
			for sRows.Next() {
				var s int
				if err := sRows.Scan(&s); err != nil {
					sRows.Close()
					return res, err
				}
				seasonPresent[s] = true
			}
			if err := sRows.Err(); err != nil {
				sRows.Close()
				return res, err
			}
			sRows.Close()

			for s := ae.StartSeason; s <= ae.EndSeason; s++ {
				if !seasonPresent[s] {
					res.addFinding(Finding{
						Status:  StatusFail,
						Code:    "ALIAS_MANAGER_MISSING_SEASON",
						Season:  s,
						Message: fmt.Sprintf("%s: merged manager_id %s is not present in season_teams for season %d", ae.Name, canonicalMgrID, s),
					})
				}
			}
		}
	}

	// 2c. Verify expected franchise continuity (e.g. roster_id = 12: dirkpboom 2019-2023, joecarrigan 2024-2026).
	for _, fc := range v.opts.ExpectedFranchiseContinuity {
		eraManagers := make([]string, 0, len(fc.Eras))
		distinctEraMgrs := make(map[string]bool)

		for _, era := range fc.Eras {
			rows, err := v.db.QueryContext(ctx, `
				SELECT l.season, l.league_id, COALESCE(st.manager_id, ''), COALESCE(m.canonical_name, ''),
				       COALESCE(a.display_name, ''), COALESCE(a.username, '')
				FROM season_teams st
				JOIN leagues l ON l.league_id = st.league_id
				LEFT JOIN managers m ON m.manager_id = st.manager_id
				LEFT JOIN manager_sleeper_aliases a ON a.sleeper_user_id = st.owner_user_id
				WHERE st.roster_id = ?
				  AND l.season BETWEEN ? AND ?
				ORDER BY l.season ASC
			`, fc.RosterID, era.StartSeason, era.EndSeason)
			if err != nil {
				return res, err
			}

			seenSeasons := make(map[int]bool)
			eraMgrSet := make(map[string]bool)
			for rows.Next() {
				var season int
				var leagueID, mgrID, canonName, dispName, userName string
				if err := rows.Scan(&season, &leagueID, &mgrID, &canonName, &dispName, &userName); err != nil {
					rows.Close()
					return res, err
				}
				seenSeasons[season] = true
				if mgrID == "" {
					res.addFinding(Finding{
						Status:   StatusFail,
						Code:     "FRANCHISE_ERA_NULL_MANAGER",
						Season:   season,
						LeagueID: leagueID,
						RosterID: fc.RosterID,
						Message:  fmt.Sprintf("roster_id=%d season %d has empty manager_id (expected %s)", fc.RosterID, season, era.Handle),
					})
					continue
				}
				eraMgrSet[mgrID] = true
				if era.Handle != "" &&
					!strings.EqualFold(canonName, era.Handle) &&
					!strings.EqualFold(dispName, era.Handle) &&
					!strings.EqualFold(userName, era.Handle) {
					res.addFinding(Finding{
						Status:   StatusFail,
						Code:     "FRANCHISE_ERA_HANDLE_MISMATCH",
						Season:   season,
						LeagueID: leagueID,
						RosterID: fc.RosterID,
						Message:  fmt.Sprintf("roster_id=%d season %d owned by manager %s (%q / %q), expected %q", fc.RosterID, season, mgrID, canonName, dispName, era.Handle),
					})
				}
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return res, err
			}
			rows.Close()

			for s := era.StartSeason; s <= era.EndSeason; s++ {
				if !seenSeasons[s] {
					res.addFinding(Finding{
						Status:   StatusFail,
						Code:     "FRANCHISE_ERA_MISSING_SEASON",
						Season:   s,
						RosterID: fc.RosterID,
						Message:  fmt.Sprintf("roster_id=%d missing from season_teams in season %d (era %s)", fc.RosterID, s, era.Handle),
					})
				}
			}
			if len(eraMgrSet) != 1 {
				res.addFinding(Finding{
					Status:   StatusFail,
					Code:     "FRANCHISE_ERA_MULTIPLE_MANAGERS",
					RosterID: fc.RosterID,
					Message:  fmt.Sprintf("roster_id=%d expected 1 manager during %d-%d (%s), found %d distinct manager_ids", fc.RosterID, era.StartSeason, era.EndSeason, era.Handle, len(eraMgrSet)),
				})
			} else {
				for m := range eraMgrSet {
					eraManagers = append(eraManagers, m)
					distinctEraMgrs[m] = true
				}
			}
		}

		if len(fc.Eras) > 1 && len(distinctEraMgrs) != len(fc.Eras) {
			res.addFinding(Finding{
				Status:   StatusFail,
				Code:     "FRANCHISE_ERAS_NOT_DISTINCT",
				RosterID: fc.RosterID,
				Message:  fmt.Sprintf("roster_id=%d expected %d distinct manager_ids across eras, got %d (%v)", fc.RosterID, len(fc.Eras), len(distinctEraMgrs), eraManagers),
			})
		}
	}

	res.Summary = fmt.Sprintf("identity & continuity audited (%d findings)", len(res.Findings))
	return res, nil
}

// ============================================================================
// Check 3: Regular-Season Score & Record Reconciliation
// ============================================================================

type rawRosterCheck struct {
	RosterID int `json:"roster_id"`
	Settings struct {
		Wins        int `json:"wins"`
		Losses      int `json:"losses"`
		Ties        int `json:"ties"`
		Fpts        int `json:"fpts"`
		FptsDecimal int `json:"fpts_decimal"`
	} `json:"settings"`
}

func (v *Verifier) checkRegularSeasonReconciliation(ctx context.Context) (CheckResult, error) {
	res := CheckResult{
		ID:     "regular_season_reconciliation",
		Name:   "Regular-Season Score & Record Reconciliation",
		Status: StatusPass,
	}

	leagues, err := v.loadLeagues(ctx)
	if err != nil {
		return res, err
	}

	tol := v.opts.ScoreTolerance
	if tol <= 0 {
		tol = 0.05
	}
	starterTol := v.opts.StarterSumTolerance
	if starterTol <= 0 {
		starterTol = 0.05
	}

	completedSeasons := 0
	teamsChecked := 0

	for _, l := range leagues {
		if l.status != "complete" {
			continue
		}
		completedSeasons++

		if !l.playoffWeekStart.Valid || l.playoffWeekStart.Int64 <= int64(l.startWeek) {
			res.addFinding(Finding{
				Status:   StatusFail,
				Code:     "INVALID_PLAYOFF_WEEK_START",
				Season:   l.season,
				LeagueID: l.leagueID,
				Message:  fmt.Sprintf("completed season %d has invalid playoff_week_start (start_week=%d, playoff_week_start=%v)", l.season, l.startWeek, l.playoffWeekStart),
			})
			continue
		}
		regEndWeek := int(l.playoffWeekStart.Int64) - 1

		// Cross-check season_teams vs raw /league/{id}/rosters.
		rawRosterByID := make(map[int]rawRosterCheck)
		if raw, ok, err := v.loadRawPayload(ctx, fmt.Sprintf("/league/%s/rosters", l.leagueID)); err != nil {
			return res, err
		} else if ok && !isNullOrEmptyJSON(raw) {
			var rr []rawRosterCheck
			if err := json.Unmarshal(raw, &rr); err == nil {
				for _, r := range rr {
					rawRosterByID[r.RosterID] = r
				}
			}
		}

		// Cross-check regular-season team_weeks effective_points sum vs raw /league/{id}/matchups/{w}.
		rawMatchupSum := make(map[int]float64)
		rawMatchupWeeks := make(map[int]int)
		expectedWeeks := regEndWeek - l.startWeek + 1
		for w := l.startWeek; w <= regEndWeek; w++ {
			raw, ok, err := v.loadRawPayload(ctx, fmt.Sprintf("/league/%s/matchups/%d", l.leagueID, w))
			if err != nil {
				return res, err
			}
			if !ok || isNullOrEmptyJSON(raw) {
				continue
			}
			var rawMs []struct {
				RosterID     int      `json:"roster_id"`
				Points       float64  `json:"points"`
				CustomPoints *float64 `json:"custom_points"`
			}
			if err := json.Unmarshal(raw, &rawMs); err == nil {
				for _, m := range rawMs {
					eff := m.Points
					if m.CustomPoints != nil {
						eff = *m.CustomPoints
					}
					rawMatchupSum[m.RosterID] += math.Round(eff*100) / 100
					rawMatchupWeeks[m.RosterID]++
				}
			}
		}

		// Compare season_teams against aggregated regular-season team_weeks.
		rows, err := v.db.QueryContext(ctx, `
			SELECT
				st.roster_id,
				st.wins, st.losses, st.ties, st.fpts,
				COALESCE(SUM(CASE WHEN tw.result = 'W' THEN 1 ELSE 0 END), 0) AS calc_w,
				COALESCE(SUM(CASE WHEN tw.result = 'L' THEN 1 ELSE 0 END), 0) AS calc_l,
				COALESCE(SUM(CASE WHEN tw.result = 'T' THEN 1 ELSE 0 END), 0) AS calc_t,
				COALESCE(SUM(tw.effective_points), 0.0) AS calc_fpts,
				COUNT(tw.week) AS reg_weeks
			FROM season_teams st
			LEFT JOIN team_weeks tw
				ON tw.league_id = st.league_id
				AND tw.roster_id = st.roster_id
				AND tw.week BETWEEN ? AND ?
			WHERE st.league_id = ?
			GROUP BY st.roster_id
			ORDER BY st.roster_id ASC
		`, l.startWeek, regEndWeek, l.leagueID)
		if err != nil {
			return res, fmt.Errorf("reconcile season %d: %w", l.season, err)
		}

		for rows.Next() {
			var rid, stW, stL, stT, calcW, calcL, calcT, regWeeks int
			var stFpts, calcFpts float64
			if err := rows.Scan(&rid, &stW, &stL, &stT, &stFpts, &calcW, &calcL, &calcT, &calcFpts, &regWeeks); err != nil {
				rows.Close()
				return res, err
			}
			teamsChecked++

			hasRawRoster := false
			rawRosterFpts := 0.0
			if rr, ok := rawRosterByID[rid]; ok {
				hasRawRoster = true
				rawRosterFpts = float64(rr.Settings.Fpts) + float64(rr.Settings.FptsDecimal)/100.0
				if rr.Settings.Fpts < 0 {
					rawRosterFpts = float64(rr.Settings.Fpts) - math.Abs(float64(rr.Settings.FptsDecimal))/100.0
				}
				if math.Abs(stFpts-rawRosterFpts) > 0.005 || stW != rr.Settings.Wins || stL != rr.Settings.Losses || stT != rr.Settings.Ties {
					res.addFinding(Finding{
						Status:   StatusFail,
						Code:     "SEASON_TEAM_RAW_MISMATCH",
						Season:   l.season,
						LeagueID: l.leagueID,
						RosterID: rid,
						Message:  fmt.Sprintf("season_teams (%d-%d-%d, %.2f) != raw rosters payload (%d-%d-%d, %.2f)", stW, stL, stT, stFpts, rr.Settings.Wins, rr.Settings.Losses, rr.Settings.Ties, rawRosterFpts),
					})
				}
			}

			hasAllRawMatchups := rawMatchupWeeks[rid] == expectedWeeks
			rawMatchupsFpts := math.Round(rawMatchupSum[rid]*100) / 100
			if hasAllRawMatchups && math.Abs(calcFpts-rawMatchupsFpts) > 0.01 {
				res.addFinding(Finding{
					Status:   StatusFail,
					Code:     "TEAM_WEEKS_RAW_FPTS_MISMATCH",
					Season:   l.season,
					LeagueID: l.leagueID,
					RosterID: rid,
					Message:  fmt.Sprintf("sum(team_weeks.effective_points)=%.2f != sum(raw matchups)=%.2f", calcFpts, rawMatchupsFpts),
				})
			}

			if regWeeks != expectedWeeks {
				res.addFinding(Finding{
					Status:   StatusFail,
					Code:     "MISSING_REGULAR_SEASON_WEEKS",
					Season:   l.season,
					LeagueID: l.leagueID,
					RosterID: rid,
					Message:  fmt.Sprintf("found %d regular-season team_weeks (weeks %d..%d), expected %d", regWeeks, l.startWeek, regEndWeek, expectedWeeks),
				})
			}

			recordMatches := calcW == stW && calcL == stL && calcT == stT
			if !recordMatches {
				res.addFinding(Finding{
					Status:   StatusFail,
					Code:     "REGULAR_SEASON_RECORD_MISMATCH",
					Season:   l.season,
					LeagueID: l.leagueID,
					RosterID: rid,
					Message:  fmt.Sprintf("computed W-L-T (%d-%d-%d) != season_teams (%d-%d-%d)", calcW, calcL, calcT, stW, stL, stT),
				})
			}

			if math.Abs(calcFpts-stFpts) > tol {
				// Distinguish a sync/normalization bug from upstream Sleeper stat-correction drift
				// (where normalized DB matches both raw /rosters and raw /matchups exactly, all weeks
				// are present, and W-L-T matches, but Sleeper's own raw endpoints differ slightly).
				isUpstreamDrift := hasRawRoster &&
					hasAllRawMatchups &&
					regWeeks == expectedWeeks &&
					recordMatches &&
					math.Abs(stFpts-rawRosterFpts) <= 0.01 &&
					math.Abs(calcFpts-rawMatchupsFpts) <= 0.01 &&
					math.Abs(rawMatchupsFpts-rawRosterFpts) > tol

				if isUpstreamDrift {
					res.addFinding(Finding{
						Status:   StatusWarn,
						Code:     "UPSTREAM_SLEEPER_FPTS_DRIFT",
						Season:   l.season,
						LeagueID: l.leagueID,
						RosterID: rid,
						Message: fmt.Sprintf("normalized DB matches both raw payloads exactly, but Sleeper's raw matchups sum (%.2f) differs from raw rosters fpts (%.2f) by %+.2f (upstream stat-correction drift)",
							rawMatchupsFpts, rawRosterFpts, rawMatchupsFpts-rawRosterFpts),
						Details: map[string]any{
							"calc_fpts":         calcFpts,
							"season_fpts":       stFpts,
							"raw_matchups_fpts": rawMatchupsFpts,
							"raw_roster_fpts":   rawRosterFpts,
							"diff":              calcFpts - stFpts,
						},
					})
				} else {
					res.addFinding(Finding{
						Status:   StatusFail,
						Code:     "REGULAR_SEASON_FPTS_MISMATCH",
						Season:   l.season,
						LeagueID: l.leagueID,
						RosterID: rid,
						Message:  fmt.Sprintf("sum(team_weeks.effective_points)=%.2f != season_teams.fpts=%.2f (diff=%+.2f, tol=±%.2f)", calcFpts, stFpts, calcFpts-stFpts, tol),
						Details: map[string]any{
							"calc_fpts":   calcFpts,
							"season_fpts": stFpts,
							"diff":        calcFpts - stFpts,
						},
					})
				}
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return res, err
		}
		rows.Close()
	}

	// Flag any week where team_weeks.points != sum(team_week_players.points for is_starter = 1)
	// unless custom_points is set.
	starterRows, err := v.db.QueryContext(ctx, `
		SELECT
			l.season,
			tw.league_id,
			tw.week,
			tw.roster_id,
			tw.points,
			COALESCE(SUM(CASE WHEN twp.is_starter = 1 THEN twp.points ELSE 0.0 END), 0.0) AS starter_sum
		FROM team_weeks tw
		JOIN leagues l ON l.league_id = tw.league_id
		LEFT JOIN team_week_players twp
			ON twp.league_id = tw.league_id
			AND twp.week = tw.week
			AND twp.roster_id = tw.roster_id
		WHERE tw.custom_points IS NULL
		GROUP BY tw.league_id, tw.week, tw.roster_id
		HAVING ABS(tw.points - COALESCE(SUM(CASE WHEN twp.is_starter = 1 THEN twp.points ELSE 0.0 END), 0.0)) > ?
		ORDER BY l.season ASC, tw.week ASC, tw.roster_id ASC
	`, starterTol)
	if err != nil {
		return res, fmt.Errorf("starter sum check: %w", err)
	}
	starterMismatches := 0
	for starterRows.Next() {
		var season, week, rid int
		var lid string
		var twPts, starterSum float64
		if err := starterRows.Scan(&season, &lid, &week, &rid, &twPts, &starterSum); err != nil {
			starterRows.Close()
			return res, err
		}
		starterMismatches++
		res.addFinding(Finding{
			Status:   StatusFail,
			Code:     "STARTER_POINTS_SUM_MISMATCH",
			Season:   season,
			LeagueID: lid,
			Week:     week,
			RosterID: rid,
			Message:  fmt.Sprintf("team_weeks.points=%.2f != sum(starter points)=%.2f (diff=%.2f)", twPts, starterSum, twPts-starterSum),
			Details: map[string]any{
				"team_week_points": twPts,
				"starter_sum":      starterSum,
				"diff":             twPts - starterSum,
			},
		})
	}
	if err := starterRows.Err(); err != nil {
		starterRows.Close()
		return res, err
	}
	starterRows.Close()

	res.Summary = fmt.Sprintf("reconciled %d team-seasons across %d completed seasons; %d starter-sum mismatches",
		teamsChecked, completedSeasons, starterMismatches)
	return res, nil
}

// ============================================================================
// Check 4: Playoff Bracket Reconciliation
// ============================================================================

func (v *Verifier) checkPlayoffBracketReconciliation(ctx context.Context) (CheckResult, error) {
	res := CheckResult{
		ID:     "playoff_bracket_reconciliation",
		Name:   "Playoff Bracket Reconciliation",
		Status: StatusPass,
	}

	leagues, err := v.loadLeagues(ctx)
	if err != nil {
		return res, err
	}

	completedSeasons := 0
	bracketMatchesChecked := 0

	for _, l := range leagues {
		if l.status != "complete" {
			continue
		}
		completedSeasons++
		playoffType := 0
		if l.playoffType.Valid {
			playoffType = int(l.playoffType.Int64)
		}

		// Cross-check raw bracket lengths against bracket_matches.
		for _, bt := range []string{"winners", "losers"} {
			raw, ok, err := v.loadRawPayload(ctx, fmt.Sprintf("/league/%s/%s_bracket", l.leagueID, bt))
			if err != nil {
				return res, err
			}
			var rawCount int
			if ok && !isNullOrEmptyJSON(raw) {
				var arr []json.RawMessage
				if err := json.Unmarshal(raw, &arr); err == nil {
					rawCount = len(arr)
				}
			}
			var dbCount int
			if err := v.db.QueryRowContext(ctx, `
				SELECT COUNT(*) FROM bracket_matches WHERE league_id = ? AND bracket_type = ?
			`, l.leagueID, bt).Scan(&dbCount); err != nil {
				return res, err
			}
			if rawCount != dbCount {
				res.addFinding(Finding{
					Status:   StatusFail,
					Code:     "BRACKET_COUNT_MISMATCH_RAW",
					Season:   l.season,
					LeagueID: l.leagueID,
					Message:  fmt.Sprintf("%s_bracket normalized rows (%d) != raw payload rows (%d)", bt, dbCount, rawCount),
				})
			}
		}

		// Load team_weeks effective_points for playoff weeks in this league.
		type wkRoster struct {
			week     int
			rosterID int
		}
		twPoints := make(map[wkRoster]float64)
		twRows, err := v.db.QueryContext(ctx, `
			SELECT week, roster_id, effective_points
			FROM team_weeks
			WHERE league_id = ?
		`, l.leagueID)
		if err != nil {
			return res, err
		}
		for twRows.Next() {
			var w, rid int
			var pts float64
			if err := twRows.Scan(&w, &rid, &pts); err != nil {
				twRows.Close()
				return res, err
			}
			twPoints[wkRoster{week: w, rosterID: rid}] = pts
		}
		if err := twRows.Err(); err != nil {
			twRows.Close()
			return res, err
		}
		twRows.Close()

		// Load actual matchups by (week, rMin, rMax).
		type matchupPair struct {
			week int
			rMin int
			rMax int
		}
		actualMatchups := make(map[matchupPair]bool)
		mRows, err := v.db.QueryContext(ctx, `
			SELECT week, team1_roster_id, team2_roster_id
			FROM matchups
			WHERE league_id = ? AND team2_roster_id IS NOT NULL
		`, l.leagueID)
		if err != nil {
			return res, err
		}
		for mRows.Next() {
			var w, r1, r2 int
			if err := mRows.Scan(&w, &r1, &r2); err != nil {
				mRows.Close()
				return res, err
			}
			if r1 > r2 {
				r1, r2 = r2, r1
			}
			actualMatchups[matchupPair{week: w, rMin: r1, rMax: r2}] = true
		}
		if err := mRows.Err(); err != nil {
			mRows.Close()
			return res, err
		}
		mRows.Close()

		// Audit every bracket_matches row.
		bRows, err := v.db.QueryContext(ctx, `
			SELECT
				bracket_type, match_num, round, week,
				t1_roster_id, t2_roster_id, winner_roster_id, loser_roster_id,
				placement_rank, t1_original_roster_id, t2_original_roster_id
			FROM bracket_matches
			WHERE league_id = ?
			ORDER BY bracket_type ASC, round ASC, match_num ASC
		`, l.leagueID)
		if err != nil {
			return res, err
		}

		var champWinnerFromBracket *int
		explicitlyPlaced := make(map[int]bool)
		for bRows.Next() {
			var bt string
			var mNum, round int
			var week, t1, t2, winR, loseR, placeRank, t1Orig, t2Orig sql.NullInt64
			if err := bRows.Scan(&bt, &mNum, &round, &week, &t1, &t2, &winR, &loseR, &placeRank, &t1Orig, &t2Orig); err != nil {
				bRows.Close()
				return res, err
			}
			bracketMatchesChecked++

			if placeRank.Valid && winR.Valid && loseR.Valid {
				explicitlyPlaced[int(winR.Int64)] = true
				explicitlyPlaced[int(loseR.Int64)] = true
			}

			if bt == "winners" && placeRank.Valid && placeRank.Int64 == 1 && winR.Valid {
				wVal := int(winR.Int64)
				champWinnerFromBracket = &wVal
			}

			hasOverride := t1Orig.Valid || t2Orig.Valid
			if hasOverride {
				res.addFinding(Finding{
					Status:   StatusWarn,
					Code:     "BRACKET_MANUAL_OVERRIDE",
					Season:   l.season,
					LeagueID: l.leagueID,
					Week:     int(week.Int64),
					Message: fmt.Sprintf("%s bracket match m=%d (round %d) has commissioner override (t1=%v orig=%v, t2=%v orig=%v)",
						bt, mNum, round, nullIntStr(t1), nullIntStr(t1Orig), nullIntStr(t2), nullIntStr(t2Orig)),
				})
			}

			if !week.Valid || !t1.Valid || !t2.Valid {
				res.addFinding(Finding{
					Status:   StatusFail,
					Code:     "BRACKET_MATCH_INCOMPLETE",
					Season:   l.season,
					LeagueID: l.leagueID,
					Week:     int(week.Int64),
					Message:  fmt.Sprintf("%s bracket match m=%d (round %d) missing week/t1/t2 in completed season", bt, mNum, round),
				})
				continue
			}

			w := int(week.Int64)
			r1, r2 := int(t1.Int64), int(t2.Int64)
			rMin, rMax := r1, r2
			if rMin > rMax {
				rMin, rMax = rMax, r1
			}

			if !actualMatchups[matchupPair{week: w, rMin: rMin, rMax: rMax}] {
				status := StatusFail
				code := "BRACKET_MATCHUP_NOT_FOUND"
				if hasOverride {
					status = StatusWarn
					code = "BRACKET_OVERRIDE_MATCHUP_MISMATCH"
				}
				res.addFinding(Finding{
					Status:   status,
					Code:     code,
					Season:   l.season,
					LeagueID: l.leagueID,
					Week:     w,
					Message:  fmt.Sprintf("%s bracket match m=%d (round %d, r%d vs r%d) has no corresponding week %d matchup row", bt, mNum, round, r1, r2, w),
				})
			}

			if !winR.Valid {
				res.addFinding(Finding{
					Status:   StatusFail,
					Code:     "BRACKET_MISSING_WINNER",
					Season:   l.season,
					LeagueID: l.leagueID,
					Week:     w,
					Message:  fmt.Sprintf("%s bracket match m=%d (round %d) has NULL winner_roster_id in completed season", bt, mNum, round),
				})
				continue
			}

			p1, ok1 := twPoints[wkRoster{week: w, rosterID: r1}]
			p2, ok2 := twPoints[wkRoster{week: w, rosterID: r2}]
			if !ok1 || !ok2 {
				res.addFinding(Finding{
					Status:   StatusFail,
					Code:     "BRACKET_MISSING_TEAM_WEEK_SCORES",
					Season:   l.season,
					LeagueID: l.leagueID,
					Week:     w,
					Message:  fmt.Sprintf("%s bracket match m=%d missing team_weeks score for r%d (ok=%v) or r%d (ok=%v)", bt, mNum, r1, ok1, r2, ok2),
				})
				continue
			}

			// Determine expected advancing team from effective_points (ignoring exact ties where tiebreaker rules apply).
			// In Sleeper's losers_bracket when playoff_type == 0 (Toilet Bowl), the lower-scoring team
			// advances deeper into the toilet bowl and is recorded in `w` (winner_roster_id), while the
			// higher-scoring team escapes and is recorded in `l` (loser_roster_id).
			if math.Abs(p1-p2) > 0.005 {
				higherRoster := r1
				lowerRoster := r2
				if p2 > p1 {
					higherRoster = r2
					lowerRoster = r1
				}
				expectedAdvancer := higherRoster
				expectedOther := lowerRoster
				isToiletBowl := bt == "losers" && playoffType == 0
				if isToiletBowl {
					expectedAdvancer = lowerRoster
					expectedOther = higherRoster
				}

				actualWinner := int(winR.Int64)
				if actualWinner != expectedAdvancer {
					res.addFinding(Finding{
						Status:   StatusFail,
						Code:     "BRACKET_WINNER_SCORE_MISMATCH",
						Season:   l.season,
						LeagueID: l.leagueID,
						Week:     w,
						Message: fmt.Sprintf("%s bracket (playoff_type=%d) m=%d: winner_roster_id=r%d, expected r%d (r%d=%.2f vs r%d=%.2f)",
							bt, playoffType, mNum, actualWinner, expectedAdvancer, r1, p1, r2, p2),
						Details: map[string]any{
							"bracket_type":       bt,
							"playoff_type":       playoffType,
							"toilet_bowl":        isToiletBowl,
							"match_num":          mNum,
							"winner_roster_id":   actualWinner,
							"expected_roster_id": expectedAdvancer,
							"r1":                 r1,
							"p1":                 p1,
							"r2":                 r2,
							"p2":                 p2,
						},
					})
				}
				if loseR.Valid && int(loseR.Int64) != expectedOther {
					res.addFinding(Finding{
						Status:   StatusFail,
						Code:     "BRACKET_LOSER_SCORE_MISMATCH",
						Season:   l.season,
						LeagueID: l.leagueID,
						Week:     w,
						Message: fmt.Sprintf("%s bracket (playoff_type=%d) m=%d: loser_roster_id=r%d, expected r%d (r%d=%.2f vs r%d=%.2f)",
							bt, playoffType, mNum, int(loseR.Int64), expectedOther, r1, p1, r2, p2),
					})
				}
			}
		}
		if err := bRows.Err(); err != nil {
			bRows.Close()
			return res, err
		}
		bRows.Close()

		// Verify champion and final_standing 1..total_rosters for this completed season.
		stRows, err := v.db.QueryContext(ctx, `
			SELECT roster_id, final_standing, is_champion
			FROM season_teams
			WHERE league_id = ?
			ORDER BY roster_id ASC
		`, l.leagueID)
		if err != nil {
			return res, err
		}
		var champs []int
		standingOwners := make(map[int][]int)
		var nullStandings []int
		for stRows.Next() {
			var rid, isChamp int
			var finalSt sql.NullInt64
			if err := stRows.Scan(&rid, &finalSt, &isChamp); err != nil {
				stRows.Close()
				return res, err
			}
			if isChamp == 1 {
				champs = append(champs, rid)
			}
			if !finalSt.Valid {
				nullStandings = append(nullStandings, rid)
			} else {
				rank := int(finalSt.Int64)
				standingOwners[rank] = append(standingOwners[rank], rid)
			}
		}
		if err := stRows.Err(); err != nil {
			stRows.Close()
			return res, err
		}
		stRows.Close()

		if len(champs) != 1 {
			res.addFinding(Finding{
				Status:   StatusFail,
				Code:     "INVALID_CHAMPION_COUNT",
				Season:   l.season,
				LeagueID: l.leagueID,
				Message:  fmt.Sprintf("completed season %d has %d champions (%v), expected exactly 1", l.season, len(champs), champs),
			})
		} else if champWinnerFromBracket != nil && champs[0] != *champWinnerFromBracket {
			res.addFinding(Finding{
				Status:   StatusFail,
				Code:     "CHAMPION_BRACKET_MISMATCH",
				Season:   l.season,
				LeagueID: l.leagueID,
				Message:  fmt.Sprintf("season_teams champion r%d != winners_bracket championship winner r%d", champs[0], *champWinnerFromBracket),
			})
		}

		if len(nullStandings) > 0 {
			res.addFinding(Finding{
				Status:   StatusFail,
				Code:     "MISSING_FINAL_STANDINGS",
				Season:   l.season,
				LeagueID: l.leagueID,
				Message:  fmt.Sprintf("completed season %d has NULL final_standing for rosters %v", l.season, nullStandings),
			})
		}

		var missingRanks []int
		for rank := 1; rank <= l.totalRosters; rank++ {
			owners := standingOwners[rank]
			if len(owners) == 0 {
				missingRanks = append(missingRanks, rank)
			} else if len(owners) > 1 {
				res.addFinding(Finding{
					Status:   StatusFail,
					Code:     "DUPLICATE_FINAL_STANDING",
					Season:   l.season,
					LeagueID: l.leagueID,
					Message:  fmt.Sprintf("completed season %d has duplicate final_standing=%d for rosters %v", l.season, rank, owners),
				})
			}
		}
		if len(missingRanks) > 0 {
			res.addFinding(Finding{
				Status:   StatusFail,
				Code:     "MISSING_FINAL_STANDING_RANKS",
				Season:   l.season,
				LeagueID: l.leagueID,
				Message:  fmt.Sprintf("completed season %d missing final_standing ranks %v", l.season, missingRanks),
			})
		}

		// Report any rosters whose final_standing was not determined by an explicit bracket placement match
		// (e.g., unplayed consolation slots left undetermined by Sleeper).
		if len(explicitlyPlaced) > 0 && len(explicitlyPlaced) < l.totalRosters {
			var unplaced []int
			for rank := 1; rank <= l.totalRosters; rank++ {
				for _, rid := range standingOwners[rank] {
					if !explicitlyPlaced[rid] {
						unplaced = append(unplaced, rid)
					}
				}
			}
			sort.Ints(unplaced)
			if len(unplaced) > 0 {
				res.addFinding(Finding{
					Status:   StatusWarn,
					Code:     "UNPLAYED_CONSOLATION_SLOTS",
					Season:   l.season,
					LeagueID: l.leagueID,
					Message:  fmt.Sprintf("completed season %d has %d roster(s) (%v) without explicit bracket placement_rank (assigned via regular-season tiebreaker)", l.season, len(unplaced), unplaced),
				})
			}
		}
	}

	res.Summary = fmt.Sprintf("audited %d bracket matches across %d completed seasons (%d findings)",
		bracketMatchesChecked, completedSeasons, len(res.Findings))
	return res, nil
}

// ============================================================================
// Check 5: Draft & Keeper Sanity
// ============================================================================

func (v *Verifier) checkDraftAndKeeperSanity(ctx context.Context) (CheckResult, error) {
	res := CheckResult{
		ID:     "draft_keeper_sanity",
		Name:   "Draft & Keeper Sanity",
		Status: StatusPass,
	}

	rows, err := v.db.QueryContext(ctx, `
		SELECT
			d.draft_id, d.league_id, l.season, d.status, d.rounds, d.teams, l.total_rosters,
			COUNT(dp.pick_no) AS pick_count,
			COALESCE(SUM(CASE WHEN dp.is_keeper = 1 THEN 1 ELSE 0 END), 0) AS keeper_count
		FROM drafts d
		JOIN leagues l ON l.league_id = d.league_id
		LEFT JOIN draft_picks dp ON dp.draft_id = d.draft_id
		GROUP BY d.draft_id
		ORDER BY l.season ASC, d.draft_id ASC
	`)
	if err != nil {
		return res, fmt.Errorf("query drafts: %w", err)
	}

	type draftSummary struct {
		draftID      string
		leagueID     string
		season       int
		status       string
		rounds       int
		teams        int
		totalRosters int
		pickCount    int
		keeperCount  int
	}
	var drafts []draftSummary
	keepersBySeason := make(map[int]int)
	draftsBySeason := make(map[int]int)

	for rows.Next() {
		var d draftSummary
		if err := rows.Scan(&d.draftID, &d.leagueID, &d.season, &d.status, &d.rounds, &d.teams, &d.totalRosters, &d.pickCount, &d.keeperCount); err != nil {
			rows.Close()
			return res, err
		}
		drafts = append(drafts, d)
		keepersBySeason[d.season] += d.keeperCount
		draftsBySeason[d.season]++
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return res, err
	}
	rows.Close()

	for _, d := range drafts {
		expectedPicks := d.rounds * d.totalRosters
		if d.status == "complete" {
			if d.pickCount != expectedPicks {
				res.addFinding(Finding{
					Status:   StatusFail,
					Code:     "DRAFT_PICK_COUNT_MISMATCH",
					Season:   d.season,
					LeagueID: d.leagueID,
					Message:  fmt.Sprintf("draft %s has %d picks, expected rounds*total_rosters = %d*%d = %d", d.draftID, d.pickCount, d.rounds, d.totalRosters, expectedPicks),
				})
			}
		} else {
			res.addFinding(Finding{
				Status:   StatusWarn,
				Code:     "DRAFT_NOT_COMPLETE",
				Season:   d.season,
				LeagueID: d.leagueID,
				Message:  fmt.Sprintf("draft %s has status=%q (%d/%d picks)", d.draftID, d.status, d.pickCount, expectedPicks),
			})
		}

		// Cross-check against raw /draft/{id}/picks payload.
		if raw, ok, err := v.loadRawPayload(ctx, fmt.Sprintf("/draft/%s/picks", d.draftID)); err != nil {
			return res, err
		} else if ok && !isNullOrEmptyJSON(raw) {
			var rawPicks []struct {
				IsKeeper *bool `json:"is_keeper"`
			}
			if err := json.Unmarshal(raw, &rawPicks); err == nil {
				if len(rawPicks) != d.pickCount {
					res.addFinding(Finding{
						Status:   StatusFail,
						Code:     "DRAFT_PICKS_RAW_COUNT_MISMATCH",
						Season:   d.season,
						LeagueID: d.leagueID,
						Message:  fmt.Sprintf("draft %s normalized picks (%d) != raw /draft/%s/picks (%d)", d.draftID, d.pickCount, d.draftID, len(rawPicks)),
					})
				}
				rawKeepers := 0
				for _, rp := range rawPicks {
					if rp.IsKeeper != nil && *rp.IsKeeper {
						rawKeepers++
					}
				}
				if rawKeepers != d.keeperCount {
					res.addFinding(Finding{
						Status:   StatusFail,
						Code:     "DRAFT_KEEPERS_RAW_MISMATCH",
						Season:   d.season,
						LeagueID: d.leagueID,
						Message:  fmt.Sprintf("draft %s normalized keepers (%d) != raw is_keeper=true count (%d)", d.draftID, d.keeperCount, rawKeepers),
					})
				}
			}
		}
	}

	// Verify keeper seasons have > 0 keepers and non-keeper seasons have 0 keepers.
	for _, s := range v.opts.KeeperSeasons {
		if draftsBySeason[s] == 0 {
			res.addFinding(Finding{
				Status:  StatusFail,
				Code:    "MISSING_DRAFT_FOR_SEASON",
				Season:  s,
				Message: fmt.Sprintf("expected keeper season %d has no draft rows", s),
			})
			continue
		}
		if keepersBySeason[s] == 0 {
			res.addFinding(Finding{
				Status:  StatusFail,
				Code:    "NO_KEEPERS_IN_KEEPER_SEASON",
				Season:  s,
				Message: fmt.Sprintf("keeper season %d has 0 picks with is_keeper=1 (expected > 0)", s),
			})
		}
	}

	for _, s := range v.opts.NonKeeperSeasons {
		if draftsBySeason[s] == 0 {
			res.addFinding(Finding{
				Status:  StatusFail,
				Code:    "MISSING_DRAFT_FOR_SEASON",
				Season:  s,
				Message: fmt.Sprintf("expected non-keeper season %d has no draft rows", s),
			})
			continue
		}
		if keepersBySeason[s] != 0 {
			res.addFinding(Finding{
				Status:  StatusFail,
				Code:    "UNEXPECTED_KEEPERS_IN_NON_KEEPER_SEASON",
				Season:  s,
				Message: fmt.Sprintf("non-keeper season %d has %d picks with is_keeper=1 (expected 0)", s, keepersBySeason[s]),
			})
		}
	}

	res.Summary = fmt.Sprintf("audited %d drafts (%d findings)", len(drafts), len(res.Findings))
	return res, nil
}

// ============================================================================
// Check 6: Transactions & Players Completeness
// ============================================================================

func (v *Verifier) checkTransactionsAndPlayers(ctx context.Context) (CheckResult, error) {
	res := CheckResult{
		ID:     "transactions_players_completeness",
		Name:   "Transactions & Players Completeness",
		Status: StatusPass,
	}

	// 6a. Verify both complete and failed transactions exist in the DB.
	var completeTx, failedTx, totalTx int
	if err := v.db.QueryRowContext(ctx, `
		SELECT
			COUNT(*),
			COALESCE(SUM(CASE WHEN status = 'complete' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'failed' THEN 1 ELSE 0 END), 0)
		FROM transactions
	`).Scan(&totalTx, &completeTx, &failedTx); err != nil {
		return res, fmt.Errorf("count transactions: %w", err)
	}

	if completeTx == 0 {
		res.addFinding(Finding{
			Status:  StatusFail,
			Code:    "NO_COMPLETE_TRANSACTIONS",
			Message: "expected status='complete' transactions in DB, found 0",
		})
	}
	if failedTx == 0 {
		res.addFinding(Finding{
			Status:  StatusFail,
			Code:    "NO_FAILED_TRANSACTIONS",
			Message: "expected status='failed' transactions (e.g. failed waiver bids) in DB, found 0",
		})
	}

	// If season 2025 is present, verify failed waiver bids were preserved in 2025 specifically.
	var has2025, failed2025Waivers int
	if err := v.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM leagues WHERE season = 2025`).Scan(&has2025); err != nil {
		return res, err
	}
	if has2025 > 0 {
		if err := v.db.QueryRowContext(ctx, `
			SELECT COUNT(*)
			FROM transactions t
			JOIN leagues l ON l.league_id = t.league_id
			WHERE l.season = 2025 AND t.type = 'waiver' AND t.status = 'failed'
		`).Scan(&failed2025Waivers); err != nil {
			return res, err
		}
		if failed2025Waivers == 0 {
			res.addFinding(Finding{
				Status:  StatusFail,
				Code:    "NO_2025_FAILED_WAIVERS",
				Season:  2025,
				Message: "expected failed waiver bids in season 2025, found 0",
			})
		}
	}

	// Cross-check normalized transaction count per league against raw /league/{id}/transactions/* payloads.
	leagues, err := v.loadLeagues(ctx)
	if err != nil {
		return res, err
	}
	for _, l := range leagues {
		prefix := fmt.Sprintf("/league/%s/transactions/", l.leagueID)
		rows, err := v.db.QueryContext(ctx, `
			SELECT endpoint, payload_json
			FROM raw_sleeper_payloads
			WHERE endpoint LIKE ?
		`, prefix+"%")
		if err != nil {
			return res, err
		}
		rawTxIDs := make(map[string]struct{})
		for rows.Next() {
			var ep, payload string
			if err := rows.Scan(&ep, &payload); err != nil {
				rows.Close()
				return res, err
			}
			suffix := strings.TrimPrefix(ep, prefix)
			if strings.Contains(suffix, "/") {
				continue
			}
			if _, err := strconv.Atoi(suffix); err != nil {
				continue
			}
			if isNullOrEmptyJSON([]byte(payload)) {
				continue
			}
			var arr []struct {
				TransactionID string `json:"transaction_id"`
			}
			if err := json.Unmarshal([]byte(payload), &arr); err == nil {
				for _, t := range arr {
					if id := strings.TrimSpace(t.TransactionID); id != "" {
						rawTxIDs[id] = struct{}{}
					}
				}
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return res, err
		}
		rows.Close()

		var dbTxCount int
		if err := v.db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM transactions WHERE league_id = ?
		`, l.leagueID).Scan(&dbTxCount); err != nil {
			return res, err
		}
		if dbTxCount != len(rawTxIDs) {
			res.addFinding(Finding{
				Status:   StatusFail,
				Code:     "TRANSACTION_COUNT_MISMATCH_RAW",
				Season:   l.season,
				LeagueID: l.leagueID,
				Message:  fmt.Sprintf("normalized transactions (%d) != unique raw transactions (%d)", dbTxCount, len(rawTxIDs)),
			})
		}
	}

	// 6b. Verify every player_id referenced in team_week_players, draft_picks, and transaction_assets
	// exists in players or has a non-empty snapshot in draft_picks.
	playerChecks := []struct {
		code  string
		table string
		query string
	}{
		{
			code:  "MISSING_PLAYER_IN_TEAM_WEEK_PLAYERS",
			table: "team_week_players",
			query: `
				SELECT DISTINCT twp.player_id
				FROM team_week_players twp
				LEFT JOIN players p ON p.player_id = twp.player_id
				WHERE p.player_id IS NULL
				ORDER BY twp.player_id
			`,
		},
		{
			code:  "MISSING_PLAYER_IN_DRAFT_PICKS",
			table: "draft_picks",
			query: `
				SELECT DISTINCT dp.player_id
				FROM draft_picks dp
				LEFT JOIN players p ON p.player_id = dp.player_id
				WHERE p.player_id IS NULL
				  AND (dp.player_name_snapshot IS NULL OR TRIM(dp.player_name_snapshot) = '')
				ORDER BY dp.player_id
			`,
		},
		{
			code:  "MISSING_PLAYER_IN_TRANSACTION_ASSETS",
			table: "transaction_assets",
			query: `
				SELECT DISTINCT ta.player_id
				FROM transaction_assets ta
				LEFT JOIN players p ON p.player_id = ta.player_id
				WHERE ta.player_id IS NOT NULL
				  AND p.player_id IS NULL
				ORDER BY ta.player_id
			`,
		},
	}

	for _, pc := range playerChecks {
		pRows, err := v.db.QueryContext(ctx, pc.query)
		if err != nil {
			return res, fmt.Errorf("%s query: %w", pc.code, err)
		}
		var missing []string
		for pRows.Next() {
			var pid string
			if err := pRows.Scan(&pid); err != nil {
				pRows.Close()
				return res, err
			}
			missing = append(missing, pid)
		}
		if err := pRows.Err(); err != nil {
			pRows.Close()
			return res, err
		}
		pRows.Close()

		if len(missing) > 0 {
			res.addFinding(Finding{
				Status:  StatusFail,
				Code:    pc.code,
				Message: fmt.Sprintf("%d player_id(s) in %s missing from players table: %v", len(missing), pc.table, limitStrings(missing, 10)),
			})
		}
	}

	// Also check if any referenced player_id is a stub lacking position/name (i.e. full_name == player_id AND position IS NULL),
	// which indicates a player missing from /players/nfl without a draft snapshot fallback.
	stubRows, err := v.db.QueryContext(ctx, `
		SELECT p.player_id
		FROM players p
		WHERE p.full_name = p.player_id
		  AND p.position IS NULL
		  AND (
			EXISTS (SELECT 1 FROM team_week_players twp WHERE twp.player_id = p.player_id)
			OR EXISTS (SELECT 1 FROM transaction_assets ta WHERE ta.player_id = p.player_id)
			OR EXISTS (SELECT 1 FROM draft_picks dp WHERE dp.player_id = p.player_id AND (dp.player_name_snapshot IS NULL OR TRIM(dp.player_name_snapshot) = ''))
		  )
		ORDER BY p.player_id
	`)
	if err != nil {
		return res, err
	}
	var unresolvedStubs []string
	for stubRows.Next() {
		var pid string
		if err := stubRows.Scan(&pid); err != nil {
			stubRows.Close()
			return res, err
		}
		unresolvedStubs = append(unresolvedStubs, pid)
	}
	if err := stubRows.Err(); err != nil {
		stubRows.Close()
		return res, err
	}
	stubRows.Close()

	if len(unresolvedStubs) > 0 {
		res.addFinding(Finding{
			Status:  StatusWarn,
			Code:    "UNRESOLVED_STUB_PLAYERS",
			Message: fmt.Sprintf("%d referenced player_id(s) exist only as metadata-less stubs (absent from /players/nfl and without draft snapshot): %v", len(unresolvedStubs), limitStrings(unresolvedStubs, 10)),
		})
	}

	var playersCount int
	_ = v.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM players`).Scan(&playersCount)

	res.Summary = fmt.Sprintf("transactions=%d (complete=%d, failed=%d), players=%d (%d findings)",
		totalTx, completeTx, failedTx, playersCount, len(res.Findings))
	return res, nil
}

// ============================================================================
// Check 7: Optimal Lineup Sanity
// ============================================================================

func (v *Verifier) checkOptimalLineupSanity(ctx context.Context) (CheckResult, error) {
	res := CheckResult{
		ID:     "optimal_lineup_sanity",
		Name:   "Optimal Lineup Sanity",
		Status: StatusPass,
	}

	tol := v.opts.OptimalLineupTolerance
	if tol <= 0 {
		tol = 0.01
	}

	var totalChecked, customBoostedSkipped int
	rows, err := v.db.QueryContext(ctx, `
		SELECT
			l.season, tw.league_id, tw.week, tw.roster_id,
			tw.points, tw.custom_points, tw.effective_points, tw.optimal_points
		FROM team_weeks tw
		JOIN leagues l ON l.league_id = tw.league_id
		ORDER BY l.season ASC, tw.week ASC, tw.roster_id ASC
	`)
	if err != nil {
		return res, fmt.Errorf("query team_weeks for optimal sanity: %w", err)
	}

	violations := 0
	for rows.Next() {
		var season, week, rid int
		var lid string
		var pts, effPts, optPts float64
		var customPts sql.NullFloat64
		if err := rows.Scan(&season, &lid, &week, &rid, &pts, &customPts, &effPts, &optPts); err != nil {
			rows.Close()
			return res, err
		}
		totalChecked++

		// Skip effective_points check when custom_points manually boosted the score above natural points.
		if customPts.Valid && customPts.Float64 > pts {
			customBoostedSkipped++
			if optPts < pts-tol {
				violations++
				res.addFinding(Finding{
					Status:   StatusFail,
					Code:     "OPTIMAL_BELOW_NATURAL_POINTS",
					Season:   season,
					LeagueID: lid,
					Week:     week,
					RosterID: rid,
					Message:  fmt.Sprintf("optimal_points=%.2f < natural points=%.2f (custom_points=%.2f, diff=%.2f)", optPts, pts, customPts.Float64, optPts-pts),
				})
			}
			continue
		}

		if optPts < effPts-tol {
			violations++
			res.addFinding(Finding{
				Status:   StatusFail,
				Code:     "OPTIMAL_BELOW_EFFECTIVE_POINTS",
				Season:   season,
				LeagueID: lid,
				Week:     week,
				RosterID: rid,
				Message:  fmt.Sprintf("optimal_points=%.2f < effective_points=%.2f (points=%.2f, diff=%.2f)", optPts, effPts, pts, optPts-effPts),
				Details: map[string]any{
					"optimal_points":   optPts,
					"effective_points": effPts,
					"points":           pts,
					"diff":             optPts - effPts,
				},
			})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return res, err
	}
	rows.Close()

	res.Summary = fmt.Sprintf("checked %d team-weeks (%d custom-boosted exempt), %d violations",
		totalChecked, customBoostedSkipped, violations)
	return res, nil
}

func nullIntStr(n sql.NullInt64) string {
	if !n.Valid {
		return "NULL"
	}
	return strconv.FormatInt(n.Int64, 10)
}

func limitStrings(s []string, maxLen int) []string {
	if len(s) <= maxLen {
		return s
	}
	out := make([]string, maxLen+1)
	copy(out, s[:maxLen])
	out[maxLen] = fmt.Sprintf("...(+%d more)", len(s)-maxLen)
	return out
}
