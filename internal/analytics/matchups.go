package analytics

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// GetWeekMatchups returns all matchups (and any teams on bye) for a given season and week.
func (r *Repository) GetWeekMatchups(ctx context.Context, opts WeekMatchupsOptions) (*WeekMatchupsResult, error) {
	if opts.Week <= 0 {
		return nil, fmt.Errorf("%w: week must be > 0", ErrInvalidInput)
	}
	ref, err := r.resolveLeague(ctx, opts.Season, opts.LeagueID, opts.IncludeSupplemental)
	if err != nil {
		return nil, err
	}

	mRows, err := r.db.QueryContext(ctx, selectWeekMatchupsSQL, ref.LeagueID, opts.Week)
	if err != nil {
		return nil, fmt.Errorf("query week matchups: %w", err)
	}
	defer mRows.Close()

	res := &WeekMatchupsResult{
		LeagueID:       ref.LeagueID,
		Season:         ref.Season,
		LeagueName:     ref.Name,
		IsSupplemental: ref.IsSupplemental,
		Week:           opts.Week,
		Matchups:       make([]WeekMatchupSummary, 0),
	}

	for mRows.Next() {
		var (
			ms                             WeekMatchupSummary
			bType                          sql.NullString
			bRound, place, t2R, winR       sql.NullInt64
			t2Pts, margin                  sql.NullFloat64
			isTie                          int
		)
		if err := mRows.Scan(
			&ms.MatchupID, &ms.GameType, &bType, &bRound, &place,
			&ms.Team1RosterID, &ms.Team1ManagerID, &ms.Team1Manager, &ms.Team1TeamName, &ms.Team1Points,
			&t2R, &ms.Team2ManagerID, &ms.Team2Manager, &ms.Team2TeamName, &t2Pts,
			&winR, &ms.WinnerManager, &isTie, &margin,
		); err != nil {
			return nil, fmt.Errorf("scan week matchup: %w", err)
		}
		ms.BracketType = nullStringPtr(bType)
		ms.BracketRound = nullIntPtr(bRound)
		ms.PlacementRank = nullIntPtr(place)
		ms.Team2RosterID = nullIntPtr(t2R)
		ms.Team2Points = nullFloatPtr(t2Pts)
		ms.WinnerRosterID = nullIntPtr(winR)
		ms.IsTie = isTie == 1
		ms.Margin = nullFloatPtr(margin)
		res.Matchups = append(res.Matchups, ms)
	}
	if err := mRows.Err(); err != nil {
		return nil, fmt.Errorf("iterate week matchups: %w", err)
	}

	// Include any teams on bye this week.
	bRows, err := r.db.QueryContext(ctx, selectWeekByesSQL, ref.LeagueID, opts.Week)
	if err != nil {
		return nil, fmt.Errorf("query week byes: %w", err)
	}
	defer bRows.Close()

	for bRows.Next() {
		var b ByeTeamSummary
		if err := bRows.Scan(
			&b.RosterID, &b.ManagerID, &b.ManagerName, &b.TeamName,
			&b.EffectivePoints, &b.BenchPoints, &b.OptimalPoints,
		); err != nil {
			return nil, fmt.Errorf("scan bye team: %w", err)
		}
		res.Byes = append(res.Byes, b)
	}
	if err := bRows.Err(); err != nil {
		return nil, fmt.Errorf("iterate week byes: %w", err)
	}

	return res, nil
}

