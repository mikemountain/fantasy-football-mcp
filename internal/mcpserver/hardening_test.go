package mcpserver_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"ffmcp/internal/mcpserver"
	"ffmcp/internal/testutil"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// fixtureWithExtraManagers is the fixture league plus n managers named
// "Extra 01" ... "Extra NN" (ids mgr_extra_01 ...), with no aliases, seasons or
// games. They exist only in this test's in-memory DB, so name lists can be
// pushed past the 25-entry cap; fixture.sql is unchanged.
func fixtureWithExtraManagers(t *testing.T, n int) *sql.DB {
	t.Helper()
	db := testutil.OpenFixture(t)
	for i := 1; i <= n; i++ {
		if _, err := db.ExecContext(t.Context(),
			`INSERT INTO managers (manager_id, canonical_name) VALUES (?, ?)`,
			fmt.Sprintf("mgr_extra_%02d", i), fmt.Sprintf("Extra %02d", i)); err != nil {
			t.Fatalf("insert extra manager %d: %v", i, err)
		}
	}
	return db
}

// resolveCapResult mirrors resolve_manager's structured output, cap fields included.
type resolveCapResult struct {
	ManagerID  string `json:"manager_id"`
	Candidates []struct {
		ManagerID string `json:"manager_id"`
		Name      string `json:"name"`
	} `json:"candidates"`
	TotalCandidates int    `json:"total_candidates"`
	Truncated       bool   `json:"truncated"`
	Note            string `json:"note"`
}

func decodeResolveCap(t *testing.T, res *mcp.CallToolResult) resolveCapResult {
	t.Helper()
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	var out resolveCapResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode structured content %s: %v", raw, err)
	}
	return out
}

// "Extra" is a prefix of all 30 extra managers and of no fixture manager, so
// the candidates are Extra 01..30 sorted by name; the first 25 are Extra 01..25.
func TestResolveManagerCandidatesCapped(t *testing.T) {
	cs := connectDB(t, fixtureWithExtraManagers(t, 30), mcpserver.Deps{})

	res := callResolve(t, cs, "Extra")
	if res.IsError {
		t.Fatalf("IsError = true, want false (ambiguity is a normal result); text: %s", resultText(res))
	}
	got := decodeResolveCap(t, res)
	if got.ManagerID != "" {
		t.Errorf("manager_id = %q, want empty for an ambiguous name", got.ManagerID)
	}
	if len(got.Candidates) != 25 {
		t.Fatalf("len(candidates) = %d, want 25 (capped)", len(got.Candidates))
	}
	if first, last := got.Candidates[0].Name, got.Candidates[24].Name; first != "Extra 01" || last != "Extra 25" {
		t.Errorf("candidates run %q..%q, want \"Extra 01\"..\"Extra 25\"", first, last)
	}
	if got.TotalCandidates != 30 {
		t.Errorf("total_candidates = %d, want 30", got.TotalCandidates)
	}
	if !got.Truncated {
		t.Error("truncated = false, want true")
	}
}

// EXPECTED "Name resolution": "Da" -> Dave, Daniel. Two candidates, nothing cut.
func TestResolveManagerCandidatesNotTruncated(t *testing.T) {
	cs := connectFixture(t)

	got := decodeResolveCap(t, callResolve(t, cs, "Da"))
	var names []string
	for _, c := range got.Candidates {
		names = append(names, c.Name)
	}
	if !slices.Equal(names, []string{"Daniel", "Dave"}) {
		t.Errorf("candidates = %v, want [Daniel Dave]", names)
	}
	if got.TotalCandidates != 2 {
		t.Errorf("total_candidates = %d, want 2", got.TotalCandidates)
	}
	if got.Truncated {
		t.Error("truncated = true, want false")
	}
}

// The not-found message suggests at most 25 names.
// With 30 extras the sorted names are Chris, Daniel, Dave, Extra 01..30, Michael
// (34). The first 25 are Chris, Daniel, Dave, Extra 01..22; 34 - 25 = 9 more.
func TestResolveManagerNotFoundListCapped(t *testing.T) {
	cs := connectDB(t, fixtureWithExtraManagers(t, 30), mcpserver.Deps{})

	res := callResolve(t, cs, "Zed")
	if !res.IsError {
		t.Fatalf("IsError = false, want true")
	}
	text := resultText(res)
	for _, want := range []string{"Zed", "Chris", "Extra 22", "9 more"} {
		if !strings.Contains(text, want) {
			t.Errorf("error text %q does not mention %q", text, want)
		}
	}
	if strings.Contains(text, "Extra 23") {
		t.Errorf("error text %q lists more than 25 names (has \"Extra 23\")", text)
	}
}

// With only the 4 fixture managers, every name is listed and nothing is cut.
func TestResolveManagerNotFoundListComplete(t *testing.T) {
	cs := connectFixture(t)

	res := callResolve(t, cs, "Zed")
	if !res.IsError {
		t.Fatalf("IsError = false, want true")
	}
	text := resultText(res)
	for _, want := range []string{"Chris", "Daniel", "Dave", "Michael"} {
		if !strings.Contains(text, want) {
			t.Errorf("error text %q does not mention %q", text, want)
		}
	}
	if strings.Contains(text, "more") {
		t.Errorf("error text %q says names were cut, want the full list", text)
	}
}

