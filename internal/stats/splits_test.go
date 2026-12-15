package stats_test

import (
	"math"
	"testing"

	"ffmcp/internal/stats"
)

// g builds a regular-season game. pf/pa are points for and against.
func g(season, week int, result string, pf, pa float64) stats.Game {
	return stats.Game{Season: season, Week: week, GameType: "regular", OpponentID: "mgr_opp", Result: result, PF: pf, PA: pa}
}

func withType(gm stats.Game, gameType string) stats.Game {
	gm.GameType = gameType
	return gm
}

func withOpp(gm stats.Game, opp string) stats.Game {
	gm.OpponentID = opp
	return gm
}

const eps = 1e-9

func near(a, b float64) bool { return math.Abs(a-b) < eps }

func TestSplits(t *testing.T) {
	tests := []struct {
		name                string
		games               []stats.Game
		filter              stats.SplitFilter
		wantW, wantL, wantT int
		wantGames           int
		wantPct             float64
		wantPF, wantPA      float64
		wantWeeks           []int // weeks of Matched, in order
	}{
		{
			name:  "zero games: no NaN",
			games: nil,
		},
		{
			// W, L, T: win% = (1 + 0.5) / 3 = 0.5. PF (100+80+90)/3 = 90, PA (90+95+90)/3 = 91.666…
			name:  "ties count half a win",
			games: []stats.Game{g(2025, 1, "W", 100, 90), g(2025, 2, "L", 80, 95), g(2025, 3, "T", 90, 90)},
			wantW: 1, wantL: 1, wantT: 1, wantGames: 3,
			wantPct: 1.5 / 3, wantPF: 270.0 / 3, wantPA: 275.0 / 3,
			wantWeeks: []int{1, 2, 3},
		},
		{
			// Only the W counts: avg PF 100, not (100+0+0)/3.
			name:  "BYE and PENDING never counted",
			games: []stats.Game{g(2025, 1, "W", 100, 90), g(2025, 2, "BYE", 110, 0), g(2025, 3, "PENDING", 0, 0)},
			wantW: 1, wantGames: 1, wantPct: 1, wantPF: 100, wantPA: 90,
			wantWeeks: []int{1},
		},
		{
			name:  "empty scope defaults to regular",
			games: scopeGames(),
			wantW: 1, wantGames: 1, wantPct: 1, wantPF: 100, wantPA: 90,
			wantWeeks: []int{1},
		},
		{
			name:   "scope regular excludes every bracket",
			games:  scopeGames(),
			filter: stats.SplitFilter{Scope: "regular"},
			wantW:  1, wantGames: 1, wantPct: 1, wantPF: 100, wantPA: 90,
			wantWeeks: []int{1},
		},
		{
			// playoffs = winners_bracket only (matches analytics.gameScopeSQLCondition).
			name:   "scope playoffs is winners bracket only",
			games:  scopeGames(),
			filter: stats.SplitFilter{Scope: "playoffs"},
			wantL:  1, wantGames: 1, wantPct: 0, wantPF: 120, wantPA: 125,
			wantWeeks: []int{2},
		},
		{
			// W, L, W, T: (2 + 0.5) / 4. PF (100+120+110+80)/4 = 102.5, PA (90+125+100+80)/4 = 98.75.
			name:   "scope all includes losers bracket and consolation",
			games:  scopeGames(),
			filter: stats.SplitFilter{Scope: "all"},
			wantW:  2, wantL: 1, wantT: 1, wantGames: 4,
			wantPct: 2.5 / 4, wantPF: 102.5, wantPA: 98.75,
			wantWeeks: []int{1, 2, 3, 4},
		},
		{
			// 2025: W1 L, W2 W (after L), W3 L (after W). 2026: W1 W is NOT after 2025 W3's loss.
			name: "after a loss stays within the season",
			games: []stats.Game{
				g(2025, 1, "L", 90, 100), g(2025, 2, "W", 110, 100), g(2025, 3, "L", 95, 105),
				g(2026, 1, "W", 120, 100),
			},
			filter: stats.SplitFilter{AfterResult: "L"},
			wantW:  1, wantGames: 1, wantPct: 1, wantPF: 110, wantPA: 100,
			wantWeeks: []int{2},
		},
		{
			// W1 L, W2 BYE (not a game), W3 W: the game before W3 is W1, a loss.
			name: "after a loss skips a bye week",
			games: []stats.Game{
				g(2025, 1, "L", 90, 100), g(2025, 2, "BYE", 0, 0), g(2025, 3, "W", 110, 100),
			},
			filter: stats.SplitFilter{AfterResult: "L"},
			wantW:  1, wantGames: 1, wantPct: 1, wantPF: 110, wantPA: 100,
			wantWeeks: []int{3},
		},
		{
			// W1 W (first game: no previous), W2 W (after W), W3 PENDING (after W, but not played).
			name: "after a win: first game of season has no previous, PENDING excluded",
			games: []stats.Game{
				g(2025, 1, "W", 100, 90), g(2025, 2, "W", 105, 95), g(2025, 3, "PENDING", 0, 0),
			},
			filter: stats.SplitFilter{AfterResult: "W"},
			wantW:  1, wantGames: 1, wantPct: 1, wantPF: 105, wantPA: 95,
			wantWeeks: []int{2},
		},
		{
			// W14 regular L, W15 winners_bracket W: the game before W15 is the W14 loss,
			// even though W14 is outside scope playoffs. Only W15 matches: 1-0, PF 120, PA 110.
			name: "after a loss looks back past the scope",
			games: []stats.Game{
				g(2025, 14, "L", 90, 100), withType(g(2025, 15, "W", 120, 110), "winners_bracket"),
			},
			filter: stats.SplitFilter{Scope: "playoffs", AfterResult: "L"},
			wantW:  1, wantGames: 1, wantPct: 1, wantPF: 120, wantPA: 110,
			wantWeeks: []int{15},
		},
		{
			// Margins: 0 (tie, close), 4.99 (close), 5.0 (not close: strict <), 10 (not close).
			name: "close games: strict less-than, ties count",
			games: []stats.Game{
				g(2025, 1, "T", 90, 90), g(2025, 2, "L", 95, 99.99), g(2025, 3, "W", 105, 100), g(2025, 4, "W", 110, 100),
			},
			filter: stats.SplitFilter{MaxMargin: 5},
			wantL:  1, wantT: 1, wantGames: 2,
			wantPct: 0.5 / 2, wantPF: (90 + 95) / 2.0, wantPA: (90 + 99.99) / 2,
			wantWeeks: []int{1, 2},
		},
		{
			// 64.02 - 59.02 is 4.999999999999993 in float64, but the margin is 5.00: not close.
			// Only W2 (L by 4.99) is close: 0-1, PF 95, PA 99.99.
			name: "close games: a two-decimal margin equal to max_margin is not close",
			games: []stats.Game{
				g(2025, 1, "W", 64.02, 59.02), g(2025, 2, "L", 95, 99.99),
			},
			filter: stats.SplitFilter{MaxMargin: 5},
			wantL:  1, wantGames: 1,
			wantPct: 0, wantPF: 95, wantPA: 99.99,
			wantWeeks: []int{2},
		},
		{
			name: "season range is inclusive, 0 is unbounded",
			games: []stats.Game{
				g(2024, 1, "W", 100, 90), g(2025, 1, "L", 90, 100), g(2026, 1, "W", 110, 100), g(2027, 1, "L", 80, 100),
			},
			filter: stats.SplitFilter{SeasonFrom: 2025, SeasonTo: 2026},
			wantW:  1, wantL: 1, wantGames: 2,
			wantPct: 0.5, wantPF: 100, wantPA: 100,
			wantWeeks: []int{1, 1},
		},
		{
			name: "season_from only",
			games: []stats.Game{
				g(2024, 1, "W", 100, 90), g(2025, 1, "L", 90, 100),
			},
			filter: stats.SplitFilter{SeasonFrom: 2025},
			wantL:  1, wantGames: 1, wantPF: 90, wantPA: 100,
			wantWeeks: []int{1},
		},
		{
			name: "week filter",
			games: []stats.Game{
				g(2025, 1, "W", 100, 90), g(2025, 2, "L", 90, 100), g(2026, 2, "L", 80, 100),
			},
			filter: stats.SplitFilter{Week: 2},
			wantL:  2, wantGames: 2, wantPF: 85, wantPA: 100,
			wantWeeks: []int{2, 2},
		},
		{
			name: "opponent filter",
			games: []stats.Game{
				withOpp(g(2025, 1, "W", 100, 90), "mgr_a"), withOpp(g(2025, 2, "L", 90, 100), "mgr_b"),
			},
			filter: stats.SplitFilter{OpponentID: "mgr_b"},
			wantL:  1, wantGames: 1, wantPF: 90, wantPA: 100,
			wantWeeks: []int{2},
		},
		{
			// One manager, two rosters (co-owned) playing in the same week: both games count.
			name: "co-owned teams: same week, both games count",
			games: []stats.Game{
				withOpp(g(2025, 1, "W", 100, 90), "mgr_a"), withOpp(g(2025, 1, "L", 80, 100), "mgr_b"),
			},
			wantW: 1, wantL: 1, wantGames: 2,
			wantPct: 0.5, wantPF: 90, wantPA: 95,
			wantWeeks: []int{1, 1},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stats.Splits(tt.games, tt.filter)
			if got.Wins != tt.wantW || got.Losses != tt.wantL || got.Ties != tt.wantT || got.Games != tt.wantGames {
				t.Errorf("record = %d-%d-%d in %d games, want %d-%d-%d in %d",
					got.Wins, got.Losses, got.Ties, got.Games, tt.wantW, tt.wantL, tt.wantT, tt.wantGames)
			}
			if !near(got.WinPct, tt.wantPct) {
				t.Errorf("WinPct = %v, want %v", got.WinPct, tt.wantPct)
			}
			if !near(got.AvgPF, tt.wantPF) || !near(got.AvgPA, tt.wantPA) {
				t.Errorf("avg PF/PA = %v/%v, want %v/%v", got.AvgPF, got.AvgPA, tt.wantPF, tt.wantPA)
			}
			var weeks []int
			for _, m := range got.Matched {
				weeks = append(weeks, m.Week)
			}
			if len(weeks) != len(tt.wantWeeks) {
				t.Fatalf("matched weeks = %v, want %v", weeks, tt.wantWeeks)
			}
			for i := range weeks {
				if weeks[i] != tt.wantWeeks[i] {
					t.Fatalf("matched weeks = %v, want %v", weeks, tt.wantWeeks)
				}
			}
		})
	}
}