// GetMatchupDetail returns the full box score for a matchup including starters, bench,
// optimal lineup comparison, points left on bench, and lineup efficiency.
func (r *Repository) GetMatchupDetail(ctx context.Context, opts MatchupDetailOptions) (*MatchupDetailResult, error) {
	if opts.Week <= 0 {
		return nil, fmt.Errorf("%w: week must be > 0", ErrInvalidInput)
	}
	ref, err := r.resolveLeague(ctx, opts.Season, opts.LeagueID, opts.IncludeSupplemental)
	if err != nil {
		return nil, err
	}

	matchupID := opts.MatchupID
	if matchupID <= 0 {
		switch {
		case opts.RosterID > 0:
			var mid sql.NullInt64
			err := r.db.QueryRowContext(ctx, selectMatchupIDByRosterSQL, ref.LeagueID, opts.Week, opts.RosterID).Scan(&mid)
			if err == sql.ErrNoRows || !mid.Valid {
				return nil, fmt.Errorf("%w: no matchup for roster %d in season %d week %d", ErrNotFound, opts.RosterID, ref.Season, opts.Week)
			}
			if err != nil {
				return nil, fmt.Errorf("lookup matchup by roster: %w", err)
			}
			matchupID = int(mid.Int64)
		case strings.TrimSpace(opts.Manager) != "":
			mgr, err := r.ResolveManager(ctx, opts.Manager)
			if err != nil {
				return nil, err
			}
			var mid sql.NullInt64
			err = r.db.QueryRowContext(ctx, selectMatchupIDByManagerSQL, ref.LeagueID, opts.Week, mgr.ManagerID).Scan(&mid)
			if err == sql.ErrNoRows || !mid.Valid {
				return nil, fmt.Errorf("%w: no matchup for manager %q in season %d week %d", ErrNotFound, mgr.CanonicalName, ref.Season, opts.Week)
			}
			if err != nil {
				return nil, fmt.Errorf("lookup matchup by manager: %w", err)
			}
			matchupID = int(mid.Int64)
		default:
			return nil, fmt.Errorf("%w: one of matchup_id, manager, or roster_id is required", ErrInvalidInput)
		}
	}

	var (
		gameType  string
		t1Roster  int
		t2Roster  sql.NullInt64
		margin    sql.NullFloat64
		isTieInt  int
	)
	err = r.db.QueryRowContext(ctx, selectMatchupHeaderSQL, ref.LeagueID, opts.Week, matchupID).Scan(&gameType, &t1Roster, &t2Roster, &margin, &isTieInt)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("%w: matchup %d not found in season %d week %d", ErrNotFound, matchupID, ref.Season, opts.Week)
	}
	if err != nil {
		return nil, fmt.Errorf("query matchup detail: %w", err)
	}

	team1, err := r.loadMatchupTeamDetail(ctx, ref.LeagueID, opts.Week, t1Roster)
	if err != nil {
		return nil, err
	}

	res := &MatchupDetailResult{
		LeagueID:       ref.LeagueID,
		Season:         ref.Season,
		LeagueName:     ref.Name,
		IsSupplemental: ref.IsSupplemental,
		Week:           opts.Week,
		MatchupID:      matchupID,
		GameType:       gameType,
		Margin:         nullFloatPtr(margin),
		IsTie:          isTieInt == 1,
		Team1:          *team1,
	}

	if t2Roster.Valid {
		team2, err := r.loadMatchupTeamDetail(ctx, ref.LeagueID, opts.Week, int(t2Roster.Int64))
		if err != nil {
			return nil, err
		}
		res.Team2 = team2
	}

	return res, nil
}

func (r *Repository) loadMatchupTeamDetail(ctx context.Context, leagueID string, week, rosterID int) (*MatchupTeamDetail, error) {
	var (
		td         MatchupTeamDetail
		customPts  sql.NullFloat64
	)
	err := r.db.QueryRowContext(ctx, selectMatchupTeamWeekSQL, leagueID, week, rosterID).Scan(
		&td.RosterID, &td.ManagerID, &td.ManagerName, &td.TeamName,
		&td.Result, &td.Points, &customPts, &td.EffectivePoints,
		&td.BenchPoints, &td.OptimalPoints,
	)
	if err != nil {
		return nil, fmt.Errorf("load team_week (%s, w=%d, r=%d): %w", leagueID, week, rosterID, err)
	}
	td.CustomPoints = nullFloatPtr(customPts)
	td.PointsLeftOnBench = round2(td.OptimalPoints - td.EffectivePoints)
	if td.PointsLeftOnBench < 0 {
		td.PointsLeftOnBench = 0
	}
	if td.OptimalPoints > 0 {
		eff := round4(td.EffectivePoints / td.OptimalPoints)
		td.LineupEfficiency = &eff
	}
	td.Starters = make([]LineupPlayer, 0)
	td.Bench = make([]LineupPlayer, 0)

	pRows, err := r.db.QueryContext(ctx, selectMatchupLineupPlayersSQL, leagueID, week, rosterID)
	if err != nil {
		return nil, fmt.Errorf("load lineup players (%s, w=%d, r=%d): %w", leagueID, week, rosterID, err)
	}
	defer pRows.Close()

	for pRows.Next() {
		var (
			lp        LineupPlayer
			isStarter int
			slotIdx   sql.NullInt64
		)
		if err := pRows.Scan(
			&lp.PlayerID, &lp.PlayerName, &lp.Position, &lp.NFLTeam,
			&lp.Points, &isStarter, &slotIdx, &lp.StarterSlotType,
		); err != nil {
			return nil, fmt.Errorf("scan lineup player: %w", err)
		}
		lp.IsStarter = isStarter == 1
		lp.StarterSlotIndex = nullIntPtr(slotIdx)
		if lp.IsStarter {
			td.Starters = append(td.Starters, lp)
		} else {
			td.Bench = append(td.Bench, lp)
		}
	}
	if err := pRows.Err(); err != nil {
		return nil, fmt.Errorf("iterate lineup players: %w", err)
	}

	return &td, nil
}
