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

// draftReportResult mirrors get_draft_report's structured output as a client sees it.
type draftReportResult struct {
	Report  string `json:"report"`
	Filters struct {
		SeasonFrom        *int     `json:"season_from"`
		SeasonTo          *int     `json:"season_to"`
		Position          string   `json:"position"`
		IncludeKeepers    bool     `json:"include_keepers"`
		AfterRound        *int     `json:"after_round"`
		HitRank           *int     `json:"hit_rank"`
		Limit             int      `json:"limit"`
		ExcludedPositions []string `json:"excluded_positions"`
	} `json:"filters"`
	MostDrafted []struct {
		PlayerID  string   `json:"player_id"`
		Player    string   `json:"player"`
		Position  string   `json:"position"`
		Managers  int      `json:"managers"`
		Times     int      `json:"times_drafted"`
		Seasons   []int    `json:"seasons"`
		DraftedBy []string `json:"drafted_by"`
	} `json:"most_drafted"`
	LateHits []struct {
		ManagerID string  `json:"manager_id"`
		Manager   string  `json:"manager"`
		LatePicks int     `json:"late_picks"`
		Hits      int     `json:"hits"`
		HitRate   float64 `json:"hit_rate"`
		HitList   []struct {
			Season     int     `json:"season"`
			Round      int     `json:"round"`
			PickNo     int     `json:"pick_no"`
			PlayerID   string  `json:"player_id"`
			Player     string  `json:"player"`
			Position   string  `json:"position"`
			Points     float64 `json:"points"`
			FinishRank int     `json:"finish_rank"`
		} `json:"hit_list"`
	} `json:"late_hits"`
	PositionValue []struct {
		Position   string  `json:"position"`
		ManagerID  string  `json:"manager_id"`
		Manager    string  `json:"manager"`
		Picks      int     `json:"picks"`
		TotalDelta float64 `json:"total_delta"`
		AvgDelta   float64 `json:"avg_delta"`
	} `json:"position_value"`
	Misses []struct {
		ManagerID     string  `json:"manager_id"`
		Manager       string  `json:"manager"`
		Picks         int     `json:"picks"`
		Misses        int     `json:"misses"`
		MissRate      float64 `json:"miss_rate"`
		TotalRegret   float64 `json:"total_regret"`
		RegretPerPick float64 `json:"regret_per_pick"`
		BiggestMiss   *struct {
			Season       int     `json:"season"`
			Round        int     `json:"round"`
			PickNo       int     `json:"pick_no"`
			Player       string  `json:"player"`
			Position     string  `json:"position"`
			Points       float64 `json:"points"`
			BetterPlayer string  `json:"better_player"`
			BetterPickNo int     `json:"better_pick_no"`
			BetterPoints float64 `json:"better_points"`
			Regret       float64 `json:"regret"`
		} `json:"biggest_miss"`
	} `json:"misses"`
	Total     int    `json:"total"`
	Truncated bool   `json:"truncated"`
	Note      string `json:"note"`
}

func callDraftReport(t *testing.T, cs *mcp.ClientSession, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	defer cancel()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_draft_report", Arguments: args})
	if err != nil {
		t.Fatalf("CallTool(get_draft_report, %v): %v", args, err)
	}
	return res
}

func decodeDraftReport(t *testing.T, res *mcp.CallToolResult) draftReportResult {
	t.Helper()
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	var out draftReportResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode structured content %s: %v", raw, err)
	}
	return out
}

// mostDraftedKeys renders rows as "player managers/times seasons by".
func mostDraftedKeys(r draftReportResult) []string {
	var keys []string
	for _, p := range r.MostDrafted {
		keys = append(keys, fmt.Sprintf("%s %d/%d %v %v", p.Player, p.Managers, p.Times, p.Seasons, p.DraftedBy))
	}
	return keys
}

