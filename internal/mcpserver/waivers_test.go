package mcpserver_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"ffmcp/internal/mcpserver"
	"ffmcp/internal/testutil"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// waiverResult mirrors get_waiver_activity's structured output as a client sees it.
type waiverResult struct {
	Season   *int `json:"season"`
	Managers []struct {
		ManagerID     string `json:"manager_id"`
		Manager       string `json:"manager"`
		BidsPlaced    int    `json:"bids_placed"`
		WaiversWon    int    `json:"waivers_won"`
		WaiversLost   int    `json:"waivers_lost"`
		FailedOther   int    `json:"failed_other"`
		FAABSpent     int    `json:"faab_spent"`
		ContestedWins int    `json:"contested_wins"`
		OverbidTotal  int    `json:"overbid_total"`
	} `json:"managers"`
	TotalManagers     int  `json:"total_managers"`
	ManagersTruncated bool `json:"managers_truncated"`
	Claims            []struct {
		Season      int    `json:"season"`
		Week        int    `json:"week"`
		PlayerID    string `json:"player_id"`
		Player      string `json:"player"`
		ManagerID   string `json:"manager_id"`
		Manager     string `json:"manager"`
		Bid         int    `json:"bid"`
		RunnerUpID  string `json:"runner_up_id"`
		RunnerUp    string `json:"runner_up"`
		RunnerUpBid *int   `json:"runner_up_bid"`
		Overbid     *int   `json:"overbid"`
		Bidders     int    `json:"bidders"`
	} `json:"claims"`
	TotalClaims int    `json:"total_claims"`
	Truncated   bool   `json:"truncated"`
	Note        string `json:"note"`
}

func callWaivers(t *testing.T, cs *mcp.ClientSession, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	defer cancel()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_waiver_activity", Arguments: args})
	if err != nil {
		t.Fatalf("CallTool(get_waiver_activity, %v): %v", args, err)
	}
	return res
}

func decodeWaivers(t *testing.T, res *mcp.CallToolResult) waiverResult {
	t.Helper()
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	var out waiverResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode structured content %s: %v", raw, err)
	}
	return out
}

// waiverManagerRows renders managers as "id bids/won/lost spent contested overbid".
func waiverManagerRows(r waiverResult) []string {
	keys := make([]string, 0, len(r.Managers))
	for _, m := range r.Managers {
		keys = append(keys, fmt.Sprintf("%s %d/%d/%d spent=%d contested=%d overbid=%d",
			m.ManagerID, m.BidsPlaced, m.WaiversWon, m.WaiversLost, m.FAABSpent, m.ContestedWins, m.OverbidTotal))
	}
	return keys
}

// waiverClaimRows renders claims as "season week player winner bid runner-up overbid bidders";
// "-" stands for an absent runner-up, runner-up bid or overbid.
func waiverClaimRows(r waiverResult) []string {
	opt := func(p *int) string {
		if p == nil {
			return "-"
		}
		return fmt.Sprint(*p)
	}
	keys := make([]string, 0, len(r.Claims))
	for _, c := range r.Claims {
		runnerUp := c.RunnerUpID
		if runnerUp == "" {
			runnerUp = "-"
		}
		keys = append(keys, fmt.Sprintf("%d W%d %s %s %d runner-up=%s@%s overbid=%s bidders=%d",
			c.Season, c.Week, c.Player, c.ManagerID, c.Bid, runnerUp, opt(c.RunnerUpBid), opt(c.Overbid), c.Bidders))
	}
	return keys
}

// Expected values: fixture.sql transactions and the EXPECTED "Waivers" block.
//
//	2025 W2 Wade Waiver: Dave 30 complete, Chris 22 failed, Michael 10 failed
//	                     -> runner-up Chris 22, overbid 30 - 22 = 8, 3 bidders
//	2026 W3 Fred Faab:   Chris 5 complete, nobody else bid -> no runner-up, no overbid
//	2026 W1 Frank Free:  Daniel, free_agent with no bid -> not a waiver bid at all
//
// Per manager (bids placed = won + lost; FAAB spent = sum of winning bids):
//
//	Chris   2 = 1 + 1, spent 5  (2026)   -- matches season_teams.waiver_budget_used 2026
//	Dave    1 = 1 + 0, spent 30 (2025)   -- matches season_teams.waiver_budget_used 2025
//	Michael 1 = 0 + 1, spent 0
//	Daniel  0,         spent 0
//
// Managers are sorted by bids placed, then FAAB spent, then name.
var (
	wadeClaim = "2025 W2 Wade Waiver mgr_dave 30 runner-up=mgr_chris@22 overbid=8 bidders=3"
	fredClaim = "2026 W3 Fred Faab mgr_chris 5 runner-up=-@- overbid=- bidders=1"
)

