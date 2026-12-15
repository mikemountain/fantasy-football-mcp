package mcpserver_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// splitsResult mirrors query_game_splits' structured output as a client sees it.
type splitsResult struct {
	ManagerID    string  `json:"manager_id"`
	Manager      string  `json:"manager"`
	Wins         int     `json:"wins"`
	Losses       int     `json:"losses"`
	Ties         int     `json:"ties"`
	Games        int     `json:"games"`
	WinPct       float64 `json:"win_pct"`
	AvgPF        float64 `json:"avg_pf"`
	AvgPA        float64 `json:"avg_pa"`
	TotalMatches int     `json:"total_matches"`
	Truncated    bool    `json:"truncated"`
	GamesList    []struct {
		Season   int     `json:"season"`
		Week     int     `json:"week"`
		GameType string  `json:"game_type"`
		Opponent string  `json:"opponent"`
		Result   string  `json:"result"`
		PF       float64 `json:"pf"`
		PA       float64 `json:"pa"`
	} `json:"games_list"`
}

func callSplits(t *testing.T, cs *mcp.ClientSession, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	defer cancel()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "query_game_splits", Arguments: args})
	if err != nil {
		t.Fatalf("CallTool(query_game_splits, %v): %v", args, err)
	}
	return res
}

func decodeSplits(t *testing.T, res *mcp.CallToolResult) splitsResult {
	t.Helper()
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	var out splitsResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode structured content %s: %v", raw, err)
	}
	return out
}

// gameKeys renders the matched games as "season/week/result" for readable comparisons.
func gameKeys(r splitsResult) []string {
	keys := make([]string, 0, len(r.GamesList))
	for _, g := range r.GamesList {
		keys = append(keys, fmt.Sprintf("%d/%d/%s", g.Season, g.Week, g.Result))
	}
	return keys
}

