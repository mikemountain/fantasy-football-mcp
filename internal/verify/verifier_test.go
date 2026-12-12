package verify

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ffmcp/internal/config"
	"ffmcp/internal/db"
	"ffmcp/internal/normalize"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "verify_test.db")
	conn, err := db.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := db.Migrate(ctx, conn); err != nil {
		t.Fatalf("db.Migrate: %v", err)
	}
	return conn
}

func insertRaw(t *testing.T, conn *sql.DB, endpoint, payload string) {
	t.Helper()
	_, err := conn.Exec(`
		INSERT INTO raw_sleeper_payloads (endpoint, payload_json, sha256, is_immutable, fetched_at)
		VALUES (?, ?, 'deadbeef', 1, '2026-01-01T00:00:00Z')
		ON CONFLICT(endpoint) DO UPDATE SET payload_json = excluded.payload_json
	`, endpoint, payload)
	if err != nil {
		t.Fatalf("insert raw %s: %v", endpoint, err)
	}
}

// seedSyntheticLeagueDB builds a compact 3-season (2019 linked, 2020 supplemental, 2021 linked)
// 4-team league fixture normalized via normalize.Normalizer so all Silver + Bronze tables are realistic.
func seedSyntheticLeagueDB(t *testing.T) (*sql.DB, *config.Config, Options) {
	t.Helper()
	conn := openTestDB(t)

	cfg := &config.Config{
		RootLeagueID:          "L2021",
		SupplementalLeagueIDs: []string{"L2020"},
		ManagerAliases: map[string]string{
			"U_RAVI_OLD": "U_RAVI_MAIN",
		},
		DBPath: ":memory:",
	}

	insertRaw(t, conn, "/players/nfl", `{
		"P_QB1": {"player_id":"P_QB1","full_name":"QB One","position":"QB","fantasy_positions":["QB"],"team":"KC","status":"Active","active":true},
		"P_QB2": {"player_id":"P_QB2","full_name":"QB Two","position":"QB","fantasy_positions":["QB"],"team":"BUF","status":"Active","active":true},
		"P_RB1": {"player_id":"P_RB1","full_name":"RB One","position":"RB","fantasy_positions":["RB"],"team":"SF","status":"Active","active":true},
		"P_RB2": {"player_id":"P_RB2","full_name":"RB Two","position":"RB","fantasy_positions":["RB"],"team":"PHI","status":"Active","active":true},
		"P_RB3": {"player_id":"P_RB3","full_name":"RB Three","position":"RB","fantasy_positions":["RB"],"team":"DET","status":"Active","active":true},
		"P_WR1": {"player_id":"P_WR1","full_name":"WR One","position":"WR","fantasy_positions":["WR"],"team":"MIN","status":"Active","active":true},
		"P_WR2": {"player_id":"P_WR2","full_name":"WR Two","position":"WR","fantasy_positions":["WR"],"team":"CIN","status":"Active","active":true},
		"P_WR3": {"player_id":"P_WR3","full_name":"WR Three","position":"WR","fantasy_positions":["WR"],"team":"DAL","status":"Active","active":true}
	}`)

	type seasonSpec struct {
		id          string
		prevID      string
		season      string
		playoffType int
		r1Owner     string
		r1Display   string
		r4Owner     string
		r4Display   string
		hasKeeper   bool
		r1PointsW1  float64
		r2PointsW1  float64
		r3PointsW1  float64
		r4PointsW1  float64
		// Playoff week 2 scores: winners r1 vs r2, losers r3 vs r4
		r1PointsW2 float64
		r2PointsW2 float64
		r3PointsW2 float64
		r4PointsW2 float64
	}

	specs := []seasonSpec{
		{
			id: "L2019", prevID: "", season: "2019", playoffType: 1,
			r1Owner: "U_RAVI_MAIN", r1Display: "raviraaaj",
			r4Owner: "U_OLD_12", r4Display: "dirkpboom",
			hasKeeper:  false,
			r1PointsW1: 45, r2PointsW1: 35, r3PointsW1: 30, r4PointsW1: 20,
			r1PointsW2: 50, r2PointsW2: 40, r3PointsW2: 38, r4PointsW2: 28,
		},
		{
			// 2020 supplemental season with Toilet Bowl (playoff_type=0) and Ravi's alternate account!
			id: "L2020", prevID: "", season: "2020", playoffType: 0,
			r1Owner: "U_RAVI_OLD", r1Display: "raviraj1",
			r4Owner: "U_OLD_12", r4Display: "dirkpboom",
			hasKeeper:  false,
			r1PointsW1: 45, r2PointsW1: 35, r3PointsW1: 30, r4PointsW1: 20,
			r1PointsW2: 50, r2PointsW2: 40, r3PointsW2: 38, r4PointsW2: 28,
		},
		{
			// 2021 linked season with keeper picks and roster 4 (acting as franchise seat) transferred!
			id: "L2021", prevID: "L2019", season: "2021", playoffType: 1,
			r1Owner: "U_RAVI_MAIN", r1Display: "raviraaaj",
			r4Owner: "U_NEW_12", r4Display: "joecarrigan",
			hasKeeper:  true,
			r1PointsW1: 45, r2PointsW1: 35, r3PointsW1: 30, r4PointsW1: 20,
			r1PointsW2: 50, r2PointsW2: 40, r3PointsW2: 38, r4PointsW2: 28,
		},
	}

	for _, sp := range specs {
		prevJSON := "null"
		if sp.prevID != "" {
			prevJSON = fmt.Sprintf("%q", sp.prevID)
		}
		insertRaw(t, conn, "/league/"+sp.id, fmt.Sprintf(`{
			"league_id": %q,
			"season": %q,
			"name": "Test League %s",
			"status": "complete",
			"previous_league_id": %s,
			"total_rosters": 4,
			"roster_positions": ["QB", "RB", "BN"],
			"scoring_settings": {"pass_td": 4.0},
			"settings": {"type": 1, "start_week": 1, "playoff_week_start": 2, "leg": 2, "playoff_teams": 2, "playoff_type": %d}
		}`, sp.id, sp.season, sp.season, prevJSON, sp.playoffType))

		insertRaw(t, conn, "/league/"+sp.id+"/users", fmt.Sprintf(`[
			{"user_id": %q, "display_name": %q, "is_owner": true, "metadata": {"team_name": "Team 1"}},
			{"user_id": "U2", "display_name": "user2", "is_owner": false, "metadata": {"team_name": "Team 2"}},
			{"user_id": "U3", "display_name": "user3", "is_owner": false, "metadata": {"team_name": "Team 3"}},
			{"user_id": %q, "display_name": %q, "is_owner": false, "metadata": {"team_name": "Team 4"}}
		]`, sp.r1Owner, sp.r1Display, sp.r4Owner, sp.r4Display))

		insertRaw(t, conn, "/league/"+sp.id+"/rosters", fmt.Sprintf(`[
			{"roster_id": 1, "owner_id": %q, "settings": {"wins": 1, "losses": 0, "ties": 0, "fpts": %d, "fpts_decimal": 0, "fpts_against": %d, "fpts_against_decimal": 0, "ppts": %d, "ppts_decimal": 0}},
			{"roster_id": 2, "owner_id": "U2", "settings": {"wins": 0, "losses": 1, "ties": 0, "fpts": %d, "fpts_decimal": 0, "fpts_against": %d, "fpts_against_decimal": 0, "ppts": %d, "ppts_decimal": 0}},
			{"roster_id": 3, "owner_id": "U3", "settings": {"wins": 1, "losses": 0, "ties": 0, "fpts": %d, "fpts_decimal": 0, "fpts_against": %d, "fpts_against_decimal": 0, "ppts": %d, "ppts_decimal": 0}},
			{"roster_id": 4, "owner_id": %q, "settings": {"wins": 0, "losses": 1, "ties": 0, "fpts": %d, "fpts_decimal": 0, "fpts_against": %d, "fpts_against_decimal": 0, "ppts": %d, "ppts_decimal": 0}}
		]`,
			sp.r1Owner, int(sp.r1PointsW1), int(sp.r2PointsW1), int(sp.r1PointsW1),
			int(sp.r2PointsW1), int(sp.r1PointsW1), int(sp.r2PointsW1),
			int(sp.r3PointsW1), int(sp.r4PointsW1), int(sp.r3PointsW1),
			sp.r4Owner, int(sp.r4PointsW1), int(sp.r3PointsW1), int(sp.r4PointsW1),
		))

		// Winners bracket: r1 vs r2 in round 1 (week 2), r1 wins.
		insertRaw(t, conn, "/league/"+sp.id+"/winners_bracket", `[
			{"m": 1, "r": 1, "p": 1, "t1": 1, "t2": 2, "w": 1, "l": 2}
		]`)

		// Losers bracket: r3 (38) vs r4 (28) in round 1 (week 2).
		// If playoff_type == 0 (Toilet Bowl), r4 loses and is recorded as "w" (advances to 4th place);
		// If playoff_type == 1 (Consolation), r3 wins and is recorded as "w" (3rd place).
		if sp.playoffType == 0 {
			insertRaw(t, conn, "/league/"+sp.id+"/losers_bracket", `[
				{"m": 1, "r": 1, "p": 1, "t1": 3, "t2": 4, "w": 4, "l": 3}
			]`)
		} else {
			insertRaw(t, conn, "/league/"+sp.id+"/losers_bracket", `[
				{"m": 1, "r": 1, "p": 1, "t1": 3, "t2": 4, "w": 3, "l": 4}
			]`)
		}

		// Week 1 regular season matchups (QB + RB starters, bench player scores less).
		insertRaw(t, conn, "/league/"+sp.id+"/matchups/1", fmt.Sprintf(`[
			{"roster_id":1,"matchup_id":1,"points":%.2f,"starters":["P_QB1","P_RB1"],"starters_points":[25,20],"players":["P_QB1","P_RB1","P_RB3"],"players_points":{"P_QB1":25,"P_RB1":20,"P_RB3":5}},
			{"roster_id":2,"matchup_id":1,"points":%.2f,"starters":["P_QB2","P_RB2"],"starters_points":[20,15],"players":["P_QB2","P_RB2","P_WR1"],"players_points":{"P_QB2":20,"P_RB2":15,"P_WR1":3}},
			{"roster_id":3,"matchup_id":2,"points":%.2f,"starters":["P_QB1","P_RB1"],"starters_points":[18,12],"players":["P_QB1","P_RB1"],"players_points":{"P_QB1":18,"P_RB1":12}},
			{"roster_id":4,"matchup_id":2,"points":%.2f,"starters":["P_QB2","P_RB2"],"starters_points":[12,8],"players":["P_QB2","P_RB2"],"players_points":{"P_QB2":12,"P_RB2":8}}
		]`, sp.r1PointsW1, sp.r2PointsW1, sp.r3PointsW1, sp.r4PointsW1))

		// Week 2 playoff matchups.
		insertRaw(t, conn, "/league/"+sp.id+"/matchups/2", fmt.Sprintf(`[
			{"roster_id":1,"matchup_id":1,"points":%.2f,"starters":["P_QB1","P_RB1"],"starters_points":[30,20],"players":["P_QB1","P_RB1"],"players_points":{"P_QB1":30,"P_RB1":20}},
			{"roster_id":2,"matchup_id":1,"points":%.2f,"starters":["P_QB2","P_RB2"],"starters_points":[25,15],"players":["P_QB2","P_RB2"],"players_points":{"P_QB2":25,"P_RB2":15}},
			{"roster_id":3,"matchup_id":2,"points":%.2f,"starters":["P_QB1","P_RB1"],"starters_points":[22,16],"players":["P_QB1","P_RB1"],"players_points":{"P_QB1":22,"P_RB1":16}},
			{"roster_id":4,"matchup_id":2,"points":%.2f,"starters":["P_QB2","P_RB2"],"starters_points":[16,12],"players":["P_QB2","P_RB2"],"players_points":{"P_QB2":16,"P_RB2":12}}
		]`, sp.r1PointsW2, sp.r2PointsW2, sp.r3PointsW2, sp.r4PointsW2))

		// Draft: 1 round * 4 teams = 4 picks.
		draftID := "D_" + sp.id
		insertRaw(t, conn, "/league/"+sp.id+"/drafts", fmt.Sprintf(`[{"draft_id":%q,"league_id":%q,"season":%q,"status":"complete"}]`, draftID, sp.id, sp.season))
		insertRaw(t, conn, "/draft/"+draftID, fmt.Sprintf(`{
			"draft_id":%q,"league_id":%q,"season":%q,"status":"complete","type":"snake",
			"settings":{"rounds":1,"teams":4},
			"slot_to_roster_id":{"1":1,"2":2,"3":3,"4":4}
		}`, draftID, sp.id, sp.season))

		keeperVal := "null"
		if sp.hasKeeper {
			keeperVal = "true"
		}
		insertRaw(t, conn, "/draft/"+draftID+"/picks", fmt.Sprintf(`[
			{"draft_id":%q,"pick_no":1,"round":1,"draft_slot":1,"roster_id":1,"picked_by":%q,"player_id":"P_QB1","is_keeper":%s,"metadata":{"first_name":"QB","last_name":"One","position":"QB","team":"KC"}},
			{"draft_id":%q,"pick_no":2,"round":1,"draft_slot":2,"roster_id":2,"picked_by":"U2","player_id":"P_QB2","is_keeper":null,"metadata":{"first_name":"QB","last_name":"Two","position":"QB","team":"BUF"}},
			{"draft_id":%q,"pick_no":3,"round":1,"draft_slot":3,"roster_id":3,"picked_by":"U3","player_id":"P_RB1","is_keeper":null,"metadata":{"first_name":"RB","last_name":"One","position":"RB","team":"SF"}},
			{"draft_id":%q,"pick_no":4,"round":1,"draft_slot":4,"roster_id":4,"picked_by":%q,"player_id":"P_RB2","is_keeper":null,"metadata":{"first_name":"RB","last_name":"Two","position":"RB","team":"PHI"}}
		]`, draftID, sp.r1Owner, keeperVal, draftID, draftID, draftID, sp.r4Owner))

		// Transactions: both complete and failed waiver bids.
		insertRaw(t, conn, "/league/"+sp.id+"/transactions/1", fmt.Sprintf(`[
			{"transaction_id":"TX_C_%s","type":"waiver","status":"complete","leg":1,"creator":%q,"roster_ids":[1],"consenter_ids":[1],"adds":{"P_WR1":1},"drops":{"P_RB3":1},"settings":{"waiver_bid":10}},
			{"transaction_id":"TX_F_%s","type":"waiver","status":"failed","leg":1,"creator":"U2","roster_ids":[2],"consenter_ids":[2],"adds":{"P_WR1":2},"settings":{"waiver_bid":5}}
		]`, sp.id, sp.r1Owner, sp.id))
	}

	ctx := context.Background()
	norm, err := normalize.New(conn, cfg)
	if err != nil {
		t.Fatalf("normalize.New: %v", err)
	}
	if _, err := norm.NormalizeAll(ctx); err != nil {
		t.Fatalf("NormalizeAll: %v", err)
	}

	opts := Options{
		ExpectedLinkedSeasons:       []int{2019, 2021},
		ExpectedSupplementalSeasons: []int{2020},
		ExpectedTeamsPerSeason:      4,
		KeeperSeasons:               []int{2021},
		NonKeeperSeasons:            []int{2019, 2020},
		ScoreTolerance:              0.05,
		StarterSumTolerance:         0.05,
		OptimalLineupTolerance:      0.01,
		ExpectedAliasMerges: []AliasExpectation{
			{
				Name:    "raviraj alias merge",
				UserIDs: []string{"U_RAVI_OLD", "U_RAVI_MAIN"},
				DisplayNames: map[string]string{
					"U_RAVI_OLD":  "raviraj1",
					"U_RAVI_MAIN": "raviraaaj",
				},
				StartSeason: 2019,
				EndSeason:   2021,
			},
		},
		ExpectedFranchiseContinuity: []FranchiseContinuityExpectation{
			{
				RosterID: 4,
				Eras: []FranchiseEra{
					{Handle: "dirkpboom", StartSeason: 2019, EndSeason: 2020},
					{Handle: "joecarrigan", StartSeason: 2021, EndSeason: 2021},
				},
			},
		},
	}

	return conn, cfg, opts
}