func TestGetWaiverActivity(t *testing.T) {
	cs := connectFixture(t)

	tests := []struct {
		name         string
		args         map[string]any
		wantSeason   *int
		wantManagers []string
		wantClaims   []string
	}{
		{
			// Default: every season. Chris (2 bids) first; Dave and Michael have 1 bid each,
			// Dave spent more. Daniel's free-agent add is not a bid.
			name: "every season by default",
			args: map[string]any{},
			wantManagers: []string{
				"mgr_chris 2/1/1 spent=5 contested=0 overbid=0",
				"mgr_dave 1/1/0 spent=30 contested=1 overbid=8",
				"mgr_michael 1/0/1 spent=0 contested=0 overbid=0",
				"mgr_daniel 0/0/0 spent=0 contested=0 overbid=0",
			},
			wantClaims: []string{wadeClaim, fredClaim},
		},
		{
			// 2025 only: the Wade Waiver auction. Chris before Michael (1 bid, 0 spent each; name).
			name:       "season 2025",
			args:       map[string]any{"season": 2025},
			wantSeason: intPtr(2025),
			wantManagers: []string{
				"mgr_dave 1/1/0 spent=30 contested=1 overbid=8",
				"mgr_chris 1/0/1 spent=0 contested=0 overbid=0",
				"mgr_michael 1/0/1 spent=0 contested=0 overbid=0",
				"mgr_daniel 0/0/0 spent=0 contested=0 overbid=0",
			},
			wantClaims: []string{wadeClaim},
		},
		{
			// 2026 only: Chris's uncontested Fred Faab claim; everyone else 0, by name.
			name:       "season 2026",
			args:       map[string]any{"season": 2026},
			wantSeason: intPtr(2026),
			wantManagers: []string{
				"mgr_chris 1/1/0 spent=5 contested=0 overbid=0",
				"mgr_daniel 0/0/0 spent=0 contested=0 overbid=0",
				"mgr_dave 0/0/0 spent=0 contested=0 overbid=0",
				"mgr_michael 0/0/0 spent=0 contested=0 overbid=0",
			},
			wantClaims: []string{fredClaim},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := callWaivers(t, cs, tt.args)
			if res.IsError {
				t.Fatalf("IsError = true: %s", resultText(res))
			}
			got := decodeWaivers(t, res)
			if rows := waiverManagerRows(got); !slices.Equal(rows, tt.wantManagers) {
				t.Errorf("managers =\n  %v\nwant\n  %v", rows, tt.wantManagers)
			}
			if rows := waiverClaimRows(got); !slices.Equal(rows, tt.wantClaims) {
				t.Errorf("claims =\n  %v\nwant\n  %v", rows, tt.wantClaims)
			}
			if got.TotalClaims != len(tt.wantClaims) {
				t.Errorf("total_claims = %d, want %d", got.TotalClaims, len(tt.wantClaims))
			}
			if got.Truncated {
				t.Error("truncated = true, want false")
			}
			if got.TotalManagers != 4 || got.ManagersTruncated {
				t.Errorf("total_managers = %d, managers_truncated = %v; want 4, false", got.TotalManagers, got.ManagersTruncated)
			}
			switch {
			case tt.wantSeason == nil && got.Season != nil:
				t.Errorf("season = %d, want absent", *got.Season)
			case tt.wantSeason != nil && (got.Season == nil || *got.Season != *tt.wantSeason):
				t.Errorf("season = %v, want %d", got.Season, *tt.wantSeason)
			}
		})
	}
}

func intPtr(v int) *int { return &v }