// Expected values: fixture.sql team_weeks (lines 134-172) and the EXPECTED block.
// Regular season unless the case sets scope. PF/PA averages are rounded to 2 dp,
// win % to 3 dp.
func TestQueryGameSplits(t *testing.T) {
	cs := connectFixture(t)

	tests := []struct {
		name                string
		args                map[string]any
		wantID              string
		wantW, wantL, wantT int
		wantGames           int
		wantPct             float64
		wantPF, wantPA      float64
		wantKeys            []string
	}{
		{
			// EXPECTED "After a loss": lost 2025 W1 -> won W2 120-80; lost 2026 W2 -> won W3 141-100.
			// PF (120+141)/2 = 130.50, PA (80+100)/2 = 90.00.
			name:   "Michael after a loss",
			args:   map[string]any{"manager": "Michael", "after_result": "L"},
			wantID: "mgr_michael", wantW: 2, wantGames: 2, wantPct: 1,
			wantPF: 130.5, wantPA: 90,
			wantKeys: []string{"2025/2/W", "2026/3/W"},
		},
		{
			// After a win: 2025 W3 T 90-90 (W2 was a W); 2026 W2 L 95-99 (W1 was a W).
			// 2026 W4 follows W3's win but is PENDING: not counted.
			// win% 0.5/2 = .250, PF (90+95)/2 = 92.50, PA (90+99)/2 = 94.50.
			name:   "Michael after a win, PENDING excluded",
			args:   map[string]any{"manager": "mikey2019", "after_result": "w"},
			wantID: "mgr_michael", wantL: 1, wantT: 1, wantGames: 2, wantPct: 0.25,
			wantPF: 92.5, wantPA: 94.5,
			wantKeys: []string{"2025/3/T", "2026/2/L"},
		},
		{
			// EXPECTED "Week filters": Chris never won week 2. 2025 99-101 L, 2026 118.5-120 L.
			// PF (99+118.5)/2 = 108.75, PA (101+120)/2 = 110.50.
			name:   "Chris in week 2",
			args:   map[string]any{"manager": "Chris", "week": 2},
			wantID: "mgr_chris", wantL: 2, wantGames: 2, wantPct: 0,
			wantPF: 108.75, wantPA: 110.5,
			wantKeys: []string{"2025/2/L", "2026/2/L"},
		},
		{
			// EXPECTED "Week filters": Michael week 1 is 1-1. 2025 100-110 L, 2026 130-100 W.
			// PF (100+130)/2 = 115.00, PA (110+100)/2 = 105.00.
			name:   "Michael in week 1",
			args:   map[string]any{"manager": "Michael", "week": 1},
			wantID: "mgr_michael", wantW: 1, wantL: 1, wantGames: 2, wantPct: 0.5,
			wantPF: 115, wantPA: 105,
			wantKeys: []string{"2025/1/L", "2026/1/W"},
		},
		{
			// EXPECTED "Close games": Michael 0-1-1. Margins 10, 40, 0 (tie), 30, 4, 41:
			// only 2025 W3 (T 90-90) and 2026 W2 (L 95-99) are under 5.
			// win% 0.5/2 = .250, PF (90+95)/2 = 92.50, PA (90+99)/2 = 94.50.
			name:   "Michael close games",
			args:   map[string]any{"manager": "Michael", "max_margin": 5.0},
			wantID: "mgr_michael", wantL: 1, wantT: 1, wantGames: 2, wantPct: 0.25,
			wantPF: 92.5, wantPA: 94.5,
			wantKeys: []string{"2025/3/T", "2026/2/L"},
		},
		{
			// EXPECTED "Records": Michael career 3-2-1, 6 games (2026 W4 PENDING is not a 7th).
			// win% (3 + 0.5)/6 = .583. PF 676/6 = 112.67.
			// PA (110+80+90+100+99+100)/6 = 579/6 = 96.50.
			name:   "Michael with no filters never counts PENDING",
			args:   map[string]any{"manager": "Michael"},
			wantID: "mgr_michael", wantW: 3, wantL: 2, wantT: 1, wantGames: 6, wantPct: 0.583,
			wantPF: 112.67, wantPA: 96.5,
			wantKeys: []string{"2025/1/L", "2025/2/W", "2025/3/T", "2026/1/W", "2026/2/L", "2026/3/W"},
		},
		{
			// Week 4: 2026 is PENDING and 2025 is a losers_bracket game (outside regular scope).
			// An empty split is a normal result, not an error.
			name:   "Michael in week 4 has no games",
			args:   map[string]any{"manager": "Michael", "week": 4},
			wantID: "mgr_michael", wantKeys: []string{},
		},
		{
			// EXPECTED head to head, scope=all: Michael vs Chris 2-0-1.
			// 2025 W3 T 90-90, 2025 W4 losers_bracket W 115-85, 2026 W3 W 141-100.
			// win% (2 + 0.5)/3 = .833. PF (90+115+141)/3 = 115.33, PA (90+85+100)/3 = 91.67.
			name:   "Michael vs Chris including playoffs",
			args:   map[string]any{"manager": "Michael", "opponent": "Chris", "scope": "all"},
			wantID: "mgr_michael", wantW: 2, wantT: 1, wantGames: 3, wantPct: 0.833,
			wantPF: 115.33, wantPA: 91.67,
			wantKeys: []string{"2025/3/T", "2025/4/W", "2026/3/W"},
		},
		{
			// EXPECTED "Records": Michael 2026 is 2-1. PF 366/3 = 122.00, PA 299/3 = 99.67.
			name:   "Michael from 2026",
			args:   map[string]any{"manager": "Michael", "season_from": 2026},
			wantID: "mgr_michael", wantW: 2, wantL: 1, wantGames: 3, wantPct: 0.667,
			wantPF: 122, wantPA: 99.67,
			wantKeys: []string{"2026/1/W", "2026/2/L", "2026/3/W"},
		},
		{
			// Michael in 2025 only: 1-1-1. PF (100+120+90)/3 = 103.33, PA (110+80+90)/3 = 93.33.
			name:   "Michael in 2025 only",
			args:   map[string]any{"manager": "Michael", "season_from": 2025, "season_to": 2025},
			wantID: "mgr_michael", wantW: 1, wantL: 1, wantT: 1, wantGames: 3, wantPct: 0.5,
			wantPF: 103.33, wantPA: 93.33,
			wantKeys: []string{"2025/1/L", "2025/2/W", "2025/3/T"},
		},
		{
			// playoffs = winners bracket only: Dave won the 2025 final 130-125.
			name:   "Dave in the playoffs",
			args:   map[string]any{"manager": "Dave", "scope": "playoffs"},
			wantID: "mgr_dave", wantW: 1, wantGames: 1, wantPct: 1,
			wantPF: 130, wantPA: 125,
			wantKeys: []string{"2025/4/W"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := callSplits(t, cs, tt.args)
			if res.IsError {
				t.Fatalf("IsError = true, want false; text: %s", resultText(res))
			}
			got := decodeSplits(t, res)
			if got.ManagerID != tt.wantID {
				t.Errorf("manager_id = %q, want %q", got.ManagerID, tt.wantID)
			}
			if got.Wins != tt.wantW || got.Losses != tt.wantL || got.Ties != tt.wantT || got.Games != tt.wantGames {
				t.Errorf("record = %d-%d-%d in %d games, want %d-%d-%d in %d",
					got.Wins, got.Losses, got.Ties, got.Games, tt.wantW, tt.wantL, tt.wantT, tt.wantGames)
			}
			if math.Abs(got.WinPct-tt.wantPct) > 1e-6 {
				t.Errorf("win_pct = %v, want %v", got.WinPct, tt.wantPct)
			}
			if math.Abs(got.AvgPF-tt.wantPF) > 1e-6 || math.Abs(got.AvgPA-tt.wantPA) > 1e-6 {
				t.Errorf("avg_pf/avg_pa = %v/%v, want %v/%v", got.AvgPF, got.AvgPA, tt.wantPF, tt.wantPA)
			}
			if keys := gameKeys(got); !slices.Equal(keys, tt.wantKeys) {
				t.Errorf("games_list = %v, want %v", keys, tt.wantKeys)
			}
			if got.TotalMatches != tt.wantGames || got.Truncated {
				t.Errorf("total_matches = %d, truncated = %v; want %d, false", got.TotalMatches, got.Truncated, tt.wantGames)
			}
		})
	}
}

