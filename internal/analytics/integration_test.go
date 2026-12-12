package analytics

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"ffmcp/internal/db"
)

// TestRealLeagueDBIntegration runs read-only analytical assertions against the real
// workspace data/league.db (if present and migrated to 003_gold_views.sql).
func TestRealLeagueDBIntegration(t *testing.T) {
	dbPath := filepath.Join("..", "..", "data", "league.db")
	if _, err := os.Stat(dbPath); err != nil {
		t.Skipf("real league database not found at %s: %v", dbPath, err)
	}

	ctx := context.Background()
	conn, err := db.OpenReadOnly(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenReadOnly(%s): %v", dbPath, err)
	}
	defer conn.Close()

	// Ensure migration 003 has been applied on data/league.db before asserting Gold views.
	var viewCount int
	if err := conn.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM sqlite_master WHERE type = 'view' AND name = 'v_season_standings'
	`).Scan(&viewCount); err != nil || viewCount == 0 {
		t.Skip("003_gold_views.sql not yet applied to data/league.db")
	}

	repo, err := New(conn, dbPath)
	if err != nil {
		t.Fatalf("analytics.New: %v", err)
	}

	// 1. ListSeasons: 7 linked seasons vs 8 with 2020 COVIDirty Dozen supplemental.
	noSupp, err := repo.ListSeasons(ctx, ListSeasonsOptions{IncludeSupplemental: false})
	if err != nil {
		t.Fatalf("ListSeasons(false): %v", err)
	}
	withSupp, err := repo.ListSeasons(ctx, ListSeasonsOptions{IncludeSupplemental: true})
	if err != nil {
		t.Fatalf("ListSeasons(true): %v", err)
	}
	if len(noSupp) != 7 || len(withSupp) != 8 {
		t.Fatalf("season counts: noSupp=%d withSupp=%d, want 7 and 8", len(noSupp), len(withSupp))
	}
	found2020Supp := false
	for _, s := range withSupp {
		if s.Season == 2020 && s.IsSupplemental {
			found2020Supp = true
		}
	}
	if !found2020Supp {
		t.Errorf("expected 2020 supplemental season in IncludeSupplemental=true")
	}

	// 2. GetLeagueRules diff: 2023 -> 2024 (SUPER_FLEX -> DEF) and 2024 -> 2025 (TE Premium).
	r24, err := repo.GetLeagueRules(ctx, LeagueRulesOptions{Season: 2023, CompareSeason: 2024})
	if err != nil {
		t.Fatalf("GetLeagueRules(2023 vs 2024): %v", err)
	}
	if len(r24.Diffs) == 0 {
		t.Errorf("expected rule diffs between 2023 and 2024")
	}
	r25, err := repo.GetLeagueRules(ctx, LeagueRulesOptions{Season: 2024, CompareSeason: 2025})
	if err != nil {
		t.Fatalf("GetLeagueRules(2024 vs 2025): %v", err)
	}
	if len(r25.Diffs) == 0 {
		t.Errorf("expected rule diffs between 2024 and 2025")
	}

	// 3. Manager career stats & H2H using real Sleeper alias merge (raviraj1 -> raviraaaj).
	raviNoSupp, err := repo.GetManagerCareerStats(ctx, ManagerCareerStatsOptions{
		Manager:             "raviraj1",
		IncludeSupplemental: false,
		GameScope:           GameScopeRegular,
	})
	if err != nil {
		t.Fatalf("GetManagerCareerStats(raviraj1, no supp): %v", err)
	}
	raviWithSupp, err := repo.GetManagerCareerStats(ctx, ManagerCareerStatsOptions{
		Manager:             "raviraaaj",
		IncludeSupplemental: true,
		GameScope:           GameScopeRegular,
	})
	if err != nil {
		t.Fatalf("GetManagerCareerStats(raviraaaj, with supp): %v", err)
	}
	if raviNoSupp.Manager.ManagerID != raviWithSupp.Manager.ManagerID {
		t.Errorf("expected raviraj1 and raviraaaj to resolve to same manager_id, got %s vs %s",
			raviNoSupp.Manager.ManagerID, raviWithSupp.Manager.ManagerID)
	}
	if raviWithSupp.SeasonsPlayed != raviNoSupp.SeasonsPlayed+1 {
		t.Errorf("expected +1 season with supplemental: noSupp=%d withSupp=%d",
			raviNoSupp.SeasonsPlayed, raviWithSupp.SeasonsPlayed)
	}

	h2h, err := repo.GetHeadToHead(ctx, HeadToHeadOptions{
		ManagerA:            "raviraj1",
		ManagerB:            "dirkpboom",
		IncludeSupplemental: true,
		GameScope:           GameScopeAll,
	})
	if err != nil {
		t.Fatalf("GetHeadToHead(raviraj1 vs dirkpboom): %v", err)
	}
	if h2h.TotalGames == 0 {
		t.Errorf("expected >0 H2H games between raviraj1 and dirkpboom")
	}

	// 4. Transactions & FAAB IncludeFailed toggle on real data.
	faabDefault, err := repo.GetFAABStats(ctx, FAABStatsOptions{
		IncludeSupplemental: true,
		IncludeFailed:       false,
		TopBidsLimit:        50,
	})
	if err != nil {
		t.Fatalf("GetFAABStats(default): %v", err)
	}
	for _, b := range faabDefault.TopBids {
		if b.Status != "complete" {
			t.Errorf("unexpected non-complete FAAB bid when IncludeFailed=false: %+v", b)
		}
	}

	faabWithFailed, err := repo.GetFAABStats(ctx, FAABStatsOptions{
		IncludeSupplemental: true,
		IncludeFailed:       true,
		TopBidsLimit:        100,
	})
	if err != nil {
		t.Fatalf("GetFAABStats(with failed): %v", err)
	}
	totalFailedCount := 0
	for _, m := range faabWithFailed.ManagerSummaries {
		totalFailedCount += m.FailedBids
	}
	if totalFailedCount == 0 {
		t.Errorf("expected >0 failed FAAB bids across real league history when IncludeFailed=true")
	}

	// 5. All-time leaderboard, standings, bracket, matchups, draft, keepers, player history, read-only SQL.
	lb, err := repo.GetAllTimeLeaderboard(ctx, LeaderboardOptions{IncludeSupplemental: true, GameScope: GameScopeAll})
	if err != nil || len(lb) == 0 {
		t.Fatalf("GetAllTimeLeaderboard: len=%d err=%v", len(lb), err)
	}
	st25, err := repo.GetSeasonStandings(ctx, SeasonStandingsOptions{Season: 2025})
	if err != nil || len(st25.Standings) != 12 {
		t.Fatalf("GetSeasonStandings(2025): len=%d err=%v", len(st25.Standings), err)
	}
	br25, err := repo.GetPlayoffBracket(ctx, PlayoffBracketOptions{Season: 2025})
	if err != nil || len(br25.WinnersBracket) == 0 {
		t.Fatalf("GetPlayoffBracket(2025): winners=%d err=%v", len(br25.WinnersBracket), err)
	}
	wk25, err := repo.GetWeekMatchups(ctx, WeekMatchupsOptions{Season: 2025, Week: 1})
	if err != nil || len(wk25.Matchups) != 6 {
		t.Fatalf("GetWeekMatchups(2025, w1): len=%d err=%v", len(wk25.Matchups), err)
	}
	md25, err := repo.GetMatchupDetail(ctx, MatchupDetailOptions{Season: 2025, Week: 1, MatchupID: wk25.Matchups[0].MatchupID})
	if err != nil || len(md25.Team1.Starters) == 0 {
		t.Fatalf("GetMatchupDetail(2025, w1): err=%v", err)
	}
	dr25, err := repo.GetDraftRecap(ctx, DraftRecapOptions{Season: 2025})
	if err != nil || len(dr25.Picks) == 0 {
		t.Fatalf("GetDraftRecap(2025): picks=%d err=%v", len(dr25.Picks), err)
	}
	kh, err := repo.GetKeeperHistory(ctx, KeeperHistoryOptions{IncludeSupplemental: true})
	if err != nil || len(kh) == 0 {
		t.Fatalf("GetKeeperHistory: len=%d err=%v", len(kh), err)
	}
	ph, err := repo.GetPlayerLeagueHistory(ctx, PlayerHistoryOptions{Player: "Patrick Mahomes", IncludeSupplemental: true})
	if err != nil || len(ph.WeeklyLogs) == 0 {
		t.Fatalf("GetPlayerLeagueHistory(Patrick Mahomes): logs=%d err=%v", len(ph.WeeklyLogs), err)
	}
	sqlRes, err := repo.QueryReadOnlySQL(ctx, "SELECT season, canonical_name FROM v_season_standings WHERE is_champion = 1 ORDER BY season", ReadOnlySQLOptions{})
	if err != nil || sqlRes.RowCount < 7 {
		t.Fatalf("QueryReadOnlySQL(champions): count=%d err=%v", sqlRes.RowCount, err)
	}
}