// lateHitKeys renders rows as "manager hits/late rate [player pos rank points (season rd pick)]".
func lateHitKeys(r draftReportResult) []string {
	var keys []string
	for _, m := range r.LateHits {
		var hits []string
		for _, h := range m.HitList {
			hits = append(hits, fmt.Sprintf("%s %s%d %.1f (%d r%d p%d)",
				h.Player, h.Position, h.FinishRank, h.Points, h.Season, h.Round, h.PickNo))
		}
		keys = append(keys, fmt.Sprintf("%s %d/%d %.3f %v", m.Manager, m.Hits, m.LatePicks, m.HitRate, hits))
	}
	return keys
}

func ptr(v int) *int { return &v }

func intOrNil(p *int) string {
	if p == nil {
		return "nil"
	}
	return fmt.Sprint(*p)
}

// Expected values: the "Draft analysis" block of testdata/fixture.sql.
func TestGetDraftReportMostDrafted(t *testing.T) {
	cs := connectFixture(t)

	tests := []struct {
		name          string
		args          map[string]any
		want          []string
		wantTotal     int
		wantTruncated bool
	}{
		{
			// 11 non-keeper players; the default limit of 10 drops the last by name.
			name: "default: keepers left out, limit 10",
			args: map[string]any{"report": "most_drafted"},
			want: []string{
				"Ryan Runner 2/2 [2025 2026] [Michael Chris]",
				"Quinn Passer 1/2 [2025 2026] [Dave Dave]",
				"Larry Late 1/1 [2025] [Dave]",
				"Quentin Arm 1/1 [2025] [Daniel]",
				"Quincy Backup 1/1 [2025] [Chris]",
				"Rex Rusher 1/1 [2025] [Chris]",
				"Ricky Reserve 1/1 [2025] [Dave]",
				"Wally Wideout 1/1 [2025] [Daniel]",
				"Walt Slot 1/1 [2025] [Michael]",
				"Wes Late 1/1 [2025] [Daniel]",
			},
			wantTotal:     11,
			wantTruncated: true,
		},
		{
			// Sam Keeper (Michael 2025 and 2026) ties Quinn on 1/2 and follows by name.
			name: "include_keepers adds Sam Keeper and Kyle Kept",
			args: map[string]any{"report": "most_drafted", "include_keepers": true, "limit": 3},
			want: []string{
				"Ryan Runner 2/2 [2025 2026] [Michael Chris]",
				"Quinn Passer 1/2 [2025 2026] [Dave Dave]",
				"Sam Keeper 1/2 [2025 2026] [Michael Michael]",
			},
			wantTotal:     13,
			wantTruncated: true,
		},
		{
			// 2026 alone: Quinn (Dave) and Ryan (Chris) once each, by name.
			name: "one season",
			args: map[string]any{"report": "most_drafted", "season_from": 2026, "season_to": 2026},
			want: []string{
				"Quinn Passer 1/1 [2026] [Dave]",
				"Ryan Runner 1/1 [2026] [Chris]",
			},
			wantTotal: 2,
		},
		{
			// position is case-insensitive.
			name: "position filter",
			args: map[string]any{"report": "most_drafted", "position": "qb"},
			want: []string{
				"Quinn Passer 1/2 [2025 2026] [Dave Dave]",
				"Quentin Arm 1/1 [2025] [Daniel]",
				"Quincy Backup 1/1 [2025] [Chris]",
			},
			wantTotal: 3,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := callDraftReport(t, cs, tt.args)
			if res.IsError {
				t.Fatalf("IsError = true: %s", resultText(res))
			}
			got := decodeDraftReport(t, res)
			if got.Report != "most_drafted" {
				t.Errorf("report = %q, want most_drafted", got.Report)
			}
			if keys := mostDraftedKeys(got); !slices.Equal(keys, tt.want) {
				t.Errorf("most_drafted:\n got  %q\n want %q", keys, tt.want)
			}
			if got.Total != tt.wantTotal || got.Truncated != tt.wantTruncated {
				t.Errorf("total = %d, truncated = %t; want %d, %t", got.Total, got.Truncated, tt.wantTotal, tt.wantTruncated)
			}
			if tt.wantTruncated && !strings.Contains(got.Note, "limit") {
				t.Errorf("note = %q, want it to say rows were cut and how to see more (limit)", got.Note)
			}
			if len(got.LateHits) != 0 {
				t.Errorf("late_hits has %d rows in a most_drafted report", len(got.LateHits))
			}
		})
	}
}

