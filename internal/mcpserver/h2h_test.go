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

// h2hBigGame is a biggest win or loss as the client sees it, from the side
// the surrounding record describes.
type h2hBigGame struct {
	Season        int     `json:"season"`
	Week          int     `json:"week"`
	GameType      string  `json:"game_type"`
	PointsFor     float64 `json:"points_for"`
	PointsAgainst float64 `json:"points_against"`
	Margin        float64 `json:"margin"`
}

// h2hResult mirrors get_head_to_head's structured output as a client sees it.
// Without an opponent, Opponents is set and each row is that opponent's record
// against the manager. With an opponent, Pairing is set, from the manager's side.
type h2hResult struct {
	ManagerID string `json:"manager_id"`
	Manager   string `json:"manager"`
	Scope     string `json:"scope"`
	Opponents []struct {
		OpponentID          string      `json:"opponent_id"`
		Opponent            string      `json:"opponent"`
		OpponentWins        int         `json:"opponent_wins"`
		OpponentLosses      int         `json:"opponent_losses"`
		OpponentTies        int         `json:"opponent_ties"`
		Games               int         `json:"games"`
		OpponentWinPct      float64     `json:"opponent_win_pct"`
		OpponentPointDiff   float64     `json:"opponent_point_diff"`
		OpponentBiggestWin  *h2hBigGame `json:"opponent_biggest_win"`
		OpponentBiggestLoss *h2hBigGame `json:"opponent_biggest_loss"`
	} `json:"opponents"`
	TotalOpponents int  `json:"total_opponents"`
	Truncated      bool `json:"truncated"`
	Pairing        *struct {
		OpponentID    string      `json:"opponent_id"`
		Opponent      string      `json:"opponent"`
		Wins          int         `json:"wins"`
		Losses        int         `json:"losses"`
		Ties          int         `json:"ties"`
		Games         int         `json:"games"`
		WinPct        float64     `json:"win_pct"`
		PointsFor     float64     `json:"points_for"`
		PointsAgainst float64     `json:"points_against"`
		PointDiff     float64     `json:"point_diff"`
		BiggestWin    *h2hBigGame `json:"biggest_win"`
		BiggestLoss   *h2hBigGame `json:"biggest_loss"`
		GamesList     []struct {
			Season   int     `json:"season"`
			Week     int     `json:"week"`
			GameType string  `json:"game_type"`
			Result   string  `json:"result"`
			PF       float64 `json:"pf"`
			PA       float64 `json:"pa"`
		} `json:"games_list"`
		TotalGames int  `json:"total_games"`
		Truncated  bool `json:"truncated"`
	} `json:"pairing"`
}

func callH2H(t *testing.T, cs *mcp.ClientSession, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	defer cancel()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_head_to_head", Arguments: args})
	if err != nil {
		t.Fatalf("CallTool(get_head_to_head, %v): %v", args, err)
	}
	return res
}

func decodeH2H(t *testing.T, res *mcp.CallToolResult) h2hResult {
	t.Helper()
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	var out h2hResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode structured content %s: %v", raw, err)
	}
	return out
}

// bigKey renders a biggest win/loss as "season/week margin", or "none".
func bigKey(g *h2hBigGame) string {
	if g == nil {
		return "none"
	}
	return fmt.Sprintf("%d/%d %.1f", g.Season, g.Week, g.Margin)
}

// h2hRow is one expected opponent row, from the opponent's side.
type h2hRow struct {
	id              string
	w, l, t, games  int
	pct, diff       float64
	bigWin, bigLoss string // bigKey form
}

