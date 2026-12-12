package normalize

import (
	"context"
	"database/sql"
	"math"
	"os"
	"path/filepath"
	"testing"

	"ffmcp/internal/config"
	"ffmcp/internal/db"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "test.db")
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

func TestCombineSplitPoints(t *testing.T) {
	tests := []struct {
		whole, dec int
		want       float64
	}{
		{1777, 4, 1777.04}, // critical: NOT 1777.4
		{1777, 40, 1777.40},
		{1443, 86, 1443.86},
		{1620, 78, 1620.78},
		{1500, 9, 1500.09},
		{0, 0, 0},
		{0, 5, 0.05},
		{-10, 5, -10.05},
	}
	for _, tc := range tests {
		got := CombineSplitPoints(tc.whole, tc.dec)
		if math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("CombineSplitPoints(%d, %d) = %.6f, want %.6f", tc.whole, tc.dec, got, tc.want)
		}
	}
}

func TestRoundScoringPoints(t *testing.T) {
	tests := []struct {
		raw  float64
		want float64
	}{
		{0.10000000149011612, 0.1},
		{0.03999999910593033, 0.04},
		{0.5, 0.5},
		{-2.00000001, -2.0},
		{-0.000000001, 0.0},
		{0.33333333, 0.3333},
	}
	for _, tc := range tests {
		got := RoundScoringPoints(tc.raw)
		if math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("RoundScoringPoints(%.17g) = %.10g, want %.10g", tc.raw, got, tc.want)
		}
		if got == 0 && math.Signbit(got) {
			t.Errorf("RoundScoringPoints(%.17g) returned negative zero", tc.raw)
		}
	}
}

func TestCoerceKeeperFlag(t *testing.T) {
	tr := true
	fa := false
	if got := CoerceKeeperFlag(&tr); got != 1 {
		t.Errorf("CoerceKeeperFlag(&true) = %d, want 1", got)
	}
	if got := CoerceKeeperFlag(&fa); got != 0 {
		t.Errorf("CoerceKeeperFlag(&false) = %d, want 0", got)
	}
	if got := CoerceKeeperFlag(nil); got != 0 {
		t.Errorf("CoerceKeeperFlag(nil) = %d, want 0", got)
	}
}