func hasCode(cr *CheckResult, code string, status Status) bool {
	if cr == nil {
		return false
	}
	for _, f := range cr.Findings {
		if f.Code == code && f.Status == status {
			return true
		}
	}
	return false
}

func TestVerifyAllPassesCleanlyOnValidFixture(t *testing.T) {
	conn, cfg, opts := seedSyntheticLeagueDB(t)
	v, err := New(conn, cfg, WithOptions(opts))
	if err != nil {
		t.Fatalf("verify.New: %v", err)
	}
	rep, err := v.VerifyAll(context.Background())
	if err != nil {
		t.Fatalf("VerifyAll: %v", err)
	}
	if rep.Status != StatusPass || rep.FailCount != 0 || rep.WarnCount != 0 || rep.PassCount != 7 {
		t.Fatalf("expected clean 7/7 PASS report, got:\n%s", rep.FormatText())
	}
	if !strings.Contains(rep.FormatText(), "Verification PASS") {
		t.Errorf("unexpected FormatText output: %s", rep.FormatText())
	}
}

func TestCheckSeasonCoverageDetectsViolations(t *testing.T) {
	conn, cfg, opts := seedSyntheticLeagueDB(t)

	// Mark 2020 as non-supplemental and add an extra unnormalized raw league.
	if _, err := conn.Exec(`UPDATE leagues SET is_supplemental = 0 WHERE league_id = 'L2020'`); err != nil {
		t.Fatal(err)
	}
	insertRaw(t, conn, "/league/L_UNNORM", `{"league_id":"L_UNNORM","season":"2022","status":"complete"}`)

	// Expect a missing season (2022) as well.
	opts.ExpectedLinkedSeasons = append(opts.ExpectedLinkedSeasons, 2022)

	v, _ := New(conn, cfg, WithOptions(opts))
	rep, err := v.VerifyAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	cr := rep.CheckByID("season_coverage")
	if cr == nil || cr.Status != StatusFail {
		t.Fatalf("expected season_coverage FAIL, got %+v", cr)
	}
	for _, code := range []string{"WRONG_SUPPLEMENTAL_TAG", "UNNORMALIZED_RAW_LEAGUE", "MISSING_SEASON"} {
		if !hasCode(cr, code, StatusFail) {
			t.Errorf("expected finding %s (FAIL), got findings: %+v", code, cr.Findings)
		}
	}
}

