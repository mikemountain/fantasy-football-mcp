package mcpserver_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"ffmcp/internal/mcpserver"
	"ffmcp/internal/testutil"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// keeperResult mirrors get_keeper_history's structured output as a client sees it.
type keeperResult struct {
	ManagerID string `json:"manager_id"`
	PlayerID  string `json:"player_id"`
	Keepers   []struct {
		Season        int     `json:"season"`
		ManagerID     string  `json:"manager_id"`
		Manager       string  `json:"manager"`
		TeamName      string  `json:"team_name"`
		PlayerID      string  `json:"player_id"`
		Player        string  `json:"player"`
		Position      string  `json:"position"`
		Round         int     `json:"round"`
		PickNo        int     `json:"pick_no"`
		TotalPoints   float64 `json:"total_points"`
		StarterPoints float64 `json:"starter_points"`
		WeeksRostered int     `json:"weeks_rostered"`
		WeeksStarted  int     `json:"weeks_started"`
	} `json:"keepers"`
	TotalKeepers int    `json:"total_keepers"`
	Truncated    bool   `json:"truncated"`
	Note         string `json:"note"`
}

func callKeepers(t *testing.T, cs *mcp.ClientSession, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	defer cancel()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_keeper_history", Arguments: args})
	if err != nil {
		t.Fatalf("CallTool(get_keeper_history, %v): %v", args, err)
	}
	return res
}

func decodeKeepers(t *testing.T, res *mcp.CallToolResult) keeperResult {
	t.Helper()
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	var out keeperResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode structured content %s: %v", raw, err)
	}
	return out
}

// keeperRowKey renders one row as "season player manager rd/pick points rostered/started".
func keeperRowKey(season int, player, managerID string, round, pickNo int, total, starter float64, rostered, started int) string {
	return fmt.Sprintf("%d %s %s rd%d/%d %.1f (starter %.1f) %d/%d",
		season, player, managerID, round, pickNo, total, starter, rostered, started)
}

func keeperKeys(r keeperResult) []string {
	keys := make([]string, 0, len(r.Keepers))
	for _, k := range r.Keepers {
		keys = append(keys, keeperRowKey(k.Season, k.Player, k.ManagerID, k.Round, k.PickNo,
			k.TotalPoints, k.StarterPoints, k.WeeksRostered, k.WeeksStarted))
	}
	return keys
}

// Expected values: fixture.sql draft_picks (is_keeper = 1), team_week_players and
// the EXPECTED "Keepers" block.
//
//	D2025 pick 9:  round 3, Michael (u_mike_old), Sam Keeper
//	D2026 pick 8:  round 2, Michael (u_mike),     Sam Keeper
//	D2026 pick 10: round 3, Dave,                 Kyle Kept
//
// Sam Keeper on Michael's roster, every week a starter:
//
//	2025: 15 + 20 + 10 + 12 = 57.0 over 4 weeks (week 4 is a playoff game and counts)
//	2026: 18 + 22 + 25      = 65.0 over 3 weeks (week 4 is PENDING and is left out)
//
// Kyle Kept has no team_week_players rows: 0.0 points, 0 weeks.
// Rows are ordered by season, then round, then pick.
var (
	samKeeper2025 = keeperRowKey(2025, "Sam Keeper", "mgr_michael", 3, 9, 57.0, 57.0, 4, 4)
	samKeeper2026 = keeperRowKey(2026, "Sam Keeper", "mgr_michael", 2, 8, 65.0, 65.0, 3, 3)
	kyleKept2026  = keeperRowKey(2026, "Kyle Kept", "mgr_dave", 3, 10, 0.0, 0.0, 0, 0)
)

