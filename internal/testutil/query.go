package testutil

// SQL used by the fixture loader and its tests. Kept here per the AGENTS.md
// rule that every package keeps its SQL as constants in query.go.
const (
	pragmaForeignKeysSQL     = `PRAGMA foreign_keys;`
	pragmaForeignKeyCheckSQL = `PRAGMA foreign_key_check;`

	countManagersSQL  = `SELECT COUNT(*) FROM managers`
	listManagerIDsSQL = `SELECT manager_id FROM managers ORDER BY manager_id`

	countGoldViewsSQL = `SELECT COUNT(*) FROM sqlite_master WHERE type = 'view' AND name LIKE 'v\_%' ESCAPE '\'`
	tableExistsSQL    = `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`
)
