package analytics

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
)

// GetPlayerLeagueHistory searches for a player by ID or name and returns all drafts,
// keepers, transactions, per-season summaries, and weekly starts/scores across league history.
func (r *Repository) GetPlayerLeagueHistory(ctx context.Context, opts PlayerHistoryOptions) (*PlayerLeagueHistory, error) {
	player, err := r.ResolvePlayer(ctx, opts.Player)
	if err != nil {
		return nil, err
	}

	suppFlag := supplementalFilterInt(opts.IncludeSupplemental)
	includeFailedInt := 0
	if opts.IncludeFailed {
		includeFailedInt = 1
	}

	res := &PlayerLeagueHistory{
		Player:              *player,
		IncludeSupplemental: opts.IncludeSupplemental,
		IncludeFailed:       opts.IncludeFailed,
		Drafts:              make([]PlayerDraftEvent, 0),
		Transactions:        make([]PlayerTransactionEvent, 0),
		SeasonSummaries:     make([]PlayerSeasonSummary, 0),
		WeeklyLogs:          make([]PlayerWeeklyLog, 0),
	}

	// 1. Drafts & keepers.
	dRows, err := r.db.QueryContext(ctx, `
		SELECT
			dp.league_id,
			l.season,
			l.is_supplemental,
			dp.draft_id,
			dp.round,
			dp.pick_no,
			dp.pick_in_round,
			dp.roster_id,
			COALESCE(dp.manager_id, ''),
			COALESCE(m.canonical_name, ''),
			dp.is_keeper
		FROM draft_picks dp
		JOIN leagues l ON l.league_id = dp.league_id
		LEFT JOIN managers m ON m.manager_id = dp.manager_id
		WHERE dp.player_id = ?
		  AND (? = 1 OR l.is_supplemental = 0)
		  AND (? = 0 OR l.season = ?)
		ORDER BY l.season ASC, dp.pick_no ASC
	`, player.PlayerID, suppFlag, opts.Season, opts.Season)
	if err != nil {
		return nil, fmt.Errorf("query player drafts: %w", err)
	}
	defer dRows.Close()

	for dRows.Next() {
		var (
			de               PlayerDraftEvent
			isSupp, isKeeper int
		)
		if err := dRows.Scan(
			&de.LeagueID, &de.Season, &isSupp, &de.DraftID,
			&de.Round, &de.PickNo, &de.PickInRound,
			&de.RosterID, &de.ManagerID, &de.ManagerName, &isKeeper,
		); err != nil {
			return nil, fmt.Errorf("scan player draft event: %w", err)
		}
		de.IsSupplemental = isSupp == 1
		de.IsKeeper = isKeeper == 1
		res.Drafts = append(res.Drafts, de)
	}
	if err := dRows.Err(); err != nil {
		return nil, fmt.Errorf("iterate player drafts: %w", err)
	}

	// 2. Transactions (trades, waivers, free agents).
	tRows, err := r.db.QueryContext(ctx, `
		SELECT
			transaction_id,
			league_id,
			season,
			is_supplemental,
			week,
			type,
			status,
			direction,
			roster_id,
			COALESCE(manager_id, ''),
			COALESCE(manager_name, ''),
			COALESCE(counterparty_manager_name, ''),
			waiver_bid,
			COALESCE(notes, '')
		FROM v_transactions_detailed
		WHERE player_id = ?
		  AND (? = 1 OR is_supplemental = 0)
		  AND (? = 1 OR status = 'complete')
		  AND (? = 0 OR season = ?)
		ORDER BY season ASC, week ASC, COALESCE(created_at, 0) ASC, asset_id ASC
	`, player.PlayerID, suppFlag, includeFailedInt, opts.Season, opts.Season)
	if err != nil {
		return nil, fmt.Errorf("query player transactions: %w", err)
	}
	defer tRows.Close()

	for tRows.Next() {
		var (
			te        PlayerTransactionEvent
			isSupp    int
			waiverBid sql.NullInt64
		)
		if err := tRows.Scan(
			&te.TransactionID, &te.LeagueID, &te.Season, &isSupp, &te.Week,
			&te.Type, &te.Status, &te.Direction, &te.RosterID,
			&te.ManagerID, &te.ManagerName, &te.CounterpartyManagerName,
			&waiverBid, &te.Notes,
		); err != nil {
			return nil, fmt.Errorf("scan player transaction event: %w", err)
		}
		te.IsSupplemental = isSupp == 1
		te.WaiverBid = nullIntPtr(waiverBid)
		res.Transactions = append(res.Transactions, te)
	}
	if err := tRows.Err(); err != nil {
		return nil, fmt.Errorf("iterate player transactions: %w", err)
	}

	// 3. Weekly logs (starts, bench appearances, points) + aggregated season summaries.
	wRows, err := r.db.QueryContext(ctx, `
		SELECT
			twp.league_id,
			l.season,
			l.is_supplemental,
			twp.week,
			tw.game_type,
			twp.roster_id,
			COALESCE(tw.manager_id, ''),
			COALESCE(m.canonical_name, ''),
			twp.points,
			twp.is_starter,
			COALESCE(twp.starter_slot_type, '')
		FROM team_week_players twp
		JOIN team_weeks tw
			ON tw.league_id = twp.league_id
		   AND tw.week = twp.week
		   AND tw.roster_id = twp.roster_id
		JOIN leagues l ON l.league_id = twp.league_id
		LEFT JOIN managers m ON m.manager_id = tw.manager_id
		WHERE twp.player_id = ?
		  AND tw.result != 'PENDING'
		  AND (? = 1 OR l.is_supplemental = 0)
		  AND (? = 0 OR l.season = ?)
		ORDER BY l.season ASC, twp.week ASC, twp.roster_id ASC
	`, player.PlayerID, suppFlag, opts.Season, opts.Season)
	if err != nil {
		return nil, fmt.Errorf("query player weekly logs: %w", err)
	}
	defer wRows.Close()

	type seasonAgg struct {
		summary    PlayerSeasonSummary
		managerSet map[string]struct{}
	}
	byLeague := make(map[string]*seasonAgg)
	leagueOrder := make([]string, 0)

	for wRows.Next() {
		var (
			wl                PlayerWeeklyLog
			isSupp, isStarter int
		)
		if err := wRows.Scan(
			&wl.LeagueID, &wl.Season, &isSupp, &wl.Week, &wl.GameType,
			&wl.RosterID, &wl.ManagerID, &wl.ManagerName,
			&wl.Points, &isStarter, &wl.StarterSlotType,
		); err != nil {
			return nil, fmt.Errorf("scan player weekly log: %w", err)
		}
		wl.IsSupplemental = isSupp == 1
		wl.IsStarter = isStarter == 1
		res.WeeklyLogs = append(res.WeeklyLogs, wl)

		agg, ok := byLeague[wl.LeagueID]
		if !ok {
			agg = &seasonAgg{
				summary: PlayerSeasonSummary{
					LeagueID:       wl.LeagueID,
					Season:         wl.Season,
					IsSupplemental: wl.IsSupplemental,
				},
				managerSet: make(map[string]struct{}),
			}
			byLeague[wl.LeagueID] = agg
			leagueOrder = append(leagueOrder, wl.LeagueID)
		}
		if wl.ManagerName != "" {
			agg.managerSet[wl.ManagerName] = struct{}{}
		}
		agg.summary.WeeksRostered++
		agg.summary.TotalPoints = round2(agg.summary.TotalPoints + wl.Points)
		if wl.IsStarter {
			agg.summary.WeeksStarted++
			agg.summary.StarterPoints = round2(agg.summary.StarterPoints + wl.Points)
		}
	}
	if err := wRows.Err(); err != nil {
		return nil, fmt.Errorf("iterate player weekly logs: %w", err)
	}

	for _, lid := range leagueOrder {
		agg := byLeague[lid]
		mgrs := make([]string, 0, len(agg.managerSet))
		for name := range agg.managerSet {
			mgrs = append(mgrs, name)
		}
		sort.Strings(mgrs)
		agg.summary.Managers = mgrs
		if agg.summary.WeeksRostered > 0 {
			agg.summary.AvgPoints = round2(agg.summary.TotalPoints / float64(agg.summary.WeeksRostered))
		}
		res.SeasonSummaries = append(res.SeasonSummaries, agg.summary)
	}

	return res, nil
}
