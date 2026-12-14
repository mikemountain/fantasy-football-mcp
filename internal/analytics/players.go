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
	dRows, err := r.db.QueryContext(ctx, selectPlayerDraftsSQL, player.PlayerID, suppFlag, opts.Season, opts.Season)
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
	tRows, err := r.db.QueryContext(ctx, selectPlayerTransactionsSQL, player.PlayerID, suppFlag, includeFailedInt, opts.Season, opts.Season)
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
	wRows, err := r.db.QueryContext(ctx, selectPlayerWeeklyLogsSQL, player.PlayerID, suppFlag, opts.Season, opts.Season)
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
