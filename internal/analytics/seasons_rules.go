package analytics

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"sort"
	"strings"
)

// ListSeasons returns all leagues/seasons ordered chronologically, honoring IncludeSupplemental.
func (r *Repository) ListSeasons(ctx context.Context, opts ListSeasonsOptions) ([]SeasonSummary, error) {
	suppFlag := supplementalFilterInt(opts.IncludeSupplemental)
	rows, err := r.db.QueryContext(ctx, selectSeasonsSummarySQL, suppFlag)
	if err != nil {
		return nil, fmt.Errorf("list seasons: %w", err)
	}
	defer rows.Close()

	out := make([]SeasonSummary, 0)
	for rows.Next() {
		var (
			s                                    SeasonSummary
			isSupp                               int
			playoffWeekStart, finalLeg           sql.NullInt64
			playoffTeams, maxKeepers             sql.NullInt64
			waiverBudget, tradeDeadline          sql.NullInt64
			champMgrID, champName, champTeamName sql.NullString
		)
		if err := rows.Scan(
			&s.LeagueID, &s.Season, &s.Name, &s.Status, &isSupp,
			&s.TotalRosters, &s.DivisionsCount, &s.StartWeek,
			&playoffWeekStart, &finalLeg, &playoffTeams, &maxKeepers,
			&waiverBudget, &tradeDeadline,
			&champMgrID, &champName, &champTeamName,
		); err != nil {
			return nil, fmt.Errorf("scan season summary: %w", err)
		}
		s.IsSupplemental = isSupp == 1
		s.PlayoffWeekStart = nullIntPtr(playoffWeekStart)
		s.FinalLeg = nullIntPtr(finalLeg)
		s.PlayoffTeams = nullIntPtr(playoffTeams)
		s.MaxKeepers = nullIntPtr(maxKeepers)
		s.WaiverBudget = nullIntPtr(waiverBudget)
		s.TradeDeadline = nullIntPtr(tradeDeadline)
		s.ChampionManagerID = nullStringPtr(champMgrID)
		s.ChampionName = nullStringPtr(champName)
		s.ChampionTeamName = nullStringPtr(champTeamName)
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate seasons: %w", err)
	}
	return out, nil
}

// GetLeagueRules returns scoring rules, roster slot counts, and league settings for a season,
// and optionally computes a structured diff against CompareSeason / CompareLeagueID.
func (r *Repository) GetLeagueRules(ctx context.Context, opts LeagueRulesOptions) (*LeagueRulesResult, error) {
	baseRules, err := r.loadSeasonRules(ctx, opts.Season, opts.LeagueID, opts.IncludeSupplemental)
	if err != nil {
		return nil, err
	}

	res := &LeagueRulesResult{
		Season: *baseRules,
	}

	if opts.CompareSeason > 0 || strings.TrimSpace(opts.CompareLeagueID) != "" {
		cmpRules, err := r.loadSeasonRules(ctx, opts.CompareSeason, opts.CompareLeagueID, opts.IncludeSupplemental)
		if err != nil {
			return nil, err
		}
		res.CompareSeason = cmpRules
		res.Diffs = diffSeasonRules(baseRules, cmpRules)
	}

	return res, nil
}

