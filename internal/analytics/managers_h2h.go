package analytics

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
)

// GetManagerCareerStats returns a manager's career aggregates and per-season breakdown,
// respecting IncludeSupplemental and GameScope (regular, playoffs, all).
func (r *Repository) GetManagerCareerStats(ctx context.Context, opts ManagerCareerStatsOptions) (*ManagerCareerStats, error) {
	scope, err := normalizeGameScope(opts.GameScope)
	if err != nil {
		return nil, err
	}
	mgr, err := r.ResolveManager(ctx, opts.Manager)
	if err != nil {
		return nil, err
	}

	suppFlag := supplementalFilterInt(opts.IncludeSupplemental)
	query := managerCareerStatsSQL(scope)

	rows, err := r.db.QueryContext(ctx, query, mgr.ManagerID, suppFlag)
	if err != nil {
		return nil, fmt.Errorf("query manager career stats: %w", err)
	}
	defer rows.Close()

	res := &ManagerCareerStats{
		Manager:             *mgr,
		IncludeSupplemental: opts.IncludeSupplemental,
		GameScope:           scope,
		Seasons:             make([]ManagerSeasonStat, 0),
	}

	var (
		totalBench  float64
		totalGames  int
		totalEff    float64
		totalOpt    float64
		bestFinish  *int
		worstFinish *int
	)

	for rows.Next() {
		var (
			st                                ManagerSeasonStat
			isSupp, isChamp                   int
			sBenchTotal                       float64
			sGames                            int
			regRank, finalRank, madePlayoffs  sql.NullInt64
		)
		if err := rows.Scan(
			&st.LeagueID, &st.Season, &isSupp, &st.LeagueName, &st.LeagueStatus,
			&st.RosterID, &st.TeamName,
			&st.Wins, &st.Losses, &st.Ties,
			&st.RegularWins, &st.RegularLosses, &st.RegularTies,
			&st.PlayoffWins, &st.PlayoffLosses, &st.PlayoffTies,
			&st.AllPlayWins, &st.AllPlayLosses, &st.AllPlayTies,
			&st.PointsFor, &st.PointsAgainst, &sBenchTotal, &sGames,
			&st.EffectivePoints, &st.OptimalPoints,
			&regRank, &finalRank, &madePlayoffs, &isChamp,
		); err != nil {
			return nil, fmt.Errorf("scan manager season stat: %w", err)
		}
		st.IsSupplemental = isSupp == 1
		st.WinPct = winPct(st.Wins, st.Losses, st.Ties)
		st.AllPlayWinPct = winPct(st.AllPlayWins, st.AllPlayLosses, st.AllPlayTies)
		if sGames > 0 {
			st.AvgBenchPoints = round2(sBenchTotal / float64(sGames))
		}
		if st.OptimalPoints > 0 {
			e := round4(st.EffectivePoints / st.OptimalPoints)
			st.LineupEfficiency = &e
		}
		st.RegularSeasonRank = nullIntPtr(regRank)
		st.FinalStanding = nullIntPtr(finalRank)
		st.MadePlayoffs = nullBoolPtr(madePlayoffs)
		st.IsChampion = isChamp == 1

		res.Seasons = append(res.Seasons, st)
		res.SeasonsPlayed++
		if st.LeagueStatus == "complete" {
			res.CompletedSeasons++
		}
		if st.IsChampion {
			res.Championships++
		}
		if st.MadePlayoffs != nil && *st.MadePlayoffs {
			res.PlayoffAppearances++
		}
		if st.FinalStanding != nil {
			fs := *st.FinalStanding
			if bestFinish == nil || fs < *bestFinish {
				v := fs
				bestFinish = &v
			}
			if worstFinish == nil || fs > *worstFinish {
				v := fs
				worstFinish = &v
			}
		}

		res.Wins += st.Wins
		res.Losses += st.Losses
		res.Ties += st.Ties
		res.RegularWins += st.RegularWins
		res.RegularLosses += st.RegularLosses
		res.RegularTies += st.RegularTies
		res.PlayoffWins += st.PlayoffWins
		res.PlayoffLosses += st.PlayoffLosses
		res.PlayoffTies += st.PlayoffTies
		res.AllPlayWins += st.AllPlayWins
		res.AllPlayLosses += st.AllPlayLosses
		res.AllPlayTies += st.AllPlayTies
		res.PointsFor = round2(res.PointsFor + st.PointsFor)
		res.PointsAgainst = round2(res.PointsAgainst + st.PointsAgainst)
		totalBench += sBenchTotal
		totalGames += sGames
		totalEff += st.EffectivePoints
		totalOpt += st.OptimalPoints
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate manager season stats: %w", err)
	}

	res.BestFinish = bestFinish
	res.WorstFinish = worstFinish
	res.WinPct = winPct(res.Wins, res.Losses, res.Ties)
	res.AllPlayWinPct = winPct(res.AllPlayWins, res.AllPlayLosses, res.AllPlayTies)
	if totalGames > 0 {
		res.PointsPerGame = round2(res.PointsFor / float64(totalGames))
		res.AvgBenchPoints = round2(totalBench / float64(totalGames))
	}
	if totalOpt > 0 {
		e := round4(totalEff / totalOpt)
		res.LineupEfficiency = &e
	}

	return res, nil
}

