package db

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
)

// Runner runs hand-written SQL: a Conn (d.Writer(), d.Reader()) or a *Tx
// (WithRawTx). Write `?` placeholders; Postgres gets them as $1..$n.
type Runner interface {
	Engine() Engine
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Conn is a connection pool for hand-written SQL that knows its engine.
type Conn struct {
	db     *sql.DB
	engine Engine
}

// Engine is the pool's database engine.
func (c Conn) Engine() Engine { return c.engine }

// ExecContext runs a statement; `?` placeholders are rebound for the engine.
func (c Conn) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return c.db.ExecContext(ctx, Rebind(c.engine, query), args...)
}

// QueryContext runs a query; `?` placeholders are rebound for the engine.
func (c Conn) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return c.db.QueryContext(ctx, Rebind(c.engine, query), args...)
}

// QueryRowContext runs a query returning at most one row.
func (c Conn) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return c.db.QueryRowContext(ctx, Rebind(c.engine, query), args...)
}

// Tx is a write transaction for hand-written SQL (see WithRawTx).
type Tx struct {
	tx     *sql.Tx
	engine Engine
}

// Engine is the transaction's database engine.
func (t *Tx) Engine() Engine { return t.engine }

// ExecContext runs a statement; `?` placeholders are rebound for the engine.
func (t *Tx) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return t.tx.ExecContext(ctx, Rebind(t.engine, query), args...)
}

// QueryContext runs a query; `?` placeholders are rebound for the engine.
func (t *Tx) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return t.tx.QueryContext(ctx, Rebind(t.engine, query), args...)
}

// QueryRowContext runs a query returning at most one row.
func (t *Tx) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return t.tx.QueryRowContext(ctx, Rebind(t.engine, query), args...)
}

// Rebind rewrites `?` placeholders to $1..$n for Postgres (`?NNN` becomes
// $NNN) and returns query unchanged for the other engines. Question marks
// inside '...' strings, "..." identifiers, -- and /* */ comments are left
// alone. Postgres-only quoting (E'...', $$...$$) is not recognized: write
// such SQL with $n directly.
func Rebind(e Engine, query string) string {
	if e != EnginePostgres || strings.IndexByte(query, '?') < 0 {
		return query
	}
	var b strings.Builder
	b.Grow(len(query) + 16)
	n := 0
	for i := 0; i < len(query); i++ {
		c := query[i]
		switch {
		case c == '\'' || c == '"':
			end := closingQuote(query, i)
			b.WriteString(query[i:end])
			i = end - 1
		case c == '-' && strings.HasPrefix(query[i:], "--"):
			end := len(query)
			if j := strings.IndexByte(query[i:], '\n'); j >= 0 {
				end = i + j
			}
			b.WriteString(query[i:end])
			i = end - 1
		case c == '/' && strings.HasPrefix(query[i:], "/*"):
			end := len(query)
			if j := strings.Index(query[i+2:], "*/"); j >= 0 {
				end = i + 2 + j + 2
			}
			b.WriteString(query[i:end])
			i = end - 1
		case c == '?':
			j := i + 1
			for j < len(query) && query[j] >= '0' && query[j] <= '9' {
				j++
			}
			b.WriteByte('$')
			if j > i+1 { // ?NNN: explicit number
				b.WriteString(query[i+1 : j])
				i = j - 1
				continue
			}
			n++
			b.WriteString(strconv.Itoa(n))
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// closingQuote returns the index just past the quote that closes the one at
// query[start] (a doubled quote is an escaped one), or len(query).
func closingQuote(query string, start int) int {
	q := query[start]
	for j := start + 1; j < len(query); j++ {
		if query[j] != q {
			continue
		}
		if j+1 < len(query) && query[j+1] == q {
			j++
			continue
		}
		return j + 1
	}
	return len(query)
}
