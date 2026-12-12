package sleeper

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"ffmcp/internal/config"
	"ffmcp/internal/db"
)

type mockSleeperServer struct {
	mu       sync.Mutex
	payloads map[string]string
	hits     map[string]int
	server   *httptest.Server
}

func newMockSleeperServer(t *testing.T, initial map[string]string) *mockSleeperServer {
	t.Helper()
	m := &mockSleeperServer{
		payloads: make(map[string]string, len(initial)),
		hits:     make(map[string]int),
	}
	for k, v := range initial {
		m.payloads[k] = v
	}
	m.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		m.hits[r.URL.Path]++
		body, ok := m.payloads[r.URL.Path]
		m.mu.Unlock()

		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found: ` + r.URL.Path + `"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockSleeperServer) set(endpoint, body string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.payloads[endpoint] = body
}

func (m *mockSleeperServer) resetHits() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hits = make(map[string]int)
}

func (m *mockSleeperServer) hitCount(endpoint string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.hits[endpoint]
}

func (m *mockSleeperServer) totalHits() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	total := 0
	for _, c := range m.hits {
		total += c
	}
	return total
}

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	conn, err := db.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("db.Open failed: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := db.Migrate(ctx, conn); err != nil {
		t.Fatalf("db.Migrate failed: %v", err)
	}
	return conn
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func buildFixturePayloads() map[string]string {
	// Chain: L2026 (in_season, leg 3, nfl leg 2) -> L2025 (complete, leg 2) -> "0"
	// Supplemental: L2020 (complete, leg 2, previous_league_id null)
	// Also L2025 is listed twice if someone adds a duplicate? Config validates no dupes in supplemental,
	// so we test overlapping chain + supplemental separately.
	return map[string]string{
		"/state/nfl":   `{"season":"2026","season_type":"regular","week":2,"leg":2}`,
		"/players/nfl": `{"4046":{"full_name":"Patrick Mahomes","position":"QB"}}`,

		// 2026 (in_season): settings.leg=3, nfl_state.leg=2 => max_week = min(3, 2) = 2
		"/league/L2026":                 `{"league_id":"L2026","previous_league_id":"L2025","season":"2026","status":"in_season","settings":{"start_week":1,"leg":3}}`,
		"/league/L2026/users":           `[{"user_id":"u1"}]`,
		"/league/L2026/rosters":         `[{"roster_id":1}]`,
		"/league/L2026/drafts":          `[{"draft_id":"D2026","league_id":"L2026","season":"2026","status":"complete"}]`,
		"/draft/D2026":                  `{"draft_id":"D2026","draft_order":{"u1":1},"slot_to_roster_id":{"1":1}}`,
		"/draft/D2026/picks":            `[{"pick_no":1,"player_id":"4046"}]`,
		"/league/L2026/winners_bracket": `null`,
		"/league/L2026/losers_bracket":  `null`,
		"/league/L2026/traded_picks":    `[]`,
		"/league/L2026/transactions/0":  `[]`,
		"/league/L2026/matchups/1":      `[{"roster_id":1,"points":100.5}]`,
		"/league/L2026/transactions/1":  `[]`,
		"/league/L2026/matchups/2":      `[{"roster_id":1,"points":112.0}]`,
		"/league/L2026/transactions/2":  `[{"transaction_id":"tx2"}]`,

		// 2025 (complete): settings.start_week=1, settings.leg=2 => weeks 1..2 + tx/0
		"/league/L2025":                 `{"league_id":"L2025","previous_league_id":"0","season":"2025","status":"complete","settings":{"start_week":1,"leg":2}}`,
		"/league/L2025/users":           `[{"user_id":"u1"}]`,
		"/league/L2025/rosters":         `[{"roster_id":1}]`,
		"/league/L2025/drafts":          `[{"draft_id":"D2025","league_id":"L2025","season":"2025","status":"complete"}]`,
		"/draft/D2025":                  `{"draft_id":"D2025","draft_order":{"u1":1},"slot_to_roster_id":{"1":1}}`,
		"/draft/D2025/picks":            `[{"pick_no":1,"player_id":"4046"}]`,
		"/league/L2025/winners_bracket": `[{"r":1,"m":1,"w":1}]`,
		"/league/L2025/losers_bracket":  `[]`,
		"/league/L2025/traded_picks":    `[]`,
		"/league/L2025/transactions/0":  `[{"transaction_id":"off2025"}]`,
		"/league/L2025/matchups/1":      `[{"roster_id":1,"points":95.0}]`,
		"/league/L2025/transactions/1":  `[]`,
		"/league/L2025/matchups/2":      `[{"roster_id":1,"points":120.0}]`,
		"/league/L2025/transactions/2":  `[]`,

		// 2020 (supplemental, complete): previous_league_id null, start_week=1, leg=1
		"/league/L2020":                 `{"league_id":"L2020","previous_league_id":null,"season":"2020","status":"complete","settings":{"start_week":1,"leg":1}}`,
		"/league/L2020/users":           `[{"user_id":"u1"}]`,
		"/league/L2020/rosters":         `[{"roster_id":1}]`,
		"/league/L2020/drafts":          `[{"draft_id":"D2020","league_id":"L2020","season":"2020","status":"complete"}]`,
		"/draft/D2020":                  `{"draft_id":"D2020","draft_order":{"u1":1},"slot_to_roster_id":{"1":1}}`,
		"/draft/D2020/picks":            `[{"pick_no":1,"player_id":"4046"}]`,
		"/league/L2020/winners_bracket": `[{"r":1,"m":1,"w":1}]`,
		"/league/L2020/losers_bracket":  `[]`,
		"/league/L2020/traded_picks":    `[]`,
		"/league/L2020/transactions/0":  `[]`,
		"/league/L2020/matchups/1":      `[{"roster_id":1,"points":88.5}]`,
		"/league/L2020/transactions/1":  `[]`,
	}
}