// GetAllTimeLeaderboard returns career rankings across all managers, honoring
// IncludeSupplemental, GameScope, SortBy, and Limit.
func (r *Repository) GetAllTimeLeaderboard(ctx context.Context, opts LeaderboardOptions) ([]LeaderboardEntry, error) {
	scope, err := normalizeGameScope(opts.GameScope)
	if err != nil {
		return nil, err
	}
	sortBy := strings.ToLower(strings.TrimSpace(opts.SortBy))
	if sortBy == "" {
		sortBy = "wins"
	}
	switch sortBy {
	case "wins", "win_pct", "fpts", "ppg", "championships", "playoffs", "all_play_win_pct", "lineup_efficiency":
	default:
		return nil, fmt.Errorf("%w: unsupported sort_by %q", ErrInvalidInput, opts.SortBy)
	}

	suppFlag := supplementalFilterInt(opts.IncludeSupplemental)
	query := allTimeLeaderboardSQL(scope)

	rows, err := r.db.QueryContext(ctx, query, suppFlag)
	if err != nil {
		return nil, fmt.Errorf("query all-time leaderboard: %w", err)
	}
	defer rows.Close()

	entries := make([]LeaderboardEntry, 0)
	for rows.Next() {
		var (
			e          LeaderboardEntry
			totalBench float64
			totalGames int
			totalEff   float64
			totalOpt   float64
		)
		if err := rows.Scan(
			&e.ManagerID, &e.CanonicalName, &e.SeasonsPlayed,
			&e.Championships, &e.PlayoffAppearances,
			&e.Wins, &e.Losses, &e.Ties,
			&e.RegularWins, &e.RegularLosses, &e.RegularTies,
			&e.PlayoffWins, &e.PlayoffLosses, &e.PlayoffTies,
			&e.AllPlayWins, &e.AllPlayLosses, &e.AllPlayTies,
			&e.PointsFor, &e.PointsAgainst,
			&totalBench, &totalGames, &totalEff, &totalOpt,
		); err != nil {
			return nil, fmt.Errorf("scan leaderboard entry: %w", err)
		}
		e.WinPct = winPct(e.Wins, e.Losses, e.Ties)
		e.AllPlayWinPct = winPct(e.AllPlayWins, e.AllPlayLosses, e.AllPlayTies)
		if totalGames > 0 {
			e.PointsPerGame = round2(e.PointsFor / float64(totalGames))
			e.AvgBenchPoints = round2(totalBench / float64(totalGames))
		}
		if totalOpt > 0 {
			eff := round4(totalEff / totalOpt)
			e.LineupEfficiency = &eff
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate leaderboard: %w", err)
	}

	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		switch sortBy {
		case "win_pct":
			if a.WinPct != b.WinPct {
				return a.WinPct > b.WinPct
			}
		case "fpts":
			if a.PointsFor != b.PointsFor {
				return a.PointsFor > b.PointsFor
			}
		case "ppg":
			if a.PointsPerGame != b.PointsPerGame {
				return a.PointsPerGame > b.PointsPerGame
			}
		case "championships":
			if a.Championships != b.Championships {
				return a.Championships > b.Championships
			}
		case "playoffs":
			if a.PlayoffAppearances != b.PlayoffAppearances {
				return a.PlayoffAppearances > b.PlayoffAppearances
			}
		case "all_play_win_pct":
			if a.AllPlayWinPct != b.AllPlayWinPct {
				return a.AllPlayWinPct > b.AllPlayWinPct
			}
		case "lineup_efficiency":
			ea, eb := 0.0, 0.0
			if a.LineupEfficiency != nil {
				ea = *a.LineupEfficiency
			}
			if b.LineupEfficiency != nil {
				eb = *b.LineupEfficiency
			}
			if ea != eb {
				return ea > eb
			}
		default: // "wins"
			if a.Wins != b.Wins {
				return a.Wins > b.Wins
			}
		}
		if a.WinPct != b.WinPct {
			return a.WinPct > b.WinPct
		}
		if a.PointsFor != b.PointsFor {
			return a.PointsFor > b.PointsFor
		}
		return a.CanonicalName < b.CanonicalName
	})

	if opts.Limit > 0 && opts.Limit < len(entries) {
		entries = entries[:opts.Limit]
	}
	for i := range entries {
		entries[i].Rank = i + 1
	}

	return entries, nil
}

