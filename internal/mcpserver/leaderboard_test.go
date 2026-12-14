package mcpserver_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// leaderboardResult mirrors get_leaderboard's structured output as a client sees it.
type leaderboardResult struct {
	Metric       string `json:"metric"`
	Order        string `json:"order"`
	ValueMeaning string `json:"value_meaning"`
	Filters      struct {
		SeasonFrom  *int     `json:"season_from"`
		SeasonTo    *int     `json:"season_to"`
		Limit       int      `json:"limit"`
		CloseMargin *float64 `json:"close_margin"`
	} `json:"filters"`
	Rows []struct {
		Rank            int      `json:"rank"`
		ManagerID       string   `json:"manager_id"`
		Manager         string   `json:"manager"`
		Value           float64  `json:"value"`
		Wins            int      `json:"wins"`
		Losses          int      `json:"losses"`
		Ties            int      `json:"ties"`
		Games           int      `json:"games"`
		Season          int      `json:"season"`
		SeasonsCounted  int      `json:"seasons_counted"`
		TotalPointsLeft *float64 `json:"total_points_left"`
	} `json:"rows"`
	TotalManagers int    `json:"total_managers"`
	Truncated     bool   `json:"truncated"`
	Note          string `json:"note"`
}

func callLeaderboard(t *testing.T, cs *mcp.ClientSession, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	defer cancel()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_leaderboard", Arguments: args})
	if err != nil {
		t.Fatalf("CallTool(get_leaderboard, %v): %v", args, err)
	}
	return res
}

func decodeLeaderboard(t *testing.T, res *mcp.CallToolResult) leaderboardResult {
	t.Helper()
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	var out leaderboardResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode structured content %s: %v", raw, err)
	}
	return out
}

// leaderboardKeys renders rows as "rank manager value", e.g. "1 Michael 112.67".
func leaderboardKeys(r leaderboardResult) []string {
	keys := make([]string, 0, len(r.Rows))
	for _, row := range r.Rows {
		keys = append(keys, fmt.Sprintf("%d %s %g", row.Rank, row.Manager, row.Value))
	}
	return keys
}

// leaderboardRecords renders rows as "manager W-L-T/games".
func leaderboardRecords(r leaderboardResult) []string {
	recs := make([]string, 0, len(r.Rows))
	for _, row := range r.Rows {
		recs = append(recs, fmt.Sprintf("%s %d-%d-%d/%d", row.Manager, row.Wins, row.Losses, row.Ties, row.Games))
	}
	return recs
}

