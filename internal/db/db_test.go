package db

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestOpenCreatesParentDirAndEnforcesPragmas(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "nested", "data", "league.db")

	conn, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open(%q) failed: %v", dbPath, err)
	}
	defer conn.Close()

	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("expected database file %q to exist: %v", dbPath, err)
	}

	// Verify pragmas on two separate pooled connections to ensure DSN pragmas apply per-connection.
	conn.SetMaxOpenConns(2)
	c1, err := conn.Conn(ctx)
	if err != nil {
		t.Fatalf("acquire conn 1: %v", err)
	}
	defer c1.Close()

	c2, err := conn.Conn(ctx)
	if err != nil {
		t.Fatalf("acquire conn 2: %v", err)
	}
	defer c2.Close()

	for idx, c := range []*struct {
		name string
		fn   func(query string, dest ...any) error
	}{
		{name: "conn1", fn: func(q string, d ...any) error { return c1.QueryRowContext(ctx, q).Scan(d...) }},
		{name: "conn2", fn: func(q string, d ...any) error { return c2.QueryRowContext(ctx, q).Scan(d...) }},
	} {
		var journalMode string
		if err := c.fn("PRAGMA journal_mode;", &journalMode); err != nil {
			t.Fatalf("%s (%d): query journal_mode: %v", c.name, idx, err)
		}
		if !strings.EqualFold(journalMode, "wal") {
			t.Errorf("%s: journal_mode = %q, want wal", c.name, journalMode)
		}

		var foreignKeys int
		if err := c.fn("PRAGMA foreign_keys;", &foreignKeys); err != nil {
			t.Fatalf("%s (%d): query foreign_keys: %v", c.name, idx, err)
		}
		if foreignKeys != 1 {
			t.Errorf("%s: foreign_keys = %d, want 1", c.name, foreignKeys)
		}

		var busyTimeout int
		if err := c.fn("PRAGMA busy_timeout;", &busyTimeout); err != nil {
			t.Fatalf("%s (%d): query busy_timeout: %v", c.name, idx, err)
		}
		if busyTimeout != 5000 {
			t.Errorf("%s: busy_timeout = %d, want 5000", c.name, busyTimeout)
		}
	}
}

func TestOpenRejectsEmptyPath(t *testing.T) {
	if _, err := Open(context.Background(), "   "); err == nil {
		t.Fatal("expected error for empty db path")
	}
}

func TestMigrateBronzeRawAndIdempotency(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "league.db")

	conn, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer conn.Close()

	// First migration run.
	if err := Migrate(ctx, conn); err != nil {
		t.Fatalf("first Migrate failed: %v", err)
	}

	applied, err := AppliedMigrations(ctx, conn)
	if err != nil {
		t.Fatalf("AppliedMigrations failed: %v", err)
	}
	if len(applied) != 3 || applied[0] != "001_bronze_raw.sql" || applied[1] != "002_silver_schema.sql" || applied[2] != "003_gold_views.sql" {
		t.Fatalf("applied migrations = %v, want [001_bronze_raw.sql 002_silver_schema.sql 003_gold_views.sql]", applied)
	}

	// Verify bronze tables accept data and enforce defaults/constraints.
	if _, err := conn.ExecContext(ctx, `
		INSERT INTO raw_sleeper_payloads (endpoint, payload_json, sha256, fetched_at)
		VALUES (?, ?, ?, ?)
	`, "/league/1389739526129213440", `{"league_id":"1389739526129213440"}`, "abc123", "2026-01-01T00:00:00Z"); err != nil {
		t.Fatalf("insert raw_sleeper_payloads failed: %v", err)
	}

	var isImmutable int
	if err := conn.QueryRowContext(ctx, `
		SELECT is_immutable FROM raw_sleeper_payloads WHERE endpoint = ?
	`, "/league/1389739526129213440").Scan(&isImmutable); err != nil {
		t.Fatalf("select raw_sleeper_payloads failed: %v", err)
	}
	if isImmutable != 0 {
		t.Errorf("is_immutable default = %d, want 0", isImmutable)
	}

	if _, err := conn.ExecContext(ctx, `
		INSERT INTO sync_state (resource_key, last_synced_at, status, payload_hash)
		VALUES (?, ?, ?, ?)
	`, "league:1389739526129213440", "2026-01-01T00:00:00Z", "ok", "abc123"); err != nil {
		t.Fatalf("insert sync_state failed: %v", err)
	}

	// Second migration run must be idempotent and preserve data.
	if err := Migrate(ctx, conn); err != nil {
		t.Fatalf("second Migrate failed: %v", err)
	}

	appliedAfter, err := AppliedMigrations(ctx, conn)
	if err != nil {
		t.Fatalf("AppliedMigrations after second run failed: %v", err)
	}
	if len(appliedAfter) != 3 || appliedAfter[0] != "001_bronze_raw.sql" || appliedAfter[1] != "002_silver_schema.sql" || appliedAfter[2] != "003_gold_views.sql" {
		t.Fatalf("applied migrations after second run = %v, want [001_bronze_raw.sql 002_silver_schema.sql 003_gold_views.sql]", appliedAfter)
	}

	var count int
	if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM raw_sleeper_payloads").Scan(&count); err != nil {
		t.Fatalf("count raw_sleeper_payloads failed: %v", err)
	}
	if count != 1 {
		t.Errorf("raw_sleeper_payloads count = %d, want 1", count)
	}
}

