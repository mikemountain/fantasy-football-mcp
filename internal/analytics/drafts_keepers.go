package analytics

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// GetDraftRecap returns draft metadata, draft order slots, and draft picks for a season,
// enriched with season fantasy points scored for the drafting roster.
func (r *Repository) GetDraftRecap(ctx context.Context, opts DraftRecapOptions) (*DraftRecapResult, error) {
	ref, err := r.resolveLeague(ctx, opts.Season, opts.LeagueID, opts.IncludeSupplemental)
	if err != nil {
		return nil, err
	}

	var filterMgrID string
	if strings.TrimSpace(opts.Manager) != "" {
		mgr, err := r.ResolveManager(ctx, opts.Manager)
		if err != nil {
			return nil, err
		}
		filterMgrID = mgr.ManagerID
	}

	var res DraftRecapResult
	err = r.db.QueryRowContext(ctx, `
		SELECT draft_id, status, draft_type, rounds, teams
		FROM drafts
		WHERE league_id = ?
		ORDER BY CASE WHEN status = 'complete' THEN 0 ELSE 1 END ASC, draft_id ASC
		LIMIT 1
	`, ref.LeagueID).Scan(&res.DraftID, &res.Status, &res.DraftType, &res.Rounds, &res.Teams)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("%w: no draft found for season %d (league %s)", ErrNotFound, ref.Season, ref.LeagueID)
	}
	if err != nil {
		return nil, fmt.Errorf("query draft for %s: %w", ref.LeagueID, err)
	}

	res.LeagueID = ref.LeagueID
	res.Season = ref.Season
	res.LeagueName = ref.Name
	res.IsSupplemental = ref.IsSupplemental
	res.Slots = make([]DraftSlotView, 0)
	res.Picks = make([]DraftPickView, 0)

	// Load draft slots.
	slotRows, err := r.db.QueryContext(ctx, `
		SELECT
			ds.draft_slot,
			ds.roster_id,
			COALESCE(ds.manager_id, ''),
			COALESCE(m.canonical_name, ''),
			COALESCE(st.team_name, '')
		FROM draft_slots ds
		LEFT JOIN managers m ON m.manager_id = ds.manager_id
		LEFT JOIN season_teams st ON st.league_id = ? AND st.roster_id = ds.roster_id
		WHERE ds.draft_id = ?
		ORDER BY ds.draft_slot ASC
	`, ref.LeagueID, res.DraftID)
	if err != nil {
		return nil, fmt.Errorf("query draft slots: %w", err)
	}
	defer slotRows.Close()

	for slotRows.Next() {
		var (
			sv  DraftSlotView
			rid sql.NullInt64
		)
		if err := slotRows.Scan(&sv.DraftSlot, &rid, &sv.ManagerID, &sv.ManagerName, &sv.TeamName); err != nil {
			return nil, fmt.Errorf("scan draft slot: %w", err)
		}
		sv.RosterID = nullIntPtr(rid)
		res.Slots = append(res.Slots, sv)
	}
	if err := slotRows.Err(); err != nil {
		return nil, fmt.Errorf("iterate draft slots: %w", err)
	}

	keepersOnlyInt := 0
	if opts.KeepersOnly {
		keepersOnlyInt = 1
	}

	pickRows, err := r.db.QueryContext(ctx, `
		WITH roster_player_pts AS (
			SELECT
				twp.league_id,
				twp.roster_id,
				twp.player_id,
				ROUND(COALESCE(SUM(twp.points), 0), 2) AS total_points,
				ROUND(COALESCE(SUM(CASE WHEN twp.is_starter = 1 THEN twp.points ELSE 0 END), 0), 2) AS starter_points
			FROM team_week_players twp
			JOIN team_weeks tw
				ON tw.league_id = twp.league_id
			   AND tw.week = twp.week
			   AND tw.roster_id = twp.roster_id
			WHERE twp.league_id = ?
			  AND tw.result != 'PENDING'
			GROUP BY twp.league_id, twp.roster_id, twp.player_id
		)
		SELECT
			dp.pick_no,
			dp.round,
			dp.pick_in_round,
			dp.draft_slot,
			dp.roster_id,
			COALESCE(dp.manager_id, ''),
			COALESCE(m.canonical_name, ''),
			COALESCE(st.team_name, ''),
			dp.player_id,
			COALESCE(p.full_name, dp.player_name_snapshot, dp.player_id),
			COALESCE(dp.position_snapshot, p.position, ''),
			COALESCE(dp.nfl_team_snapshot, p.nfl_team, ''),
			dp.is_keeper,
			COALESCE(rpp.total_points, 0),
			COALESCE(rpp.starter_points, 0)
		FROM draft_picks dp
		LEFT JOIN managers m ON m.manager_id = dp.manager_id
		LEFT JOIN season_teams st ON st.league_id = dp.league_id AND st.roster_id = dp.roster_id
		LEFT JOIN players p ON p.player_id = dp.player_id
		LEFT JOIN roster_player_pts rpp
			ON rpp.league_id = dp.league_id
		   AND rpp.roster_id = dp.roster_id
		   AND rpp.player_id = dp.player_id
		WHERE dp.draft_id = ?
		  AND (? = 0 OR dp.round = ?)
		  AND (? = '' OR dp.manager_id = ?)
		  AND (? = 0 OR dp.is_keeper = 1)
		ORDER BY dp.pick_no ASC
	`, ref.LeagueID, res.DraftID, opts.Round, opts.Round, filterMgrID, filterMgrID, keepersOnlyInt)
	if err != nil {
		return nil, fmt.Errorf("query draft picks: %w", err)
	}
	defer pickRows.Close()

	for pickRows.Next() {
		var (
			pv       DraftPickView
			isKeeper int
		)
		if err := pickRows.Scan(
			&pv.PickNo, &pv.Round, &pv.PickInRound, &pv.DraftSlot,
			&pv.RosterID, &pv.ManagerID, &pv.ManagerName, &pv.TeamName,
			&pv.PlayerID, &pv.PlayerName, &pv.Position, &pv.NFLTeam,
			&isKeeper, &pv.SeasonPoints, &pv.StarterPoints,
		); err != nil {
			return nil, fmt.Errorf("scan draft pick: %w", err)
		}
		pv.IsKeeper = isKeeper == 1
		res.Picks = append(res.Picks, pv)
	}
	if err := pickRows.Err(); err != nil {
		return nil, fmt.Errorf("iterate draft picks: %w", err)
	}

	return &res, nil
}