func TestSyncChainWalkingAndSupplementalDeduplication(t *testing.T) {
	ctx := context.Background()
	mock := newMockSleeperServer(t, buildFixturePayloads())
	conn := openTestDB(t)

	// Include L2025 (already reachable via L2026.previous_league_id) AND L2020 (standalone supplemental)
	// to verify both chain walking and deduplication.
	cfg := &config.Config{
		RootLeagueID:          "L2026",
		SupplementalLeagueIDs: []string{"L2025", "L2020"},
		ManagerAliases:        map[string]string{},
		DBPath:                "ignored.db",
	}

	client := NewClient(WithBaseURL(mock.server.URL), WithRateLimit(0))
	syncer, err := NewSyncer(client, conn, cfg, WithLogger(discardLogger()))
	if err != nil {
		t.Fatalf("NewSyncer failed: %v", err)
	}

	res, err := syncer.SyncFull(ctx, false)
	if err != nil {
		t.Fatalf("SyncFull failed: %v", err)
	}

	var gotIDs []string
	for _, l := range res.DiscoveredLeagues {
		gotIDs = append(gotIDs, l.LeagueID)
	}
	wantIDs := []string{"L2026", "L2025", "L2020"}
	if !reflect.DeepEqual(gotIDs, wantIDs) {
		t.Fatalf("discovered league IDs = %v, want %v", gotIDs, wantIDs)
	}
	if !reflect.DeepEqual(res.SyncedLeagues, wantIDs) {
		t.Fatalf("synced league IDs = %v, want %v", res.SyncedLeagues, wantIDs)
	}

	// Verify week 3 was NOT fetched for L2026 because min(settings.leg=3, nfl_state.leg=2) == 2.
	if mock.hitCount("/league/L2026/matchups/3") != 0 {
		t.Errorf("unexpected fetch of L2026 week 3 matchup")
	}
	// Verify each league endpoint was fetched exactly once (no duplicate fetch of L2025).
	if mock.hitCount("/league/L2025") != 1 || mock.hitCount("/league/L2025/users") != 1 {
		t.Errorf("expected L2025 endpoints fetched once, got /league/L2025=%d /users=%d",
			mock.hitCount("/league/L2025"), mock.hitCount("/league/L2025/users"))
	}

	// Verify /draft/{id} and /draft/{id}/picks and /transactions/0 were stored in raw_sleeper_payloads.
	requiredEndpoints := []struct {
		endpoint  string
		immutable int
	}{
		{"/state/nfl", 0},
		{"/players/nfl", 0},
		{"/league/L2026", 0},
		{"/draft/D2026", 0},
		{"/draft/D2026/picks", 0},
		{"/league/L2026/transactions/0", 0},
		{"/league/L2026/matchups/2", 0},
		{"/league/L2025", 1},
		{"/draft/D2025", 1},
		{"/draft/D2025/picks", 1},
		{"/league/L2025/winners_bracket", 1},
		{"/league/L2025/losers_bracket", 1},
		{"/league/L2025/traded_picks", 1},
		{"/league/L2025/transactions/0", 1},
		{"/league/L2025/matchups/2", 1},
		{"/league/L2020", 1},
		{"/draft/D2020", 1},
		{"/draft/D2020/picks", 1},
		{"/league/L2020/transactions/0", 1},
		{"/league/L2020/matchups/1", 1},
	}
	for _, tc := range requiredEndpoints {
		var imm int
		var sha string
		err := conn.QueryRowContext(ctx,
			`SELECT is_immutable, sha256 FROM raw_sleeper_payloads WHERE endpoint = ?`,
			tc.endpoint,
		).Scan(&imm, &sha)
		if err != nil {
			t.Errorf("endpoint %q missing from raw_sleeper_payloads: %v", tc.endpoint, err)
			continue
		}
		if imm != tc.immutable {
			t.Errorf("endpoint %q is_immutable = %d, want %d", tc.endpoint, imm, tc.immutable)
		}
		if len(sha) != 64 {
			t.Errorf("endpoint %q sha256 length = %d, want 64 hex chars", tc.endpoint, len(sha))
		}
	}
}