func TestGetDraftReportMostDraftedFilters(t *testing.T) {
	cs := connectFixture(t)
	got := decodeDraftReport(t, callDraftReport(t, cs, map[string]any{"report": "most_drafted", "position": "rb"}))
	f := got.Filters
	if f.Position != "RB" || f.IncludeKeepers || f.Limit != 10 || f.SeasonFrom != nil || f.SeasonTo != nil {
		t.Errorf("filters = %+v, want position RB, include_keepers false, limit 10, no seasons", f)
	}
	if f.AfterRound != nil || f.HitRank != nil {
		t.Errorf("filters after_round = %s, hit_rank = %s; want both absent outside late_hits",
			intOrNil(f.AfterRound), intOrNil(f.HitRank))
	}
	if len(got.MostDrafted) == 0 {
		t.Fatal("most_drafted is empty, want Ryan Runner first")
	}
	if got.MostDrafted[0].PlayerID != "p_ryan" || got.MostDrafted[0].Position != "RB" {
		t.Errorf("first row = %+v, want p_ryan at RB", got.MostDrafted[0])
	}
}

func TestGetDraftReportLateHits(t *testing.T) {
	cs := connectFixture(t)

	tests := []struct {
		name           string
		args           map[string]any
		want           []string
		wantAfterRound int
		wantHitRank    *int
	}{
		{
			// Round 3 of 2025: Larry RB1 and Wes WR1 are top 2; Quincy is QB3.
			// Michael's round-3 pick is a keeper. Daniel and Dave tie: name order.
			// Larry's 75 = 30 for Dave + 45 for Chris (any roster).
			name: "2025, after round 2, top 2",
			args: map[string]any{"report": "late_hits", "season_from": 2025, "season_to": 2025, "after_round": 2, "hit_rank": 2},
			want: []string{
				"Daniel 1/1 1.000 [Wes Late WR1 55.0 (2025 r3 p11)]",
				"Dave 1/1 1.000 [Larry Late RB1 75.0 (2025 r3 p10)]",
				"Chris 0/1 0.000 []",
			},
			wantAfterRound: 2,
			wantHitRank:    ptr(2),
		},
		{
			// hit_rank omitted: the draft's 4 teams, so Quincy's QB3 is a hit too.
			name: "hit_rank defaults to teams",
			args: map[string]any{"report": "late_hits", "after_round": 2},
			want: []string{
				"Chris 1/1 1.000 [Quincy Backup QB3 30.0 (2025 r3 p12)]",
				"Daniel 1/1 1.000 [Wes Late WR1 55.0 (2025 r3 p11)]",
				"Dave 1/1 1.000 [Larry Late RB1 75.0 (2025 r3 p10)]",
			},
			wantAfterRound: 2,
		},
		{
			name:           "position filter",
			args:           map[string]any{"report": "late_hits", "after_round": 2, "hit_rank": 2, "position": "RB"},
			want:           []string{"Dave 1/1 1.000 [Larry Late RB1 75.0 (2025 r3 p10)]"},
			wantAfterRound: 2,
			wantHitRank:    ptr(2),
		},
		{
			// 2026 rounds 2-3 hold only keepers. With them: Sam Keeper (65) is RB1 ahead
			// of Ryan Runner (0); Kyle Kept is the only WR but never scored, and a pick
			// with no points is never a hit.
			name: "keepers count when included",
			args: map[string]any{"report": "late_hits", "season_from": 2026, "after_round": 1, "hit_rank": 2, "include_keepers": true},
			want: []string{
				"Michael 1/1 1.000 [Sam Keeper RB1 65.0 (2026 r2 p8)]",
				"Dave 0/1 0.000 []",
			},
			wantAfterRound: 1,
			wantHitRank:    ptr(2),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := callDraftReport(t, cs, tt.args)
			if res.IsError {
				t.Fatalf("IsError = true: %s", resultText(res))
			}
			got := decodeDraftReport(t, res)
			if keys := lateHitKeys(got); !slices.Equal(keys, tt.want) {
				t.Errorf("late_hits:\n got  %q\n want %q", keys, tt.want)
			}
			if got.Total != len(tt.want) || got.Truncated {
				t.Errorf("total = %d, truncated = %t; want %d, false", got.Total, got.Truncated, len(tt.want))
			}
			if got.Filters.AfterRound == nil || *got.Filters.AfterRound != tt.wantAfterRound {
				t.Errorf("filters.after_round = %s, want %d", intOrNil(got.Filters.AfterRound), tt.wantAfterRound)
			}
			if intOrNil(got.Filters.HitRank) != intOrNil(tt.wantHitRank) {
				t.Errorf("filters.hit_rank = %s, want %s", intOrNil(got.Filters.HitRank), intOrNil(tt.wantHitRank))
			}
			if len(got.MostDrafted) != 0 {
				t.Errorf("most_drafted has %d rows in a late_hits report", len(got.MostDrafted))
			}
		})
	}
}