// GetKeeperHistory queries v_keeper_history across seasons, honoring IncludeSupplemental
// and optional Season, Manager (fuzzy matched), and Player (ID or name) filters.
func (r *Repository) GetKeeperHistory(ctx context.Context, opts KeeperHistoryOptions) ([]KeeperHistoryRow, error) {
	var filterMgrID string
	if strings.TrimSpace(opts.Manager) != "" {
		mgr, err := r.ResolveManager(ctx, opts.Manager)
		if err != nil {
			return nil, err
		}
		filterMgrID = mgr.ManagerID
	}

	var filterPlayerID string
	if strings.TrimSpace(opts.Player) != "" {
		p, err := r.ResolvePlayer(ctx, opts.Player)
		if err != nil {
			return nil, err
		}
		filterPlayerID = p.PlayerID
	}

	suppFlag := supplementalFilterInt(opts.IncludeSupplemental)

	rows, err := r.db.QueryContext(ctx, `
		SELECT
			league_id,
			season,
			is_supplemental,
			league_name,
			draft_id,
			roster_id,
			COALESCE(manager_id, ''),
			COALESCE(manager_name, ''),
			COALESCE(team_name, ''),
			round,
			pick_no,
			pick_in_round,
			player_id,
			COALESCE(player_name, player_id),
			COALESCE(position, ''),
			COALESCE(nfl_team, ''),
			total_points,
			starter_points,
			weeks_rostered,
			weeks_started
		FROM v_keeper_history
		WHERE (? = 1 OR is_supplemental = 0)
		  AND (? = 0 OR season = ?)
		  AND (? = '' OR manager_id = ?)
		  AND (? = '' OR player_id = ?)
		ORDER BY season ASC, round ASC, pick_no ASC
	`, suppFlag, opts.Season, opts.Season, filterMgrID, filterMgrID, filterPlayerID, filterPlayerID)
	if err != nil {
		return nil, fmt.Errorf("query keeper history: %w", err)
	}
	defer rows.Close()

	out := make([]KeeperHistoryRow, 0)
	for rows.Next() {
		var (
			k      KeeperHistoryRow
			isSupp int
		)
		if err := rows.Scan(
			&k.LeagueID, &k.Season, &isSupp, &k.LeagueName, &k.DraftID,
			&k.RosterID, &k.ManagerID, &k.ManagerName, &k.TeamName,
			&k.Round, &k.PickNo, &k.PickInRound,
			&k.PlayerID, &k.PlayerName, &k.Position, &k.NFLTeam,
			&k.TotalPoints, &k.StarterPoints, &k.WeeksRostered, &k.WeeksStarted,
		); err != nil {
			return nil, fmt.Errorf("scan keeper history row: %w", err)
		}
		k.IsSupplemental = isSupp == 1
		out = append(out, k)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate keeper history: %w", err)
	}

	return out, nil
}
