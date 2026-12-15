package testutil

import (
	"context"
	"database/sql"
	"slices"
	"testing"
	"time"
)

const testTimeout = 2 * time.Second

func queryInt(t *testing.T, conn *sql.DB, query string, args ...any) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	defer cancel()
	var n int
	if err := conn.QueryRowContext(ctx, query, args...).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	return n
}

// fixture.sql lines 20-24 insert exactly four managers.
func TestOpenFixtureHasFourManagers(t *testing.T) {
	conn := OpenFixture(t)

	if got := queryInt(t, conn, countManagersSQL); got != 4 {
		t.Errorf("managers = %d, want 4", got)
	}
}

// The canonical manager ids from fixture.sql lines 21-24, sorted.
func TestOpenFixtureManagerIDs(t *testing.T) {
	conn := OpenFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	defer cancel()

	rows, err := conn.QueryContext(ctx, listManagerIDsSQL)
	if err != nil {
		t.Fatalf("list managers: %v", err)
	}
	defer rows.Close()

	var got []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan manager_id: %v", err)
		}
		got = append(got, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate managers: %v", err)
	}

	want := []string{"mgr_chris", "mgr_daniel", "mgr_dave", "mgr_michael"}
	if !slices.Equal(got, want) {
		t.Errorf("manager ids = %v, want %v", got, want)
	}
}

// The fixture must be loaded with foreign keys enforced (fixture.sql header).
func TestOpenFixtureForeignKeysOn(t *testing.T) {
	conn := OpenFixture(t)

	if got := queryInt(t, conn, pragmaForeignKeysSQL); got != 1 {
		t.Errorf("PRAGMA foreign_keys = %d, want 1", got)
	}
}

// Acceptance: PRAGMA foreign_key_check returns no rows.
func TestOpenFixtureForeignKeyCheckClean(t *testing.T) {
	conn := OpenFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	defer cancel()

	rows, err := conn.QueryContext(ctx, pragmaForeignKeyCheckSQL)
	if err != nil {
		t.Fatalf("foreign_key_check: %v", err)
	}
	defer rows.Close()

	n := 0
	for rows.Next() {
		n++
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate foreign_key_check: %v", err)
	}
	if n != 0 {
		t.Errorf("foreign_key_check returned %d violation rows, want 0", n)
	}
}

// Only migrations 002 and 003 are applied: the six gold views from 003 exist
// (v_season_standings, v_manager_season_summary, v_head_to_head_games,
// v_keeper_history, v_rule_changes, v_transactions_detailed) and the bronze
// table from 001 does not.
func TestOpenFixtureAppliesOnly002And003(t *testing.T) {
	conn := OpenFixture(t)

	if got := queryInt(t, conn, countGoldViewsSQL); got != 6 {
		t.Errorf("gold views = %d, want 6", got)
	}
	if got := queryInt(t, conn, tableExistsSQL, "raw_sleeper_payloads"); got != 0 {
		t.Errorf("raw_sleeper_payloads exists (count %d); migration 001 must not be applied", got)
	}
}

// Acceptance: the DB is closed via t.Cleanup when the test that opened it ends.
func TestOpenFixtureClosedOnCleanup(t *testing.T) {
	var conn *sql.DB
	t.Run("open", func(t *testing.T) {
		conn = OpenFixture(t)
	})
	if conn == nil {
		t.Fatal("OpenFixture did not return a DB")
	}

	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	defer cancel()
	if err := conn.PingContext(ctx); err == nil {
		t.Error("PingContext after subtest cleanup = nil, want a closed-database error")
	}
}
