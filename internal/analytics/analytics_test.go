package analytics

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ffmcp/internal/db"
)

func setupFixtureRepo(t *testing.T) (*Repository, *sql.DB, string) {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "fixture.db")

	conn, err := db.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	if err := db.Migrate(ctx, conn); err != nil {
		t.Fatalf("db.Migrate: %v", err)
	}

	seedFixtureData(t, ctx, conn)

	repo, err := New(conn, dbPath)
	if err != nil {
		t.Fatalf("analytics.New: %v", err)
	}
	return repo, conn, dbPath
}

func seedFixtureData(t *testing.T, ctx context.Context, conn *sql.DB) {
	t.Helper()

	stmts := []string{
		// Managers & aliases
		`INSERT INTO managers (manager_id, canonical_name) VALUES
			('mgr_alice', 'Alice'),
			('mgr_bob', 'Bob'),
			('mgr_ravi', 'raviraaaj'),
			('mgr_dave', 'Dave')`,
		`INSERT INTO manager_sleeper_aliases (sleeper_user_id, manager_id, display_name, username) VALUES
			('u_alice', 'mgr_alice', 'Alice', 'alice_ff'),
			('u_bob', 'mgr_bob', 'Bob', 'bobby_b'),
			('u_ravi_old', 'mgr_ravi', 'raviraj1', 'raviraj1'),
			('u_ravi_new', 'mgr_ravi', 'raviraaaj', 'raviraaaj'),
			('u_dave', 'mgr_dave', 'Dave', 'dave_d')`,

		// Players
		`INSERT INTO players (player_id, full_name, position, nfl_team, status, active, search_rank, search_full_name) VALUES
			('p_mahomes', 'Patrick Mahomes', 'QB', 'KC', 'Active', 1, 10, 'patrickmahomes'),
			('p_jefferson', 'Justin Jefferson', 'WR', 'MIN', 'Active', 1, 5, 'justinjefferson'),
			('p_kelce', 'Travis Kelce', 'TE', 'KC', 'Active', 1, 25, 'traviskelce'),
			('p_cmac', 'Christian McCaffrey', 'RB', 'SF', 'Active', 1, 2, 'christianmccaffrey'),
			('p_bench_wr', 'Tank Dell', 'WR', 'HOU', 'Active', 1, 60, 'tankdell'),
			('p_waiver_rb', 'Kyren Williams', 'RB', 'LAR', 'Active', 1, 18, 'kyrenwilliams')`,

		// Leagues:
		// 2020 supplemental (COVIDirty Dozen)
		// 2023 regular (SUPER_FLEX)
		// 2024 regular (DEF instead of SUPER_FLEX)
		// 2025 regular (TE Premium bonus_rec_te = 0.5)
		`INSERT INTO leagues (league_id, season, name, status, is_supplemental, total_rosters, divisions_count, start_week, playoff_week_start, final_leg, playoff_teams, playoff_type, max_keepers, waiver_budget, trade_deadline) VALUES
			('lg_2020', 2020, 'COVIDirty Dozen', 'complete', 1, 4, 2, 1, 2, 2, 2, 0, 0, 100, 10),
			('lg_2023', 2023, 'Dirty Dozen', 'complete', 0, 4, 2, 1, 3, 3, 2, 0, 2, 100, 11),
			('lg_2024', 2024, 'Dirty Dozen', 'complete', 0, 4, 2, 1, 3, 3, 2, 0, 2, 100, 11),
			('lg_2025', 2025, 'Dirty Dozen', 'complete', 0, 4, 2, 1, 3, 3, 2, 0, 2, 100, 11)`,

		// Divisions
		`INSERT INTO league_divisions (league_id, division_id, name) VALUES
			('lg_2020', 1, 'North'), ('lg_2020', 2, 'South'),
			('lg_2023', 1, 'East'), ('lg_2023', 2, 'West'),
			('lg_2024', 1, 'East'), ('lg_2024', 2, 'West'),
			('lg_2025', 1, 'East'), ('lg_2025', 2, 'West')`,

		// Roster slots: 2023 has SUPER_FLEX; 2024 swaps SUPER_FLEX -> DEF; 2025 keeps DEF
		`INSERT INTO league_roster_slots (league_id, slot_index, slot_type, is_starter) VALUES
			('lg_2023', 0, 'QB', 1), ('lg_2023', 1, 'RB', 1), ('lg_2023', 2, 'WR', 1), ('lg_2023', 3, 'TE', 1), ('lg_2023', 4, 'SUPER_FLEX', 1), ('lg_2023', 5, 'BN', 0),
			('lg_2024', 0, 'QB', 1), ('lg_2024', 1, 'RB', 1), ('lg_2024', 2, 'WR', 1), ('lg_2024', 3, 'TE', 1), ('lg_2024', 4, 'DEF', 1), ('lg_2024', 5, 'BN', 0),
			('lg_2025', 0, 'QB', 1), ('lg_2025', 1, 'RB', 1), ('lg_2025', 2, 'WR', 1), ('lg_2025', 3, 'TE', 1), ('lg_2025', 4, 'DEF', 1), ('lg_2025', 5, 'BN', 0)`,

		// Scoring rules: 2025 adds TE Premium (bonus_rec_te = 0.5)
		`INSERT INTO league_scoring_rules (league_id, stat_key, points_norm, points_raw) VALUES
			('lg_2023', 'pass_td', 4.0, 4.0), ('lg_2023', 'rec', 0.5, 0.5),
			('lg_2024', 'pass_td', 4.0, 4.0), ('lg_2024', 'rec', 0.5, 0.5),
			('lg_2025', 'pass_td', 4.0, 4.0), ('lg_2025', 'rec', 0.5, 0.5), ('lg_2025', 'bonus_rec_te', 0.5, 0.5)`,

		// Season teams
		// 2020 (supplemental): Alice wins championship
		`INSERT INTO season_teams (league_id, roster_id, owner_user_id, manager_id, division_id, team_name, wins, losses, ties, fpts, fpts_against, ppts, waiver_budget_used, regular_season_rank, final_standing, made_playoffs, is_champion) VALUES
			('lg_2020', 1, 'u_alice', 'mgr_alice', 1, 'Alice Covid Squad', 1, 0, 0, 120.0, 100.0, 130.0, 10, 1, 1, 1, 1),
			('lg_2020', 2, 'u_ravi_old', 'mgr_ravi', 1, 'Ravi 2020', 0, 1, 0, 100.0, 120.0, 110.0, 0, 2, 2, 1, 0),
			('lg_2020', 3, 'u_bob', 'mgr_bob', 2, 'Bob 2020', 1, 0, 0, 95.0, 90.0, 100.0, 0, 3, 3, 0, 0),
			('lg_2020', 4, 'u_dave', 'mgr_dave', 2, 'Dave 2020', 0, 1, 0, 90.0, 95.0, 100.0, 0, 4, 4, 0, 0)`,

		// 2024 (main): Ravi beats Alice in regular season & playoffs; Bob 3rd, Dave 4th
		`INSERT INTO season_teams (league_id, roster_id, owner_user_id, manager_id, division_id, team_name, wins, losses, ties, fpts, fpts_against, ppts, waiver_budget_used, regular_season_rank, final_standing, made_playoffs, is_champion) VALUES
			('lg_2024', 1, 'u_alice', 'mgr_alice', 1, 'Alice Aces', 1, 1, 0, 210.0, 220.0, 240.0, 25, 2, 2, 1, 0),
			('lg_2024', 2, 'u_ravi_new', 'mgr_ravi', 1, 'Ravi Rockets', 2, 0, 0, 250.0, 200.0, 260.0, 40, 1, 1, 1, 1),
			('lg_2024', 3, 'u_bob', 'mgr_bob', 2, 'Bob Bombers', 1, 1, 0, 190.0, 200.0, 210.0, 15, 3, 3, 0, 0),
			('lg_2024', 4, 'u_dave', 'mgr_dave', 2, 'Dave Ducks', 0, 2, 0, 170.0, 200.0, 195.0, 0, 4, 4, 0, 0)`,

		// Bracket matches for 2024 (week 3)
		`INSERT INTO bracket_matches (league_id, bracket_type, match_num, round, week, t1_roster_id, t2_roster_id, winner_roster_id, loser_roster_id, placement_rank) VALUES
			('lg_2024', 'winners', 1, 1, 3, 2, 1, 2, 1, 1),
			('lg_2024', 'losers', 1, 1, 3, 3, 4, 4, 3, 1)`,

		// Matchups:
		// 2020 week 1 regular: Alice (120) vs Ravi (100), Bob (95) vs Dave (90)
		`INSERT INTO matchups (league_id, week, matchup_id, game_type, team1_roster_id, team1_manager_id, team1_points, team2_roster_id, team2_manager_id, team2_points, winner_roster_id, loser_roster_id, is_tie, margin) VALUES
			('lg_2020', 1, 1, 'regular', 1, 'mgr_alice', 120.0, 2, 'mgr_ravi', 100.0, 1, 2, 0, 20.0),
			('lg_2020', 1, 2, 'regular', 3, 'mgr_bob', 95.0, 4, 'mgr_dave', 90.0, 3, 4, 0, 5.0)`,

		// 2024 week 1 regular: Alice (100) vs Ravi (130), Bob (90) vs Dave (80)
		// 2024 week 2 regular: Alice (110) vs Bob (100), Ravi (120) vs Dave (90)
		// 2024 week 3 playoffs: Ravi (140) vs Alice (115) [winners_bracket], Bob (105) vs Dave (85) [losers_bracket]
		`INSERT INTO matchups (league_id, week, matchup_id, game_type, bracket_type, bracket_round, bracket_match_num, placement_rank, team1_roster_id, team1_manager_id, team1_points, team2_roster_id, team2_manager_id, team2_points, winner_roster_id, loser_roster_id, is_tie, margin) VALUES
			('lg_2024', 1, 1, 'regular', NULL, NULL, NULL, NULL, 1, 'mgr_alice', 100.0, 2, 'mgr_ravi', 130.0, 2, 1, 0, 30.0),
			('lg_2024', 1, 2, 'regular', NULL, NULL, NULL, NULL, 3, 'mgr_bob', 90.0, 4, 'mgr_dave', 80.0, 3, 4, 0, 10.0),
			('lg_2024', 2, 1, 'regular', NULL, NULL, NULL, NULL, 1, 'mgr_alice', 110.0, 3, 'mgr_bob', 100.0, 1, 3, 0, 10.0),
			('lg_2024', 2, 2, 'regular', NULL, NULL, NULL, NULL, 2, 'mgr_ravi', 120.0, 4, 'mgr_dave', 90.0, 2, 4, 0, 30.0),
			('lg_2024', 3, 1, 'winners_bracket', 'winners', 1, 1, 1, 1, 'mgr_alice', 115.0, 2, 'mgr_ravi', 140.0, 2, 1, 0, 25.0),
			('lg_2024', 3, 2, 'losers_bracket', 'losers', 1, 1, 1, 3, 'mgr_bob', 105.0, 4, 'mgr_dave', 85.0, 3, 4, 0, 20.0)`,

		// Team weeks for 2020 week 1
		`INSERT INTO team_weeks (league_id, week, roster_id, manager_id, matchup_id, game_type, opponent_roster_id, opponent_manager_id, points, effective_points, opponent_points, result, bench_points, optimal_points) VALUES
			('lg_2020', 1, 1, 'mgr_alice', 1, 'regular', 2, 'mgr_ravi', 120.0, 120.0, 100.0, 'W', 30.0, 130.0),
			('lg_2020', 1, 2, 'mgr_ravi', 1, 'regular', 1, 'mgr_alice', 100.0, 100.0, 120.0, 'L', 20.0, 110.0),
			('lg_2020', 1, 3, 'mgr_bob', 2, 'regular', 4, 'mgr_dave', 95.0, 95.0, 90.0, 'W', 15.0, 100.0),
			('lg_2020', 1, 4, 'mgr_dave', 2, 'regular', 3, 'mgr_bob', 90.0, 90.0, 95.0, 'L', 10.0, 100.0)`,

		// Team weeks for 2024 weeks 1, 2, 3
		// Week 1 scores: Ravi 130 (3-0 all-play), Alice 100 (2-1), Bob 90 (1-2), Dave 80 (0-3)
		// Week 2 scores: Ravi 120 (3-0 all-play), Alice 110 (2-1), Bob 100 (1-2), Dave 90 (0-3)
		// Total regular all-play: Ravi 6-0, Alice 4-2, Bob 2-4, Dave 0-6
		`INSERT INTO team_weeks (league_id, week, roster_id, manager_id, matchup_id, game_type, opponent_roster_id, opponent_manager_id, points, effective_points, opponent_points, result, bench_points, optimal_points) VALUES
			('lg_2024', 1, 1, 'mgr_alice', 1, 'regular', 2, 'mgr_ravi', 100.0, 100.0, 130.0, 'L', 40.0, 125.0),
			('lg_2024', 1, 2, 'mgr_ravi', 1, 'regular', 1, 'mgr_alice', 130.0, 130.0, 100.0, 'W', 20.0, 130.0),
			('lg_2024', 1, 3, 'mgr_bob', 2, 'regular', 4, 'mgr_dave', 90.0, 90.0, 80.0, 'W', 10.0, 100.0),
			('lg_2024', 1, 4, 'mgr_dave', 2, 'regular', 3, 'mgr_bob', 80.0, 80.0, 90.0, 'L', 15.0, 90.0),

			('lg_2024', 2, 1, 'mgr_alice', 1, 'regular', 3, 'mgr_bob', 110.0, 110.0, 100.0, 'W', 20.0, 125.0),
			('lg_2024', 2, 2, 'mgr_ravi', 2, 'regular', 4, 'mgr_dave', 120.0, 120.0, 90.0, 'W', 30.0, 130.0),
			('lg_2024', 2, 3, 'mgr_bob', 1, 'regular', 1, 'mgr_alice', 100.0, 100.0, 110.0, 'L', 20.0, 110.0),
			('lg_2024', 2, 4, 'mgr_dave', 2, 'regular', 2, 'mgr_ravi', 90.0, 90.0, 120.0, 'L', 15.0, 105.0),

			('lg_2024', 3, 1, 'mgr_alice', 1, 'winners_bracket', 2, 'mgr_ravi', 115.0, 115.0, 140.0, 'L', 30.0, 125.0),
			('lg_2024', 3, 2, 'mgr_ravi', 1, 'winners_bracket', 1, 'mgr_alice', 140.0, 140.0, 115.0, 'W', 10.0, 140.0),
			('lg_2024', 3, 3, 'mgr_bob', 2, 'losers_bracket', 4, 'mgr_dave', 105.0, 105.0, 85.0, 'W', 12.0, 110.0),
			('lg_2024', 3, 4, 'mgr_dave', 2, 'losers_bracket', 3, 'mgr_bob', 85.0, 85.0, 105.0, 'L', 8.0, 95.0)`,

		// Team week players (for matchup detail, keeper points, and player history)
		`INSERT INTO team_week_players (league_id, week, roster_id, player_id, points, is_starter, starter_slot_index, starter_slot_type) VALUES
			('lg_2024', 1, 1, 'p_mahomes', 25.0, 1, 0, 'QB'),
			('lg_2024', 1, 1, 'p_jefferson', 30.0, 1, 2, 'WR'),
			('lg_2024', 1, 1, 'p_bench_wr', 40.0, 0, NULL, NULL),
			('lg_2024', 1, 2, 'p_cmac', 35.0, 1, 1, 'RB'),
			('lg_2024', 1, 2, 'p_kelce', 20.0, 1, 3, 'TE'),
			('lg_2024', 2, 1, 'p_jefferson', 22.5, 1, 2, 'WR'),
			('lg_2024', 3, 1, 'p_jefferson', 18.5, 1, 2, 'WR'),
			('lg_2020', 1, 1, 'p_jefferson', 15.0, 1, 2, 'WR')`,

		// Drafts, slots, picks (with keepers)
		`INSERT INTO drafts (draft_id, league_id, season, status, draft_type, rounds, teams) VALUES
			('dr_2020', 'lg_2020', 2020, 'complete', 'snake', 2, 4),
			('dr_2024', 'lg_2024', 2024, 'complete', 'snake', 2, 4)`,
		`INSERT INTO draft_slots (draft_id, draft_slot, roster_id, sleeper_user_id, manager_id) VALUES
			('dr_2024', 1, 1, 'u_alice', 'mgr_alice'),
			('dr_2024', 2, 2, 'u_ravi_new', 'mgr_ravi'),
			('dr_2024', 3, 3, 'u_bob', 'mgr_bob'),
			('dr_2024', 4, 4, 'u_dave', 'mgr_dave')`,
		`INSERT INTO draft_picks (draft_id, pick_no, league_id, round, draft_slot, pick_in_round, roster_id, picked_by_user_id, manager_id, player_id, is_keeper, player_name_snapshot, position_snapshot, nfl_team_snapshot) VALUES
			('dr_2020', 1, 'lg_2020', 1, 1, 1, 1, 'u_alice', 'mgr_alice', 'p_jefferson', 1, 'Justin Jefferson', 'WR', 'MIN'),
			('dr_2024', 1, 'lg_2024', 1, 1, 1, 1, 'u_alice', 'mgr_alice', 'p_jefferson', 1, 'Justin Jefferson', 'WR', 'MIN'),
			('dr_2024', 2, 'lg_2024', 1, 2, 2, 2, 'u_ravi_new', 'mgr_ravi', 'p_cmac', 0, 'Christian McCaffrey', 'RB', 'SF')`,

		// Transactions: complete waiver, failed waiver with failure notes, trade, and supplemental 2020 waiver
		`INSERT INTO transactions (transaction_id, league_id, week, leg, type, status, creator_user_id, creator_manager_id, waiver_bid, waiver_seq, created_at, notes) VALUES
			('tx_win_waiver', 'lg_2024', 1, 1, 'waiver', 'complete', 'u_ravi_new', 'mgr_ravi', 40, 1, 1726000000, 'Your waiver claim was processed successfully!'),
			('tx_fail_waiver', 'lg_2024', 1, 1, 'waiver', 'failed', 'u_alice', 'mgr_alice', 35, 2, 1726000001, 'This player was claimed by another owner with a higher bid.'),
			('tx_trade', 'lg_2024', 2, 2, 'trade', 'complete', 'u_alice', 'mgr_alice', NULL, NULL, 1726600000, NULL),
			('tx_2020_waiver', 'lg_2020', 1, 1, 'waiver', 'complete', 'u_alice', 'mgr_alice', 10, 1, 1600000000, NULL)`,

		`INSERT INTO transaction_rosters (transaction_id, roster_id, consented) VALUES
			('tx_win_waiver', 2, 1),
			('tx_fail_waiver', 1, 1),
			('tx_trade', 1, 1),
			('tx_trade', 2, 1),
			('tx_2020_waiver', 1, 1)`,

		`INSERT INTO transaction_assets (transaction_id, asset_type, direction, roster_id, counterparty_roster_id, player_id, pick_season, pick_round, pick_original_roster_id, faab_amount) VALUES
			('tx_win_waiver', 'player', 'add', 2, NULL, 'p_waiver_rb', NULL, NULL, NULL, NULL),
			('tx_fail_waiver', 'player', 'add', 1, NULL, 'p_waiver_rb', NULL, NULL, NULL, NULL),
			('tx_trade', 'player', 'add', 1, 2, 'p_kelce', NULL, NULL, NULL, NULL),
			('tx_trade', 'player', 'drop', 2, 1, 'p_kelce', NULL, NULL, NULL, NULL),
			('tx_trade', 'player', 'add', 2, 1, 'p_bench_wr', NULL, NULL, NULL, NULL),
			('tx_trade', 'player', 'drop', 1, 2, 'p_bench_wr', NULL, NULL, NULL, NULL),
			('tx_2020_waiver', 'player', 'add', 1, NULL, 'p_waiver_rb', NULL, NULL, NULL, NULL)`,
	}

	for _, stmt := range stmts {
		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed SQL failed:\n%s\nerr: %v", stmt, err)
		}
	}
}

