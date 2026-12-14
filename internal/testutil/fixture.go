// Package testutil provides shared test helpers. It is imported only from
// _test.go files.
package testutil

import (
	"database/sql"
	"testing"
)

// OpenFixture returns an in-memory SQLite DB loaded with the silver schema
// (migration 002), the gold views (migration 003) and testdata/fixture.sql.
// The DB is closed automatically when the test ends.
func OpenFixture(t testing.TB) *sql.DB {
	t.Helper()
	t.Fatal("OpenFixture: not implemented")
	return nil
}