func TestGetKeeperHistory(t *testing.T) {
	cs := connectFixture(t)

	tests := []struct {
		name          string
		args          map[string]any
		wantManagerID string
		wantPlayerID  string
		wantRows      []string
		wantNote      []string // substrings the note must contain; nil means no note
	}{
		{
			name:     "no filters lists every keeper",
			args:     map[string]any{},
			wantRows: []string{samKeeper2025, samKeeper2026, kyleKept2026},
		},
		{
			// Ticket accept: Sam Keeper kept 2025 and 2026; points 57.0 and 65.0.
			name:         "player by full name",
			args:         map[string]any{"player": "Sam Keeper"},
			wantPlayerID: "p_keeper",
			wantRows:     []string{samKeeper2025, samKeeper2026},
		},
		{
			// "keeper" is part of "Sam Keeper" only; "Kyle Kept" does not contain it.
			name:         "player by part of the name, ignoring case",
			args:         map[string]any{"player": "keeper"},
			wantPlayerID: "p_keeper",
			wantRows:     []string{samKeeper2025, samKeeper2026},
		},
		{
			name:         "player by exact player_id",
			args:         map[string]any{"player": "p_keeper"},
			wantPlayerID: "p_keeper",
			wantRows:     []string{samKeeper2025, samKeeper2026},
		},
		{
			// mikey2019 is the 2025 account (u_mike_old); 2026 was picked by u_mike.
			// Both rows come back because keepers group by manager_id.
			name:          "manager by old Sleeper username",
			args:          map[string]any{"manager": "mikey2019"},
			wantManagerID: "mgr_michael",
			wantRows:      []string{samKeeper2025, samKeeper2026},
		},
		{
			name:          "manager with one keeper",
			args:          map[string]any{"manager": "Dave"},
			wantManagerID: "mgr_dave",
			wantRows:      []string{kyleKept2026},
		},
		{
			// Sam Keeper was kept, but never by Dave: an empty answer, not an error.
			name:          "manager and player that never met",
			args:          map[string]any{"manager": "Dave", "player": "Sam Keeper"},
			wantManagerID: "mgr_dave",
			wantPlayerID:  "p_keeper",
			wantRows:      []string{},
			wantNote:      []string{"Dave", "Sam Keeper"},
		},
		{
			name:          "manager who never kept anyone",
			args:          map[string]any{"manager": "Chris"},
			wantManagerID: "mgr_chris",
			wantRows:      []string{},
			wantNote:      []string{"Chris"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := callKeepers(t, cs, tt.args)
			if res.IsError {
				t.Fatalf("IsError = true: %s", resultText(res))
			}
			got := decodeKeepers(t, res)
			if got.ManagerID != tt.wantManagerID {
				t.Errorf("manager_id = %q, want %q", got.ManagerID, tt.wantManagerID)
			}
			if got.PlayerID != tt.wantPlayerID {
				t.Errorf("player_id = %q, want %q", got.PlayerID, tt.wantPlayerID)
			}
			if keys := keeperKeys(got); strings.Join(keys, "\n") != strings.Join(tt.wantRows, "\n") {
				t.Errorf("keepers =\n  %s\nwant\n  %s", strings.Join(keys, "\n  "), strings.Join(tt.wantRows, "\n  "))
			}
			if got.TotalKeepers != len(tt.wantRows) {
				t.Errorf("total_keepers = %d, want %d", got.TotalKeepers, len(tt.wantRows))
			}
			if got.Truncated {
				t.Error("truncated = true, want false")
			}
			if tt.wantNote == nil && got.Note != "" {
				t.Errorf("note = %q, want none", got.Note)
			}
			for _, s := range tt.wantNote {
				if !strings.Contains(got.Note, s) {
					t.Errorf("note %q does not mention %q", got.Note, s)
				}
			}
		})
	}
}

// Rows carry the team, position and manager name next to the ids.
func TestGetKeeperHistoryRowDetail(t *testing.T) {
	cs := connectFixture(t)
	got := decodeKeepers(t, callKeepers(t, cs, map[string]any{"manager": "Dave"}))
	if len(got.Keepers) != 1 {
		t.Fatalf("len(keepers) = %d, want 1", len(got.Keepers))
	}
	k := got.Keepers[0]
	if k.Manager != "Dave" || k.TeamName != "Wave Riders" || k.PlayerID != "p_kept" || k.Position != "WR" {
		t.Errorf("row = manager %q, team %q, player_id %q, position %q; want Dave, Wave Riders, p_kept, WR",
			k.Manager, k.TeamName, k.PlayerID, k.Position)
	}
}