func TestGoldViewsDirectQueries(t *testing.T) {
	ctx := context.Background()
	_, conn, _ := setupFixtureRepo(t)

	// 1. v_season_standings
	var divName, canonName string
	var isChamp int
	if err := conn.QueryRowContext(ctx, `
		SELECT division_name, canonical_name, is_champion
		FROM v_season_standings
		WHERE season = 2024 AND roster_id = 2
	`).Scan(&divName, &canonName, &isChamp); err != nil {
		t.Fatalf("query v_season_standings: %v", err)
	}
	if divName != "East" || canonName != "raviraaaj" || isChamp != 1 {
		t.Errorf("v_season_standings got (%q, %q, %d), want (East, raviraaaj, 1)", divName, canonName, isChamp)
	}

	// 2. v_manager_season_summary: all-play, playoff W-L, avg bench, lineup efficiency
	var regW, regL, poW, poL, apW, apL int
	var totalPF, totalPA, avgBench, eff float64
	if err := conn.QueryRowContext(ctx, `
		SELECT regular_wins, regular_losses, playoff_wins, playoff_losses,
		       all_play_wins, all_play_losses, total_pf, total_pa, avg_bench_points, lineup_efficiency
		FROM v_manager_season_summary
		WHERE season = 2024 AND manager_id = 'mgr_alice'
	`).Scan(&regW, &regL, &poW, &poL, &apW, &apL, &totalPF, &totalPA, &avgBench, &eff); err != nil {
		t.Fatalf("query v_manager_season_summary: %v", err)
	}
	// Alice 2024: reg 1-1, playoff 0-1, all-play 4-2, total PF 100+110+115=325, PA 130+100+140=370
	// bench: (40+20+30)/3 = 30.0, optimal: 125+125+125 = 375, eff = 325/375 = 0.8667
	if regW != 1 || regL != 1 || poW != 0 || poL != 1 || apW != 4 || apL != 2 {
		t.Errorf("v_manager_season_summary records = reg %d-%d po %d-%d ap %d-%d, want reg 1-1 po 0-1 ap 4-2", regW, regL, poW, poL, apW, apL)
	}
	if totalPF != 325.0 || totalPA != 370.0 || avgBench != 30.0 || math.Abs(eff-0.8667) > 1e-4 {
		t.Errorf("v_manager_season_summary metrics = pf %.2f pa %.2f bench %.2f eff %.4f", totalPF, totalPA, avgBench, eff)
	}

	// 3. v_head_to_head_games: canonical ordering manager_a_id <= manager_b_id
	var h2hCount int
	if err := conn.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM v_head_to_head_games
		WHERE manager_a_id = 'mgr_alice' AND manager_b_id = 'mgr_ravi'
	`).Scan(&h2hCount); err != nil {
		t.Fatalf("query v_head_to_head_games: %v", err)
	}
	if h2hCount != 3 { // 2020 w1, 2024 w1, 2024 w3
		t.Errorf("v_head_to_head_games Alice-Ravi count = %d, want 3", h2hCount)
	}

	// 4. v_keeper_history: Justin Jefferson kept in 2024 by Alice -> 30 + 22.5 + 18.5 = 71.0 pts
	var keeperPts float64
	var weeksStarted int
	if err := conn.QueryRowContext(ctx, `
		SELECT total_points, weeks_started
		FROM v_keeper_history
		WHERE season = 2024 AND player_id = 'p_jefferson'
	`).Scan(&keeperPts, &weeksStarted); err != nil {
		t.Fatalf("query v_keeper_history: %v", err)
	}
	if keeperPts != 71.0 || weeksStarted != 3 {
		t.Errorf("v_keeper_history Jefferson 2024 = (%.2f pts, %d starts), want (71.00, 3)", keeperPts, weeksStarted)
	}

	// 5. v_rule_changes
	var tePrem float64
	if err := conn.QueryRowContext(ctx, `
		SELECT rule_value FROM v_rule_changes
		WHERE season = 2025 AND rule_category = 'scoring' AND rule_key = 'bonus_rec_te'
	`).Scan(&tePrem); err != nil {
		t.Fatalf("query v_rule_changes: %v", err)
	}
	if tePrem != 0.5 {
		t.Errorf("bonus_rec_te = %.2f, want 0.50", tePrem)
	}

	// 6. v_transactions_detailed preserves status
	var completeRows, failedRows int
	if err := conn.QueryRowContext(ctx, `
		SELECT
			SUM(CASE WHEN status = 'complete' THEN 1 ELSE 0 END),
			SUM(CASE WHEN status = 'failed' THEN 1 ELSE 0 END)
		FROM v_transactions_detailed
	`).Scan(&completeRows, &failedRows); err != nil {
		t.Fatalf("query v_transactions_detailed: %v", err)
	}
	if completeRows == 0 || failedRows != 1 {
		t.Errorf("v_transactions_detailed complete=%d failed=%d, want >0 and 1", completeRows, failedRows)
	}
}

func TestListSeasonsSupplementalToggle(t *testing.T) {
	ctx := context.Background()
	repo, _, _ := setupFixtureRepo(t)

	noSupp, err := repo.ListSeasons(ctx, ListSeasonsOptions{IncludeSupplemental: false})
	if err != nil {
		t.Fatalf("ListSeasons(false): %v", err)
	}
	if len(noSupp) != 3 {
		t.Fatalf("IncludeSupplemental=false returned %d seasons, want 3", len(noSupp))
	}
	for _, s := range noSupp {
		if s.Season == 2020 || s.IsSupplemental {
			t.Errorf("unexpected supplemental season in IncludeSupplemental=false: %+v", s)
		}
	}

	withSupp, err := repo.ListSeasons(ctx, ListSeasonsOptions{IncludeSupplemental: true})
	if err != nil {
		t.Fatalf("ListSeasons(true): %v", err)
	}
	if len(withSupp) != 4 {
		t.Fatalf("IncludeSupplemental=true returned %d seasons, want 4", len(withSupp))
	}
	if withSupp[0].Season != 2020 || !withSupp[0].IsSupplemental || withSupp[0].Name != "COVIDirty Dozen" {
		t.Errorf("expected first season to be 2020 COVIDirty Dozen supplemental, got %+v", withSupp[0])
	}
}

func TestGetLeagueRulesAndDiff(t *testing.T) {
	ctx := context.Background()
	repo, _, _ := setupFixtureRepo(t)

	// 2023 -> 2024: SUPER_FLEX removed, DEF added
	diff24, err := repo.GetLeagueRules(ctx, LeagueRulesOptions{
		Season:        2023,
		CompareSeason: 2024,
	})
	if err != nil {
		t.Fatalf("GetLeagueRules(2023 vs 2024): %v", err)
	}
	foundRemovedSF, foundAddedDEF := false, false
	for _, d := range diff24.Diffs {
		if d.Category == "roster_slot" && d.Key == "SUPER_FLEX" && d.ChangeType == "removed" {
			foundRemovedSF = true
		}
		if d.Category == "roster_slot" && d.Key == "DEF" && d.ChangeType == "added" {
			foundAddedDEF = true
		}
	}
	if !foundRemovedSF || !foundAddedDEF {
		t.Errorf("expected SUPER_FLEX removed & DEF added in 2023->2024 diffs, got %+v", diff24.Diffs)
	}

	// 2024 -> 2025: bonus_rec_te added (0.5)
	diff25, err := repo.GetLeagueRules(ctx, LeagueRulesOptions{
		Season:        2024,
		CompareSeason: 2025,
	})
	if err != nil {
		t.Fatalf("GetLeagueRules(2024 vs 2025): %v", err)
	}
	foundTEPrem := false
	for _, d := range diff25.Diffs {
		if d.Category == "scoring" && d.Key == "bonus_rec_te" && d.ChangeType == "added" && d.ToValue != nil && *d.ToValue == 0.5 {
			foundTEPrem = true
		}
	}
	if !foundTEPrem {
		t.Errorf("expected bonus_rec_te=0.5 added in 2024->2025 diffs, got %+v", diff25.Diffs)
	}
}

func TestManagerCareerStatsAndLeaderboard(t *testing.T) {
	ctx := context.Background()
	repo, _, _ := setupFixtureRepo(t)

	// Alice excluding 2020 supplemental: 1 season (2024), 0 championships, regular 1-1, playoff 0-1, all 1-2
	aliceNoSupp, err := repo.GetManagerCareerStats(ctx, ManagerCareerStatsOptions{
		Manager:             "Alice",
		IncludeSupplemental: false,
		GameScope:           GameScopeAll,
	})
	if err != nil {
		t.Fatalf("GetManagerCareerStats(no supp): %v", err)
	}
	if aliceNoSupp.SeasonsPlayed != 1 || aliceNoSupp.Championships != 0 || aliceNoSupp.Wins != 1 || aliceNoSupp.Losses != 2 {
		t.Errorf("Alice(no supp, all) = seasons=%d champs=%d %d-%d, want 1, 0, 1-2",
			aliceNoSupp.SeasonsPlayed, aliceNoSupp.Championships, aliceNoSupp.Wins, aliceNoSupp.Losses)
	}

	// Alice including 2020 supplemental: 2 seasons, 1 championship, all 2-2
	aliceWithSupp, err := repo.GetManagerCareerStats(ctx, ManagerCareerStatsOptions{
		Manager:             "Alice",
		IncludeSupplemental: true,
		GameScope:           GameScopeAll,
	})
	if err != nil {
		t.Fatalf("GetManagerCareerStats(with supp): %v", err)
	}
	if aliceWithSupp.SeasonsPlayed != 2 || aliceWithSupp.Championships != 1 || aliceWithSupp.Wins != 2 || aliceWithSupp.Losses != 2 {
		t.Errorf("Alice(with supp, all) = seasons=%d champs=%d %d-%d, want 2, 1, 2-2",
			aliceWithSupp.SeasonsPlayed, aliceWithSupp.Championships, aliceWithSupp.Wins, aliceWithSupp.Losses)
	}

	// Playoff scope only for Ravi (fuzzy matched via old alias "raviraj1"): 1-0 in 2024 playoffs
	raviPlayoffs, err := repo.GetManagerCareerStats(ctx, ManagerCareerStatsOptions{
		Manager:             "raviraj1",
		IncludeSupplemental: false,
		GameScope:           GameScopePlayoffs,
	})
	if err != nil {
		t.Fatalf("GetManagerCareerStats(raviraj1 playoffs): %v", err)
	}
	if raviPlayoffs.Manager.ManagerID != "mgr_ravi" || raviPlayoffs.Wins != 1 || raviPlayoffs.Losses != 0 || raviPlayoffs.PointsFor != 140.0 {
		t.Errorf("Ravi playoffs = %+v", raviPlayoffs)
	}

	// Leaderboard sorted by wins (regular scope, no supplemental): Ravi #1 (2-0)
	lb, err := repo.GetAllTimeLeaderboard(ctx, LeaderboardOptions{
		IncludeSupplemental: false,
		GameScope:           GameScopeRegular,
		SortBy:              "wins",
	})
	if err != nil {
		t.Fatalf("GetAllTimeLeaderboard: %v", err)
	}
	if len(lb) != 4 || lb[0].ManagerID != "mgr_ravi" || lb[0].Wins != 2 {
		t.Fatalf("unexpected leaderboard: %+v", lb)
	}
}

func TestHeadToHeadFuzzyAndSupplemental(t *testing.T) {
	ctx := context.Background()
	repo, _, _ := setupFixtureRepo(t)

	// Fuzzy match: "alice_ff" (username) vs "raviraj" (fuzzy/prefix for raviraj1/raviraaaj)
	// Excluding 2020 supplemental: 2 games in 2024 (Ravi 2-0 over Alice)
	h2hNoSupp, err := repo.GetHeadToHead(ctx, HeadToHeadOptions{
		ManagerA:            "alice_ff",
		ManagerB:            "raviraj",
		IncludeSupplemental: false,
		GameScope:           GameScopeAll,
	})
	if err != nil {
		t.Fatalf("GetHeadToHead(no supp): %v", err)
	}
	if h2hNoSupp.TotalGames != 2 || h2hNoSupp.ManagerAWins != 0 || h2hNoSupp.ManagerBWins != 2 {
		t.Errorf("H2H no supp = %d games (%d-%d), want 2 games (0-2)", h2hNoSupp.TotalGames, h2hNoSupp.ManagerAWins, h2hNoSupp.ManagerBWins)
	}

	// Including 2020 supplemental: 3 games (Alice won 2020 w1, Ravi won 2024 w1 & w3 -> 1-2)
	h2hWithSupp, err := repo.GetHeadToHead(ctx, HeadToHeadOptions{
		ManagerA:            "Alice Aces", // team name match!
		ManagerB:            "raviraaaj",
		IncludeSupplemental: true,
		GameScope:           GameScopeAll,
	})
	if err != nil {
		t.Fatalf("GetHeadToHead(with supp): %v", err)
	}
	if h2hWithSupp.TotalGames != 3 || h2hWithSupp.ManagerAWins != 1 || h2hWithSupp.ManagerBWins != 2 {
		t.Errorf("H2H with supp = %d games (%d-%d), want 3 games (1-2)", h2hWithSupp.TotalGames, h2hWithSupp.ManagerAWins, h2hWithSupp.ManagerBWins)
	}

	// Playoffs scope only: 1 game (2024 week 3 winners_bracket)
	h2hPO, err := repo.GetHeadToHead(ctx, HeadToHeadOptions{
		ManagerA:            "Alice",
		ManagerB:            "raviraaaj",
		IncludeSupplemental: true,
		GameScope:           GameScopePlayoffs,
	})
	if err != nil {
		t.Fatalf("GetHeadToHead(playoffs): %v", err)
	}
	if h2hPO.TotalGames != 1 || h2hPO.Games[0].GameType != "winners_bracket" {
		t.Errorf("H2H playoffs = %+v, want 1 winners_bracket game", h2hPO)
	}
}

func TestStandingsBracketMatchupsAndDetail(t *testing.T) {
	ctx := context.Background()
	repo, _, _ := setupFixtureRepo(t)

	// Standings for 2020 rejected when IncludeSupplemental=false
	if _, err := repo.GetSeasonStandings(ctx, SeasonStandingsOptions{Season: 2020, IncludeSupplemental: false}); !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound for 2020 with IncludeSupplemental=false, got %v", err)
	}

	st, err := repo.GetSeasonStandings(ctx, SeasonStandingsOptions{Season: 2024})
	if err != nil {
		t.Fatalf("GetSeasonStandings(2024): %v", err)
	}
	if len(st.Standings) != 4 || st.Standings[0].CanonicalName != "raviraaaj" || !st.Standings[0].IsChampion {
		t.Errorf("unexpected 2024 standings: %+v", st.Standings)
	}

	bracket, err := repo.GetPlayoffBracket(ctx, PlayoffBracketOptions{Season: 2024})
	if err != nil {
		t.Fatalf("GetPlayoffBracket(2024): %v", err)
	}
	if len(bracket.WinnersBracket) != 1 || len(bracket.LosersBracket) != 1 {
		t.Errorf("bracket counts = winners:%d losers:%d, want 1, 1", len(bracket.WinnersBracket), len(bracket.LosersBracket))
	}
	if bracket.WinnersBracket[0].T1Points == nil || *bracket.WinnersBracket[0].T1Points != 140.0 {
		t.Errorf("expected winners bracket T1Points=140.0, got %+v", bracket.WinnersBracket[0])
	}

	wk, err := repo.GetWeekMatchups(ctx, WeekMatchupsOptions{Season: 2024, Week: 1})
	if err != nil {
		t.Fatalf("GetWeekMatchups: %v", err)
	}
	if len(wk.Matchups) != 2 {
		t.Fatalf("expected 2 matchups in 2024 week 1, got %d", len(wk.Matchups))
	}

	detail, err := repo.GetMatchupDetail(ctx, MatchupDetailOptions{Season: 2024, Week: 1, Manager: "Alice"})
	if err != nil {
		t.Fatalf("GetMatchupDetail: %v", err)
	}
	if len(detail.Team1.Starters) != 2 || len(detail.Team1.Bench) != 1 {
		t.Errorf("expected 2 starters and 1 bench for Alice week 1, got %d starters, %d bench", len(detail.Team1.Starters), len(detail.Team1.Bench))
	}
	if detail.Team1.PointsLeftOnBench != 25.0 || detail.Team1.LineupEfficiency == nil || *detail.Team1.LineupEfficiency != 0.8 {
		t.Errorf("unexpected optimal comparison: left=%.2f eff=%v", detail.Team1.PointsLeftOnBench, detail.Team1.LineupEfficiency)
	}
}

func TestDraftRecapAndKeeperHistory(t *testing.T) {
	ctx := context.Background()
	repo, _, _ := setupFixtureRepo(t)

	recap, err := repo.GetDraftRecap(ctx, DraftRecapOptions{Season: 2024})
	if err != nil {
		t.Fatalf("GetDraftRecap(2024): %v", err)
	}
	if len(recap.Slots) != 4 || len(recap.Picks) != 2 {
		t.Fatalf("expected 4 slots and 2 picks, got %d slots, %d picks", len(recap.Slots), len(recap.Picks))
	}
	if !recap.Picks[0].IsKeeper || recap.Picks[0].SeasonPoints != 71.0 {
		t.Errorf("expected pick 1 keeper with 71.0 season points, got %+v", recap.Picks[0])
	}

	kNoSupp, err := repo.GetKeeperHistory(ctx, KeeperHistoryOptions{IncludeSupplemental: false})
	if err != nil {
		t.Fatalf("GetKeeperHistory(no supp): %v", err)
	}
	if len(kNoSupp) != 1 || kNoSupp[0].Season != 2024 {
		t.Errorf("expected 1 keeper without supplemental, got %+v", kNoSupp)
	}

	kWithSupp, err := repo.GetKeeperHistory(ctx, KeeperHistoryOptions{IncludeSupplemental: true})
	if err != nil {
		t.Fatalf("GetKeeperHistory(with supp): %v", err)
	}
	if len(kWithSupp) != 2 {
		t.Errorf("expected 2 keepers with supplemental, got %+v", kWithSupp)
	}
}

func TestTransactionsAndFAABIncludeFailedToggle(t *testing.T) {
	ctx := context.Background()
	repo, _, _ := setupFixtureRepo(t)

	// Default IncludeFailed=false must exclude failed waiver claims.
	txComplete, err := repo.GetTransactions(ctx, TransactionsOptions{
		IncludeSupplemental: false,
		IncludeFailed:       false,
	})
	if err != nil {
		t.Fatalf("GetTransactions(IncludeFailed=false): %v", err)
	}
	if len(txComplete) != 2 { // tx_win_waiver + tx_trade (excludes tx_fail_waiver and 2020 supplemental)
		t.Fatalf("expected 2 complete non-supplemental transactions, got %d: %+v", len(txComplete), txComplete)
	}
	for _, tx := range txComplete {
		if tx.Status != "complete" {
			t.Errorf("unexpected non-complete transaction when IncludeFailed=false: %+v", tx)
		}
	}

	// IncludeFailed=true returns failed waiver with notes.
	txWithFailed, err := repo.GetTransactions(ctx, TransactionsOptions{
		IncludeSupplemental: false,
		IncludeFailed:       true,
	})
	if err != nil {
		t.Fatalf("GetTransactions(IncludeFailed=true): %v", err)
	}
	if len(txWithFailed) != 3 {
		t.Fatalf("expected 3 transactions with failed included, got %d", len(txWithFailed))
	}
	foundFailed := false
	for _, tx := range txWithFailed {
		if tx.TransactionID == "tx_fail_waiver" && tx.Status == "failed" && strings.Contains(tx.Notes, "higher bid") {
			foundFailed = true
		}
	}
	if !foundFailed {
		t.Errorf("expected tx_fail_waiver with failure notes when IncludeFailed=true, got %+v", txWithFailed)
	}

	// FAAB stats: IncludeFailed=false -> only Ravi's $40 winning bid
	faabDefault, err := repo.GetFAABStats(ctx, FAABStatsOptions{
		IncludeSupplemental: false,
		IncludeFailed:       false,
	})
	if err != nil {
		t.Fatalf("GetFAABStats(IncludeFailed=false): %v", err)
	}
	if len(faabDefault.TopBids) != 1 || faabDefault.TopBids[0].Status != "complete" || faabDefault.TopBids[0].WaiverBid != 40 {
		t.Errorf("expected 1 winning $40 bid when IncludeFailed=false, got %+v", faabDefault.TopBids)
	}

	// FAAB stats: IncludeFailed=true -> includes Alice's failed $35 bid with failure notes
	faabWithFailed, err := repo.GetFAABStats(ctx, FAABStatsOptions{
		IncludeSupplemental: false,
		IncludeFailed:       true,
	})
	if err != nil {
		t.Fatalf("GetFAABStats(IncludeFailed=true): %v", err)
	}
	if len(faabWithFailed.TopBids) != 2 {
		t.Fatalf("expected 2 bids when IncludeFailed=true, got %d", len(faabWithFailed.TopBids))
	}
	foundFailedBid := false
	for _, b := range faabWithFailed.TopBids {
		if b.Status == "failed" && b.WaiverBid == 35 && strings.Contains(b.Notes, "higher bid") {
			foundFailedBid = true
		}
	}
	if !foundFailedBid {
		t.Errorf("expected failed $35 FAAB bid with failure notes, got %+v", faabWithFailed.TopBids)
	}
}

func TestPlayerLeagueHistory(t *testing.T) {
	ctx := context.Background()
	repo, _, _ := setupFixtureRepo(t)

	histNoSupp, err := repo.GetPlayerLeagueHistory(ctx, PlayerHistoryOptions{
		Player:              "Justin Jefferson",
		IncludeSupplemental: false,
	})
	if err != nil {
		t.Fatalf("GetPlayerLeagueHistory(no supp): %v", err)
	}
	if histNoSupp.Player.PlayerID != "p_jefferson" || len(histNoSupp.Drafts) != 1 || len(histNoSupp.WeeklyLogs) != 3 {
		t.Errorf("unexpected Jefferson history (no supp): drafts=%d logs=%d", len(histNoSupp.Drafts), len(histNoSupp.WeeklyLogs))
	}
	if len(histNoSupp.SeasonSummaries) != 1 || histNoSupp.SeasonSummaries[0].TotalPoints != 71.0 {
		t.Errorf("unexpected Jefferson season summaries: %+v", histNoSupp.SeasonSummaries)
	}

	histWithSupp, err := repo.GetPlayerLeagueHistory(ctx, PlayerHistoryOptions{
		Player:              "p_jefferson",
		IncludeSupplemental: true,
	})
	if err != nil {
		t.Fatalf("GetPlayerLeagueHistory(with supp): %v", err)
	}
	if len(histWithSupp.Drafts) != 2 || len(histWithSupp.WeeklyLogs) != 4 {
		t.Errorf("expected 2 drafts & 4 weekly logs with supplemental, got %d & %d", len(histWithSupp.Drafts), len(histWithSupp.WeeklyLogs))
	}

	// Verify transactions respect IncludeFailed on player history too
	kyrenDefault, err := repo.GetPlayerLeagueHistory(ctx, PlayerHistoryOptions{
		Player:              "Kyren Williams",
		IncludeSupplemental: false,
		IncludeFailed:       false,
	})
	if err != nil {
		t.Fatalf("GetPlayerLeagueHistory(Kyren default): %v", err)
	}
	if len(kyrenDefault.Transactions) != 1 {
		t.Errorf("expected 1 complete transaction for Kyren, got %d", len(kyrenDefault.Transactions))
	}

	kyrenWithFailed, err := repo.GetPlayerLeagueHistory(ctx, PlayerHistoryOptions{
		Player:              "Kyren Williams",
		IncludeSupplemental: false,
		IncludeFailed:       true,
	})
	if err != nil {
		t.Fatalf("GetPlayerLeagueHistory(Kyren with failed): %v", err)
	}
	if len(kyrenWithFailed.Transactions) != 2 {
		t.Errorf("expected 2 transactions (complete + failed) for Kyren, got %d", len(kyrenWithFailed.Transactions))
	}
}

func TestQueryReadOnlySQLSecurityAndRowCap(t *testing.T) {
	ctx := context.Background()
	repo, _, _ := setupFixtureRepo(t)

	// Valid SELECT and WITH CTE queries succeed (including string literal 'DELETE' and status_updated_at column).
	res, err := repo.QueryReadOnlySQL(ctx, `
		WITH top_teams AS (
			SELECT season, canonical_name, wins, 'DELETE' AS note_literal
			FROM v_season_standings
			WHERE is_supplemental = 0
		)
		SELECT season, canonical_name, wins, note_literal FROM top_teams ORDER BY wins DESC;
	`, ReadOnlySQLOptions{MaxRows: 2})
	if err != nil {
		t.Fatalf("valid WITH SELECT failed: %v", err)
	}
	if res.RowCount != 2 || !res.Truncated {
		t.Errorf("expected 2 truncated rows, got count=%d truncated=%v", res.RowCount, res.Truncated)
	}

	// Reject every write / DDL / PRAGMA / ATTACH / multi-statement attempt.
	unsafeQueries := []struct {
		name string
		sql  string
	}{
		{"INSERT", "INSERT INTO managers (manager_id, canonical_name) VALUES ('x', 'Evil')"},
		{"UPDATE", "UPDATE managers SET canonical_name = 'Evil'"},
		{"DELETE", "DELETE FROM managers"},
		{"PRAGMA", "PRAGMA user_version = 99"},
		{"PRAGMA read", "PRAGMA table_info(managers)"},
		{"ATTACH", "ATTACH DATABASE ':memory:' AS evil"},
		{"DETACH", "DETACH DATABASE main"},
		{"DROP", "DROP TABLE managers"},
		{"ALTER", "ALTER TABLE managers ADD COLUMN x TEXT"},
		{"CREATE", "CREATE TABLE evil (id INT)"},
		{"REPLACE", "REPLACE INTO managers VALUES ('x', 'Evil', NULL)"},
		{"VACUUM", "VACUUM"},
		{"multi-statement injection", "SELECT 1; DELETE FROM managers"},
		{"CTE with DELETE", "WITH d AS (SELECT 1) DELETE FROM managers"},
		{"comment hidden PRAGMA", "-- harmless comment\n/* block */ PRAGMA query_only = OFF"},
		{"empty query", "   -- just a comment"},
	}

	for _, tc := range unsafeQueries {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := repo.QueryReadOnlySQL(ctx, tc.sql, ReadOnlySQLOptions{}); !errors.Is(err, ErrUnsafeSQL) {
				t.Errorf("expected ErrUnsafeSQL for %q, got %v", tc.sql, err)
			}
		})
	}
	// Unterminated block comment must be rejected.
	if _, err := repo.QueryReadOnlySQL(ctx, "SELECT 1 /* unterminated", ReadOnlySQLOptions{}); !errors.Is(err, ErrUnsafeSQL) {
		t.Errorf("expected ErrUnsafeSQL for unterminated comment, got %v", err)
	}
	// UTF-8 identifier alias must tokenize cleanly without error.
	utf8Res, err := repo.QueryReadOnlySQL(ctx, `SELECT 1 AS café`, ReadOnlySQLOptions{
		Timeout: 10 * time.Minute, // exceeds MaxReadOnlyTimeout and should be capped cleanly
	})
	if err != nil {
		t.Fatalf("UTF-8 identifier query failed: %v", err)
	}
	if utf8Res.RowCount != 1 {
		t.Fatalf("expected 1 row, got %d", utf8Res.RowCount)
	}
}
func TestGetTransactionsLimitCapAndBatching(t *testing.T) {
	ctx := context.Background()
	repo, conn, _ := setupFixtureRepo(t)
	// Seed 510 additional transactions (> txAssetBatchSize=250 and > MaxTransactionsLimit=500)
	// to verify both multi-batch IN (...) loading and Limit capping.
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	for i := 0; i < 510; i++ {
		id := fmt.Sprintf("tx_bulk_%03d", i)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO transactions (transaction_id, league_id, week, leg, type, status, creator_user_id, creator_manager_id, created_at)
			VALUES (?, 'lg_2024', 2, 2, 'free_agent', 'complete', 'u_ravi_new', 'mgr_ravi', ?)
		`, id, 1700000000+i); err != nil {
			_ = tx.Rollback()
			t.Fatalf("insert tx %s: %v", id, err)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO transaction_assets (transaction_id, asset_type, direction, roster_id, player_id)
			VALUES (?, 'player', 'add', 1, 'p_mahomes')
		`, id); err != nil {
			_ = tx.Rollback()
			t.Fatalf("insert asset %s: %v", id, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit bulk tx: %v", err)
	}
	got, err := repo.GetTransactions(ctx, TransactionsOptions{
		Season: 2024,
		Limit:  99999, // exceeds MaxTransactionsLimit and SQLite variable bounds
	})
	if err != nil {
		t.Fatalf("GetTransactions(large limit): %v", err)
	}
	if len(got) != MaxTransactionsLimit {
		t.Fatalf("expected limit to cap at %d transactions, got %d", MaxTransactionsLimit, len(got))
	}
	withAssets := 0
	for _, item := range got {
		if len(item.Assets) > 0 {
			withAssets++
		}
	}
	if withAssets != MaxTransactionsLimit {
		t.Fatalf("expected all %d batched transactions to have their asset loaded, got %d", MaxTransactionsLimit, withAssets)
	}
}
func TestResolveManagerAndPlayerErrorContracts(t *testing.T) {
	ctx := context.Background()
	repo, conn, _ := setupFixtureRepo(t)
	if _, err := repo.ResolveManager(ctx, "   "); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("empty manager query: got %v, want ErrInvalidInput", err)
	}
	if _, err := repo.ResolveManager(ctx, "zzzz_nonexistent_mgr"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown manager query: got %v, want ErrNotFound", err)
	}
	if _, err := repo.ResolvePlayer(ctx, "   "); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("empty player query: got %v, want ErrInvalidInput", err)
	}
	if _, err := repo.ResolvePlayer(ctx, "zzzz_nonexistent_player"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown player query: got %v, want ErrNotFound", err)
	}
	// Insert two identically prefixed managers to trigger ErrAmbiguousManager.
	if _, err := conn.ExecContext(ctx, `INSERT INTO managers (manager_id, canonical_name) VALUES ('m_sam1', 'SamA'), ('m_sam2', 'SamB')`); err != nil {
		t.Fatalf("seed ambiguous managers: %v", err)
	}
	if _, err := repo.ResolveManager(ctx, "Sam"); !errors.Is(err, ErrAmbiguousManager) {
		t.Errorf("ambiguous manager query: got %v, want ErrAmbiguousManager", err)
	}
}
