package db

import "fmt"

const (
	pragmaQueryOnlyOnSQL      = `PRAGMA query_only = ON;`
	pragmaQueryOnlyCheckSQL   = `PRAGMA query_only;`
	pragmaJournalModeWALSQL   = `PRAGMA journal_mode = WAL;`
	pragmaForeignKeysOnSQL    = `PRAGMA foreign_keys = ON;`
	pragmaForeignKeysCheckSQL = `PRAGMA foreign_keys;`
	pragmaBusyTimeoutCheckSQL = `PRAGMA busy_timeout;`
	pragmaBusyTimeoutSetFmt   = `PRAGMA busy_timeout = %d;`

	createMigrationsTableSQL = `
CREATE TABLE IF NOT EXISTS schema_migrations (
    version TEXT PRIMARY KEY,
    applied_at TEXT NOT NULL
);`

	selectAppliedMigrationsSQL = `SELECT version FROM schema_migrations ORDER BY version ASC`
	insertSchemaMigrationSQL   = `INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`
)

func pragmaBusyTimeoutSetSQL(ms int) string {
	return fmt.Sprintf(pragmaBusyTimeoutSetFmt, ms)
}