// Tools that need one manager reject an ambiguous name, listing at most 25
// candidates: Extra 01..25 of 30, so 5 more.
func TestAmbiguousManagerErrorCapped(t *testing.T) {
	cs := connectDB(t, fixtureWithExtraManagers(t, 30), mcpserver.Deps{})

	tests := []struct {
		name string
		call func() *mcp.CallToolResult
	}{
		{"query_game_splits manager", func() *mcp.CallToolResult {
			return callSplits(t, cs, map[string]any{"manager": "Extra"})
		}},
		{"get_head_to_head opponent", func() *mcp.CallToolResult {
			return callH2H(t, cs, map[string]any{"manager": "Michael", "opponent": "Extra"})
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := tt.call()
			if !res.IsError {
				t.Fatalf("IsError = false, want true")
			}
			text := resultText(res)
			for _, want := range []string{"Extra 01", "Extra 25", "5 more"} {
				if !strings.Contains(text, want) {
					t.Errorf("error text %q does not mention %q", text, want)
				}
			}
			if strings.Contains(text, "Extra 26") {
				t.Errorf("error text %q lists more than 25 candidates (has \"Extra 26\")", text)
			}
		})
	}
}

// Every handler that queries the database bounds it with Deps.QueryTimeout.
// A negative timeout makes context.WithTimeout return an already-cancelled
// context (synchronously, so the test is deterministic; a 1ns timeout races a
// timer goroutine against fast queries), and database/sql returns
// context.DeadlineExceeded before the first query. The inputs are valid, so only
// the timeout can fail them. A handler's Go error reaches the client as an
// IsError result (server fault).
func TestHandlersHonourQueryTimeout(t *testing.T) {
	cs := connectDB(t, testutil.OpenFixture(t), mcpserver.Deps{QueryTimeout: -time.Second})

	tools := []struct {
		name string
		args map[string]any
	}{
		{"resolve_manager", map[string]any{"name": "Mike"}},
		{"query_game_splits", map[string]any{"manager": "Michael"}},
		{"get_head_to_head", map[string]any{"manager": "Michael"}},
		{"get_leaderboard", map[string]any{"metric": "ppg"}},
		{"get_keeper_history", map[string]any{}},
		{"get_waiver_activity", map[string]any{}},
		{"get_draft_report", map[string]any{"report": "most_drafted"}},
	}
	for _, tt := range tools {
		t.Run(tt.name, func(t *testing.T) {
			res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: tt.name, Arguments: tt.args})
			if err != nil {
				t.Fatalf("CallTool(%s): %v", tt.name, err)
			}
			if !res.IsError {
				t.Fatalf("IsError = false, want true (query should time out)")
			}
			if text := resultText(res); !strings.Contains(text, "deadline exceeded") {
				t.Errorf("error text %q does not mention \"deadline exceeded\"", text)
			}
		})
	}

	t.Run("league://seasons", func(t *testing.T) {
		_, err := readResource(t, cs, "league://seasons")
		if err == nil {
			t.Fatal("ReadResource(league://seasons) err = nil, want a timeout error")
		}
		if !strings.Contains(err.Error(), "deadline exceeded") {
			t.Errorf("error %q does not mention \"deadline exceeded\"", err)
		}
	})
}

// AGENTS.md hardening: the default query timeout is 2s. Every other test in
// this package runs with Deps{}, so the default path is exercised too.
func TestDefaultQueryTimeout(t *testing.T) {
	if mcpserver.DefaultQueryTimeout != 2*time.Second {
		t.Errorf("DefaultQueryTimeout = %v, want 2s", mcpserver.DefaultQueryTimeout)
	}
}

// invalidInput holds one bad call per registered tool. A tool added without an
// entry here fails TestEveryToolIsHardened.
var invalidInput = map[string]map[string]any{
	"resolve_manager":     {"name": ""},
	"query_game_splits":   {"manager": "Michael", "week": 0},
	"get_head_to_head":    {"manager": "Michael", "scope": "x"},
	"get_leaderboard":     {"metric": "nope"},
	"get_keeper_history":  {"manager": "Zed"},
	"get_waiver_activity": {"season": 1999},
	"get_draft_report":    {"report": "nope"},
}

// Ticket 9 acceptance: every registered tool has an example question, names its
// defaults when it has optional inputs, and answers bad input with IsError.
func TestEveryToolIsHardened(t *testing.T) {
	cs := connectFixture(t)

	res, err := cs.ListTools(t.Context(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	var listed []string
	for _, tool := range res.Tools {
		listed = append(listed, tool.Name)
	}
	var want []string
	for name := range invalidInput {
		want = append(want, name)
	}
	slices.Sort(listed)
	slices.Sort(want)
	if !slices.Equal(listed, want) {
		t.Fatalf("registered tools = %v, want %v: add a new tool to invalidInput", listed, want)
	}

	for _, tool := range res.Tools {
		t.Run(tool.Name, func(t *testing.T) {
			if !strings.Contains(tool.Description, "Example:") {
				t.Errorf("description has no \"Example:\": %q", tool.Description)
			}

			raw, err := json.Marshal(tool.InputSchema)
			if err != nil {
				t.Fatalf("marshal input schema: %v", err)
			}
			var schema struct {
				Properties map[string]json.RawMessage `json:"properties"`
				Required   []string                   `json:"required"`
			}
			if err := json.Unmarshal(raw, &schema); err != nil {
				t.Fatalf("decode input schema %s: %v", raw, err)
			}
			hasOptional := false
			for prop := range schema.Properties {
				if !slices.Contains(schema.Required, prop) {
					hasOptional = true
				}
			}
			if hasOptional && !strings.Contains(tool.Description, "default") {
				t.Errorf("tool has optional inputs but its description names no default: %q", tool.Description)
			}

			callRes, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: tool.Name, Arguments: invalidInput[tool.Name]})
			if err != nil {
				t.Fatalf("CallTool(%s, %v): %v", tool.Name, invalidInput[tool.Name], err)
			}
			if !callRes.IsError {
				t.Errorf("CallTool(%s, %v): IsError = false, want true", tool.Name, invalidInput[tool.Name])
			}
		})
	}
}
