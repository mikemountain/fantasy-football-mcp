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

	mRows, err := r.db.QueryContext(ctx, `
		SELECT
			m.matchup_id,
			m.game_type,
			m.bracket_type,
			m.bracket_round,
			m.placement_rank,
			m.team1_roster_id,
			COALESCE(m.team1_manager_id, ''),
			COALESCE(ma1.canonical_name, ''),
			COALESCE(st1.team_name, ''),
			m.team1_points,
			m.team2_roster_id,
			COALESCE(m.team2_manager_id, ''),
			COALESCE(ma2.canonical_name, ''),
			COALESCE(st2.team_name, ''),
			m.team2_points,
			m.winner_roster_id,
			COALESCE(mw.canonical_name, ''),
			m.is_tie,
			m.margin
		FROM matchups m
		LEFT JOIN managers ma1 ON ma1.manager_id = m.team1_manager_id
		LEFT JOIN season_teams st1 ON st1.league_id = m.league_id AND st1.roster_id = m.team1_roster_id
		LEFT JOIN managers ma2 ON ma2.manager_id = m.team2_manager_id
		LEFT JOIN season_teams st2 ON st2.league_id = m.league_id AND st2.roster_id = m.team2_roster_id
		LEFT JOIN season_teams stw ON stw.league_id = m.league_id AND stw.roster_id = m.winner_roster_id
		LEFT JOIN managers mw ON mw.manager_id = stw.manager_id
		WHERE m.league_id = ?
		  AND m.week = ?
		ORDER BY m.matchup_id ASC
	`, ref.LeagueID, opts.Week)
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
	bRows, err := r.db.QueryContext(ctx, `
		SELECT
			tw.roster_id,
			COALESCE(tw.manager_id, ''),
			COALESCE(m.canonical_name, ''),
			COALESCE(st.team_name, ''),
			tw.effective_points,
			tw.bench_points,
			tw.optimal_points
		FROM team_weeks tw
		LEFT JOIN managers m ON m.manager_id = tw.manager_id
		LEFT JOIN season_teams st ON st.league_id = tw.league_id AND st.roster_id = tw.roster_id
		WHERE tw.league_id = ?
		  AND tw.week = ?
		  AND tw.matchup_id IS NULL
		ORDER BY tw.roster_id ASC
	`, ref.LeagueID, opts.Week)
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
			err := r.db.QueryRowContext(ctx, `
				SELECT matchup_id
				FROM team_weeks
				WHERE league_id = ? AND week = ? AND roster_id = ?
			`, ref.LeagueID, opts.Week, opts.RosterID).Scan(&mid)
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
			err = r.db.QueryRowContext(ctx, `
				SELECT matchup_id
				FROM team_weeks
				WHERE league_id = ? AND week = ? AND manager_id = ?
			`, ref.LeagueID, opts.Week, mgr.ManagerID).Scan(&mid)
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
	err = r.db.QueryRowContext(ctx, `
		SELECT game_type, team1_roster_id, team2_roster_id, margin, is_tie
		FROM matchups
		WHERE league_id = ? AND week = ? AND matchup_id = ?
	`, ref.LeagueID, opts.Week, matchupID).Scan(&gameType, &t1Roster, &t2Roster, &margin, &isTieInt)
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
	err := r.db.QueryRowContext(ctx, `
		SELECT
			tw.roster_id,
			COALESCE(tw.manager_id, ''),
			COALESCE(m.canonical_name, ''),
			COALESCE(st.team_name, ''),
			tw.result,
			tw.points,
			tw.custom_points,
			tw.effective_points,
			tw.bench_points,
			tw.optimal_points
		FROM team_weeks tw
		LEFT JOIN managers m ON m.manager_id = tw.manager_id
		LEFT JOIN season_teams st ON st.league_id = tw.league_id AND st.roster_id = tw.roster_id
		WHERE tw.league_id = ? AND tw.week = ? AND tw.roster_id = ?
	`, leagueID, week, rosterID).Scan(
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

	pRows, err := r.db.QueryContext(ctx, `
		SELECT
			twp.player_id,
			COALESCE(p.full_name, twp.player_id),
			COALESCE(p.position, ''),
			COALESCE(p.nfl_team, ''),
			twp.points,
			twp.is_starter,
			twp.starter_slot_index,
			COALESCE(twp.starter_slot_type, '')
		FROM team_week_players twp
		LEFT JOIN players p ON p.player_id = twp.player_id
		WHERE twp.league_id = ? AND twp.week = ? AND twp.roster_id = ?
		ORDER BY
			twp.is_starter DESC,
			CASE WHEN twp.is_starter = 1 THEN COALESCE(twp.starter_slot_index, 999) ELSE 0 END ASC,
			twp.points DESC,
			p.full_name ASC
	`, leagueID, week, rosterID)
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