// Expected values: fixture.sql team_weeks (lines 134-172) and the EXPECTED
// "Head to head vs Michael" block. Michael's regular games:
//
//	2025 W1 L 100-110 Dave | W2 W 120-80 Daniel | W3 T 90-90 Chris
//	2026 W1 W 130-100 Dave | W2 L 95-99 Daniel  | W3 W 141-100 Chris
//	2026 W4 vs Dave is PENDING and never counts.
//
// Playoffs: 2025 W4 losers_bracket, Michael W 115-85 over Chris.
// Rows are sorted best-for-opponent first: win % desc, then point diff desc.
func TestGetHeadToHeadOpponents(t *testing.T) {
	cs := connectFixture(t)

	tests := []struct {
		name      string
		args      map[string]any
		wantID    string
		wantScope string
		wantRows  []h2hRow
	}{
		{
			// Ticket accept: Dave first (1-1, -20), then Daniel (1-1, -36), then Chris (0-1-1).
			// Dave:   (110-100) + (100-130) = -20; won 2025 W1 by 10, lost 2026 W1 by 30.
			// Daniel: (80-120) + (99-95)    = -36; won 2026 W2 by 4,  lost 2025 W2 by 40.
			// Chris:  (90-90) + (100-141)   = -41; win % 0.5/2 = .250; no win, lost 2026 W3 by 41.
			// The 41.0 / 40.0 pair must land on Chris and Daniel respectively.
			name:      "vs Michael, regular season",
			args:      map[string]any{"manager": "Michael"},
			wantID:    "mgr_michael",
			wantScope: "regular",
			wantRows: []h2hRow{
				{id: "mgr_dave", w: 1, l: 1, games: 2, pct: 0.5, diff: -20, bigWin: "2025/1 10.0", bigLoss: "2026/1 30.0"},
				{id: "mgr_daniel", w: 1, l: 1, games: 2, pct: 0.5, diff: -36, bigWin: "2026/2 4.0", bigLoss: "2025/2 40.0"},
				{id: "mgr_chris", l: 1, t: 1, games: 2, pct: 0.25, diff: -41, bigWin: "none", bigLoss: "2026/3 41.0"},
			},
		},
		{
			// scope all adds only the 2025 W4 losers-bracket game, Chris 85-115.
			// Chris: 0-2-1, win % 0.5/3 = .167, diff -41 + (85-115) = -71.
			// Biggest loss stays 41.0 (2026 W3), not 30.0 (2025 W4).
			name:      "vs Michael, all games",
			args:      map[string]any{"manager": "Michael", "scope": "all"},
			wantID:    "mgr_michael",
			wantScope: "all",
			wantRows: []h2hRow{
				{id: "mgr_dave", w: 1, l: 1, games: 2, pct: 0.5, diff: -20, bigWin: "2025/1 10.0", bigLoss: "2026/1 30.0"},
				{id: "mgr_daniel", w: 1, l: 1, games: 2, pct: 0.5, diff: -36, bigWin: "2026/2 4.0", bigLoss: "2025/2 40.0"},
				{id: "mgr_chris", l: 2, t: 1, games: 3, pct: 0.167, diff: -71, bigWin: "none", bigLoss: "2026/3 41.0"},
			},
		},
		{
			// Dave's regular games: 2025 W1 W 110-100 Michael | W2 W 101-99 Chris | W3 L 105-108 Daniel
			//                       2026 W1 L 100-130 Michael | W2 W 120-118.5 Chris | W3 W 97-96 Daniel
			// Michael: 1-1, (100-110) + (130-100) = +20; won 2026 W1 by 30, lost 2025 W1 by 10.
			// Daniel:  1-1, (108-105) + (96-97)   = +2;  won 2025 W3 by 3,  lost 2026 W3 by 1.
			// Chris:   0-2, (99-101) + (118.5-120) = -3.5; lost 2025 W2 by 2 and 2026 W2 by 1.5.
			name:      "vs Dave, half-point diff",
			args:      map[string]any{"manager": "Dave"},
			wantID:    "mgr_dave",
			wantScope: "regular",
			wantRows: []h2hRow{
				{id: "mgr_michael", w: 1, l: 1, games: 2, pct: 0.5, diff: 20, bigWin: "2026/1 30.0", bigLoss: "2025/1 10.0"},
				{id: "mgr_daniel", w: 1, l: 1, games: 2, pct: 0.5, diff: 2, bigWin: "2025/3 3.0", bigLoss: "2026/3 1.0"},
				{id: "mgr_chris", l: 2, games: 2, pct: 0, diff: -3.5, bigWin: "none", bigLoss: "2025/2 2.0"},
			},
		},
		{
			// Michael played only the losers bracket in 2025: no winners-bracket games.
			// An empty result is a normal answer, not an error.
			name:      "vs Michael, playoffs only",
			args:      map[string]any{"manager": "Michael", "scope": "playoffs"},
			wantID:    "mgr_michael",
			wantScope: "playoffs",
			wantRows:  []h2hRow{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := callH2H(t, cs, tt.args)
			if res.IsError {
				t.Fatalf("IsError = true, want false; text: %s", resultText(res))
			}
			got := decodeH2H(t, res)
			if got.ManagerID != tt.wantID || got.Scope != tt.wantScope {
				t.Errorf("manager_id, scope = %q, %q; want %q, %q", got.ManagerID, got.Scope, tt.wantID, tt.wantScope)
			}
			if got.Pairing != nil {
				t.Errorf("pairing is set without an opponent: %+v", got.Pairing)
			}
			if got.TotalOpponents != len(tt.wantRows) || got.Truncated {
				t.Errorf("total_opponents = %d, truncated = %v; want %d, false", got.TotalOpponents, got.Truncated, len(tt.wantRows))
			}

			var gotIDs, wantIDs []string
			for _, r := range got.Opponents {
				gotIDs = append(gotIDs, r.OpponentID)
			}
			for _, r := range tt.wantRows {
				wantIDs = append(wantIDs, r.id)
			}
			if !slices.Equal(gotIDs, wantIDs) {
				t.Fatalf("opponent order = %v, want %v", gotIDs, wantIDs)
			}

			for i, want := range tt.wantRows {
				r := got.Opponents[i]
				if r.OpponentWins != want.w || r.OpponentLosses != want.l || r.OpponentTies != want.t || r.Games != want.games {
					t.Errorf("%s: record = %d-%d-%d in %d games, want %d-%d-%d in %d", want.id,
						r.OpponentWins, r.OpponentLosses, r.OpponentTies, r.Games, want.w, want.l, want.t, want.games)
				}
				if math.Abs(r.OpponentWinPct-want.pct) > 1e-6 {
					t.Errorf("%s: opponent_win_pct = %v, want %v", want.id, r.OpponentWinPct, want.pct)
				}
				if math.Abs(r.OpponentPointDiff-want.diff) > 1e-6 {
					t.Errorf("%s: opponent_point_diff = %v, want %v", want.id, r.OpponentPointDiff, want.diff)
				}
				if got := bigKey(r.OpponentBiggestWin); got != want.bigWin {
					t.Errorf("%s: opponent_biggest_win = %s, want %s", want.id, got, want.bigWin)
				}
				if got := bigKey(r.OpponentBiggestLoss); got != want.bigLoss {
					t.Errorf("%s: opponent_biggest_loss = %s, want %s", want.id, got, want.bigLoss)
				}
			}
		})
	}
}