// scopeGames is one 2025 game of each game type:
// W1 regular W 100-90, W2 winners L 120-125, W3 losers W 110-100, W4 consolation T 80-80.
func scopeGames() []stats.Game {
	return []stats.Game{
		g(2025, 1, "W", 100, 90),
		withType(g(2025, 2, "L", 120, 125), "winners_bracket"),
		withType(g(2025, 3, "W", 110, 100), "losers_bracket"),
		withType(g(2025, 4, "T", 80, 80), "consolation"),
	}
}

func TestCap(t *testing.T) {
	games := func(n int) []stats.Game {
		out := make([]stats.Game, n)
		for i := range out {
			out[i] = g(2025, i+1, "W", 100, 90)
		}
		return out
	}
	tests := []struct {
		name          string
		in            int
		wantLen       int
		wantTruncated bool
	}{
		{"zero", 0, 0, false},
		{"exactly the cap", 25, 25, false},
		{"one over the cap", 26, 25, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, truncated := stats.Cap(games(tt.in), 25)
			if len(got) != tt.wantLen || truncated != tt.wantTruncated {
				t.Errorf("Cap(%d games, 25) = %d games, truncated %v; want %d, %v",
					tt.in, len(got), truncated, tt.wantLen, tt.wantTruncated)
			}
			if tt.wantLen > 0 && got[0].Week != 1 {
				t.Errorf("Cap kept week %d first, want the first game (week 1)", got[0].Week)
			}
		})
	}
}