// Expected values: fixture.sql season_teams (lines 74-81), team_weeks (lines 134-172) and
// the EXPECTED block. Regular season, completed games only. Points are 2 dp, win % 3 dp.
// Equal values share a rank and are listed by name.
func TestGetLeaderboard(t *testing.T) {
	cs := connectFixture(t)

	tests := []struct {
		name        string
		args        map[string]any
		wantOrder   string
		wantRows    []string  // leaderboardKeys
		wantRecords []string  // leaderboardRecords; nil skips the check
		wantSeasons []int     // rows' season; nil skips the check
		wantCounted []int     // rows' seasons_counted; nil skips the check
		wantLeft    []float64 // rows' total_points_left; nil means every row must omit it
		wantMeaning string    // substring of value_meaning; "" skips the check
		wantTotal   int
		wantTrunc   bool
		wantNote    bool // a note must be present
	}{
		{
			// EXPECTED "Points per game": career PF / 6 games.
			// Michael 676/6 = 112.67, Dave 633/6 = 105.50, Chris 609.5/6 = 101.58, Daniel 566/6 = 94.33.
			// 6 games each: the 2026 W4 PENDING row is not a 7th (676/7 would be 96.57).
			name:        "ppg",
			args:        map[string]any{"metric": "ppg"},
			wantOrder:   "desc",
			wantRows:    []string{"1 Michael 112.67", "2 Dave 105.5", "3 Chris 101.58", "4 Daniel 94.33"},
			wantRecords: []string{"Michael 3-2-1/6", "Dave 4-2-0/6", "Chris 1-4-1/6", "Daniel 3-3-0/6"},
			wantTotal:   4,
		},
		{
			// EXPECTED: highest PF in a season after the scoring switch (2026+) is Michael, 366.0.
			// 2026 PF: Michael 366.0, Chris 328.5, Dave 317.0, Daniel 283.0.
			name:        "best_season_pf from 2026",
			args:        map[string]any{"metric": "best_season_pf", "season_from": 2026},
			wantOrder:   "desc",
			wantRows:    []string{"1 Michael 366", "2 Chris 328.5", "3 Dave 317", "4 Daniel 283"},
			wantSeasons: []int{2026, 2026, 2026, 2026},
			wantTotal:   4,
		},
		{
			// EXPECTED: highest PF before the switch (2025) is Dave, 316.0.
			// 2025 PF: Dave 316, Michael 310, Daniel 283, Chris 281.
			name:        "best_season_pf to 2025",
			args:        map[string]any{"metric": "best_season_pf", "season_to": 2025},
			wantOrder:   "desc",
			wantRows:    []string{"1 Dave 316", "2 Michael 310", "3 Daniel 283", "4 Chris 281"},
			wantSeasons: []int{2025, 2025, 2025, 2025},
			wantTotal:   4,
		},
		{
			// EXPECTED "Records", career: Dave 4-2 .667, Michael 3-2-1 (3+0.5)/6 = .583,
			// Daniel 3-3 .500, Chris 1-4-1 (1+0.5)/6 = .250.
			name:        "win_pct",
			args:        map[string]any{"metric": "win_pct"},
			wantOrder:   "desc",
			wantRows:    []string{"1 Dave 0.667", "2 Michael 0.583", "3 Daniel 0.5", "4 Chris 0.25"},
			wantRecords: []string{"Dave 4-2-0/6", "Michael 3-2-1/6", "Daniel 3-3-0/6", "Chris 1-4-1/6"},
			wantTotal:   4,
		},
		{
			// EXPECTED "Luck". Luck = PF rank - regular_season_rank, summed over seasons.
			// 2025 PF rank: Dave 1 (316), Michael 2 (310), Daniel 3 (283), Chris 4 (281).
			//      finish:  Dave 1, Daniel 2, Michael 3, Chris 4.
			//      luck:    Dave 0, Michael -1, Daniel +1, Chris 0.
			// 2026 PF rank: Michael 1 (366), Chris 2 (328.5), Dave 3 (317), Daniel 4 (283).
			//      finish:  Michael 1, Dave 2, Chris 3, Daniel 4.
			//      luck:    Michael 0, Chris -1, Dave +1, Daniel 0.
			// Total: Daniel +1, Dave +1, Chris -1, Michael -1.
			name:        "luck",
			args:        map[string]any{"metric": "luck"},
			wantOrder:   "desc",
			wantRows:    []string{"1 Daniel 1", "1 Dave 1", "3 Chris -1", "3 Michael -1"},
			wantCounted: []int{2, 2, 2, 2},
			wantTotal:   4,
		},
		{
			// 2025 only (see the luck case): Daniel +1, Chris 0, Dave 0, Michael -1.
			name:      "luck to 2025",
			args:      map[string]any{"metric": "luck", "season_to": 2025},
			wantOrder: "desc",
			wantRows:  []string{"1 Daniel 1", "2 Chris 0", "2 Dave 0", "4 Michael -1"},
			wantTotal: 4,
		},
		{
			// EXPECTED "Points left on the table": optimal - points, per completed game.
			// fixture.sql team_weeks: Michael 0, Dave 5, Daniel 10, Chris 20 every completed
			// regular week, 6 games each (2026 W4 PENDING and 2025 W4 playoffs excluded).
			// Totals: Michael 0x6 = 0, Dave 5x6 = 30, Daniel 10x6 = 60, Chris 20x6 = 120.
			// Fewest per game is best. Bench points are 240 for everyone (40 x 6) and must
			// not change the order.
			name:        "points_left_on_table",
			args:        map[string]any{"metric": "points_left_on_table"},
			wantOrder:   "asc",
			wantRows:    []string{"1 Michael 0", "2 Dave 5", "3 Daniel 10", "4 Chris 20"},
			wantRecords: []string{"Michael 3-2-1/6", "Dave 4-2-0/6", "Daniel 3-3-0/6", "Chris 1-4-1/6"},
			wantLeft:    []float64{0, 30, 60, 120},
			wantMeaning: "per completed game",
			wantTotal:   4,
		},
		{
			// EXPECTED "Never finished in the bottom half": 2025 final standings Dave 1, Daniel 2,
			// Michael 3, Chris 4; 4 teams so 3rd and 4th are bottom half. 2026 has no
			// final_standing and is ignored, so each manager has 1 season judged.
			name:        "bottom_half_finishes",
			args:        map[string]any{"metric": "bottom_half_finishes"},
			wantOrder:   "asc",
			wantRows:    []string{"1 Daniel 0", "1 Dave 0", "3 Chris 1", "3 Michael 1"},
			wantCounted: []int{1, 1, 1, 1},
			wantTotal:   4,
		},
		{
			// EXPECTED "Close games" (|margin| < 5.0, the 2025 W3 tie counts):
			// Dave 3-1 .750, Daniel 3-1 .750, Michael 0-1-1 .250, Chris 0-3-1 (0.5/4) .125.
			name:        "close_game_win_pct",
			args:        map[string]any{"metric": "close_game_win_pct"},
			wantOrder:   "desc",
			wantRows:    []string{"1 Daniel 0.75", "1 Dave 0.75", "3 Michael 0.25", "4 Chris 0.125"},
			wantRecords: []string{"Daniel 3-1-0/4", "Dave 3-1-0/4", "Michael 0-1-1/2", "Chris 0-3-1/4"},
			wantTotal:   4,
		},
		{
			// Margins below 1.5: only the 2025 W3 tie (Michael-Chris, 0) and 2026 W3 Dave 97-96
			// Daniel (1.0). 2026 W2 Dave 120-118.5 Chris is exactly 1.5: not close.
			// Dave 1-0 = 1, Chris 0-0-1 = .5, Michael 0-0-1 = .5, Daniel 0-1 = 0.
			name:        "close_game_win_pct with close_margin 1.5",
			args:        map[string]any{"metric": "close_game_win_pct", "close_margin": 1.5},
			wantOrder:   "desc",
			wantRows:    []string{"1 Dave 1", "2 Chris 0.5", "2 Michael 0.5", "4 Daniel 0"},
			wantRecords: []string{"Dave 1-0-0/1", "Chris 0-0-1/1", "Michael 0-0-1/1", "Daniel 0-1-0/1"},
			wantTotal:   4,
		},
		{
			// Same order as the ppg case, cut to 2.
			name:      "limit truncates",
			args:      map[string]any{"metric": "ppg", "limit": 2},
			wantOrder: "desc",
			wantRows:  []string{"1 Michael 112.67", "2 Dave 105.5"},
			wantTotal: 4,
			wantTrunc: true,
			wantNote:  true,
		},
		{
			// No season 2030 exists: an empty leaderboard is a normal result, not an error.
			name:      "no seasons in range",
			args:      map[string]any{"metric": "ppg", "season_from": 2030},
			wantOrder: "desc",
			wantRows:  []string{},
			wantTotal: 0,
			wantNote:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := callLeaderboard(t, cs, tt.args)
			if res.IsError {
				t.Fatalf("IsError = true, want false; text: %s", resultText(res))
			}
			got := decodeLeaderboard(t, res)
			if got.Metric != tt.args["metric"] || got.Order != tt.wantOrder {
				t.Errorf("metric/order = %q/%q, want %q/%q", got.Metric, got.Order, tt.args["metric"], tt.wantOrder)
			}
			if keys := leaderboardKeys(got); !slices.Equal(keys, tt.wantRows) {
				t.Errorf("rows = %v, want %v", keys, tt.wantRows)
			}
			if tt.wantRecords != nil {
				if recs := leaderboardRecords(got); !slices.Equal(recs, tt.wantRecords) {
					t.Errorf("records = %v, want %v", recs, tt.wantRecords)
				}
			}
			if tt.wantSeasons != nil {
				seasons := make([]int, 0, len(got.Rows))
				for _, r := range got.Rows {
					seasons = append(seasons, r.Season)
				}
				if !slices.Equal(seasons, tt.wantSeasons) {
					t.Errorf("seasons = %v, want %v", seasons, tt.wantSeasons)
				}
			}
			if tt.wantCounted != nil {
				counted := make([]int, 0, len(got.Rows))
				for _, r := range got.Rows {
					counted = append(counted, r.SeasonsCounted)
				}
				if !slices.Equal(counted, tt.wantCounted) {
					t.Errorf("seasons_counted = %v, want %v", counted, tt.wantCounted)
				}
			}
			if tt.wantLeft != nil {
				left := make([]float64, 0, len(got.Rows))
				for _, r := range got.Rows {
					if r.TotalPointsLeft == nil {
						t.Errorf("%s: total_points_left is missing", r.Manager)
						continue
					}
					left = append(left, *r.TotalPointsLeft)
				}
				if !slices.Equal(left, tt.wantLeft) {
					t.Errorf("total_points_left = %v, want %v", left, tt.wantLeft)
				}
			} else {
				for _, r := range got.Rows {
					if r.TotalPointsLeft != nil {
						t.Errorf("%s: total_points_left = %v, want it omitted for %s",
							r.Manager, *r.TotalPointsLeft, got.Metric)
					}
				}
			}
			if tt.wantMeaning != "" && !strings.Contains(got.ValueMeaning, tt.wantMeaning) {
				t.Errorf("value_meaning = %q, want it to mention %q", got.ValueMeaning, tt.wantMeaning)
			}
			if got.TotalManagers != tt.wantTotal || got.Truncated != tt.wantTrunc {
				t.Errorf("total_managers = %d, truncated = %v; want %d, %v",
					got.TotalManagers, got.Truncated, tt.wantTotal, tt.wantTrunc)
			}
			if tt.wantNote && got.Note == "" {
				t.Error("note is empty, want an explanation")
			}
		})
	}
}

