package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

const (
	driverName     = "sqlite"
	busyTimeoutMS  = 5000
	journalModeWAL = "wal"
)

// Open opens (or creates) a SQLite database at dbPath using modernc.org/sqlite,
// automatically creating parent directories and enforcing WAL journal mode,
// foreign keys, and a 5000ms busy timeout on every connection.
func Open(ctx context.Context, dbPath string) (*sql.DB, error) {
	dbPath = strings.TrimSpace(dbPath)
	if dbPath == "" {
		return nil, errors.New("db path is required")
	}

	if !isMemoryDSN(dbPath) {
		dir := filepath.Dir(dbPath)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("create db parent directory %q: %w", dir, err)
			}
		}
	}

	dsn := buildDSN(dbPath)
	conn, err := sql.Open(driverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite db %q: %w", dbPath, err)
	}

	if err := conn.PingContext(ctx); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("ping sqlite db %q: %w", dbPath, err)
	}

	if err := enforcePragmas(ctx, conn, isMemoryDSN(dbPath)); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("enforce sqlite pragmas on %q: %w", dbPath, err)
	}

	return conn, nil
}

// OpenReadOnly opens an existing SQLite database in strict read-only mode
// (mode=ro&immutable=0) with PRAGMA query_only = ON and busy_timeout = 5000ms.
func OpenReadOnly(ctx context.Context, dbPath string) (*sql.DB, error) {
	dbPath = strings.TrimSpace(dbPath)
	if dbPath == "" {
		return nil, errors.New("db path is required")
	}

	dsn := buildReadOnlyDSN(dbPath)
	conn, err := sql.Open(driverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("open read-only sqlite db %q: %w", dbPath, err)
	}

	if err := conn.PingContext(ctx); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("ping read-only sqlite db %q: %w", dbPath, err)
	}

	if _, err := conn.ExecContext(ctx, "PRAGMA query_only = ON;"); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("enable query_only on %q: %w", dbPath, err)
	}
	var queryOnly int
	if err := conn.QueryRowContext(ctx, "PRAGMA query_only;").Scan(&queryOnly); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("verify query_only on %q: %w", dbPath, err)
	}
	if queryOnly != 1 {
		_ = conn.Close()
		return nil, fmt.Errorf("expected query_only=1 on %q, got %d", dbPath, queryOnly)
	}

	return conn, nil
}

func isMemoryDSN(dbPath string) bool {
	return dbPath == ":memory:" || strings.HasPrefix(dbPath, "file::memory:")
}

func buildReadOnlyDSN(dbPath string) string {
	q := url.Values{}
	q.Set("mode", "ro")
	q.Set("immutable", "0")
	q.Add("_pragma", "query_only(ON)")
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busyTimeoutMS))

	if strings.HasPrefix(dbPath, "file:") {
		sep := "?"
		if strings.Contains(dbPath, "?") {
			sep = "&"
		}
		return dbPath + sep + q.Encode()
	}

	if dbPath == ":memory:" {
		return "file::memory:?" + q.Encode()
	}

	slashPath := filepath.ToSlash(dbPath)
	escaped := strings.NewReplacer(
		"%", "%25",
		"?", "%3F",
		"#", "%23",
	).Replace(slashPath)

	return "file:" + escaped + "?" + q.Encode()
}

func buildDSN(dbPath string) string {
	pragmas := []string{
		"journal_mode(WAL)",
		"foreign_keys(ON)",
		fmt.Sprintf("busy_timeout(%d)", busyTimeoutMS),
	}

	q := url.Values{}
	for _, p := range pragmas {
		q.Add("_pragma", p)
	}

	if strings.HasPrefix(dbPath, "file:") {
		sep := "?"
		if strings.Contains(dbPath, "?") {
			sep = "&"
		}
		return dbPath + sep + q.Encode()
	}

	if dbPath == ":memory:" {
		return "file::memory:?" + q.Encode()
	}

	// Build a valid SQLite file: URI (converting Windows backslashes and escaping ?, #).
	slashPath := filepath.ToSlash(dbPath)
	escaped := strings.NewReplacer(
		"%", "%25",
		"?", "%3F",
		"#", "%23",
	).Replace(slashPath)

	return "file:" + escaped + "?" + q.Encode()
}

func enforcePragmas(ctx context.Context, conn *sql.DB, isMemory bool) error {
	var journalMode string
	if err := conn.QueryRowContext(ctx, "PRAGMA journal_mode = WAL;").Scan(&journalMode); err != nil {
		return fmt.Errorf("set journal_mode=WAL: %w", err)
	}
	if !isMemory && !strings.EqualFold(journalMode, journalModeWAL) {
		return fmt.Errorf("expected journal_mode=%q, got %q", journalModeWAL, journalMode)
	}

	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = ON;"); err != nil {
		return fmt.Errorf("set foreign_keys=ON: %w", err)
	}
	var foreignKeys int
	if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys;").Scan(&foreignKeys); err != nil {
		return fmt.Errorf("read foreign_keys: %w", err)
	}
	if foreignKeys != 1 {
		return fmt.Errorf("expected foreign_keys=1, got %d", foreignKeys)
	}

	if _, err := conn.ExecContext(ctx, fmt.Sprintf("PRAGMA busy_timeout = %d;", busyTimeoutMS)); err != nil {
		return fmt.Errorf("set busy_timeout=%d: %w", busyTimeoutMS, err)
	}
	var busyTimeout int
	if err := conn.QueryRowContext(ctx, "PRAGMA busy_timeout;").Scan(&busyTimeout); err != nil {
		return fmt.Errorf("read busy_timeout: %w", err)
	}
	if busyTimeout != busyTimeoutMS {
		return fmt.Errorf("expected busy_timeout=%d, got %d", busyTimeoutMS, busyTimeout)
	}

	return nil
}