func TestCheckIdentityContinuityDetectsDanglingAndAliasViolations(t *testing.T) {
	conn, cfg, opts := seedSyntheticLeagueDB(t)

	// Inject NULL manager_ids across core tables.
	if _, err := conn.Exec(`UPDATE team_weeks SET manager_id = NULL WHERE league_id = 'L2019' AND week = 1 AND roster_id = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`UPDATE draft_picks SET manager_id = NULL WHERE league_id = 'L2019' AND pick_no = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`UPDATE transactions SET creator_manager_id = NULL WHERE transaction_id = 'TX_C_L2019'`); err != nil {
		t.Fatal(err)
	}

	// Break alias merge by pointing U_RAVI_OLD to a separate manager.
	if _, err := conn.Exec(`INSERT INTO managers (manager_id, canonical_name) VALUES ('U_RAVI_SPLIT', 'raviraj1')`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`UPDATE manager_sleeper_aliases SET manager_id = 'U_RAVI_SPLIT' WHERE sleeper_user_id = 'U_RAVI_OLD'`); err != nil {
		t.Fatal(err)
	}

	// Break franchise continuity by assigning roster 4 in 2021 to U_OLD_12 instead of U_NEW_12.
	if _, err := conn.Exec(`UPDATE season_teams SET owner_user_id = 'U_OLD_12', manager_id = 'U_OLD_12' WHERE league_id = 'L2021' AND roster_id = 4`); err != nil {
		t.Fatal(err)
	}

	v, _ := New(conn, cfg, WithOptions(opts))
	rep, err := v.VerifyAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	cr := rep.CheckByID("identity_continuity")
	if cr == nil || cr.Status != StatusFail {
		t.Fatalf("expected identity_continuity FAIL, got %+v", cr)
	}
	for _, code := range []string{
		"TEAM_WEEKS_MISSING_MANAGER",
		"DRAFT_PICKS_MISSING_MANAGER",
		"TRANSACTIONS_MISSING_CREATOR_MANAGER",
		"ALIAS_MERGE_MISMATCH",
		"FRANCHISE_ERA_HANDLE_MISMATCH",
		"FRANCHISE_ERAS_NOT_DISTINCT",
	} {
		if !hasCode(cr, code, StatusFail) {
			t.Errorf("expected finding %s (FAIL), got findings: %+v", code, cr.Findings)
		}
	}
}