// The fixture's drafts have 3 rounds, so the default after_round of 8 leaves no
// late picks: an empty answer with a note, not an error.
func TestGetDraftReportLateHitsDefaultRound(t *testing.T) {
	cs := connectFixture(t)
	res := callDraftReport(t, cs, map[string]any{"report": "late_hits"})
	if res.IsError {
		t.Fatalf("IsError = true: %s", resultText(res))
	}
	got := decodeDraftReport(t, res)
	if len(got.LateHits) != 0 || got.Total != 0 {
		t.Errorf("late_hits = %q (total %d), want none", lateHitKeys(got), got.Total)
	}
	if got.Filters.AfterRound == nil || *got.Filters.AfterRound != 8 {
		t.Errorf("filters.after_round = %s, want the default 8", intOrNil(got.Filters.AfterRound))
	}
	if !strings.Contains(got.Note, "after_round") {
		t.Errorf("note = %q, want it to suggest a lower after_round", got.Note)
	}
}

// fixtureWithKicker is the fixture plus a test-only 2026 round-3 kicker: Chris
// takes Kenny Kicker at pick 12, and he scores 9 for Chris in 2026 W1.
// fixture.sql is unchanged.
func fixtureWithKicker(t *testing.T) *sql.DB {
	t.Helper()
	db := testutil.OpenFixture(t)
	for _, stmt := range []string{
		`INSERT INTO players (player_id, full_name, first_name, last_name, position, nfl_team, status, active)
		 VALUES ('p_kick', 'Kenny Kicker', 'Kenny', 'Kicker', 'K', 'TOR', 'Active', 1)`,
		`INSERT INTO draft_picks (draft_id, pick_no, league_id, round, draft_slot, pick_in_round, roster_id,
		                          picked_by_user_id, manager_id, player_id, is_keeper,
		                          player_name_snapshot, position_snapshot, nfl_team_snapshot)
		 VALUES ('D2026', 12, 'L2026', 3, 4, 4, 4, 'u_chris', 'mgr_chris', 'p_kick', 0, 'Kenny Kicker', 'K', 'TOR')`,
		`INSERT INTO team_week_players (league_id, week, roster_id, player_id, points, is_starter)
		 VALUES ('L2026', 1, 4, 'p_kick', 9.0, 1)`,
	} {
		if _, err := db.ExecContext(t.Context(), stmt); err != nil {
			t.Fatalf("insert kicker: %v", err)
		}
	}
	return db
}