func TestMigrateFSOrderingAndRollback(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "ordering.db")

	conn, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer conn.Close()

	fsys := fstest.MapFS{
		"migrations/002_second.sql": &fstest.MapFile{
			Data: []byte(`INSERT INTO test_order (step) VALUES (2);`),
		},
		"migrations/001_first.sql": &fstest.MapFile{
			Data: []byte(`CREATE TABLE test_order (step INTEGER NOT NULL); INSERT INTO test_order (step) VALUES (1);`),
		},
		"migrations/README.txt": &fstest.MapFile{
			Data: []byte(`ignored non-sql file`),
		},
	}

	if err := migrateFS(ctx, conn, fsys, "migrations"); err != nil {
		t.Fatalf("migrateFS failed: %v", err)
	}

	applied, err := AppliedMigrations(ctx, conn)
	if err != nil {
		t.Fatalf("AppliedMigrations failed: %v", err)
	}
	if len(applied) != 2 || applied[0] != "001_first.sql" || applied[1] != "002_second.sql" {
		t.Fatalf("applied = %v, want [001_first.sql 002_second.sql]", applied)
	}

	// Verify failing migration rolls back and is not recorded.
	fsys["migrations/003_broken.sql"] = &fstest.MapFile{
		Data: []byte(`INSERT INTO test_order (step) VALUES (3); INVALID SQL HERE;`),
	}
	if err := migrateFS(ctx, conn, fsys, "migrations"); err == nil {
		t.Fatal("expected error from broken migration")
	}

	var maxStep int
	if err := conn.QueryRowContext(ctx, "SELECT MAX(step) FROM test_order").Scan(&maxStep); err != nil {
		t.Fatalf("query max step failed: %v", err)
	}
	if maxStep != 2 {
		t.Errorf("maxStep = %d, want 2 (broken migration should have rolled back)", maxStep)
	}
}

func TestOpenReadOnlyEnforcesReadOnlyAndViewsExist(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "readonly.db")

	rw, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	if err := Migrate(ctx, rw); err != nil {
		rw.Close()
		t.Fatalf("Migrate failed: %v", err)
	}
	rw.Close()

	ro, err := OpenReadOnly(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenReadOnly failed: %v", err)
	}
	defer ro.Close()

	// Verify all 6 Gold views are present and queryable.
	views := []string{
		"v_season_standings",
		"v_manager_season_summary",
		"v_head_to_head_games",
		"v_keeper_history",
		"v_rule_changes",
		"v_transactions_detailed",
	}
	for _, v := range views {
		var count int
		if err := ro.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+v).Scan(&count); err != nil {
			t.Errorf("query view %s failed: %v", v, err)
		}
	}

	// Verify writes fail on read-only connection.
	if _, err := ro.ExecContext(ctx, `INSERT INTO managers (manager_id, canonical_name) VALUES ('m1', 'Alice')`); err == nil {
		t.Fatal("expected INSERT on read-only connection to fail, but it succeeded")
	}
}