// With an opponent, the pairing is reported from the manager's side, with every game.
func TestGetHeadToHeadPairing(t *testing.T) {
	cs := connectFixture(t)

	tests := []struct {
		name                 string
		args                 map[string]any
		wantID, wantOppID    string
		wantW, wantL, wantT  int
		wantPct              float64
		wantPF, wantPA, diff float64
		bigWin, bigLoss      string
		wantKeys             []string // season/week/result
	}{
		{
			// Ticket accept: scope all, Michael vs Chris 2-0-1.
			// 2025 W3 T 90-90, 2025 W4 losers_bracket W 115-85, 2026 W3 W 141-100.
			// win % 2.5/3 = .833; PF 90+115+141 = 346, PA 90+85+100 = 275, diff +71.
			// Biggest win 41.0 (2026 W3), not 30.0 (2025 W4).
			name:   "Michael vs Chris, all games",
			args:   map[string]any{"manager": "Michael", "opponent": "Chris", "scope": "all"},
			wantID: "mgr_michael", wantOppID: "mgr_chris",
			wantW: 2, wantT: 1, wantPct: 0.833,
			wantPF: 346, wantPA: 275, diff: 71,
			bigWin: "2026/3 41.0", bigLoss: "none",
			wantKeys: []string{"2025/3/T", "2025/4/W", "2026/3/W"},
		},
		{
			// Regular only: 2025 W3 T 90-90, 2026 W3 W 141-100.
			// win % 1.5/2 = .750; PF 231, PA 190, diff +41.
			name:   "Michael vs Chris, regular season",
			args:   map[string]any{"manager": "Michael", "opponent": "Chris"},
			wantID: "mgr_michael", wantOppID: "mgr_chris",
			wantW: 1, wantT: 1, wantPct: 0.75,
			wantPF: 231, wantPA: 190, diff: 41,
			bigWin: "2026/3 41.0", bigLoss: "none",
			wantKeys: []string{"2025/3/T", "2026/3/W"},
		},
		{
			// Names resolved through aliases. Dave vs Michael: 2025 W1 W 110-100, 2026 W1 L 100-130.
			// 2026 W4 (Dave vs Michael) is PENDING and must not appear.
			// PF 210, PA 230, diff -20.
			name:   "Dave vs Michael by alias, PENDING excluded",
			args:   map[string]any{"manager": "DaveTheWave", "opponent": "mikey2019"},
			wantID: "mgr_dave", wantOppID: "mgr_michael",
			wantW: 1, wantL: 1, wantPct: 0.5,
			wantPF: 210, wantPA: 230, diff: -20,
			bigWin: "2025/1 10.0", bigLoss: "2026/1 30.0",
			wantKeys: []string{"2025/1/W", "2026/1/L"},
		},
		{
			// Neither played in the winners bracket against the other: empty, not an error.
			name:   "Michael vs Dave, playoffs only",
			args:   map[string]any{"manager": "Michael", "opponent": "Dave", "scope": "playoffs"},
			wantID: "mgr_michael", wantOppID: "mgr_dave",
			bigWin: "none", bigLoss: "none",
			wantKeys: []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := callH2H(t, cs, tt.args)
			if res.IsError {
				t.Fatalf("IsError = true, want false; text: %s", resultText(res))
			}
			got := decodeH2H(t, res)
			if got.ManagerID != tt.wantID {
				t.Errorf("manager_id = %q, want %q", got.ManagerID, tt.wantID)
			}
			if len(got.Opponents) != 0 {
				t.Errorf("opponents is set with an opponent: %d rows", len(got.Opponents))
			}
			p := got.Pairing
			if p == nil {
				t.Fatal("pairing is not set")
			}
			if p.OpponentID != tt.wantOppID {
				t.Errorf("pairing.opponent_id = %q, want %q", p.OpponentID, tt.wantOppID)
			}
			games := tt.wantW + tt.wantL + tt.wantT
			if p.Wins != tt.wantW || p.Losses != tt.wantL || p.Ties != tt.wantT || p.Games != games {
				t.Errorf("record = %d-%d-%d in %d games, want %d-%d-%d in %d",
					p.Wins, p.Losses, p.Ties, p.Games, tt.wantW, tt.wantL, tt.wantT, games)
			}
			if math.Abs(p.WinPct-tt.wantPct) > 1e-6 {
				t.Errorf("win_pct = %v, want %v", p.WinPct, tt.wantPct)
			}
			if math.Abs(p.PointsFor-tt.wantPF) > 1e-6 || math.Abs(p.PointsAgainst-tt.wantPA) > 1e-6 ||
				math.Abs(p.PointDiff-tt.diff) > 1e-6 {
				t.Errorf("points_for/against/diff = %v/%v/%v, want %v/%v/%v",
					p.PointsFor, p.PointsAgainst, p.PointDiff, tt.wantPF, tt.wantPA, tt.diff)
			}
			if got := bigKey(p.BiggestWin); got != tt.bigWin {
				t.Errorf("biggest_win = %s, want %s", got, tt.bigWin)
			}
			if got := bigKey(p.BiggestLoss); got != tt.bigLoss {
				t.Errorf("biggest_loss = %s, want %s", got, tt.bigLoss)
			}
			keys := make([]string, 0, len(p.GamesList))
			for _, g := range p.GamesList {
				keys = append(keys, fmt.Sprintf("%d/%d/%s", g.Season, g.Week, g.Result))
			}
			if !slices.Equal(keys, tt.wantKeys) {
				t.Errorf("games_list = %v, want %v", keys, tt.wantKeys)
			}
			if p.TotalGames != games || p.Truncated {
				t.Errorf("total_games = %d, truncated = %v; want %d, false", p.TotalGames, p.Truncated, games)
			}
		})
	}
}