// Kickers and defenses are drafted late by nearly everyone and few are drafted,
// so late_hits leaves them out unless position names one. Other reports keep them.
func TestGetDraftReportLateHitsKickersAndDefenses(t *testing.T) {
	cs := connectDB(t, fixtureWithKicker(t), mcpserver.Deps{})

	// 2026 round 3 holds Kyle Kept (keeper) and Kenny Kicker: nothing is left.
	got := decodeDraftReport(t, callDraftReport(t, cs, map[string]any{
		"report": "late_hits", "season_from": 2026, "after_round": 2,
	}))
	if keys := lateHitKeys(got); len(keys) != 0 {
		t.Errorf("late_hits = %q, want none (the kicker is left out)", keys)
	}
	if !slices.Equal(got.Filters.ExcludedPositions, []string{"K", "DEF"}) {
		t.Errorf("filters.excluded_positions = %v, want [K DEF]", got.Filters.ExcludedPositions)
	}

	// Asked for by position, the only drafted kicker is K1.
	got = decodeDraftReport(t, callDraftReport(t, cs, map[string]any{
		"report": "late_hits", "season_from": 2026, "after_round": 2, "position": "k",
	}))
	if keys, want := lateHitKeys(got), []string{"Chris 1/1 1.000 [Kenny Kicker K1 9.0 (2026 r3 p12)]"}; !slices.Equal(keys, want) {
		t.Errorf("late_hits with position K:\n got  %q\n want %q", keys, want)
	}
	if len(got.Filters.ExcludedPositions) != 0 {
		t.Errorf("filters.excluded_positions = %v, want none when position is given", got.Filters.ExcludedPositions)
	}

	// most_drafted is not about hits: the kicker stays.
	got = decodeDraftReport(t, callDraftReport(t, cs, map[string]any{
		"report": "most_drafted", "season_from": 2026,
	}))
	if keys := mostDraftedKeys(got); !slices.Contains(keys, "Kenny Kicker 1/1 [2026] [Chris]") {
		t.Errorf("most_drafted = %q, want Kenny Kicker in it", keys)
	}
	if len(got.Filters.ExcludedPositions) != 0 {
		t.Errorf("most_drafted filters.excluded_positions = %v, want none", got.Filters.ExcludedPositions)
	}
}

func TestGetDraftReportInvalidInput(t *testing.T) {
	cs := connectFixture(t)
	tests := []struct {
		name     string
		args     map[string]any
		wantText []string
	}{
		// The SDK rejects a missing required input before the handler runs, so only
		// the field is named; a blank report reaches the handler, which lists the reports.
		{"missing report", map[string]any{}, []string{"report"}},
		{"blank report", map[string]any{"report": " "}, []string{"report", "most_drafted", "late_hits"}},
		{"unknown report", map[string]any{"report": "nope"}, []string{"nope", "most_drafted", "late_hits", "position_value", "misses"}},
		{"after_round 0", map[string]any{"report": "late_hits", "after_round": 0}, []string{"after_round"}},
		{"hit_rank 0", map[string]any{"report": "late_hits", "hit_rank": 0}, []string{"hit_rank"}},
		{"seasons reversed", map[string]any{"report": "most_drafted", "season_from": 2026, "season_to": 2025}, []string{"season_from", "season_to"}},
		{"unknown position", map[string]any{"report": "most_drafted", "position": "XX"}, []string{"XX", "QB", "DEF"}},
		{"limit 0", map[string]any{"report": "most_drafted", "limit": 0}, []string{"limit", "100"}},
		{"limit 101", map[string]any{"report": "most_drafted", "limit": 101}, []string{"limit", "100"}},
		{"position_value seasons reversed", map[string]any{"report": "position_value", "season_from": 2026, "season_to": 2025}, []string{"season_from", "season_to"}},
		{"misses unknown position", map[string]any{"report": "misses", "position": "XX"}, []string{"XX", "QB", "DEF"}},
		{"misses limit 0", map[string]any{"report": "misses", "limit": 0}, []string{"limit", "100"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := callDraftReport(t, cs, tt.args)
			if !res.IsError {
				t.Fatalf("IsError = false, want true")
			}
			text := resultText(res)
			for _, w := range tt.wantText {
				if !strings.Contains(text, w) {
					t.Errorf("error text %q does not mention %q", text, w)
				}
			}
		})
	}
}

func TestGetDraftReportListed(t *testing.T) {
	cs := connectFixture(t)
	tool := listedTool(t, cs, "get_draft_report")
	for _, w := range []string{"any league roster", "unrostered", "after_round", "hit_rank", "Example:",
		"position_value", "expected", "misses", "regret", "drafted later"} {
		if !strings.Contains(strings.ToLower(tool.Description), strings.ToLower(w)) {
			t.Errorf("description does not mention %q", w)
		}
	}
}