func TestSyncImmutabilityCacheSkipAndForce(t *testing.T) {
	ctx := context.Background()
	mock := newMockSleeperServer(t, buildFixturePayloads())
	conn := openTestDB(t)

	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	cfg := &config.Config{
		RootLeagueID:          "L2026",
		SupplementalLeagueIDs: []string{"L2020"},
		ManagerAliases:        map[string]string{},
		DBPath:                "ignored.db",
	}

	client := NewClient(WithBaseURL(mock.server.URL), WithRateLimit(0))
	syncer, err := NewSyncer(
		client, conn, cfg,
		WithLogger(discardLogger()),
		WithClock(func() time.Time { return now }),
	)
	if err != nil {
		t.Fatalf("NewSyncer failed: %v", err)
	}

	// Run 1: populates everything.
	res1, err := syncer.SyncFull(ctx, false)
	if err != nil {
		t.Fatalf("Run 1 SyncFull failed: %v", err)
	}
	if res1.CacheHits != 0 {
		t.Errorf("Run 1 CacheHits = %d, want 0", res1.CacheHits)
	}
	if res1.HTTPCalls != mock.totalHits() {
		t.Errorf("Run 1 HTTPCalls (%d) != server hits (%d)", res1.HTTPCalls, mock.totalHits())
	}

	// Run 2 (1 hour later, force=false): all complete league endpoints (L2025 + L2020) and /players/nfl
	// must be served from cache with 0 HTTP calls!
	now = now.Add(1 * time.Hour)
	mock.resetHits()

	res2, err := syncer.SyncFull(ctx, false)
	if err != nil {
		t.Fatalf("Run 2 SyncFull failed: %v", err)
	}
	if res2.CacheHits == 0 {
		t.Fatalf("Run 2 expected cache hits for immutable leagues + players, got 0")
	}
	if res2.PlayersFetched {
		t.Errorf("Run 2 PlayersFetched = true, want false (within 24h TTL)")
	}
	for ep := range buildFixturePayloads() {
		if ep == "/players/nfl" ||
			len(ep) >= 13 && (ep[:13] == "/league/L2025" || ep[:13] == "/league/L2020") ||
			len(ep) >= 12 && (ep[:12] == "/draft/D2025" || ep[:12] == "/draft/D2020") {
			if hits := mock.hitCount(ep); hits != 0 {
				t.Errorf("Run 2 unexpectedly fetched cached endpoint %q (%d hits)", ep, hits)
			}
		}
	}
	// Mutable league L2026 and /state/nfl MUST have been refreshed.
	if mock.hitCount("/state/nfl") != 1 {
		t.Errorf("Run 2 /state/nfl hits = %d, want 1", mock.hitCount("/state/nfl"))
	}
	if mock.hitCount("/league/L2026") != 1 || mock.hitCount("/league/L2026/matchups/2") != 1 {
		t.Errorf("Run 2 expected mutable L2026 to refresh")
	}

	// Run 3 (force=true): must bypass immutability cache and players TTL and re-fetch everything.
	mock.resetHits()
	mock.set("/league/L2025/users", `[{"user_id":"u1","refreshed":true}]`)

	res3, err := syncer.SyncFull(ctx, true)
	if err != nil {
		t.Fatalf("Run 3 SyncFull(force=true) failed: %v", err)
	}
	if res3.CacheHits != 0 {
		t.Errorf("Run 3 CacheHits = %d, want 0 when force=true", res3.CacheHits)
	}
	if !res3.PlayersFetched {
		t.Errorf("Run 3 PlayersFetched = false, want true when force=true")
	}
	if mock.hitCount("/league/L2025") != 1 || mock.hitCount("/league/L2025/users") != 1 || mock.hitCount("/league/L2020") != 1 {
		t.Errorf("Run 3 expected complete leagues to be re-fetched under force=true")
	}

	var updatedPayload string
	if err := conn.QueryRowContext(ctx, `SELECT payload_json FROM raw_sleeper_payloads WHERE endpoint = '/league/L2025/users'`).Scan(&updatedPayload); err != nil {
		t.Fatalf("query updated payload: %v", err)
	}
	if updatedPayload != `[{"user_id":"u1","refreshed":true}]` {
		t.Errorf("payload not overwritten on force=true: got %q", updatedPayload)
	}
}