// Bad input is a tool result with IsError and a message naming what to fix.
func TestQueryGameSplitsInvalidInput(t *testing.T) {
	cs := connectFixture(t)

	tests := []struct {
		name     string
		args     map[string]any
		wantText []string // each must appear in the error text
	}{
		{"week 0", map[string]any{"manager": "Michael", "week": 0}, []string{"week"}},
		{"unknown scope", map[string]any{"manager": "Michael", "scope": "x"}, []string{"scope", "regular", "playoffs", "all"}},
		{"missing manager", map[string]any{}, []string{"manager"}},
		{"blank manager", map[string]any{"manager": "  "}, []string{"manager"}},
		{"unknown manager", map[string]any{"manager": "Zed"}, []string{"Zed", "Chris", "Daniel", "Dave", "Michael"}},
		// "mgr" is a prefix of every fixture manager_id; IDs match only exactly, so this must be not-found, not ambiguous.
		{"manager_id prefix", map[string]any{"manager": "mgr"}, []string{"no manager matches", "mgr", "Chris", "Daniel", "Dave", "Michael"}},
		{"ambiguous manager", map[string]any{"manager": "Da"}, []string{"Daniel", "Dave"}},
		{"bad after_result", map[string]any{"manager": "Michael", "after_result": "X"}, []string{"after_result"}},
		{"unknown opponent", map[string]any{"manager": "Michael", "opponent": "Zed"}, []string{"Zed"}},
		// "Mike" is an alias of Michael: a manager never plays themself, so this is bad input, not 0-0.
		{"opponent is the manager", map[string]any{"manager": "Michael", "opponent": "Mike"}, []string{"same"}},
		{"non-positive max_margin", map[string]any{"manager": "Michael", "max_margin": 0}, []string{"max_margin"}},
		{"season_from after season_to", map[string]any{"manager": "Michael", "season_from": 2026, "season_to": 2025}, []string{"season_from"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := callSplits(t, cs, tt.args)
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
func TestQueryGameSplitsListed(t *testing.T) {
	cs := connectFixture(t)

	res, err := cs.ListTools(t.Context(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	i := slices.IndexFunc(res.Tools, func(tool *mcp.Tool) bool { return tool.Name == "query_game_splits" })
	if i < 0 {
		t.Fatal("query_game_splits is not registered")
	}
	if !strings.Contains(res.Tools[i].Description, "Example:") {
		t.Errorf("description %q has no \"Example:\"", res.Tools[i].Description)
	}
}