// The claims carry names as well as ids, and an uncontested claim's overbid is
// absent from the JSON, never 0 (0 means a tied bid).
func TestGetWaiverActivityClaimDetail(t *testing.T) {
	cs := connectFixture(t)
	res := callWaivers(t, cs, map[string]any{})
	if res.IsError {
		t.Fatalf("IsError = true: %s", resultText(res))
	}
	got := decodeWaivers(t, res)
	if len(got.Claims) != 2 {
		t.Fatalf("len(claims) = %d, want 2", len(got.Claims))
	}
	wade, fred := got.Claims[0], got.Claims[1]
	if wade.Player != "Wade Waiver" || wade.PlayerID != "p_wade" || wade.Manager != "Dave" || wade.RunnerUp != "Chris" {
		t.Errorf("wade claim = player %q (%s), manager %q, runner-up %q; want Wade Waiver (p_wade), Dave, Chris",
			wade.Player, wade.PlayerID, wade.Manager, wade.RunnerUp)
	}
	if fred.Manager != "Chris" || fred.RunnerUp != "" || fred.RunnerUpBid != nil || fred.Overbid != nil {
		t.Errorf("fred claim = manager %q, runner-up %q, runner-up bid %v, overbid %v; want Chris and no runner-up or overbid",
			fred.Manager, fred.RunnerUp, fred.RunnerUpBid, fred.Overbid)
	}

	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	var shape struct {
		Claims []map[string]any `json:"claims"`
	}
	if err := json.Unmarshal(raw, &shape); err != nil {
		t.Fatalf("decode claims: %v", err)
	}
	if _, ok := shape.Claims[1]["overbid"]; ok {
		t.Errorf("uncontested claim has an overbid key: %v", shape.Claims[1])
	}
	for _, m := range got.Managers {
		if m.Manager == "" {
			t.Errorf("manager %s has no name", m.ManagerID)
		}
	}
}

