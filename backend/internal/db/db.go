// Package db opens the SQLite database, runs the embedded goose migrations
// and exposes sqlc queries over two connection pools: a single-connection
// write pool (SQLite allows one writer at a time) and a multi-connection,
// query-only read pool (WAL lets readers run concurrently with the writer).
package db

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver

	"github.com/vukilis/bedocu/internal/db/gen"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// FileName is the database file name inside the configured data directory.
const FileName = "bedocu.db"

// Pragmas applied to every connection (both pools). modernc.org/sqlite runs
// each _pragma DSN parameter on every new connection, in order.
var commonPragmas = []string{
	"busy_timeout(5000)",
	"foreign_keys(1)",
	"synchronous(NORMAL)",
}

// DB holds both connection pools and their sqlc query sets.
type DB struct {
	// WriteDB is the write pool (exactly one connection). Every INSERT,
	// UPDATE, DELETE and write transaction must go through it.
	WriteDB *sql.DB
	// ReadDB is the read pool. Its connections are query_only, so an
	// accidental write fails loudly instead of racing the writer.
	ReadDB *sql.DB

	// Write and Read are sqlc query sets bound to the respective pool.
	Write *gen.Queries
	Read  *gen.Queries
}

// Open creates the parent directory of path if needed, opens both pools with
// the required pragmas and applies all pending migrations.
func Open(ctx context.Context, path string) (*DB, error) {
	if path == "" {
		return nil, errors.New("db: empty database path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("db: create data directory: %w", err)
	}

	// The write pool is opened (and migrated) first: journal_mode=WAL is
	// persistent in the file, so read connections inherit it.
	writeDB, err := openPool(ctx, dsn(path, slices.Concat([]string{"journal_mode(WAL)"}, commonPragmas), true), 1)
	if err != nil {
		return nil, fmt.Errorf("db: open write pool: %w", err)
	}
	if err := migrate(ctx, writeDB); err != nil {
		_ = writeDB.Close()
		return nil, err
	}

	readConns := max(4, runtime.NumCPU())
	readDB, err := openPool(ctx, dsn(path, slices.Concat(commonPragmas, []string{"query_only(1)"}), false), readConns)
	if err != nil {
		_ = writeDB.Close()
		return nil, fmt.Errorf("db: open read pool: %w", err)
	}

	return &DB{
		WriteDB: writeDB,
		ReadDB:  readDB,
		Write:   gen.New(writeDB),
		Read:    gen.New(readDB),
	}, nil
}

// Close closes both pools. Call it after the HTTP server and any background
// writers (audit log) have stopped.
func (d *DB) Close() error {
	return errors.Join(d.ReadDB.Close(), d.WriteDB.Close())
}

// WithTx runs fn inside a write transaction (BEGIN IMMEDIATE) and commits if
// fn returns nil, otherwise rolls back.
func (d *DB) WithTx(ctx context.Context, fn func(q *gen.Queries) error) error {
	return d.WithRawTx(ctx, func(_ *sql.Tx, q *gen.Queries) error { return fn(q) })
}

// WithRawTx is WithTx for code that also runs hand-written statements in the
// same transaction (FTS5 statements, which sqlc cannot parse): fn gets the
// *sql.Tx as well as the sqlc queries bound to it.
func (d *DB) WithRawTx(ctx context.Context, fn func(tx *sql.Tx, q *gen.Queries) error) error {
	tx, err := d.WriteDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("db: begin: %w", err)
	}
	if err := fn(tx, gen.New(tx)); err != nil {
		if rbErr := tx.Rollback(); rbErr != nil {
			return errors.Join(err, fmt.Errorf("db: rollback: %w", rbErr))
		}
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("db: commit: %w", err)
	}
	return nil
}

// NowMillis returns the current time as UTC unix milliseconds, the format of
// every timestamp column.
func NowMillis() int64 { return time.Now().UnixMilli() }

func dsn(path string, pragmas []string, write bool) string {
	q := url.Values{}
	for _, p := range pragmas {
		q.Add("_pragma", p)
	}
	if write {
		// Take the write lock at BEGIN, so a transaction never fails halfway
		// with SQLITE_BUSY when upgrading from a read to a write lock.
		q.Set("_txlock", "immediate")
	}
	return "file:" + filepath.ToSlash(path) + "?" + q.Encode()
}

func openPool(ctx context.Context, dsn string, maxConns int) (*sql.DB, error) {
	pool, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	pool.SetMaxOpenConns(maxConns)
	pool.SetMaxIdleConns(maxConns)
	pool.SetConnMaxIdleTime(0)
	pool.SetConnMaxLifetime(0)
	if err := pool.PingContext(ctx); err != nil {
		_ = pool.Close()
		return nil, err
	}
	return pool, nil
}

func migrate(ctx context.Context, writeDB *sql.DB) error {
	fsys, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("db: migrations fs: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, writeDB, fsys)
	if err != nil {
		return fmt.Errorf("db: goose provider: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("db: migrate: %w", err)
	}
	return nil
}