func (r *Repository) loadSeasonRules(ctx context.Context, season int, leagueID string, includeSupplemental bool) (*SeasonRules, error) {
	ref, err := r.resolveLeague(ctx, season, leagueID, includeSupplemental)
	if err != nil {
		return nil, err
	}

	rows, err := r.db.QueryContext(ctx, selectSeasonRulesSQL, ref.LeagueID)
	if err != nil {
		return nil, fmt.Errorf("query v_rule_changes for %s: %w", ref.LeagueID, err)
	}
	defer rows.Close()

	sr := &SeasonRules{
		LeagueID:         ref.LeagueID,
		Season:           ref.Season,
		LeagueName:       ref.Name,
		IsSupplemental:   ref.IsSupplemental,
		TotalRosters:     ref.TotalRosters,
		PlayoffTeams:     ref.PlayoffTeams,
		PlayoffWeekStart: ref.PlayoffWeekStart,
		MaxKeepers:       ref.MaxKeepers,
		WaiverBudget:     ref.WaiverBudget,
		TradeDeadline:    ref.TradeDeadline,
		StarterSlots:     make(map[string]int),
		ScoringRules:     make(map[string]float64),
		Rules:            make([]RuleItem, 0),
	}

	for rows.Next() {
		var (
			item      RuleItem
			isStarter sql.NullInt64
		)
		if err := rows.Scan(&item.Category, &item.Key, &isStarter, &item.Value, &item.RawValue); err != nil {
			return nil, fmt.Errorf("scan rule item: %w", err)
		}
		item.IsStarter = nullBoolPtr(isStarter)
		sr.Rules = append(sr.Rules, item)

		switch item.Category {
		case "scoring":
			sr.ScoringRules[item.Key] = item.Value
		case "roster_slot":
			if item.IsStarter != nil && *item.IsStarter {
				sr.StarterSlots[item.Key] = int(math.Round(item.Value))
			} else {
				sr.BenchSlots += int(math.Round(item.Value))
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate rule items: %w", err)
	}

	return sr, nil
}

func diffSeasonRules(from, to *SeasonRules) []RuleDiff {
	diffs := make([]RuleDiff, 0)

	// 1. Diff starter slots and bench slots.
	slotKeys := make(map[string]struct{})
	for k := range from.StarterSlots {
		slotKeys[k] = struct{}{}
	}
	for k := range to.StarterSlots {
		slotKeys[k] = struct{}{}
	}
	sortedSlots := sortedKeys(slotKeys)
	for _, k := range sortedSlots {
		v1, ok1 := from.StarterSlots[k]
		v2, ok2 := to.StarterSlots[k]
		if ok1 && !ok2 {
			f1 := float64(v1)
			d := -f1
			diffs = append(diffs, RuleDiff{Category: "roster_slot", Key: k, ChangeType: "removed", FromValue: &f1, Delta: &d})
		} else if !ok1 && ok2 {
			f2 := float64(v2)
			d := f2
			diffs = append(diffs, RuleDiff{Category: "roster_slot", Key: k, ChangeType: "added", ToValue: &f2, Delta: &d})
		} else if v1 != v2 {
			f1, f2 := float64(v1), float64(v2)
			d := f2 - f1
			diffs = append(diffs, RuleDiff{Category: "roster_slot", Key: k, ChangeType: "changed", FromValue: &f1, ToValue: &f2, Delta: &d})
		}
	}
	if from.BenchSlots != to.BenchSlots {
		f1, f2 := float64(from.BenchSlots), float64(to.BenchSlots)
		d := f2 - f1
		diffs = append(diffs, RuleDiff{Category: "roster_slot", Key: "BN", ChangeType: "changed", FromValue: &f1, ToValue: &f2, Delta: &d})
	}

	// 2. Diff scoring rules.
	scoreKeys := make(map[string]struct{})
	for k := range from.ScoringRules {
		scoreKeys[k] = struct{}{}
	}
	for k := range to.ScoringRules {
		scoreKeys[k] = struct{}{}
	}
	for _, k := range sortedKeys(scoreKeys) {
		v1, ok1 := from.ScoringRules[k]
		v2, ok2 := to.ScoringRules[k]
		// Treat missing key and explicit 0.0 as equivalent only if both are 0,
		// otherwise report addition/removal/change cleanly.
		if ok1 && !ok2 {
			if math.Abs(v1) < 1e-9 {
				continue
			}
			f1 := round4(v1)
			d := round4(-v1)
			diffs = append(diffs, RuleDiff{Category: "scoring", Key: k, ChangeType: "removed", FromValue: &f1, Delta: &d})
		} else if !ok1 && ok2 {
			if math.Abs(v2) < 1e-9 {
				continue
			}
			f2 := round4(v2)
			d := round4(v2)
			diffs = append(diffs, RuleDiff{Category: "scoring", Key: k, ChangeType: "added", ToValue: &f2, Delta: &d})
		} else if math.Abs(v1-v2) >= 1e-9 {
			f1, f2 := round4(v1), round4(v2)
			d := round4(v2 - v1)
			diffs = append(diffs, RuleDiff{Category: "scoring", Key: k, ChangeType: "changed", FromValue: &f1, ToValue: &f2, Delta: &d})
		}
	}

	// 3. Diff key league settings.
	compareSetting := func(key string, a, b *int) {
		if a == nil && b == nil {
			return
		}
		if a != nil && b == nil {
			f1 := float64(*a)
			diffs = append(diffs, RuleDiff{Category: "setting", Key: key, ChangeType: "removed", FromValue: &f1})
			return
		}
		if a == nil && b != nil {
			f2 := float64(*b)
			diffs = append(diffs, RuleDiff{Category: "setting", Key: key, ChangeType: "added", ToValue: &f2})
			return
		}
		if *a != *b {
			f1, f2 := float64(*a), float64(*b)
			d := f2 - f1
			diffs = append(diffs, RuleDiff{Category: "setting", Key: key, ChangeType: "changed", FromValue: &f1, ToValue: &f2, Delta: &d})
		}
	}

	if from.TotalRosters != to.TotalRosters {
		f1, f2 := float64(from.TotalRosters), float64(to.TotalRosters)
		d := f2 - f1
		diffs = append(diffs, RuleDiff{Category: "setting", Key: "total_rosters", ChangeType: "changed", FromValue: &f1, ToValue: &f2, Delta: &d})
	}
	compareSetting("playoff_teams", from.PlayoffTeams, to.PlayoffTeams)
	compareSetting("playoff_week_start", from.PlayoffWeekStart, to.PlayoffWeekStart)
	compareSetting("max_keepers", from.MaxKeepers, to.MaxKeepers)
	compareSetting("waiver_budget", from.WaiverBudget, to.WaiverBudget)
	compareSetting("trade_deadline", from.TradeDeadline, to.TradeDeadline)

	return diffs
}

func sortedKeys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// GetSeasonStandings returns the full standings table for a season, combining
// v_season_standings and v_manager_season_summary.
func (r *Repository) GetSeasonStandings(ctx context.Context, opts SeasonStandingsOptions) (*SeasonStandingsResult, error) {
	ref, err := r.resolveLeague(ctx, opts.Season, opts.LeagueID, opts.IncludeSupplemental)
	if err != nil {
		return nil, err
	}

	rows, err := r.db.QueryContext(ctx, selectSeasonStandingsSQL, ref.LeagueID)
	if err != nil {
		return nil, fmt.Errorf("query season standings for %s: %w", ref.LeagueID, err)
	}
	defer rows.Close()

	res := &SeasonStandingsResult{
		LeagueID:       ref.LeagueID,
		Season:         ref.Season,
		LeagueName:     ref.Name,
		LeagueStatus:   ref.Status,
		IsSupplemental: ref.IsSupplemental,
		Standings:      make([]SeasonStandingRow, 0),
	}

	for rows.Next() {
		var (
			row                               SeasonStandingRow
			isSupp, isChamp                   int
			divID, regRank, finalRank, madePO sql.NullInt64
			eff                               sql.NullFloat64
		)
		if err := rows.Scan(
			&row.LeagueID, &row.Season, &isSupp, &row.LeagueName,
			&divID, &row.DivisionName, &row.RosterID,
			&row.ManagerID, &row.CanonicalName, &row.TeamName,
			&row.Wins, &row.Losses, &row.Ties,
			&row.Fpts, &row.FptsAgainst, &row.Ppts, &row.WaiverBudgetUsed,
			&regRank, &finalRank, &madePO, &isChamp,
			&row.AllPlayWins, &row.AllPlayLosses, &row.AllPlayTies,
			&row.AvgBenchPoints, &eff,
			&row.RecordString, &row.Streak,
		); err != nil {
			return nil, fmt.Errorf("scan season standing row: %w", err)
		}
		row.IsSupplemental = isSupp == 1
		row.DivisionID = nullIntPtr(divID)
		row.RegularSeasonRank = nullIntPtr(regRank)
		row.FinalStanding = nullIntPtr(finalRank)
		row.MadePlayoffs = nullBoolPtr(madePO)
		row.IsChampion = isChamp == 1
		row.LineupEfficiency = nullFloatPtr(eff)
		res.Standings = append(res.Standings, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate season standings: %w", err)
	}

	return res, nil
}

// GetPlayoffBracket returns the winners and/or losers playoff bracket matches for a season,
// enriched with manager names, team names, and scores from team_weeks.
func (r *Repository) GetPlayoffBracket(ctx context.Context, opts PlayoffBracketOptions) (*PlayoffBracketResult, error) {
	bt := strings.ToLower(strings.TrimSpace(opts.BracketType))
	if bt != "" && bt != "winners" && bt != "losers" {
		return nil, fmt.Errorf("%w: bracket_type must be '', 'winners', or 'losers'", ErrInvalidInput)
	}

	ref, err := r.resolveLeague(ctx, opts.Season, opts.LeagueID, opts.IncludeSupplemental)
	if err != nil {
		return nil, err
	}

	rows, err := r.db.QueryContext(ctx, selectPlayoffBracketSQL, ref.LeagueID, bt, bt)
	if err != nil {
		return nil, fmt.Errorf("query playoff bracket for %s: %w", ref.LeagueID, err)
	}
	defer rows.Close()

	res := &PlayoffBracketResult{
		LeagueID:       ref.LeagueID,
		Season:         ref.Season,
		LeagueName:     ref.Name,
		LeagueStatus:   ref.Status,
		IsSupplemental: ref.IsSupplemental,
	}

	for rows.Next() {
		var (
			mv                                 BracketMatchView
			week, place, t1R, t2R, winR, loseR sql.NullInt64
			t1Pts, t2Pts                       sql.NullFloat64
			t1FromM, t2FromM, t1Orig, t2Orig   sql.NullInt64
			t1FromO, t2FromO                   sql.NullString
		)
		if err := rows.Scan(
			&mv.BracketType, &mv.MatchNum, &mv.Round, &week, &place,
			&t1R, &mv.T1ManagerID, &mv.T1ManagerName, &mv.T1TeamName, &t1Pts,
			&t2R, &mv.T2ManagerID, &mv.T2ManagerName, &mv.T2TeamName, &t2Pts,
			&winR, &mv.WinnerManager, &loseR,
			&t1FromM, &t1FromO, &t2FromM, &t2FromO, &t1Orig, &t2Orig,
		); err != nil {
			return nil, fmt.Errorf("scan bracket match: %w", err)
		}
		mv.Week = nullIntPtr(week)
		mv.PlacementRank = nullIntPtr(place)
		mv.T1RosterID = nullIntPtr(t1R)
		mv.T1Points = nullFloatPtr(t1Pts)
		mv.T2RosterID = nullIntPtr(t2R)
		mv.T2Points = nullFloatPtr(t2Pts)
		mv.WinnerRosterID = nullIntPtr(winR)
		mv.LoserRosterID = nullIntPtr(loseR)
		mv.T1FromMatch = nullIntPtr(t1FromM)
		mv.T1FromOutcome = nullStringPtr(t1FromO)
		mv.T2FromMatch = nullIntPtr(t2FromM)
		mv.T2FromOutcome = nullStringPtr(t2FromO)
		mv.T1OriginalRoster = nullIntPtr(t1Orig)
		mv.T2OriginalRoster = nullIntPtr(t2Orig)

		if mv.BracketType == "winners" {
			res.WinnersBracket = append(res.WinnersBracket, mv)
		} else {
			res.LosersBracket = append(res.LosersBracket, mv)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate bracket matches: %w", err)
	}

	return res, nil
}
