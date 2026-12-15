package mcpserver_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"ffmcp/internal/analytics"
	"ffmcp/internal/mcpserver"
	"ffmcp/internal/testutil"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const testTimeout = 2 * time.Second

// connectFixture serves mcpserver.New over in-memory transports, backed by the
// fixture league, and returns a connected client session.
func connectFixture(t *testing.T) *mcp.ClientSession {
	t.Helper()
	return connectDB(t, testutil.OpenFixture(t), mcpserver.Deps{})
}

// connectDB serves mcpserver.New over in-memory transports, backed by db, and
// returns a connected client session. deps.Repo is set from db.
func connectDB(t *testing.T, db *sql.DB, deps mcpserver.Deps) *mcp.ClientSession {
	t.Helper()
	repo, err := analytics.New(db, "")
	if err != nil {
		t.Fatalf("analytics.New: %v", err)
	}
	deps.Repo = repo
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	t.Cleanup(cancel)

	serverT, clientT := mcp.NewInMemoryTransports()
	ss, err := mcpserver.New(deps).Connect(ctx, serverT, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	t.Cleanup(func() { _ = ss.Close() })

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0"}, nil)
	cs, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// resolveResult mirrors the tool's structured output as a client sees it.
type resolveResult struct {
	ManagerID  string `json:"manager_id"`
	Name       string `json:"name"`
	Candidates []struct {
		ManagerID string `json:"manager_id"`
		Name      string `json:"name"`
	} `json:"candidates"`
}

func callResolve(t *testing.T, cs *mcp.ClientSession, name string) *mcp.CallToolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	defer cancel()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "resolve_manager",
		Arguments: map[string]any{"name": name},
	})
	if err != nil {
		t.Fatalf("CallTool(resolve_manager, %q): %v", name, err)
	}
	return res
}

func decodeResolve(t *testing.T, res *mcp.CallToolResult) resolveResult {
	t.Helper()
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	var out resolveResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode structured content %s: %v", raw, err)
	}
	return out
}

func resultText(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

// Names that resolve to exactly one manager. Aliases are in fixture.sql
// lines 26-31; see the EXPECTED "Name resolution" block.
func TestResolveManagerSingleMatch(t *testing.T) {
	cs := connectFixture(t)

	tests := []struct {
		query    string
		wantID   string
		wantName string
	}{
		// Prefix of display name "MikeT" and username "mikey2019"; no other manager starts with "mike".
		{"Mike", "mgr_michael", "Michael"},
		// Exact display name of u_mike.
		{"MikeT", "mgr_michael", "Michael"},
		// Exact username of Michael's old account u_mike_old (merged identity).
		{"mikey2019", "mgr_michael", "Michael"},
		// Case-insensitive exact canonical name; the exact match wins over the "DaveTheWave" prefix.
		{"DAVE", "mgr_dave", "Dave"},
		// Prefix of "Daniel", "Dan the Man" and "danman": three names, one manager, so not ambiguous.
		{"Dan", "mgr_daniel", "Daniel"},
		// Single-letter prefix "M" matches Michael's names only; must not prefix-match mgr_* IDs of other managers.
		{"M", "mgr_michael", "Michael"},
		// Exact manager_id still resolves, case-insensitively.
		{"mgr_michael", "mgr_michael", "Michael"},
		{"MGR_MICHAEL", "mgr_michael", "Michael"},
		// Exact merged sleeper_user_id resolves case-insensitively to the canonical manager.
		{"u_mike_old", "mgr_michael", "Michael"},
		{"U_MIKE_OLD", "mgr_michael", "Michael"},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			res := callResolve(t, cs, tt.query)
			if res.IsError {
				t.Fatalf("IsError = true, want false; text: %s", resultText(res))
			}
			got := decodeResolve(t, res)
			if got.ManagerID != tt.wantID || got.Name != tt.wantName {
				t.Errorf("got (%q, %q), want (%q, %q)", got.ManagerID, got.Name, tt.wantID, tt.wantName)
			}
			if len(got.Candidates) != 0 {
				t.Errorf("candidates = %+v, want none", got.Candidates)
			}
		})
	}
}

// "Da" is a prefix of Dave ("Dave", "DaveTheWave") and Daniel ("Daniel",
// "Dan the Man", "danman"). The tool must list both, sorted by name, and not guess.
func TestResolveManagerAmbiguous(t *testing.T) {
	cs := connectFixture(t)

	res := callResolve(t, cs, "Da")
	if res.IsError {
		t.Fatalf("IsError = true, want false (ambiguity is a normal result); text: %s", resultText(res))
	}
	got := decodeResolve(t, res)
	if got.ManagerID != "" {
		t.Errorf("manager_id = %q, want empty when ambiguous", got.ManagerID)
	}
	var ids, names []string
	for _, c := range got.Candidates {
		ids = append(ids, c.ManagerID)
		names = append(names, c.Name)
	}
	if want := []string{"mgr_daniel", "mgr_dave"}; !slices.Equal(ids, want) {
		t.Errorf("candidate ids = %v, want %v", ids, want)
	}
	if want := []string{"Daniel", "Dave"}; !slices.Equal(names, want) {
		t.Errorf("candidate names = %v, want %v", names, want)
	}
}

// Queries that match nobody (including prefixes of manager_id or sleeper_user_id, which only
// match on exact equality). The error must list the managers so the model can retry.
func TestResolveManagerNotFound(t *testing.T) {
	cs := connectFixture(t)

	for _, query := range []string{"Zed", "mgr", "mgr_", "u_"} {
		t.Run(query, func(t *testing.T) {
			res := callResolve(t, cs, query)
			if !res.IsError {
				t.Fatalf("IsError = false, want true; result: %s", resultText(res))
			}
			text := resultText(res)
			for _, name := range []string{query, "Chris", "Daniel", "Dave", "Michael"} {
				if !strings.Contains(text, name) {
					t.Errorf("error text %q does not mention %q", text, name)
				}
			}
		})
	}
}

func TestResolveManagerEmptyName(t *testing.T) {
	cs := connectFixture(t)

	for label, query := range map[string]string{"empty": "", "whitespace": "   "} {
		t.Run(label, func(t *testing.T) {
			res := callResolve(t, cs, query)
			if !res.IsError {
				t.Fatalf("IsError = false, want true")
			}
			if text := resultText(res); !strings.Contains(text, "name") {
				t.Errorf("error text %q does not say which input is missing", text)
			}
		})
	}
}

// Definition of done: the tool is registered and its description has an example question.
func TestResolveManagerListed(t *testing.T) {
	cs := connectFixture(t)

	res, err := cs.ListTools(t.Context(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	i := slices.IndexFunc(res.Tools, func(tool *mcp.Tool) bool { return tool.Name == "resolve_manager" })
	if i < 0 {
		t.Fatal("resolve_manager is not registered")
	}
	if !strings.Contains(res.Tools[i].Description, "Example:") {
		t.Errorf("description %q has no \"Example:\"", res.Tools[i].Description)
	}
}
