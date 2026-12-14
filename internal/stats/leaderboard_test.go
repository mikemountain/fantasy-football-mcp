package stats_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"ffmcp/internal/stats"
)

func intp(v int) *int { return &v }

// season builds a ManagerSeason. Ranks are left nil; set them with ranked.
func season(year, w, l, t int, pf, optimal float64) stats.ManagerSeason {
	return stats.ManagerSeason{Season: year, Wins: w, Losses: l, Ties: t, PF: pf, OptimalPF: optimal}
}

// ranked sets the regular-season rank and final standing; 0 leaves either nil.
func ranked(s stats.ManagerSeason, regularRank, finalStanding int) stats.ManagerSeason {
	if regularRank != 0 {
		s.RegularSeasonRank = intp(regularRank)
	}
	if finalStanding != 0 {
		s.FinalStanding = intp(finalStanding)
	}
	return s
}

func mgr(name string, seasons ...stats.ManagerSeason) stats.ManagerHistory {
	return stats.ManagerHistory{ManagerID: "mgr_" + strings.ToLower(name), Name: name, Seasons: seasons}
}

func withGames(m stats.ManagerHistory, games ...stats.Game) stats.ManagerHistory {
	m.Games = games
	return m
}

// rowKeys renders rows as "rank name value" for readable comparisons.
// Values are rounded to 3 dp so 3.5/6 reads 0.583.
func rowKeys(rows []stats.LeaderboardRow) []string {
	keys := make([]string, 0, len(rows))
	for _, r := range rows {
		keys = append(keys, fmt.Sprintf("%d %s %.3f", r.Rank, r.Name, r.Value))
	}
	return keys
}