// positionValueKeys renders rows as "position manager picks total avg".
func positionValueKeys(r draftReportResult) []string {
	var keys []string
	for _, v := range r.PositionValue {
		keys = append(keys, fmt.Sprintf("%s %s %d %.1f %.2f", v.Position, v.Manager, v.Picks, v.TotalDelta, v.AvgDelta))
	}
	return keys
}

// missesKeys renders rows as "manager misses/picks rate regret perPick biggest", where
// biggest is "player points (season rRound pPick) -> better points (pPick) = regret".
func missesKeys(r draftReportResult) []string {
	var keys []string
	for _, m := range r.Misses {
		biggest := "-"
		if b := m.BiggestMiss; b != nil {
			biggest = fmt.Sprintf("%s %.1f (%d r%d p%d) -> %s %.1f (p%d) = %.1f",
				b.Player, b.Points, b.Season, b.Round, b.PickNo, b.BetterPlayer, b.BetterPoints, b.BetterPickNo, b.Regret)
		}
		keys = append(keys, fmt.Sprintf("%s %d/%d %.3f %.1f %.2f %s",
			m.Manager, m.Misses, m.Picks, m.MissRate, m.TotalRegret, m.RegretPerPick, biggest))
	}
	return keys
}

// Expected values: "Position value (S5)" in the Draft analysis block of testdata/fixture.sql.
func TestGetDraftReportPositionValue(t *testing.T) {
	cs := connectFixture(t)

	// 2025 rows, keepers left out: expected = points of the k-th best finisher.
	//   RB: Ryan 60-75 = -15 | Rex 30-60 = -30 | Ricky 40-40 = 0 | Larry 75-30 = +45
	//   QB: Quinn 90-90, Quentin 70-70, Quincy 30-30: all 0
	//   WR: Wally 50-55 = -5 | Willy 45-50 = -5 | Walt 20-45 = -25 | Wes 55-20 = +35
	wr2025 := []string{
		"WR Daniel 2 30.0 15.00",
		"WR Chris 1 -5.0 -5.00",
		"WR Michael 1 -25.0 -25.00",
	}
	qb2025 := []string{
		"QB Chris 1 0.0 0.00",
		"QB Daniel 1 0.0 0.00",
		"QB Dave 1 0.0 0.00",
	}

	tests := []struct {
		name          string
		args          map[string]any
		want          []string
		wantTotal     int
		wantTruncated bool
	}{
		{
			name: "2025",
			args: map[string]any{"report": "position_value", "season_from": 2025, "season_to": 2025},
			want: slices.Concat(qb2025, []string{
				"RB Dave 2 45.0 22.50",
				"RB Michael 1 -15.0 -15.00",
				"RB Chris 1 -30.0 -30.00",
			}, wr2025),
			wantTotal: 9,
		},
		{
			// 2026 adds two picks that are alone at their position and scored 0, so their
			// delta is 0: Quinn (Dave QB) and Ryan (Chris RB). Chris RB is -30 / 2 = -15,
			// tying Michael's -15: name order.
			name: "every season adds up across seasons",
			args: map[string]any{"report": "position_value"},
			want: slices.Concat([]string{
				"QB Chris 1 0.0 0.00",
				"QB Daniel 1 0.0 0.00",
				"QB Dave 2 0.0 0.00",
				"RB Dave 2 45.0 22.50",
				"RB Chris 2 -30.0 -15.00",
				"RB Michael 1 -15.0 -15.00",
			}, wr2025),
			wantTotal: 9,
		},
		{
			// position is case-insensitive.
			name:      "position filter",
			args:      map[string]any{"report": "position_value", "season_from": 2025, "season_to": 2025, "position": "wr"},
			want:      wr2025,
			wantTotal: 3,
		},
		{
			// Sam Keeper (Michael, pick 9, 15+20+10 = 45) joins the 2025 RBs.
			// RB finish 75, 60, 45, 40, 30; draft order Ryan, Rex, Ricky, Sam, Larry:
			//   Ryan 60-75 = -15 | Rex 30-60 = -30 | Ricky 40-45 = -5 | Sam 45-40 = +5 | Larry 75-30 = +45
			//   Dave (-5+45)/2 = +20, Michael (-15+5)/2 = -5, Chris -30.
			name: "keepers shift the expectations when included",
			args: map[string]any{"report": "position_value", "season_from": 2025, "season_to": 2025, "include_keepers": true},
			want: slices.Concat(qb2025, []string{
				"RB Dave 2 40.0 20.00",
				"RB Michael 2 -10.0 -5.00",
				"RB Chris 1 -30.0 -30.00",
			}, wr2025),
			wantTotal: 9,
		},
		{
			name:          "limit cuts rows",
			args:          map[string]any{"report": "position_value", "season_from": 2025, "season_to": 2025, "limit": 2},
			want:          qb2025[:2],
			wantTotal:     9,
			wantTruncated: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := callDraftReport(t, cs, tt.args)
			if res.IsError {
				t.Fatalf("IsError = true: %s", resultText(res))
			}
			got := decodeDraftReport(t, res)
			if got.Report != "position_value" {
				t.Errorf("report = %q, want position_value", got.Report)
			}
			if keys := positionValueKeys(got); !slices.Equal(keys, tt.want) {
				t.Errorf("position_value:\n got  %q\n want %q", keys, tt.want)
			}
			if got.Total != tt.wantTotal || got.Truncated != tt.wantTruncated {
				t.Errorf("total = %d, truncated = %t; want %d, %t", got.Total, got.Truncated, tt.wantTotal, tt.wantTruncated)
			}
			if tt.wantTruncated && !strings.Contains(got.Note, "limit") {
				t.Errorf("note = %q, want it to say rows were cut and how to see more (limit)", got.Note)
			}
			if len(got.MostDrafted) != 0 || len(got.LateHits) != 0 || len(got.Misses) != 0 {
				t.Errorf("other reports have rows in a position_value report: %d most_drafted, %d late_hits, %d misses",
					len(got.MostDrafted), len(got.LateHits), len(got.Misses))
			}
			f := got.Filters
			if f.AfterRound != nil || f.HitRank != nil || len(f.ExcludedPositions) != 0 {
				t.Errorf("filters after_round = %s, hit_rank = %s, excluded_positions = %v; want none outside late_hits",
					intOrNil(f.AfterRound), intOrNil(f.HitRank), f.ExcludedPositions)
			}
		})
	}
	// Manager ids, not only names, identify the rows.
	got := decodeDraftReport(t, callDraftReport(t, cs, map[string]any{"report": "position_value", "position": "RB", "limit": 1}))
	if len(got.PositionValue) != 1 || got.PositionValue[0].ManagerID != "mgr_dave" {
		t.Errorf("first RB row = %+v, want mgr_dave", got.PositionValue)
	}
}