func TestSyncCurrentSkipsCompletedAndHandlesTransition(t *testing.T) {
	ctx := context.Background()
	mock := newMockSleeperServer(t, buildFixturePayloads())
	conn := openTestDB(t)

	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	cfg := &config.Config{
		RootLeagueID:          "L2026",
		SupplementalLeagueIDs: []string{"L2020"},
		ManagerAliases:        map[string]string{},
		DBPath:                "ignored.db",
	}

	client := NewClient(WithBaseURL(mock.server.URL), WithRateLimit(0))
	syncer, err := NewSyncer(
		client, conn, cfg,
		WithLogger(discardLogger()),
		WithClock(func() time.Time { return now }),
	)
	if err != nil {
		t.Fatalf("NewSyncer failed: %v", err)
	}

	// First do a full sync so L2025 and L2020 are cached as immutable.
	if _, err := syncer.SyncFull(ctx, false); err != nil {
		t.Fatalf("SyncFull failed: %v", err)
	}

	// Now run SyncCurrent: should only sync L2026 + /state/nfl (and skip L2025, L2020, fresh /players/nfl).
	now = now.Add(2 * time.Hour)
	mock.resetHits()

	res, err := syncer.SyncCurrent(ctx, false)
	if err != nil {
		t.Fatalf("SyncCurrent failed: %v", err)
	}
	if !reflect.DeepEqual(res.SyncedLeagues, []string{"L2026"}) {
		t.Errorf("SyncedLeagues = %v, want [L2026]", res.SyncedLeagues)
	}
	if !reflect.DeepEqual(res.SkippedLeagues, []string{"L2025", "L2020"}) {
		t.Errorf("SkippedLeagues = %v, want [L2025 L2020]", res.SkippedLeagues)
	}
	if mock.hitCount("/league/L2025") != 0 || mock.hitCount("/league/L2020") != 0 || mock.hitCount("/players/nfl") != 0 {
		t.Errorf("SyncCurrent unexpectedly fetched cached complete leagues or fresh players")
	}

	// Now simulate L2026 finishing the season (status transitions from in_season -> complete).
	mock.set("/league/L2026", `{"league_id":"L2026","previous_league_id":"L2025","season":"2026","status":"complete","settings":{"start_week":1,"leg":2}}`)
	mock.set("/league/L2026/winners_bracket", `[{"r":1,"m":1,"w":1}]`)
	mock.resetHits()

	resTransition, err := syncer.SyncCurrent(ctx, false)
	if err != nil {
		t.Fatalf("SyncCurrent on transition failed: %v", err)
	}
	if !reflect.DeepEqual(resTransition.SyncedLeagues, []string{"L2026"}) {
		t.Errorf("expected newly-completed L2026 to finalize once, SyncedLeagues = %v", resTransition.SyncedLeagues)
	}

	// Verify L2026 endpoints are now marked is_immutable = 1.
	var imm int
	if err := conn.QueryRowContext(ctx, `SELECT is_immutable FROM raw_sleeper_payloads WHERE endpoint = '/league/L2026/winners_bracket'`).Scan(&imm); err != nil {
		t.Fatalf("query L2026 winners_bracket: %v", err)
	}
	if imm != 1 {
		t.Errorf("L2026 winners_bracket is_immutable = %d, want 1", imm)
	}

	// Subsequent SyncCurrent skips L2026 as well with 0 HTTP calls to any league.
	mock.resetHits()
	resAfter, err := syncer.SyncCurrent(ctx, false)
	if err != nil {
		t.Fatalf("SyncCurrent after completion failed: %v", err)
	}
	if len(resAfter.SyncedLeagues) != 0 {
		t.Errorf("expected 0 synced leagues after all complete, got %v", resAfter.SyncedLeagues)
	}
	if mock.totalHits() != 1 || mock.hitCount("/state/nfl") != 1 {
		t.Errorf("expected only /state/nfl hit (1 total), got total=%d state=%d", mock.totalHits(), mock.hitCount("/state/nfl"))
	}
}