// Defaults are echoed in filters: limit 10, close_margin 5 for the close-game metric.
func TestGetLeaderboardDefaults(t *testing.T) {
	cs := connectFixture(t)

	got := decodeLeaderboard(t, callLeaderboard(t, cs, map[string]any{"metric": "close_game_win_pct"}))
	if got.Filters.Limit != 10 {
		t.Errorf("filters.limit = %d, want 10", got.Filters.Limit)
	}
	if got.Filters.CloseMargin == nil || *got.Filters.CloseMargin != 5 {
		t.Errorf("filters.close_margin = %v, want 5", got.Filters.CloseMargin)
	}
}

// Bad input is a tool result with IsError and a message naming what to fix.
func TestGetLeaderboardInvalidInput(t *testing.T) {
	cs := connectFixture(t)

	allMetrics := []string{"ppg", "best_season_pf", "win_pct", "luck",
		"points_left_on_table", "bottom_half_finishes", "close_game_win_pct"}

	tests := []struct {
		name     string
		args     map[string]any
		wantText []string // each must appear in the error text
	}{
		{"unknown metric", map[string]any{"metric": "luckiness"}, append([]string{"luckiness"}, allMetrics...)},
		{"missing metric", map[string]any{}, []string{"metric"}},
		{"blank metric", map[string]any{"metric": "  "}, append([]string{"metric"}, allMetrics...)},
		{"limit 0", map[string]any{"metric": "ppg", "limit": 0}, []string{"limit"}},
		{"limit 101", map[string]any{"metric": "ppg", "limit": 101}, []string{"limit", "100"}},
		{"close_margin 0", map[string]any{"metric": "close_game_win_pct", "close_margin": 0}, []string{"close_margin"}},
		{"negative close_margin", map[string]any{"metric": "close_game_win_pct", "close_margin": -1}, []string{"close_margin"}},
		{"season_from after season_to", map[string]any{"metric": "ppg", "season_from": 2026, "season_to": 2025}, []string{"season_from"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := callLeaderboard(t, cs, tt.args)
			if !res.IsError {
				t.Fatalf("IsError = false, want true")
			}
			text := resultText(res)
			for _, want := range tt.wantText {
				if !strings.Contains(text, want) {
					t.Errorf("error text %q does not mention %q", text, want)
				}
			}
		})
	}
}

// Definition of done: the tool is registered and its description has an example question.
func TestGetLeaderboardListed(t *testing.T) {
	cs := connectFixture(t)

	res, err := cs.ListTools(t.Context(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	i := slices.IndexFunc(res.Tools, func(tool *mcp.Tool) bool { return tool.Name == "get_leaderboard" })
	if i < 0 {
		t.Fatal("get_leaderboard is not registered")
	}
	desc := res.Tools[i].Description
	if !strings.Contains(desc, "Example:") {
		t.Errorf("description %q has no \"Example:\"", desc)
	}
	// The points_left_on_table clause must say the value is a per-game rate.
	_, clause, found := strings.Cut(desc, "points_left_on_table (")
	clause, _, _ = strings.Cut(clause, ")")
	if !found || !strings.Contains(clause, "per completed game") {
		t.Errorf("points_left_on_table clause %q does not say \"per completed game\"", clause)
	}
}