func TestComputePickInRound(t *testing.T) {
	tests := []struct {
		name          string
		pickNo        int
		round         int
		draftSlot     int
		teams         int
		draftType     string
		reversalRound int
		want          int
	}{
		{"snake r1 pick 1", 1, 1, 1, 12, "snake", 0, 1},
		{"snake r1 pick 12", 12, 1, 12, 12, "snake", 0, 12},
		{"snake r2 slot 1 pick 24", 24, 2, 1, 12, "snake", 0, 12},
		{"snake r2 slot 2 pick 23", 23, 2, 2, 12, "snake", 0, 11},
		{"snake r2 slot 8 pick 17", 17, 2, 8, 12, "snake", 0, 5},
		{"snake r3 slot 10 pick 34", 34, 3, 10, 12, "snake", 0, 10},
		// Fallback without pick_no:
		{"fallback snake r1 slot 3", 0, 1, 3, 12, "snake", 0, 3},
		{"fallback snake r2 slot 1", 0, 2, 1, 12, "snake", 0, 12},
		{"fallback snake r3 slot 1", 0, 3, 1, 12, "snake", 0, 1},
		{"fallback 3RR r3 slot 1", 0, 3, 1, 12, "snake", 3, 12},
		{"fallback 3RR r4 slot 1", 0, 4, 1, 12, "snake", 3, 1},
		{"fallback linear r2 slot 1", 0, 2, 1, 12, "linear", 0, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ComputePickInRound(tc.pickNo, tc.round, tc.draftSlot, tc.teams, tc.draftType, tc.reversalRound)
			if got != tc.want {
				t.Errorf("ComputePickInRound = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestComputeOptimalPoints(t *testing.T) {
	t.Run("standard FLEX rejects QB and picks best RB/WR/TE", func(t *testing.T) {
		slots := []string{"QB", "RB", "RB", "WR", "WR", "TE", "FLEX", "K", "DEF", "BN", "BN"}
		roster := []PlayerScore{
			{PlayerID: "qb1", Points: 28.5, Positions: []string{"QB"}},
			{PlayerID: "qb2", Points: 26.0, Positions: []string{"QB"}}, // cannot go in FLEX
			{PlayerID: "rb1", Points: 22.0, Positions: []string{"RB"}},
			{PlayerID: "rb2", Points: 14.0, Positions: []string{"RB"}},
			{PlayerID: "rb3", Points: 19.5, Positions: []string{"RB"}}, // FLEX winner
			{PlayerID: "wr1", Points: 20.0, Positions: []string{"WR"}},
			{PlayerID: "wr2", Points: 18.0, Positions: []string{"WR"}},
			{PlayerID: "wr3", Points: 12.0, Positions: []string{"WR"}},
			{PlayerID: "te1", Points: 11.0, Positions: []string{"TE"}},
			{PlayerID: "te2", Points: 8.0, Positions: []string{"TE"}},
			{PlayerID: "k1", Points: 9.0, Positions: []string{"K"}},
			{PlayerID: "PHI", Points: 13.0, Positions: []string{"DEF"}},
		}
		// Optimal: qb1(28.5) + rb1(22) + rb3(19.5) + wr1(20) + wr2(18) + te1(11) + rb2(14 in FLEX) + k1(9) + PHI(13) = 155.0
		got := ComputeOptimalPoints(slots, roster)
		want := 155.0
		if math.Abs(got-want) > 1e-6 {
			t.Errorf("ComputeOptimalPoints = %.2f, want %.2f", got, want)
		}
	})

	t.Run("SUPER_FLEX puts second QB in SUPER_FLEX", func(t *testing.T) {
		slots := []string{"QB", "RB", "WR", "TE", "FLEX", "SUPER_FLEX", "K"}
		roster := []PlayerScore{
			{PlayerID: "qb1", Points: 30.0, Positions: []string{"QB"}},
			{PlayerID: "qb2", Points: 25.0, Positions: []string{"QB"}}, // goes to SUPER_FLEX
			{PlayerID: "rb1", Points: 20.0, Positions: []string{"RB"}},
			{PlayerID: "rb2", Points: 15.0, Positions: []string{"RB"}}, // goes to FLEX
			{PlayerID: "wr1", Points: 18.0, Positions: []string{"WR"}},
			{PlayerID: "wr2", Points: 10.0, Positions: []string{"WR"}},
			{PlayerID: "te1", Points: 12.0, Positions: []string{"TE"}},
			{PlayerID: "k1", Points: 7.0, Positions: []string{"K"}},
		}
		// Optimal: qb1(30) + rb1(20) + wr1(18) + te1(12) + rb2(15) + qb2(25) + k1(7) = 127.0
		got := ComputeOptimalPoints(slots, roster)
		want := 127.0
		if math.Abs(got-want) > 1e-6 {
			t.Errorf("ComputeOptimalPoints = %.2f, want %.2f", got, want)
		}
	})

	t.Run("SUPER_FLEX chooses higher-scoring WR over weak second QB", func(t *testing.T) {
		slots := []string{"QB", "RB", "WR", "FLEX", "SUPER_FLEX"}
		roster := []PlayerScore{
			{PlayerID: "qb1", Points: 24.0, Positions: []string{"QB"}},
			{PlayerID: "qb2", Points: 6.0, Positions: []string{"QB"}},
			{PlayerID: "rb1", Points: 19.0, Positions: []string{"RB"}},
			{PlayerID: "wr1", Points: 22.0, Positions: []string{"WR"}},
			{PlayerID: "wr2", Points: 17.5, Positions: []string{"WR"}},
			{PlayerID: "wr3", Points: 14.0, Positions: []string{"WR"}},
		}
		// Optimal: qb1(24) + rb1(19) + wr1(22) + wr2(17.5) + wr3(14) = 96.5
		got := ComputeOptimalPoints(slots, roster)
		want := 96.5
		if math.Abs(got-want) > 1e-6 {
			t.Errorf("ComputeOptimalPoints = %.2f, want %.2f", got, want)
		}
	})

	t.Run("dual-position player requires exact bipartite matching", func(t *testing.T) {
		// Slots: QB, TE.
		// Players: pureQB=25, dualQBTE=20 (QB/TE), pureTE=5.
		// Greedy filling QB first with pureQB(25) + dualQBTE(20) in TE = 45.
		// What if pureQB=18, dualQBTE=25 (QB/TE), pureTE=15?
		// Filling QB with dualQBTE(25) + TE with pureTE(15) = 40,
		// whereas filling QB with pureQB(18) + TE with dualQBTE(25) = 43!
		slots := []string{"QB", "TE"}
		roster := []PlayerScore{
			{PlayerID: "pureQB", Points: 18.0, Positions: []string{"QB"}},
			{PlayerID: "taysom", Points: 25.0, Positions: []string{"QB", "TE"}},
			{PlayerID: "pureTE", Points: 15.0, Positions: []string{"TE"}},
		}
		got := ComputeOptimalPoints(slots, roster)
		want := 43.0
		if math.Abs(got-want) > 1e-6 {
			t.Errorf("ComputeOptimalPoints (dual-position) = %.2f, want %.2f", got, want)
		}
	})

	t.Run("negative scoring sole eligible player fills required slot (matches Sleeper ppts)", func(t *testing.T) {
		slots := []string{"QB", "DEF"}
		roster := []PlayerScore{
			{PlayerID: "qb1", Points: 21.5, Positions: []string{"QB"}},
			{PlayerID: "HOU", Points: -3.0, Positions: []string{"DEF"}},
		}
		got := ComputeOptimalPoints(slots, roster)
		want := 18.5
		if math.Abs(got-want) > 1e-6 {
			t.Errorf("ComputeOptimalPoints (sole negative DEF) = %.2f, want %.2f", got, want)
		}
	})
}

func TestDeriveSeasonStandings(t *testing.T) {
	intPtr := func(v int) *int { return &v }

	teams := make([]TeamStandingInput, 12)
	for i := 1; i <= 12; i++ {
		teams[i-1] = TeamStandingInput{
			RosterID: i,
			Wins:     14 - i,
			Losses:   i - 1,
			Fpts:     float64(2000 - i*30),
		}
	}

	makeBrackets := func(complete bool) []BracketMatchRecord {
		var w6, l6, w7, l7, w5, l5 *int
		var lw6, ll6, lw7, ll7, lw5, ll5 *int
		if complete {
			// Winners bracket: r1 beats r2 (p=1), r3 beats r4 (p=3), r5 beats r6 (p=5)
			w6, l6 = intPtr(1), intPtr(2)
			w7, l7 = intPtr(3), intPtr(4)
			w5, l5 = intPtr(5), intPtr(6)
			// Losers bracket: r7 beats r8 (p=1), r9 beats r10 (p=3), r11 beats r12 (p=5)
			lw6, ll6 = intPtr(7), intPtr(8)
			lw7, ll7 = intPtr(9), intPtr(10)
			lw5, ll5 = intPtr(11), intPtr(12)
		}
		return []BracketMatchRecord{
			{BracketType: "winners", MatchNum: 5, Round: 2, T1RosterID: intPtr(5), T2RosterID: intPtr(6), WinnerRosterID: w5, LoserRosterID: l5, PlacementRank: intPtr(5)},
			{BracketType: "winners", MatchNum: 6, Round: 3, T1RosterID: intPtr(1), T2RosterID: intPtr(2), WinnerRosterID: w6, LoserRosterID: l6, PlacementRank: intPtr(1)},
			{BracketType: "winners", MatchNum: 7, Round: 3, T1RosterID: intPtr(3), T2RosterID: intPtr(4), WinnerRosterID: w7, LoserRosterID: l7, PlacementRank: intPtr(3)},
			{BracketType: "losers", MatchNum: 5, Round: 2, T1RosterID: intPtr(11), T2RosterID: intPtr(12), WinnerRosterID: lw5, LoserRosterID: ll5, PlacementRank: intPtr(5)},
			{BracketType: "losers", MatchNum: 6, Round: 3, T1RosterID: intPtr(7), T2RosterID: intPtr(8), WinnerRosterID: lw6, LoserRosterID: ll6, PlacementRank: intPtr(1)},
			{BracketType: "losers", MatchNum: 7, Round: 3, T1RosterID: intPtr(9), T2RosterID: intPtr(10), WinnerRosterID: lw7, LoserRosterID: ll7, PlacementRank: intPtr(3)},
		}
	}

	t.Run("consolation bracket (playoff_type=1)", func(t *testing.T) {
		got := DeriveSeasonStandings(StandingsLeagueInfo{
			Status:           "complete",
			TotalRosters:     12,
			PlayoffTeams:     6,
			PlayoffType:      1,
			PlayoffWeekStart: 15,
			FinalLeg:         17,
		}, teams, makeBrackets(true))

		for rid := 1; rid <= 12; rid++ {
			st := got[rid]
			if st.FinalStanding == nil || *st.FinalStanding != rid {
				t.Errorf("roster %d: final_standing = %v, want %d", rid, st.FinalStanding, rid)
			}
			wantPO := 0
			if rid <= 6 {
				wantPO = 1
			}
			if st.MadePlayoffs == nil || *st.MadePlayoffs != wantPO {
				t.Errorf("roster %d: made_playoffs = %v, want %d", rid, st.MadePlayoffs, wantPO)
			}
			wantChamp := 0
			if rid == 1 {
				wantChamp = 1
			}
			if st.IsChampion != wantChamp {
				t.Errorf("roster %d: is_champion = %d, want %d", rid, st.IsChampion, wantChamp)
			}
		}
	})

	t.Run("toilet bowl bracket (playoff_type=0)", func(t *testing.T) {
		got := DeriveSeasonStandings(StandingsLeagueInfo{
			Status:           "complete",
			TotalRosters:     12,
			PlayoffTeams:     6,
			PlayoffType:      0,
			PlayoffWeekStart: 14,
			FinalLeg:         16,
		}, teams, makeBrackets(true))

		// Winners bracket: 1..6 unchanged.
		// Losers bracket toilet bowl: p=1 w(7)->12, l(8)->11; p=3 w(9)->10, l(10)->9; p=5 w(11)->8, l(12)->7.
		wantFinal := map[int]int{
			1: 1, 2: 2, 3: 3, 4: 4, 5: 5, 6: 6,
			7: 12, 8: 11, 9: 10, 10: 9, 11: 8, 12: 7,
		}
		for rid, want := range wantFinal {
			st := got[rid]
			if st.FinalStanding == nil || *st.FinalStanding != want {
				t.Errorf("roster %d: final_standing = %v, want %d", rid, st.FinalStanding, want)
			}
		}
	})

	t.Run("in_season incomplete bracket leaves final_standing NULL", func(t *testing.T) {
		got := DeriveSeasonStandings(StandingsLeagueInfo{
			Status:           "in_season",
			TotalRosters:     12,
			PlayoffTeams:     6,
			PlayoffType:      1,
			PlayoffWeekStart: 15,
			FinalLeg:         14,
		}, teams, makeBrackets(false))

		for rid := 1; rid <= 12; rid++ {
			st := got[rid]
			if st.RegularSeasonRank == nil || *st.RegularSeasonRank != rid {
				t.Errorf("roster %d: regular_season_rank = %v, want %d", rid, st.RegularSeasonRank, rid)
			}
			if st.FinalStanding != nil {
				t.Errorf("roster %d: final_standing = %d, want nil for in_season", rid, *st.FinalStanding)
			}
			if st.MadePlayoffs != nil {
				t.Errorf("roster %d: made_playoffs = %d, want nil before playoff start", rid, *st.MadePlayoffs)
			}
			if st.IsChampion != 0 {
				t.Errorf("roster %d: is_champion = %d, want 0", rid, st.IsChampion)
			}
		}
	})
}

func TestNormalizeAllEndToEndAndIdempotency(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)

	cfg := &config.Config{
		RootLeagueID:          "L2025",
		SupplementalLeagueIDs: []string{"L2020"},
		ManagerAliases: map[string]string{
			"598944073444806656": "449340099428085760",
		},
		DBPath: ":memory:",
	}

	// Players payload including numeric IDs and NFL DEF codes ("PHI", "HOU").
	insertRaw(t, conn, "/players/nfl", `{
		"1001": {"player_id":"1001","full_name":"Josh Allen","first_name":"Josh","last_name":"Allen","position":"QB","fantasy_positions":["QB"],"team":"BUF","status":"Active","active":true,"age":29,"years_exp":7,"number":17,"college":"Wyoming","search_rank":5,"search_full_name":"joshallen"},
		"1002": {"player_id":"1002","full_name":"Lamar Jackson","first_name":"Lamar","last_name":"Jackson","position":"QB","fantasy_positions":["QB"],"team":"BAL","status":"Active","active":true,"age":28,"years_exp":7,"number":8},
		"2001": {"player_id":"2001","full_name":"Saquon Barkley","first_name":"Saquon","last_name":"Barkley","position":"RB","fantasy_positions":["RB"],"team":"PHI","status":"Active","active":true},
		"2002": {"player_id":"2002","full_name":"Bijan Robinson","first_name":"Bijan","last_name":"Robinson","position":"RB","fantasy_positions":["RB"],"team":"ATL","status":"Active","active":true},
		"3001": {"player_id":"3001","full_name":"Justin Jefferson","first_name":"Justin","last_name":"Jefferson","position":"WR","fantasy_positions":["WR"],"team":"MIN","status":"Active","active":true},
		"3002": {"player_id":"3002","full_name":"Amon-Ra St. Brown","first_name":"Amon-Ra","last_name":"St. Brown","position":"WR","fantasy_positions":["WR"],"team":"DET","status":"Active","active":true},
		"4001": {"player_id":"4001","full_name":"Travis Kelce","first_name":"Travis","last_name":"Kelce","position":"TE","fantasy_positions":["TE"],"team":"KC","status":"Active","active":true},
		"5001": {"player_id":"5001","full_name":"Justin Tucker","first_name":"Justin","last_name":"Tucker","position":"K","fantasy_positions":["K"],"team":"BAL","status":"Active","active":true},
		"PHI":  {"player_id":"PHI","first_name":"Philadelphia","last_name":"Eagles","position":"DEF","fantasy_positions":["DEF"],"team":"PHI","active":true},
		"HOU":  {"player_id":"HOU","first_name":"Houston","last_name":"Texans","position":"DEF","fantasy_positions":["DEF"],"team":"HOU","active":true}
	}`)

	// Season 2020 (supplemental, SUPER_FLEX, alias user 598944073444806656 = raviraj1, seat 4 owned by dirkpboom).
	insertRaw(t, conn, "/league/L2020", `{
		"league_id":"L2020","season":"2020","name":"COVIDirty Dozen","status":"complete",
		"previous_league_id":null,"total_rosters":4,
		"roster_positions":["QB","RB","WR","TE","FLEX","SUPER_FLEX","BN","BN"],
		"scoring_settings":{"fgm_yds":0.10000000149011612,"pass_td":4,"rec":0.5},
		"settings":{"type":0,"divisions":0,"start_week":1,"playoff_week_start":14,"leg":15,"playoff_teams":2,"playoff_type":0,"max_keepers":1,"waiver_type":2,"waiver_budget":1000,"trade_deadline":9},
		"metadata":{"continued":"yes"}
	}`)
	insertRaw(t, conn, "/league/L2020/users", `[
		{"user_id":"598944073444806656","display_name":"raviraj1","avatar":"av_old","is_owner":false,"metadata":{"team_name":"IgotBrown"}},
		{"user_id":"u_mike","display_name":"mikemountain","avatar":"av_m","is_owner":true,"metadata":{"team_name":"Mike 2020"}},
		{"user_id":"u_aj","display_name":"aj4","avatar":"av_a","is_owner":false,"metadata":{"team_name":"AJ 2020"}},
		{"user_id":"u_dirk","display_name":"dirkpboom","avatar":"av_d","is_owner":false,"metadata":{"team_name":"Dirk Seat 4"}}
	]`)
	insertRaw(t, conn, "/league/L2020/rosters", `[
		{"roster_id":1,"owner_id":"598944073444806656","co_owners":null,"settings":{"wins":10,"losses":3,"ties":0,"fpts":1777,"fpts_decimal":4,"fpts_against":1500,"fpts_against_decimal":9,"ppts":1900,"ppts_decimal":5,"waiver_budget_used":450},"metadata":{"record":"WWWL","streak":"1L"}},
		{"roster_id":2,"owner_id":"u_mike","co_owners":null,"settings":{"wins":9,"losses":4,"ties":0,"fpts":1650,"fpts_decimal":50,"fpts_against":1550,"fpts_against_decimal":25,"ppts":1800,"ppts_decimal":0,"waiver_budget_used":900},"metadata":{"record":"WLWW","streak":"2W"}},
		{"roster_id":3,"owner_id":"u_aj","co_owners":null,"settings":{"wins":5,"losses":8,"ties":0,"fpts":1400,"fpts_decimal":12,"fpts_against":1600,"fpts_against_decimal":88,"ppts":1550,"ppts_decimal":0,"waiver_budget_used":100},"metadata":{"record":"LLLW","streak":"1W"}},
		{"roster_id":4,"owner_id":"u_dirk","co_owners":["u_mike"],"settings":{"wins":2,"losses":11,"ties":0,"fpts":1200,"fpts_decimal":0,"fpts_against":1750,"fpts_against_decimal":0,"ppts":1350,"ppts_decimal":0,"waiver_budget_used":50},"metadata":{"record":"LLLL","streak":"4L"}}
	]`)
	insertRaw(t, conn, "/league/L2020/winners_bracket", `[
		{"m":1,"r":1,"t1":1,"t2":2,"w":1,"l":2,"p":1}
	]`)
	insertRaw(t, conn, "/league/L2020/losers_bracket", `[
		{"m":1,"r":1,"t1":3,"t2":4,"w":4,"l":3,"p":1}
	]`)
	// Week 14 playoff matchup: roster 1 vs roster 2 (winners_bracket), roster 3 vs roster 4 (losers_bracket)
	// Plus test SUPER_FLEX optimal lineup for roster 1 (qb1=30, qb2=24, rb1=20, wr1=18, te1=10, rb2=15 => opt = 117)
	insertRaw(t, conn, "/league/L2020/matchups/14", `[
		{"roster_id":1,"matchup_id":1,"points":100.0,"custom_points":105.5,"starters":["1001","2001","3001","4001","2002","0"],"starters_points":[30,20,18,10,15,0],"players":["1001","1002","2001","2002","3001","4001"],"players_points":{"1001":30.0,"1002":24.0,"2001":20.0,"2002":15.0,"3001":18.0,"4001":10.0}},
		{"roster_id":2,"matchup_id":1,"points":102.0,"custom_points":null,"starters":["1002","2002","3002","4001","3001","1001"],"players":["1001","1002","2002","3001","3002","4001"],"players_points":{"1001":20,"1002":15,"2002":18,"3001":19,"3002":20,"4001":10}},
		{"roster_id":3,"matchup_id":2,"points":95.0,"custom_points":null,"starters":["1001"],"players":["1001"],"players_points":{"1001":95.0}},
		{"roster_id":4,"matchup_id":2,"points":70.0,"custom_points":null,"starters":["1002"],"players":["1002"],"players_points":{"1002":70.0}}
	]`)
	// Week 15: roster 1 has a BYE (matchup_id: null), roster 3 & 4 play an unbracketed consolation game
	insertRaw(t, conn, "/league/L2020/matchups/15", `[
		{"roster_id":1,"matchup_id":null,"points":110.0,"custom_points":null,"starters":["1001","2001","3001","4001","2002","1002"],"players":["1001","1002","2001","2002","3001","4001"],"players_points":{"1001":25,"1002":22,"2001":20,"2002":15,"3001":18,"4001":10}},
		{"roster_id":2,"matchup_id":null,"points":80.0,"custom_points":null,"starters":["1002"],"players":["1002"],"players_points":{"1002":80}},
		{"roster_id":3,"matchup_id":9,"points":88.0,"custom_points":null,"starters":["1001"],"players":["1001"],"players_points":{"1001":88}},
		{"roster_id":4,"matchup_id":9,"points":88.0,"custom_points":null,"starters":["1002"],"players":["1002"],"players_points":{"1002":88}}
	]`)

	// Season 2025 (primary chain, in_season, divisions, canonical user 449340099428085760 = raviraaaj, seat 4 now owned by joecarrigan).
	insertRaw(t, conn, "/league/L2025", `{
		"league_id":"L2025","season":"2025","name":"Dirty Dozen 2","status":"in_season",
		"previous_league_id":null,"total_rosters":4,
		"roster_positions":["QB","RB","WR","TE","FLEX","K","DEF","BN"],
		"scoring_settings":{"fgm_yds":0.10000000149011612},
		"settings":{"type":1,"divisions":2,"start_week":1,"playoff_week_start":15,"leg":2,"playoff_teams":2,"playoff_type":1,"max_keepers":1,"waiver_type":2,"waiver_budget":1000,"trade_deadline":10},
		"metadata":{"division_1":"North Division","division_2":"South Division"}
	}`)
	insertRaw(t, conn, "/league/L2025/users", `[
		{"user_id":"449340099428085760","display_name":"raviraaaj","avatar":"av_new","is_owner":false,"metadata":{"team_name":"Dusted"}},
		{"user_id":"u_mike","display_name":"mikemountain","avatar":"av_m","is_owner":true,"metadata":{"team_name":"Mike 2025"}},
		{"user_id":"u_aj","display_name":"aj4","avatar":"av_a","is_owner":false,"metadata":{"team_name":"AJ 2025"}},
		{"user_id":"u_joe","display_name":"joecarrigan","avatar":"av_j","is_owner":false,"metadata":{"team_name":"Joe Seat 4"}}
	]`)
	insertRaw(t, conn, "/league/L2025/rosters", `[
		{"roster_id":1,"owner_id":"449340099428085760","keepers":["3001"],"settings":{"division":1,"wins":1,"losses":0,"ties":0,"fpts":140,"fpts_decimal":5,"fpts_against":110,"fpts_against_decimal":2,"ppts":150,"ppts_decimal":0,"waiver_budget_used":100},"metadata":{"record":"W","streak":"1W"}},
		{"roster_id":2,"owner_id":"u_mike","keepers":null,"settings":{"division":1,"wins":0,"losses":1,"ties":0,"fpts":110,"fpts_decimal":2,"fpts_against":140,"fpts_against_decimal":5,"ppts":120,"ppts_decimal":0,"waiver_budget_used":50},"metadata":{"record":"L","streak":"1L"}},
		{"roster_id":3,"owner_id":"u_aj","keepers":null,"settings":{"division":2,"wins":1,"losses":0,"ties":0,"fpts":130,"fpts_decimal":0,"fpts_against":100,"fpts_against_decimal":0,"ppts":135,"ppts_decimal":0,"waiver_budget_used":0},"metadata":{"record":"W","streak":"1W"}},
		{"roster_id":4,"owner_id":"u_joe","keepers":null,"settings":{"division":2,"wins":0,"losses":1,"ties":0,"fpts":100,"fpts_decimal":0,"fpts_against":130,"fpts_against_decimal":0,"ppts":105,"ppts_decimal":0,"waiver_budget_used":200},"metadata":{"record":"L","streak":"1L"}}
	]`)
	insertRaw(t, conn, "/league/L2025/winners_bracket", `[
		{"m":1,"r":1,"t1":1,"t2":3,"w":null,"l":null,"p":1,"t1_original":1,"t2_original":2}
	]`)
	insertRaw(t, conn, "/league/L2025/losers_bracket", `[]`)
	// Week 1 (completed, week < leg=2) and Week 2 (in-progress, week == leg=2 => PENDING)
	insertRaw(t, conn, "/league/L2025/matchups/1", `[
		{"roster_id":1,"matchup_id":1,"points":140.05,"custom_points":null,"starters":["1001","2001","3001","4001","2002","5001","PHI"],"players":["1001","2001","2002","3001","4001","5001","PHI","HOU"],"players_points":{"1001":30,"2001":25,"2002":15,"3001":35,"4001":12,"5001":8.05,"PHI":15,"HOU":18}},
		{"roster_id":2,"matchup_id":1,"points":110.02,"custom_points":null,"starters":["1002","2002","3002","4001","3001","5001","HOU"],"players":["1002","2002","3002","4001","3001","5001","HOU"],"players_points":{"1002":20,"2002":18,"3002":22,"4001":12,"3001":20,"5001":8.02,"HOU":10}}
	]`)
	insertRaw(t, conn, "/league/L2025/matchups/2", `[
		{"roster_id":1,"matchup_id":1,"points":12.5,"custom_points":null,"starters":["1001"],"players":["1001"],"players_points":{"1001":12.5}},
		{"roster_id":2,"matchup_id":1,"points":0.0,"custom_points":null,"starters":["1002"],"players":["1002"],"players_points":{"1002":0.0}}
	]`)
	// Drafts + picks (testing is_keeper true/false/null, snake pick_in_round, snapshots)
	insertRaw(t, conn, "/league/L2025/drafts", `[{"draft_id":"D2025","league_id":"L2025","season":"2025","status":"complete"}]`)
	insertRaw(t, conn, "/draft/D2025", `{
		"draft_id":"D2025","league_id":"L2025","season":"2025","status":"complete","type":"snake",
		"start_time":1755000000000,"last_picked":1755009999000,
		"slot_to_roster_id":{"1":1,"2":2,"3":3,"4":4},
		"draft_order":{"449340099428085760":1,"u_mike":2,"u_aj":3,"u_joe":4},
		"settings":{"rounds":2,"teams":4,"reversal_round":0,"pick_timer":90}
	}`)
	insertRaw(t, conn, "/draft/D2025/picks", `[
		{"draft_id":"D2025","pick_no":1,"round":1,"draft_slot":1,"roster_id":1,"picked_by":"449340099428085760","player_id":"3001","is_keeper":true,"metadata":{"first_name":"Justin","last_name":"Jefferson","position":"WR","team":"MIN","years_exp":"5"}},
		{"draft_id":"D2025","pick_no":4,"round":1,"draft_slot":4,"roster_id":4,"picked_by":"u_joe","player_id":"2001","is_keeper":null,"metadata":{"first_name":"Saquon","last_name":"Barkley","position":"RB","team":"PHI","years_exp":"7"}},
		{"draft_id":"D2025","pick_no":8,"round":2,"draft_slot":1,"roster_id":1,"picked_by":"449340099428085760","player_id":"PHI","is_keeper":false,"metadata":{"first_name":"Philadelphia","last_name":"Eagles","position":"DEF","team":"PHI","years_exp":""}}
	]`)
	// Transactions: complete waiver, FAILED waiver (must be preserved!), and 2-team trade with players + draft_picks + FAAB
	insertRaw(t, conn, "/league/L2025/transactions/1", `[
		{"transaction_id":"tx_waiver_ok","type":"waiver","status":"complete","leg":1,"creator":"449340099428085760","created":1757000001000,"status_updated":1757000050000,"roster_ids":[1],"consenter_ids":[1],"adds":{"2002":1},"drops":{"5001":1},"draft_picks":[],"waiver_budget":[],"settings":{"waiver_bid":120,"seq":1},"metadata":{"notes":"Claim processed"}},
		{"transaction_id":"tx_waiver_fail","type":"waiver","status":"failed","leg":1,"creator":"u_mike","created":1757000002000,"status_updated":1757000050000,"roster_ids":[2],"consenter_ids":[2],"adds":{"2002":2},"drops":null,"draft_picks":[],"waiver_budget":[],"settings":{"waiver_bid":95,"seq":2},"metadata":{"notes":"Outbid by another manager"}},
		{"transaction_id":"tx_trade_1","type":"trade","status":"complete","leg":1,"creator":"u_aj","created":1757000003000,"status_updated":1757000090000,"roster_ids":[3,4],"consenter_ids":[3,4],"adds":{"3002":3,"2001":4},"drops":{"3002":4,"2001":3},"draft_picks":[{"season":"2026","round":3,"roster_id":3,"previous_owner_id":3,"owner_id":4}],"waiver_budget":[{"sender":4,"receiver":3,"amount":75}],"settings":null,"metadata":null}
	]`)
	insertRaw(t, conn, "/league/L2025/traded_picks", `[
		{"season":"2026","round":3,"roster_id":3,"previous_owner_id":3,"owner_id":4}
	]`)

	norm, err := New(conn, cfg)
	if err != nil {
		t.Fatalf("normalize.New: %v", err)
	}

	res1, err := norm.NormalizeAll(ctx)
	if err != nil {
		t.Fatalf("first NormalizeAll failed: %v", err)
	}
	if res1.LeaguesNormalized != 2 {
		t.Fatalf("LeaguesNormalized = %d, want 2", res1.LeaguesNormalized)
	}

	// Set a custom note on a manager to verify re-runs preserve managers.notes.
	if _, err := conn.Exec(`UPDATE managers SET notes = 'OG league member' WHERE manager_id = '449340099428085760'`); err != nil {
		t.Fatalf("update manager note: %v", err)
	}

	// Second run must be 100% idempotent.
	res2, err := norm.NormalizeAll(ctx)
	if err != nil {
		t.Fatalf("second NormalizeAll failed: %v", err)
	}
	if res2.LeaguesNormalized != res1.LeaguesNormalized ||
		res2.MatchupsNormalized != res1.MatchupsNormalized ||
		res2.TeamWeeksNormalized != res1.TeamWeeksNormalized ||
		res2.DraftPicksNormalized != res1.DraftPicksNormalized ||
		res2.TransactionsNormalized != res1.TransactionsNormalized ||
		res2.TransactionAssets != res1.TransactionAssets {
		t.Fatalf("idempotency mismatch: run1=%+v run2=%+v", res1, res2)
	}

	// 1. Verify alias merging + preserved notes.
	var mgrCount int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM managers WHERE manager_id = '449340099428085760'`).Scan(&mgrCount); err != nil || mgrCount != 1 {
		t.Fatalf("canonical manager count = %d (err=%v), want 1", mgrCount, err)
	}
	var aliasCount int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM manager_sleeper_aliases WHERE manager_id = '449340099428085760'`).Scan(&aliasCount); err != nil || aliasCount != 2 {
		t.Fatalf("alias count for Ravi = %d (err=%v), want 2", aliasCount, err)
	}
	var canonName, note string
	if err := conn.QueryRow(`SELECT canonical_name, COALESCE(notes, '') FROM managers WHERE manager_id = '449340099428085760'`).Scan(&canonName, &note); err != nil {
		t.Fatalf("query canonical manager: %v", err)
	}
	if canonName != "raviraaaj" {
		t.Errorf("canonical_name = %q, want raviraaaj", canonName)
	}
	if note != "OG league member" {
		t.Errorf("notes = %q, want 'OG league member' (preserved across rebuild)", note)
	}
	// Verify both 2020 and 2025 season_teams rows for Ravi share manager_id 449340099428085760.
	var raviSeasons int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM season_teams WHERE manager_id = '449340099428085760'`).Scan(&raviSeasons); err != nil || raviSeasons != 2 {
		t.Errorf("ravi season_teams count = %d (err=%v), want 2", raviSeasons, err)
	}

	// 2. Verify franchise seat separation (roster_id=4: u_dirk in 2020, u_joe in 2025) & co_owners.
	var seat2020, seat2025 string
	_ = conn.QueryRow(`SELECT manager_id FROM season_teams WHERE league_id = 'L2020' AND roster_id = 4`).Scan(&seat2020)
	_ = conn.QueryRow(`SELECT manager_id FROM season_teams WHERE league_id = 'L2025' AND roster_id = 4`).Scan(&seat2025)
	if seat2020 != "u_dirk" || seat2025 != "u_joe" {
		t.Errorf("seat 4 managers = (%q, %q), want (u_dirk, u_joe)", seat2020, seat2025)
	}
	var coCount int
	_ = conn.QueryRow(`SELECT COUNT(*) FROM season_team_co_owners WHERE league_id = 'L2020' AND roster_id = 4 AND manager_id = 'u_mike'`).Scan(&coCount)
	if coCount != 1 {
		t.Errorf("co_owner count = %d, want 1", coCount)
	}

	// 3. Verify split-decimal points (1777 + 4 => 1777.04) and float32 scoring rounding.
	var fpts, fptsAgainst, ppts float64
	_ = conn.QueryRow(`SELECT fpts, fpts_against, ppts FROM season_teams WHERE league_id = 'L2020' AND roster_id = 1`).Scan(&fpts, &fptsAgainst, &ppts)
	if math.Abs(fpts-1777.04) > 1e-9 || math.Abs(fptsAgainst-1500.09) > 1e-9 || math.Abs(ppts-1900.05) > 1e-9 {
		t.Errorf("split points = (%.4f, %.4f, %.4f), want (1777.04, 1500.09, 1900.05)", fpts, fptsAgainst, ppts)
	}
	var ptsNorm, ptsRaw float64
	_ = conn.QueryRow(`SELECT points_norm, points_raw FROM league_scoring_rules WHERE league_id = 'L2025' AND stat_key = 'fgm_yds'`).Scan(&ptsNorm, &ptsRaw)
	if math.Abs(ptsNorm-0.1) > 1e-9 || ptsRaw == ptsNorm {
		t.Errorf("fgm_yds = (norm=%.10g, raw=%.17g), want norm=0.1 and raw preserving float32 noise", ptsNorm, ptsRaw)
	}

	// 4. Verify supplemental flag, divisions, and roster slots order.
	var supp2020, supp2025 int
	_ = conn.QueryRow(`SELECT is_supplemental FROM leagues WHERE league_id = 'L2020'`).Scan(&supp2020)
	_ = conn.QueryRow(`SELECT is_supplemental FROM leagues WHERE league_id = 'L2025'`).Scan(&supp2025)
	if supp2020 != 1 || supp2025 != 0 {
		t.Errorf("is_supplemental = (2020:%d, 2025:%d), want (1, 0)", supp2020, supp2025)
	}
	var div1Name string
	_ = conn.QueryRow(`SELECT name FROM league_divisions WHERE league_id = 'L2025' AND division_id = 1`).Scan(&div1Name)
	if div1Name != "North Division" {
		t.Errorf("division 1 name = %q, want North Division", div1Name)
	}

	// 5. Verify custom_points override, bracket classification, bye handling, PENDING, and optimal lineup.
	var gameType string
	var team1Pts float64
	var winnerID int
	_ = conn.QueryRow(`SELECT game_type, team1_points, winner_roster_id FROM matchups WHERE league_id = 'L2020' AND week = 14 AND matchup_id = 1`).Scan(&gameType, &team1Pts, &winnerID)
	if gameType != "winners_bracket" || math.Abs(team1Pts-105.5) > 1e-9 || winnerID != 1 {
		t.Errorf("2020 w14 m1 = (type=%q, pts=%.2f, winner=%d), want (winners_bracket, 105.5, 1)", gameType, team1Pts, winnerID)
	}
	// Check optimal_points for 2020 w14 roster 1 (SUPER_FLEX puts qb2=24 in empty slot => 117.0) and skipped "0" starter.
	var opt2020, bench2020 float64
	_ = conn.QueryRow(`SELECT optimal_points, bench_points FROM team_weeks WHERE league_id = 'L2020' AND week = 14 AND roster_id = 1`).Scan(&opt2020, &bench2020)
	if math.Abs(opt2020-117.0) > 1e-6 || math.Abs(bench2020-24.0) > 1e-6 {
		t.Errorf("2020 w14 r1 = (opt=%.2f, bench=%.2f), want (117.0, 24.0)", opt2020, bench2020)
	}
	var zeroStarterRows int
	_ = conn.QueryRow(`SELECT COUNT(*) FROM team_week_players WHERE player_id = '0'`).Scan(&zeroStarterRows)
	if zeroStarterRows != 0 {
		t.Errorf("expected 0 rows for empty starter '0', got %d", zeroStarterRows)
	}
	// Playoff BYE in 2020 week 15 (roster 1 has matchup_id=NULL) + consolation tie (rosters 3 & 4).
	var byeGT, byeRes string
	var byeMID sql.NullInt64
	_ = conn.QueryRow(`SELECT game_type, result, matchup_id FROM team_weeks WHERE league_id = 'L2020' AND week = 15 AND roster_id = 1`).Scan(&byeGT, &byeRes, &byeMID)
	if byeGT != "bye" || byeRes != "BYE" || byeMID.Valid {
		t.Errorf("2020 w15 r1 bye = (gt=%q, res=%q, midValid=%v), want (bye, BYE, false)", byeGT, byeRes, byeMID.Valid)
	}
	var consGT, consRes string
	_ = conn.QueryRow(`SELECT game_type, result FROM team_weeks WHERE league_id = 'L2020' AND week = 15 AND roster_id = 3`).Scan(&consGT, &consRes)
	if consGT != "consolation" || consRes != "T" {
		t.Errorf("2020 w15 r3 consolation tie = (%q, %q), want (consolation, T)", consGT, consRes)
	}
	// In-season 2025: week 1 is W/L, week 2 (== leg) is PENDING, and DEF HOU(18) beats PHI(15) in optimal_points!
	var w1Res, w2Res string
	var w1Opt float64
	_ = conn.QueryRow(`SELECT result, optimal_points FROM team_weeks WHERE league_id = 'L2025' AND week = 1 AND roster_id = 1`).Scan(&w1Res, &w1Opt)
	_ = conn.QueryRow(`SELECT result FROM team_weeks WHERE league_id = 'L2025' AND week = 2 AND roster_id = 1`).Scan(&w2Res)
	if w1Res != "W" || w2Res != "PENDING" {
		t.Errorf("2025 results = (w1=%q, w2=%q), want (W, PENDING)", w1Res, w2Res)
	}
	// 2025 w1 r1: 30+25+35+12+15+8.05+18(HOU) = 143.05
	if math.Abs(w1Opt-143.05) > 1e-6 {
		t.Errorf("2025 w1 r1 optimal_points = %.2f, want 143.05 (swapping HOU DEF for PHI DEF)", w1Opt)
	}

	// 6. Verify 2020 toilet bowl standings (1=1st champ, 2=2nd, 3=3rd, 4=4th) & 2025 in_season NULL final_standing.
	var f2020r4, champ2020r1 int
	_ = conn.QueryRow(`SELECT final_standing FROM season_teams WHERE league_id = 'L2020' AND roster_id = 4`).Scan(&f2020r4)
	_ = conn.QueryRow(`SELECT is_champion FROM season_teams WHERE league_id = 'L2020' AND roster_id = 1`).Scan(&champ2020r1)
	if f2020r4 != 4 || champ2020r1 != 1 {
		t.Errorf("2020 standings: r4 final=%d (want 4), r1 champ=%d (want 1)", f2020r4, champ2020r1)
	}
	var f2025 sql.NullInt64
	_ = conn.QueryRow(`SELECT final_standing FROM season_teams WHERE league_id = 'L2025' AND roster_id = 1`).Scan(&f2025)
	if f2025.Valid {
		t.Errorf("2025 in_season final_standing = %d, want NULL", f2025.Int64)
	}

	// 7. Verify draft_picks keeper flags, snake pick_in_round, and metadata snapshots.
	var k1, pir8 int
	var snapName, snapPos string
	var snapExp sql.NullInt64
	_ = conn.QueryRow(`SELECT is_keeper, player_name_snapshot, position_snapshot, years_exp_snapshot FROM draft_picks WHERE draft_id = 'D2025' AND pick_no = 1`).Scan(&k1, &snapName, &snapPos, &snapExp)
	if k1 != 1 || snapName != "Justin Jefferson" || snapPos != "WR" || !snapExp.Valid || snapExp.Int64 != 5 {
		t.Errorf("pick 1 = (keeper=%d, name=%q, pos=%q, exp=%v), want (1, Justin Jefferson, WR, 5)", k1, snapName, snapPos, snapExp)
	}
	var k4, k8 int
	_ = conn.QueryRow(`SELECT is_keeper FROM draft_picks WHERE draft_id = 'D2025' AND pick_no = 4`).Scan(&k4)
	_ = conn.QueryRow(`SELECT is_keeper, pick_in_round FROM draft_picks WHERE draft_id = 'D2025' AND pick_no = 8`).Scan(&k8, &pir8)
	if k4 != 0 || k8 != 0 || pir8 != 4 {
		t.Errorf("pick 4 keeper=%d (want 0), pick 8 keeper=%d (want 0), pick_in_round=%d (want 4)", k4, k8, pir8)
	}

	// 8. Verify failed waiver preservation + trade asset counterparties (player, draft_pick, faab).
	var failStatus, failNotes string
	var failBid, failSeq int
	if err := conn.QueryRow(`SELECT status, waiver_bid, waiver_seq, notes FROM transactions WHERE transaction_id = 'tx_waiver_fail'`).Scan(&failStatus, &failBid, &failSeq, &failNotes); err != nil {
		t.Fatalf("failed waiver missing: %v", err)
	}
	if failStatus != "failed" || failBid != 95 || failSeq != 2 || failNotes != "Outbid by another manager" {
		t.Errorf("failed waiver = (%q, bid=%d, seq=%d, notes=%q)", failStatus, failBid, failSeq, failNotes)
	}
	// Check trade player counterparty (roster 3 added 3002 from roster 4).
	var cpRoster int
	if err := conn.QueryRow(`SELECT counterparty_roster_id FROM transaction_assets WHERE transaction_id = 'tx_trade_1' AND asset_type = 'player' AND direction = 'add' AND roster_id = 3 AND player_id = '3002'`).Scan(&cpRoster); err != nil || cpRoster != 4 {
		t.Errorf("trade player counterparty = %d (err=%v), want 4", cpRoster, err)
	}
	// Check trade draft_pick asset (roster 4 added 2026 R3 orig=3 from roster 3).
	var pickCP, pickSeason, pickRound, pickOrig int
	if err := conn.QueryRow(`SELECT counterparty_roster_id, pick_season, pick_round, pick_original_roster_id FROM transaction_assets WHERE transaction_id = 'tx_trade_1' AND asset_type = 'draft_pick' AND direction = 'add' AND roster_id = 4`).Scan(&pickCP, &pickSeason, &pickRound, &pickOrig); err != nil {
		t.Fatalf("trade draft_pick asset missing: %v", err)
	}
	if pickCP != 3 || pickSeason != 2026 || pickRound != 3 || pickOrig != 3 {
		t.Errorf("trade draft_pick = (cp=%d, season=%d, round=%d, orig=%d)", pickCP, pickSeason, pickRound, pickOrig)
	}
	// Check trade FAAB asset (roster 3 added 75 FAAB from roster 4; roster 4 dropped 75 FAAB to roster 3).
	var faabAddAmt, faabAddCP, faabDropAmt, faabDropCP int
	_ = conn.QueryRow(`SELECT faab_amount, counterparty_roster_id FROM transaction_assets WHERE transaction_id = 'tx_trade_1' AND asset_type = 'faab' AND direction = 'add' AND roster_id = 3`).Scan(&faabAddAmt, &faabAddCP)
	_ = conn.QueryRow(`SELECT faab_amount, counterparty_roster_id FROM transaction_assets WHERE transaction_id = 'tx_trade_1' AND asset_type = 'faab' AND direction = 'drop' AND roster_id = 4`).Scan(&faabDropAmt, &faabDropCP)
	if faabAddAmt != 75 || faabAddCP != 4 || faabDropAmt != 75 || faabDropCP != 3 {
		t.Errorf("trade faab = (add:%d from %d, drop:%d to %d), want (75 from 4, 75 to 3)", faabAddAmt, faabAddCP, faabDropAmt, faabDropCP)
	}

	// 9. Verify players DEF handling.
	var defName string
	var isDef int
	_ = conn.QueryRow(`SELECT full_name, is_defense FROM players WHERE player_id = 'PHI'`).Scan(&defName, &isDef)
	if defName != "Philadelphia Eagles" || isDef != 1 {
		t.Errorf("DEF PHI = (%q, is_defense=%d), want (Philadelphia Eagles, 1)", defName, isDef)
	}
}

func TestPerSeasonTransactionRollbackOnCorruptPayload(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)

	cfg := &config.Config{
		RootLeagueID:   "L_GOOD",
		ManagerAliases: map[string]string{},
		DBPath:         ":memory:",
	}

	insertRaw(t, conn, "/league/L_GOOD", `{"league_id":"L_GOOD","season":"2024","name":"Good","status":"complete","total_rosters":2,"roster_positions":["QB"],"scoring_settings":{},"settings":{"start_week":1,"leg":1}}`)
	insertRaw(t, conn, "/league/L_GOOD/users", `[{"user_id":"u1","display_name":"Alice"}]`)
	insertRaw(t, conn, "/league/L_GOOD/rosters", `[{"roster_id":1,"owner_id":"u1","settings":{"wins":1,"losses":0,"fpts":100,"fpts_decimal":0}}]`)

	insertRaw(t, conn, "/league/L_BAD", `{"league_id":"L_BAD","season":"2025","name":"Bad","status":"complete","total_rosters":2,"roster_positions":["QB"],"scoring_settings":{},"settings":{"start_week":1,"leg":1}}`)
	insertRaw(t, conn, "/league/L_BAD/users", `[{"user_id":"u1","display_name":"Alice"}]`)
	insertRaw(t, conn, "/league/L_BAD/rosters", `[{"roster_id":1,"owner_id":"u1","settings":{"wins":1,"losses":0,"fpts":100,"fpts_decimal":0}}]`)
	insertRaw(t, conn, "/league/L_BAD/matchups/1", `{not valid json`)

	norm, err := New(conn, cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if _, err := norm.NormalizeAll(ctx); err == nil {
		t.Fatal("expected error from corrupt L_BAD matchups payload")
	}

	// L_GOOD (2024) committed cleanly, while L_BAD (2025) rolled back completely with 0 rows.
	var goodCount, badCount int
	_ = conn.QueryRow(`SELECT COUNT(*) FROM leagues WHERE league_id = 'L_GOOD'`).Scan(&goodCount)
	_ = conn.QueryRow(`SELECT COUNT(*) FROM leagues WHERE league_id = 'L_BAD'`).Scan(&badCount)
	if goodCount != 1 {
		t.Errorf("L_GOOD league count = %d, want 1", goodCount)
	}
	if badCount != 0 {
		t.Errorf("L_BAD league count = %d, want 0 (failed season must roll back atomically)", badCount)
	}
}

func TestNormalizeRealLeagueDBCopyIfPresent(t *testing.T) {
	realDBPath := filepath.Join("..", "..", "data", "league.db")
	// Copy real DB to temp dir if present so we never mutate the workspace DB.
	srcBytes, err := openReadOnlySnapshot(realDBPath)
	if err != nil {
		t.Skipf("real league.db not available (%v), skipping real-data verification", err)
	}

	tmpDB := filepath.Join(t.TempDir(), "league_copy.db")
	if err := writeSnapshot(tmpDB, srcBytes); err != nil {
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

	norm, err := New(conn, cfg)
	if err != nil {
		t.Fatalf("normalize.New: %v", err)
	}

	res1, err := norm.NormalizeAll(ctx)
	if err != nil {
		t.Fatalf("NormalizeAll run 1 on real DB copy failed: %v", err)
	}
	res2, err := norm.NormalizeAll(ctx)
	if err != nil {
		t.Fatalf("NormalizeAll run 2 on real DB copy failed: %v", err)
	}

	if res1.LeaguesNormalized != 8 || res2.LeaguesNormalized != 8 {
		t.Fatalf("LeaguesNormalized = (%d, %d), want 8", res1.LeaguesNormalized, res2.LeaguesNormalized)
	}
	if res1.MatchupsNormalized != res2.MatchupsNormalized ||
		res1.TeamWeeksNormalized != res2.TeamWeeksNormalized ||
		res1.DraftPicksNormalized != res2.DraftPicksNormalized ||
		res1.TransactionsNormalized != res2.TransactionsNormalized ||
		res1.TransactionAssets != res2.TransactionAssets {
		t.Fatalf("re-run not idempotent: run1=%+v run2=%+v", res1, res2)
	}

	// Verify key invariants on real league data:
	// 1. Ravi alias merge: 2 aliases -> 1 canonical manager_id 449340099428085760.
	var raviAliases int
	_ = conn.QueryRow(`SELECT COUNT(*) FROM manager_sleeper_aliases WHERE manager_id = '449340099428085760'`).Scan(&raviAliases)
	if raviAliases != 2 {
		t.Errorf("Ravi alias count = %d, want 2", raviAliases)
	}

	// 2. 2025 roster 1 split-decimal points: 1777 + 4 = 1777.04.
	var fpts2025r1 float64
	_ = conn.QueryRow(`SELECT fpts FROM season_teams WHERE league_id = '1255317691976138752' AND roster_id = 1`).Scan(&fpts2025r1)
	if math.Abs(fpts2025r1-1777.04) > 1e-6 {
		t.Errorf("2025 roster 1 fpts = %.4f, want 1777.04", fpts2025r1)
	}

	// 3. Completed seasons (2019-2025) each have 12 unique final_standings and 1 champion; 2026 (in_season) has NULL final_standing.
	rows, err := conn.Query(`
		SELECT l.season, l.status,
			COUNT(DISTINCT st.final_standing),
			SUM(st.is_champion)
		FROM leagues l
		JOIN season_teams st ON st.league_id = l.league_id
		GROUP BY l.league_id
		ORDER BY l.season
	`)
	if err != nil {
		t.Fatalf("query standings summary: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var season, distFinal, champs int
		var status string
		if err := rows.Scan(&season, &status, &distFinal, &champs); err != nil {
			t.Fatalf("scan standings summary: %v", err)
		}
		if status == "complete" {
			if distFinal != 12 || champs != 1 {
				t.Errorf("season %d (complete): distinct_final=%d champs=%d, want 12 and 1", season, distFinal, champs)
			}
		} else {
			if distFinal != 0 || champs != 0 {
				t.Errorf("season %d (%s): distinct_final=%d champs=%d, want 0 and 0", season, status, distFinal, champs)
			}
		}
	}

	// 4. Failed waivers preserved (> 0).
	var failedWaivers int
	_ = conn.QueryRow(`SELECT COUNT(*) FROM transactions WHERE type = 'waiver' AND status = 'failed'`).Scan(&failedWaivers)
	if failedWaivers == 0 {
		t.Errorf("expected failed waivers to be preserved, got 0")
	}

	// 5. Log summary + check optimal_points vs Sleeper's ppts.
	var exactOpt, totalTeamSeasons int
	optRows, err := conn.Query(`
		SELECT l.season, st.roster_id, st.ppts, ROUND(SUM(tw.optimal_points), 2)
		FROM season_teams st
		JOIN leagues l ON l.league_id = st.league_id
		JOIN team_weeks tw ON tw.league_id = st.league_id AND tw.roster_id = st.roster_id
		WHERE l.status = 'complete' AND tw.week < l.playoff_week_start
		GROUP BY l.league_id, st.roster_id
	`)
	if err != nil {
		t.Fatalf("query optimal vs ppts: %v", err)
	}
	defer optRows.Close()
	for optRows.Next() {
		var season, rid int
		var ppts, sumOpt float64
		_ = optRows.Scan(&season, &rid, &ppts, &sumOpt)
		totalTeamSeasons++
		if math.Abs(ppts-sumOpt) < 0.05 {
			exactOpt++
		} else {
			t.Logf("optimal diff: %d r%d ppts=%.2f sumOpt=%.2f diff=%.2f", season, rid, ppts, sumOpt, sumOpt-ppts)
		}
	}
	t.Logf("Real DB copy verified: leagues=%d players=%d matchups=%d team_weeks=%d draft_picks=%d tx=%d failed_waivers=%d exact_opt=%d/%d",
		res1.LeaguesNormalized, res1.PlayersNormalized, res1.MatchupsNormalized, res1.TeamWeeksNormalized,
		res1.DraftPicksNormalized, res1.TransactionsNormalized, failedWaivers, exactOpt, totalTeamSeasons)
}

func openReadOnlySnapshot(path string) ([]byte, error) {
	return os.ReadFile(path)
}

func writeSnapshot(path string, data []byte) error {
	return os.WriteFile(path, data, 0o600)
}

func TestLegacyStartWeekLoweredWhenEarlierMatchupsExist(t *testing.T) {
	conn := openTestDB(t)
	cfg := &config.Config{
		RootLeagueID:   "L_LEGACY",
		ManagerAliases: map[string]string{},
		DBPath:         ":memory:",
	}

	insertRaw(t, conn, "/league/L_LEGACY", `{
		"league_id": "L_LEGACY",
		"season": "2019",
		"name": "Legacy League",
		"status": "complete",
		"total_rosters": 2,
		"roster_positions": ["QB", "BN"],
		"settings": {"start_week": 3, "playoff_week_start": 4, "leg": 4, "playoff_teams": 2}
	}`)
	insertRaw(t, conn, "/league/L_LEGACY/users", `[
		{"user_id": "u1", "display_name": "Alice"},
		{"user_id": "u2", "display_name": "Bob"}
	]`)
	insertRaw(t, conn, "/league/L_LEGACY/rosters", `[
		{"roster_id": 1, "owner_id": "u1", "settings": {"wins": 2, "losses": 1, "fpts": 300, "fpts_decimal": 0}},
		{"roster_id": 2, "owner_id": "u2", "settings": {"wins": 1, "losses": 2, "fpts": 250, "fpts_decimal": 0}}
	]`)
	insertRaw(t, conn, "/league/L_LEGACY/matchups/1", `[
		{"roster_id": 1, "matchup_id": 1, "points": 100.0},
		{"roster_id": 2, "matchup_id": 1, "points": 80.0}
	]`)
	insertRaw(t, conn, "/league/L_LEGACY/matchups/2", `[
		{"roster_id": 1, "matchup_id": 1, "points": 90.0},
		{"roster_id": 2, "matchup_id": 1, "points": 95.0}
	]`)
	insertRaw(t, conn, "/league/L_LEGACY/matchups/3", `[
		{"roster_id": 1, "matchup_id": 1, "points": 110.0},
		{"roster_id": 2, "matchup_id": 1, "points": 75.0}
	]`)

	norm, err := New(conn, cfg)
	if err != nil {
		t.Fatalf("normalize.New: %v", err)
	}
	if _, err := norm.NormalizeAll(context.Background()); err != nil {
		t.Fatalf("NormalizeAll: %v", err)
	}

	var startWeek int
	if err := conn.QueryRow(`SELECT start_week FROM leagues WHERE league_id = 'L_LEGACY'`).Scan(&startWeek); err != nil {
		t.Fatalf("query start_week: %v", err)
	}
	if startWeek != 1 {
		t.Fatalf("leagues.start_week = %d, want 1 (lowered from legacy settings.start_week=3 when week 1 matchups exist)", startWeek)
	}
}