func TestPlayersNFL24HourTTL(t *testing.T) {
	ctx := context.Background()
	mock := newMockSleeperServer(t, buildFixturePayloads())
	conn := openTestDB(t)

	currentTime := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	cfg := &config.Config{
		RootLeagueID:          "L2020", // single complete league to keep test focused
		SupplementalLeagueIDs: []string{},
		ManagerAliases:        map[string]string{},
		DBPath:                "ignored.db",
	}

	client := NewClient(WithBaseURL(mock.server.URL), WithRateLimit(0))
	syncer, err := NewSyncer(
		client, conn, cfg,
		WithLogger(discardLogger()),
		WithClock(func() time.Time { return currentTime }),
	)
	if err != nil {
		t.Fatalf("NewSyncer failed: %v", err)
	}

	// T = 0h: absent -> must fetch /players/nfl.
	res1, err := syncer.SyncCurrent(ctx, false)
	if err != nil {
		t.Fatalf("T=0 sync failed: %v", err)
	}
	if !res1.PlayersFetched || mock.hitCount("/players/nfl") != 1 {
		t.Fatalf("T=0 expected /players/nfl fetched once, fetched=%v hits=%d", res1.PlayersFetched, mock.hitCount("/players/nfl"))
	}

	// T = 23h59m: still fresh -> must NOT fetch /players/nfl.
	currentTime = currentTime.Add(23*time.Hour + 59*time.Minute)
	mock.resetHits()

	res2, err := syncer.SyncCurrent(ctx, false)
	if err != nil {
		t.Fatalf("T=23h59m sync failed: %v", err)
	}
	if res2.PlayersFetched || mock.hitCount("/players/nfl") != 0 {
		t.Fatalf("T=23h59m expected /players/nfl cache hit, fetched=%v hits=%d", res2.PlayersFetched, mock.hitCount("/players/nfl"))
	}

	// T = 24h01m: stale -> must re-fetch /players/nfl.
	currentTime = currentTime.Add(2 * time.Minute)
	mock.set("/players/nfl", `{"4046":{"full_name":"Patrick Mahomes","position":"QB","v":2}}`)
	mock.resetHits()

	res3, err := syncer.SyncCurrent(ctx, false)
	if err != nil {
		t.Fatalf("T=24h01m sync failed: %v", err)
	}
	if !res3.PlayersFetched || mock.hitCount("/players/nfl") != 1 {
		t.Fatalf("T=24h01m expected /players/nfl re-fetch, fetched=%v hits=%d", res3.PlayersFetched, mock.hitCount("/players/nfl"))
	}

	var stored string
	if err := conn.QueryRowContext(ctx, `SELECT payload_json FROM raw_sleeper_payloads WHERE endpoint = '/players/nfl'`).Scan(&stored); err != nil {
		t.Fatalf("query /players/nfl: %v", err)
	}
	if stored != `{"4046":{"full_name":"Patrick Mahomes","position":"QB","v":2}}` {
		t.Errorf("stored /players/nfl = %q, want updated v2 payload", stored)
	}

	// Even when sync_state is fresh, if the payload row itself is absent, must re-fetch.
	if _, err := conn.ExecContext(ctx, `DELETE FROM raw_sleeper_payloads WHERE endpoint = '/players/nfl'`); err != nil {
		t.Fatalf("delete /players/nfl row: %v", err)
	}
	currentTime = currentTime.Add(5 * time.Minute)
	mock.resetHits()

	res4, err := syncer.SyncCurrent(ctx, false)
	if err != nil {
		t.Fatalf("missing payload row sync failed: %v", err)
	}
	if !res4.PlayersFetched || mock.hitCount("/players/nfl") != 1 {
		t.Fatalf("expected re-fetch when raw_sleeper_payloads row is absent, fetched=%v hits=%d", res4.PlayersFetched, mock.hitCount("/players/nfl"))
	}
}

