// Package testutil provides shared test helpers. It is imported only from
// _test.go files.
package testutil

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ffmcp/internal/db"
)

const loadTimeout = 2 * time.Second

// fixtureMigrations are applied in order. 001_bronze_raw is deliberately
// skipped: the fixture only populates the silver tables and gold views.
var fixtureMigrations = []string{
	"002_silver_schema.sql",
	"003_gold_views.sql",
}

// OpenFixture returns an in-memory SQLite DB loaded with the silver schema
// (migration 002), the gold views (migration 003) and testdata/fixture.sql,
// with foreign keys enforced. The DB is closed automatically when the test ends.
//
// The pool is pinned to a single connection, because every new connection to
// ":memory:" would see its own empty database. Callers must therefore finish
// (or close) any *sql.Rows before issuing another query on the same DB.
func OpenFixture(t testing.TB) *sql.DB {
	t.Helper()

	root := repoRoot(t)

	// The timeout bounds only the open and load below; the returned DB outlives it.
	ctx, cancel := context.WithTimeout(context.Background(), loadTimeout)
	defer cancel()

	conn, err := db.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open in-memory fixture db: %v", err)
	}
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = conn.Close() })

	files := make([]string, 0, len(fixtureMigrations)+1)
	for _, name := range fixtureMigrations {
		files = append(files, filepath.Join(root, "internal", "db", "migrations", name))
	}
	files = append(files, filepath.Join(root, "testdata", "fixture.sql"))

	for _, path := range files {
		script, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		if _, err := conn.ExecContext(ctx, string(script)); err != nil {
			t.Fatalf("exec %s: %v", path, err)
		}
	}

	return conn
}

// repoRoot walks up from the working directory to the directory holding go.mod.
func repoRoot(t testing.TB) string {
	t.Helper()

	start, err := os.Getwd()
	if err != nil {
		t.Fatalf("get working directory: %v", err)
	}
	for dir := start; ; {
		_, err := os.Stat(filepath.Join(dir, "go.mod"))
		if err == nil {
			return dir
		}
		if !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("stat %s: %v", filepath.Join(dir, "go.mod"), err)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("no go.mod found in %s or any parent directory", start)
		}
		dir = parent
	}
}
