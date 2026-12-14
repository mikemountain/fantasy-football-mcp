package analytics

import (
	"context"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"ffmcp/internal/db"
)

var forbiddenSQLKeywords = map[string]struct{}{
	"INSERT":         {},
	"UPDATE":         {},
	"DELETE":         {},
	"DROP":           {},
	"ALTER":          {},
	"CREATE":         {},
	"REPLACE":        {},
	"PRAGMA":         {},
	"ATTACH":         {},
	"DETACH":         {},
	"VACUUM":         {},
	"REINDEX":        {},
	"BEGIN":          {},
	"COMMIT":         {},
	"ROLLBACK":       {},
	"SAVEPOINT":      {},
	"RELEASE":        {},
	"LOAD_EXTENSION": {},
	"TRUNCATE":       {},
}

// ValidateReadOnlySQL verifies that query is a single SELECT or WITH statement
// containing no write, DDL, PRAGMA, ATTACH, or transaction-control keywords.
func ValidateReadOnlySQL(query string) (string, error) {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return "", fmt.Errorf("%w: empty SQL query", ErrUnsafeSQL)
	}

	tokens, err := tokenizeSQL(trimmed)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrUnsafeSQL, err)
	}
	if len(tokens) == 0 {
		return "", fmt.Errorf("%w: SQL query contains no executable tokens", ErrUnsafeSQL)
	}

	// Allow at most a single trailing semicolon; reject any interior semicolons (multi-statement).
	for i, tok := range tokens {
		if tok.kind == tokSemicolon && i != len(tokens)-1 {
			return "", fmt.Errorf("%w: multiple SQL statements are not allowed", ErrUnsafeSQL)
		}
	}
	if tokens[len(tokens)-1].kind == tokSemicolon {
		tokens = tokens[:len(tokens)-1]
		if len(tokens) == 0 {
			return "", fmt.Errorf("%w: empty SQL query", ErrUnsafeSQL)
		}
	}

	first := tokens[0]
	if first.kind != tokWord || (first.upper != "SELECT" && first.upper != "WITH") {
		return "", fmt.Errorf("%w: only SELECT or WITH queries are permitted (got %q)", ErrUnsafeSQL, first.raw)
	}

	for _, tok := range tokens {
		if tok.kind != tokWord {
			continue
		}
		if _, banned := forbiddenSQLKeywords[tok.upper]; banned {
			return "", fmt.Errorf("%w: forbidden SQL keyword %q", ErrUnsafeSQL, tok.upper)
		}
	}

	return strings.TrimRight(trimmed, " \t\r\n;"), nil
}

type sqlTokenKind int

const (
	tokWord sqlTokenKind = iota
	tokSemicolon
	tokOther
)

type sqlToken struct {
	kind  sqlTokenKind
	raw   string
	upper string
}

// tokenizeSQL strips comments and string/quoted identifiers, returning executable SQL tokens.
func tokenizeSQL(s string) ([]sqlToken, error) {
	var tokens []sqlToken
	n := len(s)
	i := 0

	for i < n {
		ch := s[i]

		// Whitespace
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '\f' {
			i++
			continue
		}

		// Line comment: -- ...
		if ch == '-' && i+1 < n && s[i+1] == '-' {
			i += 2
			for i < n && s[i] != '\n' {
				i++
			}
			continue
		}

		// Block comment: /* ... */
		if ch == '/' && i+1 < n && s[i+1] == '*' {
			i += 2
			closed := false
			for i+1 < n {
				if s[i] == '*' && s[i+1] == '/' {
					i += 2
					closed = true
					break
				}
				i++
			}
			if !closed {
				return nil, fmt.Errorf("unterminated block comment")
			}
			continue
		}

		// String literal or double-quoted / backtick-quoted identifier
		if ch == '\'' || ch == '"' || ch == '`' {
			quote := ch
			i++
			closed := false
			for i < n {
				if s[i] == quote {
					if i+1 < n && s[i+1] == quote {
						i += 2 // escaped quote
						continue
					}
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				return nil, fmt.Errorf("unterminated quoted literal")
			}
			tokens = append(tokens, sqlToken{kind: tokOther, raw: string(quote)})
			continue
		}

		// Bracket-quoted identifier [col]
		if ch == '[' {
			i++
			closed := false
			for i < n {
				if s[i] == ']' {
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				return nil, fmt.Errorf("unterminated bracket identifier")
			}
			tokens = append(tokens, sqlToken{kind: tokOther, raw: "[]"})
			continue
		}

		if ch == ';' {
			tokens = append(tokens, sqlToken{kind: tokSemicolon, raw: ";"})
			i++
			continue
		}

		// Unquoted word / keyword (UTF-8 aware)
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == '_' || unicode.IsLetter(r) {
			start := i
			i += size
			for i < n {
				nr, nsize := utf8.DecodeRuneInString(s[i:])
				if nr == '_' || unicode.IsLetter(nr) || unicode.IsDigit(nr) {
					i += nsize
				} else {
					break
				}
			}
			word := s[start:i]
			tokens = append(tokens, sqlToken{
				kind:  tokWord,
				raw:   word,
				upper: strings.ToUpper(word),
			})
			continue
		}

		tokens = append(tokens, sqlToken{kind: tokOther, raw: s[i : i+size]})
		i += size
	}

	return tokens, nil
}

// QueryReadOnlySQL executes a validated SELECT/WITH SQL query on a separate read-only
// SQLite connection (mode=ro&immutable=0, PRAGMA query_only = ON) with a row cap and timeout.
func (r *Repository) QueryReadOnlySQL(ctx context.Context, query string, opts ReadOnlySQLOptions) (*SQLQueryResult, error) {
	cleanSQL, err := ValidateReadOnlySQL(query)
	if err != nil {
		return nil, err
	}

	maxRows := opts.MaxRows
	if maxRows <= 0 {
		maxRows = DefaultReadOnlyMaxRows
	}
	if maxRows > DefaultReadOnlyMaxRows {
		maxRows = DefaultReadOnlyMaxRows
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultReadOnlyTimeout
	}
	if timeout > MaxReadOnlyTimeout {
		timeout = MaxReadOnlyTimeout
	}

	queryCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	dbPath, err := r.resolveDBPath(queryCtx)
	if err != nil {
		return nil, err
	}

	roConn, err := db.OpenReadOnly(queryCtx, dbPath)
	if err != nil {
		return nil, fmt.Errorf("open read-only connection: %w", err)
	}
	defer roConn.Close()

	// Guarantee single-connection execution with query_only enforced.
	roConn.SetMaxOpenConns(1)

	rows, err := roConn.QueryContext(queryCtx, cleanSQL)
	if err != nil {
		return nil, fmt.Errorf("execute read-only SQL: %w", err)
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("read result columns: %w", err)
	}

	result := &SQLQueryResult{
		Columns: cols,
		Rows:    make([]map[string]any, 0),
	}

	scanArgs := make([]any, len(cols))
	values := make([]any, len(cols))
	for i := range values {
		scanArgs[i] = &values[i]
	}

	for rows.Next() {
		if len(result.Rows) >= maxRows {
			result.Truncated = true
			break
		}
		if err := rows.Scan(scanArgs...); err != nil {
			return nil, fmt.Errorf("scan result row: %w", err)
		}
		rowMap := make(map[string]any, len(cols))
		for i, col := range cols {
			switch v := values[i].(type) {
			case []byte:
				rowMap[col] = string(v)
			default:
				rowMap[col] = v
			}
		}
		result.Rows = append(result.Rows, rowMap)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate result rows: %w", err)
	}
	result.RowCount = len(result.Rows)

	return result, nil
}