func TestComputeWeekRange(t *testing.T) {
	tests := []struct {
		name      string
		league    LeagueSummary
		nflState  *NFLState
		wantStart int
		wantMax   int
	}{
		{
			name:      "completed season uses settings.leg",
			league:    LeagueSummary{Season: "2025", Status: "complete", Settings: LeagueSettings{StartWeek: 1, Leg: 17}},
			nflState:  &NFLState{Season: "2026", Leg: 4},
			wantStart: 1,
			wantMax:   17,
		},
		{
			name:      "in_season caps at nfl_state.leg when smaller",
			league:    LeagueSummary{Season: "2026", Status: "in_season", Settings: LeagueSettings{StartWeek: 1, Leg: 10}},
			nflState:  &NFLState{Season: "2026", Leg: 6},
			wantStart: 1,
			wantMax:   6,
		},
		{
			name:      "in_season caps at settings.leg when smaller and still starts at week 1",
			league:    LeagueSummary{Season: "2026", Status: "in_season", Settings: LeagueSettings{StartWeek: 2, Leg: 5}},
			nflState:  &NFLState{Season: "2026", Leg: 9},
			wantStart: 1,
			wantMax:   5,
		},
		{
			name:      "completed season with legacy start_week=3 still syncs from week 1",
			league:    LeagueSummary{Season: "2019", Status: "complete", Settings: LeagueSettings{StartWeek: 3, Leg: 16}},
			nflState:  &NFLState{Season: "2026", Leg: 14},
			wantStart: 1,
			wantMax:   16,
		},
		{
			name:      "pre_draft offseason yields max 0",
			league:    LeagueSummary{Season: "2026", Status: "pre_draft", Settings: LeagueSettings{StartWeek: 1, Leg: 1}},
			nflState:  &NFLState{Season: "2026", Leg: 0},
			wantStart: 1,
			wantMax:   0,
		},
		{
			name:      "default start_week to 1 when zero",
			league:    LeagueSummary{Season: "2025", Status: "complete", Settings: LeagueSettings{StartWeek: 0, Leg: 16}},
			nflState:  &NFLState{Season: "2026", Leg: 0},
			wantStart: 1,
			wantMax:   16,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotStart, gotMax := computeWeekRange(&tc.league, tc.nflState)
			if gotStart != tc.wantStart || gotMax != tc.wantMax {
				t.Errorf("computeWeekRange() = (%d, %d), want (%d, %d)", gotStart, gotMax, tc.wantStart, tc.wantMax)
			}
		})
	}
}