// Expected values: "Misses (S5)" in the Draft analysis block of testdata/fixture.sql.
func TestGetDraftReportMisses(t *testing.T) {
	cs := connectFixture(t)

	// 2025, keepers left out: regret = best later same-position pick's points - this pick's.
	//   Ryan->Larry 15, Rex->Larry 45, Ricky->Larry 35, Wally->Wes 5, Willy->Wes 10, Walt->Wes 35.
	michael := "Michael 2/2 1.000 50.0 25.00 Walt Slot 20.0 (2025 r2 p8) -> Wes Late 55.0 (p11) = 35.0"
	daniel := "Daniel 1/3 0.333 5.0 1.67 Wally Wideout 50.0 (2025 r1 p3) -> Wes Late 55.0 (p11) = 5.0"
	chrisBiggest := "Rex Rusher 30.0 (2025 r1 p4) -> Larry Late 75.0 (p10) = 45.0"
	daveBiggest := "Ricky Reserve 40.0 (2025 r2 p7) -> Larry Late 75.0 (p10) = 35.0"

	tests := []struct {
		name string
		args map[string]any
		want []string
	}{
		{
			// Michael 50/2 = 25.00 | Chris 55/3 = 18.33 | Dave 35/3 = 11.67 | Daniel 5/3 = 1.67
			name: "2025",
			args: map[string]any{"report": "misses", "season_from": 2025, "season_to": 2025},
			want: []string{
				michael,
				"Chris 2/3 0.667 55.0 18.33 " + chrisBiggest,
				"Dave 1/3 0.333 35.0 11.67 " + daveBiggest,
				daniel,
			},
		},
		{
			// 2026 adds one pick each for Chris (Ryan) and Dave (Quinn), alone at their
			// position, so no misses: Chris 55/4 = 13.75, Dave 35/4 = 8.75.
			name: "every season",
			args: map[string]any{"report": "misses"},
			want: []string{
				michael,
				"Chris 2/4 0.500 55.0 13.75 " + chrisBiggest,
				"Dave 1/4 0.250 35.0 8.75 " + daveBiggest,
				daniel,
			},
		},
		{
			// Sam Keeper (Michael, pick 9, 45) is outscored by Larry (pick 10, 75): 30.
			// Ricky's regret is still against Larry, not Sam. Michael 80/3 = 26.67.
			name: "keepers count when included",
			args: map[string]any{"report": "misses", "season_from": 2025, "season_to": 2025, "include_keepers": true},
			want: []string{
				"Michael 3/3 1.000 80.0 26.67 Walt Slot 20.0 (2025 r2 p8) -> Wes Late 55.0 (p11) = 35.0",
				"Chris 2/3 0.667 55.0 18.33 " + chrisBiggest,
				"Dave 1/3 0.333 35.0 11.67 " + daveBiggest,
				daniel,
			},
		},
		{
			// Every QB outscored the QBs drafted after him: no misses, no biggest miss.
			name: "position with no misses",
			args: map[string]any{"report": "misses", "season_from": 2025, "season_to": 2025, "position": "QB"},
			want: []string{
				"Chris 0/1 0.000 0.0 0.00 -",
				"Daniel 0/1 0.000 0.0 0.00 -",
				"Dave 0/1 0.000 0.0 0.00 -",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := callDraftReport(t, cs, tt.args)
			if res.IsError {
				t.Fatalf("IsError = true: %s", resultText(res))
			}
			got := decodeDraftReport(t, res)
			if got.Report != "misses" {
				t.Errorf("report = %q, want misses", got.Report)
			}
			if keys := missesKeys(got); !slices.Equal(keys, tt.want) {
				t.Errorf("misses:\n got  %q\n want %q", keys, tt.want)
			}
			if got.Total != len(tt.want) || got.Truncated {
				t.Errorf("total = %d, truncated = %t; want %d, false", got.Total, got.Truncated, len(tt.want))
			}
			if len(got.MostDrafted) != 0 || len(got.LateHits) != 0 || len(got.PositionValue) != 0 {
				t.Errorf("other reports have rows in a misses report: %d most_drafted, %d late_hits, %d position_value",
					len(got.MostDrafted), len(got.LateHits), len(got.PositionValue))
			}
		})
	}
}

// A season with no drafts is an empty answer with a note, not an error.
func TestGetDraftReportPositionValueAndMissesEmpty(t *testing.T) {
	cs := connectFixture(t)
	for _, report := range []string{"position_value", "misses"} {
		t.Run(report, func(t *testing.T) {
			res := callDraftReport(t, cs, map[string]any{"report": report, "season_from": 2030})
			if res.IsError {
				t.Fatalf("IsError = true: %s", resultText(res))
			}
			got := decodeDraftReport(t, res)
			if got.Report != report {
				t.Errorf("report = %q, want %s", got.Report, report)
			}
			if got.Total != 0 || len(got.PositionValue) != 0 || len(got.Misses) != 0 {
				t.Errorf("total = %d, want no rows", got.Total)
			}
			if !strings.Contains(got.Note, "season") {
				t.Errorf("note = %q, want it to point at season_from/season_to", got.Note)
			}
		})
	}
}
