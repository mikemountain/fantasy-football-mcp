package analytics_test

import (
	"fmt"
	"slices"
	"testing"

	"ffmcp/internal/analytics"
	"ffmcp/internal/testutil"
)

// draftValueKey renders a pick as "season pick round manager player pos keeper points weeks".
func draftValueKey(v analytics.DraftPickValue) string {
	return fmt.Sprintf("%d %d r%d %s %s %s k%t %.1f w%d",
		v.Season, v.PickNo, v.Round, v.ManagerName, v.PlayerName, v.Position, v.IsKeeper, v.Points, v.WeeksRostered)
}

// Expected values: the "Draft analysis" block of testdata/fixture.sql.
func TestListDraftPickValues(t *testing.T) {
	repo, err := analytics.New(testutil.OpenFixture(t), "")
	if err != nil {
		t.Fatalf("analytics.New: %v", err)
	}
	got, err := repo.ListDraftPickValues(t.Context())
	if err != nil {
		t.Fatalf("ListDraftPickValues: %v", err)
	}

	var keys []string
	for _, v := range got {
		keys = append(keys, draftValueKey(v))
	}
	want := []string{
		"2025 1 r1 Michael Ryan Runner RB kfalse 60.0 w1", // the 12 in the W4 playoff do not count
		"2025 2 r1 Dave Quinn Passer QB kfalse 90.0 w1",
		"2025 3 r1 Daniel Wally Wideout WR kfalse 50.0 w1",
		"2025 4 r1 Chris Rex Rusher RB kfalse 30.0 w1",
		"2025 5 r2 Chris Willy Wing WR kfalse 45.0 w1",
		"2025 6 r2 Daniel Quentin Arm QB kfalse 70.0 w1",
		"2025 7 r2 Dave Ricky Reserve RB kfalse 40.0 w1",
		"2025 8 r2 Michael Walt Slot WR kfalse 20.0 w1",
		"2025 9 r3 Michael Sam Keeper RB ktrue 45.0 w3", // 15 + 20 + 10; W4 playoff 12 excluded
		"2025 10 r3 Dave Larry Late RB kfalse 75.0 w2",  // 30 for Dave (W1, bench) + 45 for Chris (W2)
		"2025 11 r3 Daniel Wes Late WR kfalse 55.0 w1",
		"2025 12 r3 Chris Quincy Backup QB kfalse 30.0 w1",
		"2026 2 r1 Dave Quinn Passer QB kfalse 0.0 w0", // no 2026 points
		"2026 4 r1 Chris Ryan Runner RB kfalse 0.0 w0",
		"2026 8 r2 Michael Sam Keeper RB ktrue 65.0 w3", // 18 + 22 + 25; PENDING W4 excluded
		"2026 10 r3 Dave Kyle Kept WR ktrue 0.0 w0",
	}
	if !slices.Equal(keys, want) {
		t.Errorf("ListDraftPickValues:\n got  %q\n want %q", keys, want)
	}

	// Fixture starting slots in both seasons: QB, RB, FLEX. FLEX counts for no
	// position, so WR has none.
	wantSlots := map[string]int{"QB": 1, "RB": 1, "WR": 0}
	for _, v := range got {
		if v.Teams != 4 {
			t.Errorf("%s: Teams = %d, want 4", draftValueKey(v), v.Teams)
		}
		if v.StarterSlots != wantSlots[v.Position] {
			t.Errorf("%s: StarterSlots = %d, want %d", draftValueKey(v), v.StarterSlots, wantSlots[v.Position])
		}
		if v.ManagerID == "" || v.PlayerID == "" || v.LeagueID == "" {
			t.Errorf("%s: empty id (manager %q, player %q, league %q)", draftValueKey(v), v.ManagerID, v.PlayerID, v.LeagueID)
		}
	}
}

// Slots are counted per league: a test-only second RB slot in 2025 gives 2025
// RBs 2 and leaves 2026 RBs at 1. Bench slots never count.
func TestListDraftPickValuesStarterSlotsPerSeason(t *testing.T) {
	db := testutil.OpenFixture(t)
	if _, err := db.ExecContext(t.Context(),
		`INSERT INTO league_roster_slots (league_id, slot_index, slot_type, is_starter) VALUES
		    ('L2025', 4, 'RB', 1), ('L2025', 5, 'WR', 0)`); err != nil {
		t.Fatalf("insert slots: %v", err)
	}
	repo, err := analytics.New(db, "")
	if err != nil {
		t.Fatalf("analytics.New: %v", err)
	}
	got, err := repo.ListDraftPickValues(t.Context())
	if err != nil {
		t.Fatalf("ListDraftPickValues: %v", err)
	}
	for _, v := range got {
		want := map[string]int{"QB": 1, "RB": 1, "WR": 0}[v.Position]
		if v.Season == 2025 && v.Position == "RB" {
			want = 2
		}
		if v.StarterSlots != want {
			t.Errorf("%s: StarterSlots = %d, want %d", draftValueKey(v), v.StarterSlots, want)
		}
	}
}

// The 2020 supplemental league is never part of draft analysis.
func TestListDraftPickValuesMainLeagueOnly(t *testing.T) {
	db := testutil.OpenFixture(t)
	for _, stmt := range []string{
		`INSERT INTO leagues (league_id, season, name, status, is_supplemental, total_rosters)
		 VALUES ('L2020S', 2020, 'Supplemental', 'complete', 1, 4)`,
		`INSERT INTO season_teams (league_id, roster_id, owner_user_id, manager_id, team_name)
		 VALUES ('L2020S', 1, 'u_mike_old', 'mgr_michael', 'Supp')`,
		`INSERT INTO drafts (draft_id, league_id, season, status, draft_type, rounds, teams)
		 VALUES ('D2020S', 'L2020S', 2020, 'complete', 'snake', 1, 4)`,
		`INSERT INTO draft_picks (draft_id, pick_no, league_id, round, draft_slot, pick_in_round, roster_id,
		                          picked_by_user_id, manager_id, player_id, is_keeper)
		 VALUES ('D2020S', 1, 'L2020S', 1, 1, 1, 1, 'u_mike_old', 'mgr_michael', 'p_ryan', 0)`,
	} {
		if _, err := db.ExecContext(t.Context(), stmt); err != nil {
			t.Fatalf("insert supplemental draft: %v", err)
		}
	}
	repo, err := analytics.New(db, "")
	if err != nil {
		t.Fatalf("analytics.New: %v", err)
	}
	got, err := repo.ListDraftPickValues(t.Context())
	if err != nil {
		t.Fatalf("ListDraftPickValues: %v", err)
	}
	if len(got) != 16 {
		t.Errorf("len = %d, want the fixture's 16 main-league picks", len(got))
	}
	for _, v := range got {
		if v.Season == 2020 {
			t.Errorf("supplemental pick returned: %s", draftValueKey(v))
		}
	}
}