func TestGetWaiverActivityErrors(t *testing.T) {
	cs := connectFixture(t)

	tests := []struct {
		name     string
		args     map[string]any
		wantText []string
	}{
		{
			name:     "a season the league never had lists the seasons",
			args:     map[string]any{"season": 1999},
			wantText: []string{"1999", "2025", "2026"},
		},
		{
			name:     "season 0 is not a season",
			args:     map[string]any{"season": 0},
			wantText: []string{"2025", "2026"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := callWaivers(t, cs, tt.args)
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

// fixtureWithExtraClaims is the fixture league plus n uncontested 2026 week 1
// waiver claims by Daniel, each on its own new player (p_cap_00, ...), so each
// is its own auction. They exist only in this test's in-memory DB; fixture.sql
// is unchanged.
func fixtureWithExtraClaims(t *testing.T, n int) *sql.DB {
	t.Helper()
	db := testutil.OpenFixture(t)
	for i := 0; i < n; i++ {
		playerID := fmt.Sprintf("p_cap_%02d", i)
		txID := fmt.Sprintf("tx_cap_%02d", i)
		stmts := []struct {
			query string
			args  []any
		}{
			{`INSERT INTO players (player_id, full_name, position, active) VALUES (?, ?, 'WR', 1)`,
				[]any{playerID, fmt.Sprintf("Cap Player %02d", i)}},
			{`INSERT INTO transactions (transaction_id, league_id, week, leg, type, status,
			                            creator_user_id, creator_manager_id, waiver_bid, created_at)
			  VALUES (?, 'L2026', 1, 1, 'waiver', 'complete', 'u_dan', 'mgr_daniel', 1, ?)`,
				[]any{txID, 1788000000100 + i}},
			{`INSERT INTO transaction_rosters (transaction_id, roster_id, consented) VALUES (?, 3, 1)`,
				[]any{txID}},
			{`INSERT INTO transaction_assets (transaction_id, asset_type, direction, roster_id, player_id)
			  VALUES (?, 'player', 'add', 3, ?)`,
				[]any{txID, playerID}},
		}
		for _, s := range stmts {
			if _, err := db.ExecContext(t.Context(), s.query, s.args...); err != nil {
				t.Fatalf("insert extra claim %d: %v", i, err)
			}
		}
	}
	return db
}

// AGENTS.md: lists are capped at 25 and say when they were truncated.
// 2 fixture claims + 24 extra (2026 W1) = 26. In season and week order the
// 2025 W2 Wade Waiver claim comes first and the 2026 W3 Fred Faab claim is the
// one cut. Manager counts still cover all 26 claims: Daniel 24 bids, 24 spent.
func TestGetWaiverActivityCapped(t *testing.T) {
	cs := connectDB(t, fixtureWithExtraClaims(t, 24), mcpserver.Deps{})

	res := callWaivers(t, cs, map[string]any{})
	if res.IsError {
		t.Fatalf("IsError = true: %s", resultText(res))
	}
	got := decodeWaivers(t, res)
	if len(got.Claims) != 25 {
		t.Fatalf("len(claims) = %d, want 25", len(got.Claims))
	}
	if got.TotalClaims != 26 {
		t.Errorf("total_claims = %d, want 26", got.TotalClaims)
	}
	if !got.Truncated {
		t.Error("truncated = false, want true")
	}
	if !strings.Contains(got.Note, "25") || !strings.Contains(got.Note, "26") {
		t.Errorf("note %q does not say 25 of 26", got.Note)
	}
	claims := waiverClaimRows(got)
	if claims[0] != wadeClaim {
		t.Errorf("claims[0] = %q, want %q", claims[0], wadeClaim)
	}
	if slices.Contains(claims, fredClaim) {
		t.Errorf("claims include %q, want it cut (it is last in season and week order)", fredClaim)
	}
	if rows := waiverManagerRows(got); len(rows) == 0 || rows[0] != "mgr_daniel 24/24/0 spent=24 contested=0 overbid=0" {
		t.Errorf("managers = %v, want Daniel first with 24/24/0 spent=24", rows)
	}
}

// fixtureWithExtraRosters is the fixture league plus n managers named "Extra 01"
// ... "Extra NN", each with a 2026 roster (roster_id 5 on) and no bids. They
// exist only in this test's in-memory DB; fixture.sql is unchanged.
func fixtureWithExtraRosters(t *testing.T, n int) *sql.DB {
	t.Helper()
	db := testutil.OpenFixture(t)
	for i := 1; i <= n; i++ {
		id := fmt.Sprintf("mgr_extra_%02d", i)
		if _, err := db.ExecContext(t.Context(),
			`INSERT INTO managers (manager_id, canonical_name) VALUES (?, ?)`, id, fmt.Sprintf("Extra %02d", i)); err != nil {
			t.Fatalf("insert extra manager %d: %v", i, err)
		}
		if _, err := db.ExecContext(t.Context(),
			`INSERT INTO season_teams (league_id, roster_id, manager_id, team_name) VALUES ('L2026', ?, ?, ?)`,
			4+i, id, fmt.Sprintf("Extra Team %02d", i)); err != nil {
			t.Fatalf("insert extra roster %d: %v", i, err)
		}
	}
	return db
}

// The managers list is capped too. With 30 extra 2026 rosters (no bids) there are
// 34 managers: Chris (2 bids), Dave (1 bid, 30 spent), Michael (1 bid, 0 spent),
// then the 31 with no bids by name: Daniel, Extra 01..30. The first 25 end at Extra 21.
func TestGetWaiverActivityManagersCapped(t *testing.T) {
	cs := connectDB(t, fixtureWithExtraRosters(t, 30), mcpserver.Deps{})

	res := callWaivers(t, cs, map[string]any{})
	if res.IsError {
		t.Fatalf("IsError = true: %s", resultText(res))
	}
	got := decodeWaivers(t, res)
	if len(got.Managers) != 25 {
		t.Fatalf("len(managers) = %d, want 25", len(got.Managers))
	}
	if got.TotalManagers != 34 {
		t.Errorf("total_managers = %d, want 34", got.TotalManagers)
	}
	if !got.ManagersTruncated {
		t.Error("managers_truncated = false, want true")
	}
	if got.Truncated {
		t.Error("truncated = true, want false (only 2 claims)")
	}
	var names []string
	for _, m := range got.Managers {
		names = append(names, m.Manager)
	}
	if names[0] != "Chris" || names[3] != "Daniel" || names[4] != "Extra 01" || names[24] != "Extra 21" {
		t.Errorf("managers = %v, want Chris, Dave, Michael, Daniel, Extra 01..Extra 21", names)
	}
	if !strings.Contains(got.Note, "25") || !strings.Contains(got.Note, "34") {
		t.Errorf("note %q does not say 25 of 34 managers", got.Note)
	}
}

// Managers are the ones with a roster in the selected seasons, not every manager
// ever: zeros for a season someone wasn't in the league would mislead. The extra
// managers have 2026 rosters only, so season 2025 lists just the 4 fixture
// managers. A manager with no roster at all (fixtureWithExtraManagers) is never listed.
func TestGetWaiverActivityManagersFromRosters(t *testing.T) {
	t.Run("2025 leaves out managers with only a 2026 roster", func(t *testing.T) {
		cs := connectDB(t, fixtureWithExtraRosters(t, 2), mcpserver.Deps{})
		got := decodeWaivers(t, callWaivers(t, cs, map[string]any{"season": 2025}))
		if got.TotalManagers != 4 || len(got.Managers) != 4 {
			t.Errorf("season 2025: total_managers = %d, len(managers) = %d; want 4, 4 (%v)",
				got.TotalManagers, len(got.Managers), waiverManagerRows(got))
		}
		got = decodeWaivers(t, callWaivers(t, cs, map[string]any{"season": 2026}))
		if got.TotalManagers != 6 {
			t.Errorf("season 2026: total_managers = %d, want 6 (%v)", got.TotalManagers, waiverManagerRows(got))
		}
	})
	t.Run("a manager with no roster is never listed", func(t *testing.T) {
		cs := connectDB(t, fixtureWithExtraManagers(t, 1), mcpserver.Deps{})
		got := decodeWaivers(t, callWaivers(t, cs, map[string]any{}))
		for _, m := range got.Managers {
			if m.ManagerID == "mgr_extra_01" {
				t.Errorf("managers include mgr_extra_01, who has no roster: %v", waiverManagerRows(got))
			}
		}
		if got.TotalManagers != 4 {
			t.Errorf("total_managers = %d, want 4", got.TotalManagers)
		}
	})
}

// Bug 3 notes, as Sleeper writes them (see internal/stats/waivers_test.go).
const (
	noteRosterFull = "Unfortunately, your roster will have too many players after this transaction."
	noteOverBudget = "You are over the budget for this transaction."
)

// fixtureWithFailedClaims is the fixture league plus two failed waiver claims with
// Sleeper's failure notes. They exist only in this test's in-memory DB;
// fixture.sql (whose notes are NULL) is unchanged.
//
//	tx_wade_dan:  2025 W2, Daniel $25 on Wade Waiver, failed: roster full
//	tx_fred_mike: 2026 W3, Michael $3 on Fred Faab,  failed: over budget
func fixtureWithFailedClaims(t *testing.T) *sql.DB {
	t.Helper()
	db := testutil.OpenFixture(t)
	claims := []struct {
		txID, league, user, manager, player, notes string
		week, leg, roster, bid                     int
	}{
		{"tx_wade_dan", "L2025", "u_dan", "mgr_daniel", "p_wade", noteRosterFull, 2, 2, 3, 25},
		{"tx_fred_mike", "L2026", "u_mike", "mgr_michael", "p_fred", noteOverBudget, 3, 3, 1, 3},
	}
	for _, c := range claims {
		stmts := []struct {
			query string
			args  []any
		}{
			{`INSERT INTO transactions (transaction_id, league_id, week, leg, type, status,
			                            creator_user_id, creator_manager_id, waiver_bid, created_at, notes)
			  VALUES (?, ?, ?, ?, 'waiver', 'failed', ?, ?, ?, 1790000000000, ?)`,
				[]any{c.txID, c.league, c.week, c.leg, c.user, c.manager, c.bid, c.notes}},
			{`INSERT INTO transaction_rosters (transaction_id, roster_id, consented) VALUES (?, ?, 1)`,
				[]any{c.txID, c.roster}},
			{`INSERT INTO transaction_assets (transaction_id, asset_type, direction, roster_id, player_id)
			  VALUES (?, 'player', 'add', ?, ?)`,
				[]any{c.txID, c.roster, c.player}},
		}
		for _, s := range stmts {
			if _, err := db.ExecContext(t.Context(), s.query, s.args...); err != nil {
				t.Fatalf("insert %s: %v", c.txID, err)
			}
		}
	}
	return db
}

// waiverOtherRows renders managers as "id bids/won/lost/other".
func waiverOtherRows(r waiverResult) []string {
	keys := make([]string, 0, len(r.Managers))
	for _, m := range r.Managers {
		keys = append(keys, fmt.Sprintf("%s %d/%d/%d/%d", m.ManagerID, m.BidsPlaced, m.WaiversWon, m.WaiversLost, m.FailedOther))
	}
	return keys
}

// Bug 3: a claim that failed for a reason other than being outbid is failed_other,
// not a waiver lost, and is never the runner-up.
//
// Daniel's $25 sits between Dave's winning 30 and Chris's outbid 22. Counted as
// outbid it would be the runner-up (overbid 30 - 25 = 5); it failed on roster
// size, so the runner-up stays Chris: overbid 30 - 22 = 8, bidders Dave, Chris,
// Michael = 3 (wadeClaim, unchanged). Michael's $3 on Fred Faab failed over
// budget, so Chris's claim stays uncontested (fredClaim, unchanged).
//
// Managers (bids/won/lost/other), sorted by bids, then spent, then name:
//
//	every season: Chris 2/1/1/0 (spent 5), Michael 2/0/1/1 (0), Dave 1/1/0/0 (30), Daniel 1/0/0/1
//	2025:         Dave 1/1/0/0 (30), then Chris 1/0/1/0, Daniel 1/0/0/1, Michael 1/0/1/0 by name
//	2026:         Chris 1/1/0/0 (5), Michael 1/0/0/1, then Daniel and Dave 0/0/0/0
func TestGetWaiverActivityFailureReasons(t *testing.T) {
	cs := connectDB(t, fixtureWithFailedClaims(t), mcpserver.Deps{})

	tests := []struct {
		name       string
		args       map[string]any
		wantOther  []string
		wantClaims []string
	}{
		{
			name: "every season",
			args: map[string]any{},
			wantOther: []string{
				"mgr_chris 2/1/1/0", "mgr_michael 2/0/1/1", "mgr_dave 1/1/0/0", "mgr_daniel 1/0/0/1",
			},
			wantClaims: []string{wadeClaim, fredClaim},
		},
		{
			name: "season 2025",
			args: map[string]any{"season": 2025},
			wantOther: []string{
				"mgr_dave 1/1/0/0", "mgr_chris 1/0/1/0", "mgr_daniel 1/0/0/1", "mgr_michael 1/0/1/0",
			},
			wantClaims: []string{wadeClaim},
		},
		{
			name: "season 2026",
			args: map[string]any{"season": 2026},
			wantOther: []string{
				"mgr_chris 1/1/0/0", "mgr_michael 1/0/0/1", "mgr_daniel 0/0/0/0", "mgr_dave 0/0/0/0",
			},
			wantClaims: []string{fredClaim},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := callWaivers(t, cs, tt.args)
			if res.IsError {
				t.Fatalf("IsError = true: %s", resultText(res))
			}
			got := decodeWaivers(t, res)
			if rows := waiverOtherRows(got); !slices.Equal(rows, tt.wantOther) {
				t.Errorf("managers (bids/won/lost/other) =\n  %v\nwant\n  %v", rows, tt.wantOther)
			}
			if rows := waiverClaimRows(got); !slices.Equal(rows, tt.wantClaims) {
				t.Errorf("claims =\n  %v\nwant\n  %v", rows, tt.wantClaims)
			}
		})
	}
}

// The plain fixture has no failure notes: nothing is failed_other, so every
// existing EXPECTED value stands.
func TestGetWaiverActivityFixtureHasNoOtherFailures(t *testing.T) {
	got := decodeWaivers(t, callWaivers(t, connectFixture(t), map[string]any{}))
	if rows := waiverOtherRows(got); !slices.Equal(rows, []string{
		"mgr_chris 2/1/1/0", "mgr_dave 1/1/0/0", "mgr_michael 1/0/1/0", "mgr_daniel 0/0/0/0",
	}) {
		t.Errorf("managers (bids/won/lost/other) = %v", rows)
	}
}