// GetHeadToHead returns the all-time (or single-season) head-to-head record and game log
// between ManagerA and ManagerB, supporting name/alias fuzzy matching.
func (r *Repository) GetHeadToHead(ctx context.Context, opts HeadToHeadOptions) (*HeadToHeadResult, error) {
	scope, err := normalizeGameScope(opts.GameScope)
	if err != nil {
		return nil, err
	}
	mgrA, err := r.ResolveManager(ctx, opts.ManagerA)
	if err != nil {
		return nil, fmt.Errorf("resolve manager A: %w", err)
	}
	mgrB, err := r.ResolveManager(ctx, opts.ManagerB)
	if err != nil {
		return nil, fmt.Errorf("resolve manager B: %w", err)
	}
	if mgrA.ManagerID == mgrB.ManagerID {
		return nil, fmt.Errorf("%w: manager A and manager B resolved to the same manager (%s)", ErrInvalidInput, mgrA.CanonicalName)
	}

	// Query canonical pair ordering in v_head_to_head_games.
	canonA, canonB := mgrA.ManagerID, mgrB.ManagerID
	swapped := false
	if canonA > canonB {
		canonA, canonB = canonB, canonA
		swapped = true
	}

	suppFlag := supplementalFilterInt(opts.IncludeSupplemental)
	query := headToHeadGamesSQL(scope)

	rows, err := r.db.QueryContext(ctx, query, canonA, canonB, suppFlag, opts.Season, opts.Season)
	if err != nil {
		return nil, fmt.Errorf("query head-to-head games: %w", err)
	}
	defer rows.Close()

	res := &HeadToHeadResult{
		ManagerA:            *mgrA,
		ManagerB:            *mgrB,
		IncludeSupplemental: opts.IncludeSupplemental,
		GameScope:           scope,
		Games:               make([]HeadToHeadGame, 0),
	}

	var totalMargin float64
	for rows.Next() {
		var (
			g                   HeadToHeadGame
			isSupp, isTie       int
			bType               sql.NullString
			bRound              sql.NullInt64
			canonAPts, canonBPts float64
			winMgrID, winName   sql.NullString
		)
		if err := rows.Scan(
			&g.LeagueID, &g.Season, &isSupp, &g.Week, &g.MatchupID,
			&g.GameType, &bType, &bRound,
			&canonAPts, &canonBPts, &g.Margin, &isTie, &winMgrID, &winName,
		); err != nil {
			return nil, fmt.Errorf("scan head-to-head game: %w", err)
		}
		g.IsSupplemental = isSupp == 1
		g.BracketType = nullStringPtr(bType)
		g.BracketRound = nullIntPtr(bRound)
		g.IsTie = isTie == 1
		g.WinnerManagerID = nullStringPtr(winMgrID)
		g.WinnerName = nullStringPtr(winName)

		if swapped {
			g.ManagerAPoints = canonBPts
			g.ManagerBPoints = canonAPts
		} else {
			g.ManagerAPoints = canonAPts
			g.ManagerBPoints = canonBPts
		}
		g.PointDiff = round2(g.ManagerAPoints - g.ManagerBPoints)

		res.Games = append(res.Games, g)
		res.TotalGames++
		res.ManagerAPoints = round2(res.ManagerAPoints + g.ManagerAPoints)
		res.ManagerBPoints = round2(res.ManagerBPoints + g.ManagerBPoints)
		totalMargin += g.Margin

		if g.IsTie {
			res.Ties++
		} else if g.WinnerManagerID != nil {
			if *g.WinnerManagerID == mgrA.ManagerID {
				res.ManagerAWins++
			} else if *g.WinnerManagerID == mgrB.ManagerID {
				res.ManagerBWins++
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate head-to-head games: %w", err)
	}

	if res.TotalGames > 0 {
		res.AvgMargin = round2(totalMargin / float64(res.TotalGames))
	}

	return res, nil
}