// Bad input is an IsError result the model can act on. Player names are matched
// only against players who were kept: Sam Keeper and Kyle Kept.
func TestGetKeeperHistoryErrors(t *testing.T) {
	cs := connectFixture(t)

	tests := []struct {
		name     string
		args     map[string]any
		wantText []string
	}{
		{
			// "ke" is in both "Sam Keeper" and "Kyle Kept": never guess.
			name:     "ambiguous player lists the candidates",
			args:     map[string]any{"player": "Ke"},
			wantText: []string{"Kyle Kept", "Sam Keeper"},
		},
		{
			// Wade Waiver is a real player who was never kept.
			name:     "player never kept lists the kept players",
			args:     map[string]any{"player": "Wade Waiver"},
			wantText: []string{"Wade Waiver", "Kyle Kept", "Sam Keeper"},
		},
		{
			name:     "ambiguous manager lists the candidates",
			args:     map[string]any{"manager": "Da"},
			wantText: []string{"Dave", "Daniel"},
		},
		{
			name:     "unknown manager lists the managers",
			args:     map[string]any{"manager": "Zed"},
			wantText: []string{"Zed", "Michael", "Chris"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := callKeepers(t, cs, tt.args)
			if !res.IsError {
				t.Fatalf("IsError = false, want true; result %v", res.StructuredContent)
			}
			text := resultText(res)
			for _, s := range tt.wantText {
				if !strings.Contains(text, s) {
					t.Errorf("error text %q does not mention %q", text, s)
				}
			}
		})
	}
}

// fixtureWithExtraKeepers is the fixture league plus n more 2026 keeper picks
// (Chris keeping Frank Free, pick_no 100 on). They exist only in this test's
// in-memory DB; fixture.sql is unchanged.
func fixtureWithExtraKeepers(t *testing.T, n int) *sql.DB {
	t.Helper()
	db := testutil.OpenFixture(t)
	for i := 0; i < n; i++ {
		if _, err := db.ExecContext(t.Context(),
			`INSERT INTO draft_picks (draft_id, pick_no, league_id, round, draft_slot, pick_in_round, roster_id,
			                         picked_by_user_id, manager_id, player_id, is_keeper,
			                         player_name_snapshot, position_snapshot, nfl_team_snapshot)
			 VALUES ('D2026', ?, 'L2026', 3, 4, 4, 4, 'u_chris', 'mgr_chris', 'p_free', 1, 'Frank Free', 'RB', 'EDM')`,
			100+i); err != nil {
			t.Fatalf("insert extra keeper pick %d: %v", i, err)
		}
	}
	return db
}

// AGENTS.md: lists are capped at 25 and say when they were truncated.
// 3 fixture keepers + 23 extra = 26 rows; the first 25 are shown, in order.
func TestGetKeeperHistoryCapped(t *testing.T) {
	cs := connectDB(t, fixtureWithExtraKeepers(t, 23), mcpserver.Deps{})

	res := callKeepers(t, cs, map[string]any{})
	if res.IsError {
		t.Fatalf("IsError = true: %s", resultText(res))
	}
	got := decodeKeepers(t, res)
	if len(got.Keepers) != 25 {
		t.Fatalf("len(keepers) = %d, want 25", len(got.Keepers))
	}
	if got.TotalKeepers != 26 {
		t.Errorf("total_keepers = %d, want 26", got.TotalKeepers)
	}
	if !got.Truncated {
		t.Error("truncated = false, want true")
	}
	if !strings.Contains(got.Note, "25") || !strings.Contains(got.Note, "26") {
		t.Errorf("note %q does not say 25 of 26", got.Note)
	}
	if keys := keeperKeys(got); keys[0] != samKeeper2025 || keys[1] != samKeeper2026 || keys[2] != kyleKept2026 {
		t.Errorf("first rows = %v, want the fixture keepers in season, round, pick order", keys[:3])
	}
}
