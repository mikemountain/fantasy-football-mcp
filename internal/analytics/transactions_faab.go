package analytics

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
)

// GetTransactions returns detailed transactions with their flattened assets.
// By default (IncludeFailed=false), only status='complete' transactions are returned.
// When IncludeFailed=true, failed waiver claims and other non-complete transactions are included with notes.
func (r *Repository) GetTransactions(ctx context.Context, opts TransactionsOptions) ([]TransactionView, error) {
	txType := strings.ToLower(strings.TrimSpace(opts.Type))
	if txType != "" {
		switch txType {
		case "trade", "waiver", "free_agent", "commissioner":
		default:
			return nil, fmt.Errorf("%w: unsupported transaction type %q", ErrInvalidInput, opts.Type)
		}
	}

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

	limit := opts.Limit
	if limit <= 0 {
		limit = 100
	}

	suppFlag := supplementalFilterInt(opts.IncludeSupplemental)
	includeFailedInt := 0
	if opts.IncludeFailed {
		includeFailedInt = 1
	}

	// Step 1: Select matching transaction_ids respecting Limit so we never split a transaction's assets.
	idRows, err := r.db.QueryContext(ctx, `
		SELECT
			t.transaction_id,
			t.league_id,
			l.season,
			l.is_supplemental,
			t.week,
			t.type,
			t.status,
			t.waiver_bid,
			t.waiver_seq,
			t.created_at,
			COALESCE(t.notes, ''),
			COALESCE(t.creator_manager_id, ''),
			COALESCE(cm.canonical_name, '')
		FROM transactions t
		JOIN leagues l ON l.league_id = t.league_id
		LEFT JOIN managers cm ON cm.manager_id = t.creator_manager_id
		WHERE (? = 1 OR l.is_supplemental = 0)
		  AND (? = 1 OR t.status = 'complete')
		  AND (? = 0 OR l.season = ?)
		  AND (? = 0 OR t.week = ?)
		  AND (? = '' OR LOWER(t.type) = ?)
		  AND (
			? = ''
			OR t.creator_manager_id = ?
			OR EXISTS (
				SELECT 1
				FROM transaction_rosters tr
				JOIN season_teams st ON st.league_id = t.league_id AND st.roster_id = tr.roster_id
				WHERE tr.transaction_id = t.transaction_id AND st.manager_id = ?
			)
			OR EXISTS (
				SELECT 1
				FROM transaction_assets ta
				JOIN season_teams st ON st.league_id = t.league_id AND st.roster_id = ta.roster_id
				WHERE ta.transaction_id = t.transaction_id AND st.manager_id = ?
			)
		  )
		  AND (
			? = ''
			OR EXISTS (
				SELECT 1
				FROM transaction_assets ta
				WHERE ta.transaction_id = t.transaction_id AND ta.player_id = ?
			)
		  )
		ORDER BY l.season DESC, t.week DESC, COALESCE(t.created_at, 0) DESC, t.transaction_id DESC
		LIMIT ?
	`,
		suppFlag,
		includeFailedInt,
		opts.Season, opts.Season,
		opts.Week, opts.Week,
		txType, txType,
		filterMgrID, filterMgrID, filterMgrID, filterMgrID,
		filterPlayerID, filterPlayerID,
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("query transactions: %w", err)
	}
	defer idRows.Close()

	txs := make([]TransactionView, 0)
	byID := make(map[string]int)
	txIDs := make([]string, 0)

	for idRows.Next() {
		var (
			tv                   TransactionView
			isSupp               int
			waiverBid, waiverSeq sql.NullInt64
			createdAt            sql.NullInt64
		)
		if err := idRows.Scan(
			&tv.TransactionID, &tv.LeagueID, &tv.Season, &isSupp, &tv.Week,
			&tv.Type, &tv.Status, &waiverBid, &waiverSeq, &createdAt,
			&tv.Notes, &tv.CreatorManagerID, &tv.CreatorManagerName,
		); err != nil {
			return nil, fmt.Errorf("scan transaction header: %w", err)
		}
		tv.IsSupplemental = isSupp == 1
		tv.WaiverBid = nullIntPtr(waiverBid)
		tv.WaiverSeq = nullIntPtr(waiverSeq)
		tv.CreatedAt = nullInt64Ptr(createdAt)
		tv.Assets = make([]TransactionAssetView, 0)

		byID[tv.TransactionID] = len(txs)
		txIDs = append(txIDs, tv.TransactionID)
		txs = append(txs, tv)
	}
	if err := idRows.Err(); err != nil {
		return nil, fmt.Errorf("iterate transaction headers: %w", err)
	}

	if len(txIDs) == 0 {
		return txs, nil
	}

	// Step 2: Load assets from v_transactions_detailed using parameterized placeholders.
	placeholders := strings.Repeat("?,", len(txIDs))
	placeholders = placeholders[:len(placeholders)-1]
	args := make([]any, len(txIDs))
	for i, id := range txIDs {
		args[i] = id
	}

	assetQuery := fmt.Sprintf(`
		SELECT
			transaction_id,
			asset_type,
			direction,
			roster_id,
			COALESCE(manager_id, ''),
			COALESCE(manager_name, ''),
			counterparty_roster_id,
			COALESCE(counterparty_manager_id, ''),
			COALESCE(counterparty_manager_name, ''),
			COALESCE(player_id, ''),
			COALESCE(player_name, ''),
			COALESCE(player_position, ''),
			COALESCE(player_nfl_team, ''),
			pick_season,
			pick_round,
			pick_original_roster_id,
			COALESCE(pick_original_manager_name, ''),
			faab_amount
		FROM v_transactions_detailed
		WHERE transaction_id IN (%s)
		  AND asset_id IS NOT NULL
		ORDER BY transaction_id ASC, asset_id ASC
	`, placeholders)

	aRows, err := r.db.QueryContext(ctx, assetQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("query transaction assets: %w", err)
	}
	defer aRows.Close()

	for aRows.Next() {
		var (
			txID                                 string
			a                                    TransactionAssetView
			cpRoster, pickSeason, pickRound      sql.NullInt64
			pickOrigRoster, faabAmount           sql.NullInt64
		)
		if err := aRows.Scan(
			&txID, &a.AssetType, &a.Direction, &a.RosterID,
			&a.ManagerID, &a.ManagerName,
			&cpRoster, &a.CounterpartyManagerID, &a.CounterpartyManagerName,
			&a.PlayerID, &a.PlayerName, &a.PlayerPosition, &a.PlayerNFLTeam,
			&pickSeason, &pickRound, &pickOrigRoster, &a.PickOriginalManagerName,
			&faabAmount,
		); err != nil {
			return nil, fmt.Errorf("scan transaction asset: %w", err)
		}
		a.CounterpartyRosterID = nullIntPtr(cpRoster)
		a.PickSeason = nullIntPtr(pickSeason)
		a.PickRound = nullIntPtr(pickRound)
		a.PickOriginalRosterID = nullIntPtr(pickOrigRoster)
		a.FAABAmount = nullIntPtr(faabAmount)

		if idx, ok := byID[txID]; ok {
			txs[idx].Assets = append(txs[idx].Assets, a)
		}
	}
	if err := aRows.Err(); err != nil {
		return nil, fmt.Errorf("iterate transaction assets: %w", err)
	}

	return txs, nil
}