// Bad input is a tool result with IsError and a message naming what to fix.
func TestGetHeadToHeadInvalidInput(t *testing.T) {
	cs := connectFixture(t)

	tests := []struct {
		name     string
		args     map[string]any
		wantText []string // each must appear in the error text
	}{
		{"missing manager", map[string]any{}, []string{"manager"}},
		{"blank manager", map[string]any{"manager": "  "}, []string{"manager"}},
		{"unknown manager", map[string]any{"manager": "Zed"}, []string{"Zed", "Chris", "Daniel", "Dave", "Michael"}},
		{"ambiguous manager", map[string]any{"manager": "Da"}, []string{"Daniel", "Dave"}},
		{"unknown opponent", map[string]any{"manager": "Michael", "opponent": "Zed"}, []string{"Zed"}},
		{"ambiguous opponent", map[string]any{"manager": "Michael", "opponent": "Da"}, []string{"Daniel", "Dave"}},
		{"opponent is the manager", map[string]any{"manager": "Michael", "opponent": "Mike"}, []string{"same"}},
		{"unknown scope", map[string]any{"manager": "Michael", "scope": "x"}, []string{"scope", "regular", "playoffs", "all"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := callH2H(t, cs, tt.args)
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
func TestGetHeadToHeadListed(t *testing.T) {
	cs := connectFixture(t)

	res, err := cs.ListTools(t.Context(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	i := slices.IndexFunc(res.Tools, func(tool *mcp.Tool) bool { return tool.Name == "get_head_to_head" })
	if i < 0 {
		t.Fatal("get_head_to_head is not registered")
	}
	if !strings.Contains(res.Tools[i].Description, "Example:") {
		t.Errorf("description %q has no \"Example:\"", res.Tools[i].Description)
	}
}