func TestCheckRegularSeasonReconciliationFailWarnAndCustomPoints(t *testing.T) {
	t.Run("detects fpts, record, and starter-sum mismatches", func(t *testing.T) {
		conn, cfg, opts := seedSyntheticLeagueDB(t)

		// Corrupt season_teams fpts and record in 2019 roster 1.
		if _, err := conn.Exec(`UPDATE season_teams SET fpts = 999.99, wins = 0, losses = 1 WHERE league_id = 'L2019' AND roster_id = 1`); err != nil {
			t.Fatal(err)
		}
		// Corrupt starter points in 2020 week 1 roster 2 (without custom_points).
		if _, err := conn.Exec(`UPDATE team_week_players SET points = 99.0 WHERE league_id = 'L2020' AND week = 1 AND roster_id = 2 AND is_starter = 1 AND player_id = 'P_QB2'`); err != nil {
			t.Fatal(err)
		}
		// Set custom_points on 2021 week 1 roster 3 with mismatched points: starter-sum check must exempt it.
		if _, err := conn.Exec(`UPDATE team_weeks SET custom_points = 30.0, points = 12.0 WHERE league_id = 'L2021' AND week = 1 AND roster_id = 3`); err != nil {
			t.Fatal(err)
		}

		v, _ := New(conn, cfg, WithOptions(opts))
		rep, err := v.VerifyAll(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		cr := rep.CheckByID("regular_season_reconciliation")
		if cr == nil || cr.Status != StatusFail {
			t.Fatalf("expected regular_season_reconciliation FAIL, got %+v", cr)
		}
		for _, code := range []string{"SEASON_TEAM_RAW_MISMATCH", "REGULAR_SEASON_FPTS_MISMATCH", "REGULAR_SEASON_RECORD_MISMATCH", "STARTER_POINTS_SUM_MISMATCH"} {
			if !hasCode(cr, code, StatusFail) {
				t.Errorf("expected finding %s (FAIL), got %+v", code, cr.Findings)
			}
		}
		// Confirm L2021 r3 (with custom_points) was NOT flagged for starter-sum mismatch.
		for _, f := range cr.Findings {
			if f.Code == "STARTER_POINTS_SUM_MISMATCH" && f.LeagueID == "L2021" && f.RosterID == 3 {
				t.Errorf("expected custom_points row to be exempt from STARTER_POINTS_SUM_MISMATCH")
			}
		}
	})

	t.Run("classifies upstream Sleeper stat-correction drift as WARN when DB faithfully matches both raw payloads", func(t *testing.T) {
		conn, cfg, opts := seedSyntheticLeagueDB(t)

		// Simulate upstream Sleeper raw /rosters having fpts=44.20 while raw /matchups/1 has 45.00 (0.80 stat correction).
		insertRaw(t, conn, "/league/L2019/rosters", `[
			{"roster_id": 1, "owner_id": "U_RAVI_MAIN", "settings": {"wins": 1, "losses": 0, "ties": 0, "fpts": 44, "fpts_decimal": 20, "fpts_against": 35, "fpts_against_decimal": 0, "ppts": 45, "ppts_decimal": 0}},
			{"roster_id": 2, "owner_id": "U2", "settings": {"wins": 0, "losses": 1, "ties": 0, "fpts": 35, "fpts_decimal": 0, "fpts_against": 45, "fpts_against_decimal": 0, "ppts": 35, "ppts_decimal": 0}},
			{"roster_id": 3, "owner_id": "U3", "settings": {"wins": 1, "losses": 0, "ties": 0, "fpts": 30, "fpts_decimal": 0, "fpts_against": 20, "fpts_against_decimal": 0, "ppts": 30, "ppts_decimal": 0}},
			{"roster_id": 4, "owner_id": "U_OLD_12", "settings": {"wins": 0, "losses": 1, "ties": 0, "fpts": 20, "fpts_decimal": 0, "fpts_against": 30, "fpts_against_decimal": 0, "ppts": 20, "ppts_decimal": 0}}
		]`)
		norm, _ := normalize.New(conn, cfg)
		if _, err := norm.NormalizeAll(context.Background()); err != nil {
			t.Fatal(err)
		}

		v, _ := New(conn, cfg, WithOptions(opts))
		rep, err := v.VerifyAll(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		cr := rep.CheckByID("regular_season_reconciliation")
		if cr == nil || cr.Status != StatusWarn {
			t.Fatalf("expected regular_season_reconciliation WARN for upstream Sleeper drift, got %+v", cr)
		}
		if !hasCode(cr, "UPSTREAM_SLEEPER_FPTS_DRIFT", StatusWarn) {
			t.Errorf("expected UPSTREAM_SLEEPER_FPTS_DRIFT WARN, got %+v", cr.Findings)
		}
	})
}

func TestCheckPlayoffBracketReconciliationDetectsViolationsAndOverrides(t *testing.T) {
	conn, cfg, opts := seedSyntheticLeagueDB(t)

	// 1. Flag a commissioner override via t1_original_roster_id on L2021 winners bracket (WARN).
	if _, err := conn.Exec(`UPDATE bracket_matches SET t1_original_roster_id = 3 WHERE league_id = 'L2021' AND bracket_type = 'winners' AND match_num = 1`); err != nil {
		t.Fatal(err)
	}
	// 2. Flip winner_roster_id on L2019 winners bracket so it disagrees with higher effective_points (FAIL).
	if _, err := conn.Exec(`UPDATE bracket_matches SET winner_roster_id = 2, loser_roster_id = 1 WHERE league_id = 'L2019' AND bracket_type = 'winners' AND match_num = 1`); err != nil {
		t.Fatal(err)
	}
	// 3. Create duplicate champion in L2020 (FAIL).
	if _, err := conn.Exec(`UPDATE season_teams SET is_champion = 1 WHERE league_id = 'L2020' AND roster_id = 2`); err != nil {
		t.Fatal(err)
	}

	v, _ := New(conn, cfg, WithOptions(opts))
	rep, err := v.VerifyAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	cr := rep.CheckByID("playoff_bracket_reconciliation")
	if cr == nil || cr.Status != StatusFail {
		t.Fatalf("expected playoff_bracket_reconciliation FAIL, got %+v", cr)
	}
	if !hasCode(cr, "BRACKET_MANUAL_OVERRIDE", StatusWarn) {
		t.Errorf("expected BRACKET_MANUAL_OVERRIDE WARN, got %+v", cr.Findings)
	}
	if !hasCode(cr, "BRACKET_WINNER_SCORE_MISMATCH", StatusFail) {
		t.Errorf("expected BRACKET_WINNER_SCORE_MISMATCH FAIL, got %+v", cr.Findings)
	}
	if !hasCode(cr, "INVALID_CHAMPION_COUNT", StatusFail) {
		t.Errorf("expected INVALID_CHAMPION_COUNT FAIL, got %+v", cr.Findings)
	}
}

func TestCheckDraftAndKeeperSanityDetectsViolations(t *testing.T) {
	conn, cfg, opts := seedSyntheticLeagueDB(t)

	// Remove a draft pick from L2019 -> count != rounds * total_rosters.
	if _, err := conn.Exec(`DELETE FROM draft_picks WHERE league_id = 'L2019' AND pick_no = 4`); err != nil {
		t.Fatal(err)
	}
	// Put an unexpected keeper in non-keeper season 2020.
	if _, err := conn.Exec(`UPDATE draft_picks SET is_keeper = 1 WHERE league_id = 'L2020' AND pick_no = 1`); err != nil {
		t.Fatal(err)
	}
	// Clear keeper in keeper season 2021.
	if _, err := conn.Exec(`UPDATE draft_picks SET is_keeper = 0 WHERE league_id = 'L2021'`); err != nil {
		t.Fatal(err)
	}

	v, _ := New(conn, cfg, WithOptions(opts))
	rep, err := v.VerifyAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	cr := rep.CheckByID("draft_keeper_sanity")
	if cr == nil || cr.Status != StatusFail {
		t.Fatalf("expected draft_keeper_sanity FAIL, got %+v", cr)
	}
	for _, code := range []string{
		"DRAFT_PICK_COUNT_MISMATCH",
		"UNEXPECTED_KEEPERS_IN_NON_KEEPER_SEASON",
		"NO_KEEPERS_IN_KEEPER_SEASON",
	} {
		if !hasCode(cr, code, StatusFail) {
			t.Errorf("expected finding %s (FAIL), got %+v", code, cr.Findings)
		}
	}
}

func TestCheckTransactionsAndPlayersDetectsViolations(t *testing.T) {
	conn, cfg, opts := seedSyntheticLeagueDB(t)

	// Delete all failed transactions.
	if _, err := conn.Exec(`DELETE FROM transactions WHERE status = 'failed'`); err != nil {
		t.Fatal(err)
	}
	// Insert a metadata-less stub player referenced by team_week_players.
	if _, err := conn.Exec(`INSERT INTO players (player_id, full_name, active, is_defense) VALUES ('P_STUB', 'P_STUB', 0, 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`INSERT INTO team_week_players (league_id, week, roster_id, player_id, points, is_starter) VALUES ('L2019', 1, 1, 'P_STUB', 0, 0)`); err != nil {
		t.Fatal(err)
	}

	v, _ := New(conn, cfg, WithOptions(opts))
	rep, err := v.VerifyAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	cr := rep.CheckByID("transactions_players_completeness")
	if cr == nil || cr.Status != StatusFail {
		t.Fatalf("expected transactions_players_completeness FAIL, got %+v", cr)
	}
	if !hasCode(cr, "NO_FAILED_TRANSACTIONS", StatusFail) {
		t.Errorf("expected NO_FAILED_TRANSACTIONS FAIL, got %+v", cr.Findings)
	}
	if !hasCode(cr, "TRANSACTION_COUNT_MISMATCH_RAW", StatusFail) {
		t.Errorf("expected TRANSACTION_COUNT_MISMATCH_RAW FAIL, got %+v", cr.Findings)
	}
	if !hasCode(cr, "UNRESOLVED_STUB_PLAYERS", StatusWarn) {
		t.Errorf("expected UNRESOLVED_STUB_PLAYERS WARN, got %+v", cr.Findings)
	}
}

func TestCheckOptimalLineupSanityAndCustomPointsExemption(t *testing.T) {
	conn, cfg, opts := seedSyntheticLeagueDB(t)

	// 1. Custom-boosted score (custom_points=60 > points=45, optimal=45): must PASS (exempt).
	if _, err := conn.Exec(`UPDATE team_weeks SET custom_points = 60.0, effective_points = 60.0 WHERE league_id = 'L2019' AND week = 1 AND roster_id = 1`); err != nil {
		t.Fatal(err)
	}
	v, _ := New(conn, cfg, WithOptions(opts))
	rep1, err := v.VerifyAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if cr := rep1.CheckByID("optimal_lineup_sanity"); cr == nil || cr.Status != StatusPass {
		t.Fatalf("expected optimal_lineup_sanity PASS when custom_points boosted score, got %+v", cr)
	}

	// 2. Non-custom row with optimal_points < effective_points - 0.01: must FAIL.
	if _, err := conn.Exec(`UPDATE team_weeks SET optimal_points = 10.0 WHERE league_id = 'L2020' AND week = 1 AND roster_id = 2`); err != nil {
		t.Fatal(err)
	}
	rep2, err := v.VerifyAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	cr2 := rep2.CheckByID("optimal_lineup_sanity")
	if cr2 == nil || cr2.Status != StatusFail {
		t.Fatalf("expected optimal_lineup_sanity FAIL, got %+v", cr2)
	}
	if !hasCode(cr2, "OPTIMAL_BELOW_EFFECTIVE_POINTS", StatusFail) {
		t.Errorf("expected OPTIMAL_BELOW_EFFECTIVE_POINTS FAIL, got %+v", cr2.Findings)
	}
}

func TestVerifyRealLeagueDBCopyIfPresent(t *testing.T) {
	realDBPath := filepath.Join("..", "..", "data", "league.db")
	srcBytes, err := os.ReadFile(realDBPath)
	if err != nil {
		t.Skipf("real league.db not available (%v), skipping real-data verification", err)
	}

	tmpDB := filepath.Join(t.TempDir(), "league_copy.db")
	if err := os.WriteFile(tmpDB, srcBytes, 0o600); err != nil {
		t.Fatalf("write temp copy: %v", err)
	}

	cfg, err := config.LoadFile(filepath.Join("..", "..", "config", "league.json"))
	if err != nil {
		t.Fatalf("load league.json: %v", err)
	}
	cfg.DBPath = tmpDB

	ctx := context.Background()
	conn, err := db.Open(ctx, tmpDB)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer conn.Close()

	if err := db.Migrate(ctx, conn); err != nil {
		t.Fatalf("db.Migrate: %v", err)
	}

	norm, err := normalize.New(conn, cfg)
	if err != nil {
		t.Fatalf("normalize.New: %v", err)
	}
	if _, err := norm.NormalizeAll(ctx); err != nil {
		t.Fatalf("NormalizeAll: %v", err)
	}

	v, err := New(conn, cfg)
	if err != nil {
		t.Fatalf("verify.New: %v", err)
	}
	rep, err := v.VerifyAll(ctx)
	if err != nil {
		t.Fatalf("VerifyAll: %v", err)
	}

	t.Logf("\n%s", rep.FormatText())
	if rep.HasFailures() {
		t.Errorf("verification reported %d failed check(s)", rep.FailCount)
	}
	if len(rep.Checks) != 7 {
		t.Errorf("expected 7 checks in report, got %d", len(rep.Checks))
	}
}