// GetFAABStats returns FAAB waiver spending summaries by manager and top waiver bids.
// By default (IncludeFailed=false), only status='complete' waiver claims are included.
// When IncludeFailed=true, failed waiver bids and their failure notes are included.
func (r *Repository) GetFAABStats(ctx context.Context, opts FAABStatsOptions) (*FAABStatsResult, error) {
	var filterMgrID string
	if strings.TrimSpace(opts.Manager) != "" {
		mgr, err := r.ResolveManager(ctx, opts.Manager)
		if err != nil {
			return nil, err
		}
		filterMgrID = mgr.ManagerID
	}

	topLimit := opts.TopBidsLimit
	if topLimit <= 0 {
		topLimit = 25
	}

	suppFlag := supplementalFilterInt(opts.IncludeSupplemental)
	includeFailedInt := 0
	if opts.IncludeFailed {
		includeFailedInt = 1
	}

	// Deduplicate to one row per waiver transaction (preferring the added player asset).
	rows, err := r.db.QueryContext(ctx, `
		WITH waiver_tx AS (
			SELECT
				t.transaction_id,
				t.league_id,
				l.season,
				l.is_supplemental,
				t.week,
				t.status,
				t.waiver_bid,
				COALESCE(t.notes, '') AS notes,
				COALESCE(st_add.manager_id, st_any.manager_id, t.creator_manager_id, '') AS bid_manager_id,
				COALESCE(m_add.canonical_name, m_any.canonical_name, cm.canonical_name, '') AS bid_manager_name,
				COALESCE(ta_add.player_id, '') AS player_id,
				COALESCE(p.full_name, '') AS player_name,
				COALESCE(p.position, '') AS player_position
			FROM transactions t
			JOIN leagues l ON l.league_id = t.league_id
			LEFT JOIN managers cm ON cm.manager_id = t.creator_manager_id
			LEFT JOIN transaction_assets ta_add
				ON ta_add.id = (
					SELECT MIN(a.id)
					FROM transaction_assets a
					WHERE a.transaction_id = t.transaction_id
					  AND a.asset_type = 'player'
					  AND a.direction = 'add'
				)
			LEFT JOIN season_teams st_add
				ON st_add.league_id = t.league_id AND st_add.roster_id = ta_add.roster_id
			LEFT JOIN managers m_add ON m_add.manager_id = st_add.manager_id
			LEFT JOIN transaction_rosters tr_any
				ON tr_any.transaction_id = t.transaction_id
			   AND tr_any.roster_id = (
					SELECT MIN(tr2.roster_id)
					FROM transaction_rosters tr2
					WHERE tr2.transaction_id = t.transaction_id
			   )
			LEFT JOIN season_teams st_any
				ON st_any.league_id = t.league_id AND st_any.roster_id = tr_any.roster_id
			LEFT JOIN managers m_any ON m_any.manager_id = st_any.manager_id
			LEFT JOIN players p ON p.player_id = ta_add.player_id
			WHERE LOWER(t.type) = 'waiver'
			  AND t.waiver_bid IS NOT NULL
			  AND (? = 1 OR l.is_supplemental = 0)
			  AND (? = 1 OR t.status = 'complete')
			  AND (? = 0 OR l.season = ?)
		)
		SELECT
			transaction_id,
			season,
			is_supplemental,
			week,
			status,
			waiver_bid,
			bid_manager_id,
			bid_manager_name,
			player_id,
			player_name,
			player_position,
			notes
		FROM waiver_tx
		WHERE (? = '' OR bid_manager_id = ?)
		ORDER BY waiver_bid DESC, season DESC, week DESC, transaction_id ASC
	`,
		suppFlag,
		includeFailedInt,
		opts.Season, opts.Season,
		filterMgrID, filterMgrID,
	)
	if err != nil {
		return nil, fmt.Errorf("query FAAB stats: %w", err)
	}
	defer rows.Close()

	res := &FAABStatsResult{
		IncludeSupplemental: opts.IncludeSupplemental,
		IncludeFailed:       opts.IncludeFailed,
		Season:              opts.Season,
		ManagerSummaries:    make([]ManagerFAABSummary, 0),
		TopBids:             make([]FAABBidRecord, 0),
	}

	type mgrAgg struct {
		summary ManagerFAABSummary
		seasons map[int]struct{}
	}
	byMgr := make(map[string]*mgrAgg)

	for rows.Next() {
		var (
			rec    FAABBidRecord
			isSupp int
		)
		if err := rows.Scan(
			&rec.TransactionID, &rec.Season, &isSupp, &rec.Week,
			&rec.Status, &rec.WaiverBid,
			&rec.ManagerID, &rec.ManagerName,
			&rec.PlayerID, &rec.PlayerName, &rec.PlayerPosition,
			&rec.Notes,
		); err != nil {
			return nil, fmt.Errorf("scan FAAB bid: %w", err)
		}
		rec.IsSupplemental = isSupp == 1

		if len(res.TopBids) < topLimit {
			res.TopBids = append(res.TopBids, rec)
		}

		if rec.ManagerID != "" {
			agg, ok := byMgr[rec.ManagerID]
			if !ok {
				agg = &mgrAgg{
					summary: ManagerFAABSummary{
						ManagerID:     rec.ManagerID,
						CanonicalName: rec.ManagerName,
					},
					seasons: make(map[int]struct{}),
				}
				byMgr[rec.ManagerID] = agg
			}
			agg.seasons[rec.Season] = struct{}{}

			if rec.Status == "complete" {
				agg.summary.WinningBids++
				agg.summary.TotalSpent += rec.WaiverBid
				if rec.WaiverBid > agg.summary.MaxWinningBid {
					agg.summary.MaxWinningBid = rec.WaiverBid
				}
				if rec.WaiverBid == 0 {
					agg.summary.ZeroDollarAdds++
				}
			} else {
				agg.summary.FailedBids++
				agg.summary.TotalFailedBid += rec.WaiverBid
				if rec.WaiverBid > agg.summary.MaxFailedBid {
					agg.summary.MaxFailedBid = rec.WaiverBid
				}
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate FAAB bids: %w", err)
	}

	for _, agg := range byMgr {
		agg.summary.Seasons = len(agg.seasons)
		if agg.summary.WinningBids > 0 {
			agg.summary.AvgWinningBid = round2(float64(agg.summary.TotalSpent) / float64(agg.summary.WinningBids))
		}
		res.ManagerSummaries = append(res.ManagerSummaries, agg.summary)
	}

	sort.Slice(res.ManagerSummaries, func(i, j int) bool {
		a, b := res.ManagerSummaries[i], res.ManagerSummaries[j]
		if a.TotalSpent != b.TotalSpent {
			return a.TotalSpent > b.TotalSpent
		}
		if a.WinningBids != b.WinningBids {
			return a.WinningBids > b.WinningBids
		}
		return a.CanonicalName < b.CanonicalName
	})

	return res, nil
}
