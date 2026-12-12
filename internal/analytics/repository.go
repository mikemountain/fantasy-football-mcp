package analytics

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Repository provides typed, parameterized analytical queries over the Silver and Gold layers.
type Repository struct {
	db     *sql.DB
	dbPath string
}

// New creates a new Repository backed by conn.
// dbPath is used by QueryReadOnlySQL to open a dedicated read-only SQLite connection
// (mode=ro&immutable=0 with PRAGMA query_only = ON). If dbPath is empty, the repository
// attempts to discover the database file path via PRAGMA database_list.
func New(conn *sql.DB, dbPath string) (*Repository, error) {
	if conn == nil {
		return nil, errors.New("analytics: database connection is required")
	}
	return &Repository{
		db:     conn,
		dbPath: strings.TrimSpace(dbPath),
	}, nil
}

// resolveDBPath returns the file path to open for read-only SQL queries.
func (r *Repository) resolveDBPath(ctx context.Context) (string, error) {
	if r.dbPath != "" {
		return r.dbPath, nil
	}
	rows, err := r.db.QueryContext(ctx, "PRAGMA database_list;")
	if err != nil {
		return "", fmt.Errorf("discover sqlite db path: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var seq int
		var name, file string
		if err := rows.Scan(&seq, &name, &file); err != nil {
			return "", fmt.Errorf("scan database_list: %w", err)
		}
		if name == "main" && strings.TrimSpace(file) != "" {
			return strings.TrimSpace(file), nil
		}
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("iterate database_list: %w", err)
	}
	return "", errors.New("analytics: read-only SQL requires a file-backed SQLite database path")
}

// normalizeGameScope validates and defaults GameScope.
func normalizeGameScope(scope GameScope) (GameScope, error) {
	s := GameScope(strings.ToLower(strings.TrimSpace(string(scope))))
	switch s {
	case "", GameScopeAll:
		return GameScopeAll, nil
	case GameScopeRegular:
		return GameScopeRegular, nil
	case GameScopePlayoffs:
		return GameScopePlayoffs, nil
	default:
		return "", fmt.Errorf("%w: unsupported game_scope %q (want regular, playoffs, or all)", ErrInvalidInput, scope)
	}
}

func gameScopeSQLCondition(column string, scope GameScope) string {
	switch scope {
	case GameScopeRegular:
		return column + " = 'regular'"
	case GameScopePlayoffs:
		return column + " = 'winners_bracket'"
	default:
		return column + " IN ('regular', 'winners_bracket', 'losers_bracket', 'consolation')"
	}
}

func supplementalFilterInt(includeSupplemental bool) int {
	if includeSupplemental {
		return 1
	}
	return 0
}

func round2(v float64) float64 {
	if v >= 0 {
		return float64(int64(v*100+0.5)) / 100
	}
	return float64(int64(v*100-0.5)) / 100
}

func round4(v float64) float64 {
	if v >= 0 {
		return float64(int64(v*10000+0.5)) / 10000
	}
	return float64(int64(v*10000-0.5)) / 10000
}

func winPct(wins, losses, ties int) float64 {
	total := wins + losses + ties
	if total == 0 {
		return 0
	}
	return round4((float64(wins) + 0.5*float64(ties)) / float64(total))
}
