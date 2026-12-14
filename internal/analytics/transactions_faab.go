package analytics

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
)

const txAssetBatchSize = 250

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
		limit = DefaultTransactionsLimit
	}
	if limit > MaxTransactionsLimit {
		limit = MaxTransactionsLimit
	}

	suppFlag := supplementalFilterInt(opts.IncludeSupplemental)
	includeFailedInt := 0
	if opts.IncludeFailed {
		includeFailedInt = 1
	}

	// Step 1: Select matching transaction_ids respecting Limit so we never split a transaction's assets.
	idRows, err := r.db.QueryContext(ctx, selectTransactionsSQL,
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

	// Step 2: Load assets from v_transactions_detailed in bounded batches using parameterized placeholders.
	for start := 0; start < len(txIDs); start += txAssetBatchSize {
		end := start + txAssetBatchSize
		if end > len(txIDs) {
			end = len(txIDs)
		}
		batch := txIDs[start:end]

		placeholders := strings.Repeat("?,", len(batch))
		placeholders = placeholders[:len(placeholders)-1]
		args := make([]any, len(batch))
		for i, id := range batch {
			args[i] = id
		}

		assetQuery := selectTransactionAssetsByIDsSQL(placeholders)

		aRows, err := r.db.QueryContext(ctx, assetQuery, args...)
		if err != nil {
			return nil, fmt.Errorf("query transaction assets: %w", err)
		}

		for aRows.Next() {
			var (
				txID                            string
				a                               TransactionAssetView
				cpRoster, pickSeason, pickRound sql.NullInt64
				pickOrigRoster, faabAmount      sql.NullInt64
			)
			if err := aRows.Scan(
				&txID, &a.AssetType, &a.Direction, &a.RosterID,
				&a.ManagerID, &a.ManagerName,
				&cpRoster, &a.CounterpartyManagerID, &a.CounterpartyManagerName,
				&a.PlayerID, &a.PlayerName, &a.PlayerPosition, &a.PlayerNFLTeam,
				&pickSeason, &pickRound, &pickOrigRoster, &a.PickOriginalManagerName,
				&faabAmount,
			); err != nil {
				aRows.Close()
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
			aRows.Close()
			return nil, fmt.Errorf("iterate transaction assets: %w", err)
		}
		aRows.Close()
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
	rows, err := r.db.QueryContext(ctx, selectFAABBidsSQL,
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