func TestLeaderboard(t *testing.T) {
	tests := []struct {
		name     string
		managers []stats.ManagerHistory
		opts     stats.LeaderboardOptions
		want     []string // rowKeys
		check    func(t *testing.T, rows []stats.LeaderboardRow)
	}{
		{
			// Ann: 300 + 330 = 630 over 3 + 3 games = 105. Cat: 330 / 3 = 110.
			// Bob played no games: left out, never NaN.
			name: "ppg sums seasons and leaves out a manager with zero games",
			managers: []stats.ManagerHistory{
				mgr("Ann", season(2025, 2, 1, 0, 300, 300), season(2026, 1, 1, 1, 330, 330)),
				mgr("Bob", season(2025, 0, 0, 0, 0, 0)),
				mgr("Cat", season(2025, 3, 0, 0, 330, 330)),
			},
			opts: stats.LeaderboardOptions{Metric: "ppg"},
			want: []string{"1 Cat 110.000", "2 Ann 105.000"},
			check: func(t *testing.T, rows []stats.LeaderboardRow) {
				if rows[1].Games != 6 || rows[1].SeasonsCounted != 2 {
					t.Errorf("Ann games/seasons = %d/%d, want 6/2", rows[1].Games, rows[1].SeasonsCounted)
				}
			},
		},
		{
			// Ann 3-2-1: (3 + 0.5) / 6 = 0.5833. Cat 3-0-0: 1.
			name: "win_pct counts ties as half a win",
			managers: []stats.ManagerHistory{
				mgr("Ann", season(2025, 2, 1, 0, 300, 300), season(2026, 1, 1, 1, 330, 330)),
				mgr("Bob", season(2025, 0, 0, 0, 0, 0)),
				mgr("Cat", season(2025, 3, 0, 0, 330, 330)),
			},
			opts: stats.LeaderboardOptions{Metric: "win_pct"},
			want: []string{"1 Cat 1.000", "2 Ann 0.583"},
			check: func(t *testing.T, rows []stats.LeaderboardRow) {
				r := rows[1]
				if r.Wins != 3 || r.Losses != 2 || r.Ties != 1 || r.Games != 6 {
					t.Errorf("Ann record = %d-%d-%d in %d, want 3-2-1 in 6", r.Wins, r.Losses, r.Ties, r.Games)
				}
			},
		},
		{
			// Only 2025 is in range: 330 / 3 = 110, not (300+330+270)/9 = 100.
			name: "season range applies both bounds",
			managers: []stats.ManagerHistory{
				mgr("Ann", season(2024, 3, 0, 0, 300, 300), season(2025, 3, 0, 0, 330, 330), season(2026, 3, 0, 0, 270, 270)),
			},
			opts: stats.LeaderboardOptions{Metric: "ppg", SeasonFrom: 2025, SeasonTo: 2025},
			want: []string{"1 Ann 110.000"},
		},
		{
			// Zed and Amy tie on 110 and share rank 1; Amy is listed first by name. Bob is 3rd, not 2nd.
			name: "equal values share a rank and are listed by name",
			managers: []stats.ManagerHistory{
				mgr("Zed", season(2025, 1, 0, 0, 110, 110)),
				mgr("Bob", season(2025, 1, 0, 0, 100, 100)),
				mgr("Amy", season(2025, 1, 0, 0, 110, 110)),
			},
			opts: stats.LeaderboardOptions{Metric: "ppg"},
			want: []string{"1 Amy 110.000", "1 Zed 110.000", "3 Bob 100.000"},
		},
		{
			// ppg is shown to 2 dp: 101.2351 and 101.2349 both read 101.23, so they share
			// rank 1 and are listed by name. Values stay unrounded (rowKeys shows 3 dp).
			name: "values equal at the shown precision share a rank",
			managers: []stats.ManagerHistory{
				mgr("Bob", season(2025, 1, 0, 0, 101.2351, 101.2351)),
				mgr("Ann", season(2025, 1, 0, 0, 101.2349, 101.2349)),
			},
			opts: stats.LeaderboardOptions{Metric: "ppg"},
			want: []string{"1 Ann 101.235", "1 Bob 101.235"},
		},
		{
			// One row per manager: their best season. Bob's two 310 seasons tie: the earlier is reported.
			name: "best_season_pf reports each manager's best season",
			managers: []stats.ManagerHistory{
				mgr("Ann", season(2025, 1, 2, 0, 300, 300), season(2026, 2, 1, 0, 320, 320)),
				mgr("Bob", season(2025, 2, 1, 0, 310, 310), season(2026, 2, 1, 0, 310, 310)),
			},
			opts: stats.LeaderboardOptions{Metric: "best_season_pf"},
			want: []string{"1 Ann 320.000", "2 Bob 310.000"},
			check: func(t *testing.T, rows []stats.LeaderboardRow) {
				if rows[0].Season != 2026 || rows[1].Season != 2025 {
					t.Errorf("seasons = %d, %d; want 2026, 2025", rows[0].Season, rows[1].Season)
				}
			},
		},
		{
			// 2025 PF: Ann 300, Bob 300 (tie: both PF rank 1), Cat 280 (PF rank 3), Dan 250 (4).
			// Finish: Bob 1, Cat 2, Ann 3, Dan 4.
			// Luck = PF rank - finish: Ann 1-3 = -2, Bob 1-1 = 0, Cat 3-2 = +1, Dan 4-4 = 0.
			// Ann's 2026 has no regular_season_rank: it is skipped.
			name: "luck uses shared PF ranks and skips seasons without standings",
			managers: []stats.ManagerHistory{
				mgr("Ann", ranked(season(2025, 1, 2, 0, 300, 300), 3, 0), season(2026, 0, 0, 0, 999, 999)),
				mgr("Bob", ranked(season(2025, 3, 0, 0, 300, 300), 1, 0)),
				mgr("Cat", ranked(season(2025, 2, 1, 0, 280, 280), 2, 0)),
				mgr("Dan", ranked(season(2025, 0, 3, 0, 250, 250), 4, 0)),
			},
			opts: stats.LeaderboardOptions{Metric: "luck"},
			want: []string{"1 Cat 1.000", "2 Bob 0.000", "2 Dan 0.000", "4 Ann -2.000"},
			check: func(t *testing.T, rows []stats.LeaderboardRow) {
				if rows[3].SeasonsCounted != 1 {
					t.Errorf("Ann seasons_counted = %d, want 1 (2026 skipped)", rows[3].SeasonsCounted)
				}
			},
		},
		{
			// optimal - PF over 3 games each: Ann 330-300 = 30 -> 10/game, Bob 0 -> 0,
			// Cat 320-300 = 20 -> 6.667/game. Fewest left per game is best.
			name: "points_left_on_table sorts ascending",
			managers: []stats.ManagerHistory{
				mgr("Ann", season(2025, 1, 2, 0, 300, 330)),
				mgr("Bob", season(2025, 2, 1, 0, 300, 300)),
				mgr("Cat", season(2025, 2, 1, 0, 300, 320)),
			},
			opts: stats.LeaderboardOptions{Metric: "points_left_on_table"},
			want: []string{"1 Bob 0.000", "2 Cat 6.667", "3 Ann 10.000"},
		},
		{
			// Ann: 2 games, 220-200 = 20 left -> 20/2 = 10/game.
			// Bob: 2024 4 games 410-400 = 10 left, 2025 6 games 640-600 = 40 left
			//      -> 50 over 10 games = 5/game. (Averaging season rates would give
			//      (10/4 + 40/6)/2 = 4.583: the pooled rate is the right one.)
			// Bob ranks 1st although Ann's total (20) is lower than his (50).
			// Cal played no games: left out, never NaN.
			name: "points_left_on_table ranks per game, not by total",
			managers: []stats.ManagerHistory{
				mgr("Ann", season(2025, 1, 1, 0, 200, 220)),
				mgr("Bob", season(2024, 2, 2, 0, 400, 410), season(2025, 3, 3, 0, 600, 640)),
				mgr("Cal", season(2025, 0, 0, 0, 0, 0)),
			},
			opts: stats.LeaderboardOptions{Metric: "points_left_on_table"},
			want: []string{"1 Bob 5.000", "2 Ann 10.000"},
			check: func(t *testing.T, rows []stats.LeaderboardRow) {
				bob, ann := rows[0], rows[1]
				if bob.TotalPointsLeft != 50 || bob.Games != 10 || bob.SeasonsCounted != 2 {
					t.Errorf("Bob total/games/seasons = %v/%d/%d, want 50/10/2",
						bob.TotalPointsLeft, bob.Games, bob.SeasonsCounted)
				}
				if ann.TotalPointsLeft != 20 || ann.Games != 2 {
					t.Errorf("Ann total/games = %v/%d, want 20/2", ann.TotalPointsLeft, ann.Games)
				}
			},
		},
		{
			// 4 teams in 2025: ceil(4/2) = 2, so 3rd and 4th are bottom half.
			// 2026 has no final standings: skipped. Fay only played 2026: left out.
			name: "bottom_half_finishes in a 4-team season",
			managers: []stats.ManagerHistory{
				mgr("Ann", ranked(season(2025, 0, 0, 0, 0, 0), 0, 1), season(2026, 0, 0, 0, 0, 0)),
				mgr("Bob", ranked(season(2025, 0, 0, 0, 0, 0), 0, 2), season(2026, 0, 0, 0, 0, 0)),
				mgr("Cat", ranked(season(2025, 0, 0, 0, 0, 0), 0, 3), season(2026, 0, 0, 0, 0, 0)),
				mgr("Dan", ranked(season(2025, 0, 0, 0, 0, 0), 0, 4), season(2026, 0, 0, 0, 0, 0)),
				mgr("Fay", season(2026, 0, 0, 0, 0, 0)),
			},
			opts: stats.LeaderboardOptions{Metric: "bottom_half_finishes"},
			want: []string{"1 Ann 0.000", "1 Bob 0.000", "3 Cat 1.000", "3 Dan 1.000"},
			check: func(t *testing.T, rows []stats.LeaderboardRow) {
				for _, r := range rows {
					if r.SeasonsCounted != 1 {
						t.Errorf("%s seasons_counted = %d, want 1", r.Name, r.SeasonsCounted)
					}
				}
			},
		},
		{
			// 5 teams: ceil(5/2) = 3, so 3rd is the middle and only 4th and 5th are bottom half.
			name: "bottom_half_finishes in a 5-team season",
			managers: []stats.ManagerHistory{
				mgr("Ann", ranked(season(2025, 0, 0, 0, 0, 0), 0, 1)),
				mgr("Bob", ranked(season(2025, 0, 0, 0, 0, 0), 0, 2)),
				mgr("Cat", ranked(season(2025, 0, 0, 0, 0, 0), 0, 3)),
				mgr("Dan", ranked(season(2025, 0, 0, 0, 0, 0), 0, 4)),
				mgr("Eve", ranked(season(2025, 0, 0, 0, 0, 0), 0, 5)),
			},
			opts: stats.LeaderboardOptions{Metric: "bottom_half_finishes"},
			want: []string{"1 Ann 0.000", "1 Bob 0.000", "1 Cat 0.000", "4 Dan 1.000", "4 Eve 1.000"},
		},
		{
			// CloseMargin 5. Ann: W by 4.9 (close), L by exactly 5 (not close), T 90-90 (close),
			// PENDING 0-0 and BYE ignored, winners_bracket W by 1 ignored -> 1-0-1, (1 + 0.5)/2 = 0.75.
			// Bob only won by 10: no close games, left out. Cat: L by 2 -> 0-1, 0.
			name: "close_game_win_pct",
			managers: []stats.ManagerHistory{
				withGames(mgr("Ann", season(2025, 0, 0, 0, 0, 0)),
					g(2025, 1, "W", 104.9, 100), g(2025, 2, "L", 95, 100), g(2025, 3, "T", 90, 90),
					g(2025, 4, "PENDING", 0, 0), g(2025, 5, "BYE", 0, 0),
					withType(g(2025, 6, "W", 101, 100), "winners_bracket")),
				withGames(mgr("Bob", season(2025, 0, 0, 0, 0, 0)), g(2025, 1, "W", 110, 100)),
				withGames(mgr("Cat", season(2025, 0, 0, 0, 0, 0)), g(2025, 1, "L", 98, 100)),
			},
			opts: stats.LeaderboardOptions{Metric: "close_game_win_pct", CloseMargin: 5},
			want: []string{"1 Ann 0.750", "2 Cat 0.000"},
			check: func(t *testing.T, rows []stats.LeaderboardRow) {
				r := rows[0]
				if r.Wins != 1 || r.Losses != 0 || r.Ties != 1 || r.Games != 2 {
					t.Errorf("Ann close record = %d-%d-%d in %d, want 1-0-1 in 2", r.Wins, r.Losses, r.Ties, r.Games)
				}
			},
		},
		{
			// Cat's close 2024 win is outside the range, so only the 2025 loss counts.
			name: "close_game_win_pct respects the season range",
			managers: []stats.ManagerHistory{
				withGames(mgr("Cat", season(2024, 0, 0, 0, 0, 0), season(2025, 0, 0, 0, 0, 0)),
					g(2024, 1, "W", 101, 100), g(2025, 1, "L", 98, 100)),
			},
			opts: stats.LeaderboardOptions{Metric: "close_game_win_pct", CloseMargin: 5, SeasonFrom: 2025},
			want: []string{"1 Cat 0.000"},
		},
		{
			// 64.02 - 59.02 is 4.999999999999993 in float64, but the margin is 5.00: not close.
			// Dan's only close game is the L by 2 -> 0-1, 0.
			name: "close_game_win_pct: a two-decimal margin equal to close_margin is not close",
			managers: []stats.ManagerHistory{
				withGames(mgr("Dan", season(2025, 0, 0, 0, 0, 0)),
					g(2025, 1, "W", 64.02, 59.02), g(2025, 2, "L", 98, 100)),
			},
			opts: stats.LeaderboardOptions{Metric: "close_game_win_pct", CloseMargin: 5},
			want: []string{"1 Dan 0.000"},
			check: func(t *testing.T, rows []stats.LeaderboardRow) {
				if r := rows[0]; r.Wins != 0 || r.Losses != 1 || r.Games != 1 {
					t.Errorf("Dan close record = %d-%d in %d, want 0-1 in 1", r.Wins, r.Losses, r.Games)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rows, err := stats.Leaderboard(tt.managers, tt.opts)
			if err != nil {
				t.Fatalf("Leaderboard: %v", err)
			}
			if got := rowKeys(rows); !slices.Equal(got, tt.want) {
				t.Fatalf("rows = %v, want %v", got, tt.want)
			}
			if tt.check != nil {
				tt.check(t, rows)
			}
		})
	}
}

func TestLeaderboardUnknownMetric(t *testing.T) {
	_, err := stats.Leaderboard([]stats.ManagerHistory{mgr("Ann", season(2025, 1, 0, 0, 100, 100))},
		stats.LeaderboardOptions{Metric: "luckiness"})
	if err == nil || !strings.Contains(err.Error(), "luckiness") {
		t.Errorf("err = %v, want an error naming %q", err, "luckiness")
	}
}
