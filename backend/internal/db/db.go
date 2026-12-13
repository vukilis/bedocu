// Package db opens the database (SQLite by default, PostgreSQL or MariaDB),
// runs the engine's embedded goose migrations and exposes the queries
// (gen.Querier) over two connection pools: a single-connection write pool
// (the code relies on serialized writes, and SQLite allows one writer at a
// time anyway) and a multi-connection read-only read pool.
package db

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver

	"github.com/vukilis/bedocu/internal/db/gen"
)

//go:embed migrations/*.sql
var sqliteMigrations embed.FS

//go:embed postgres/migrations/*.sql
var postgresMigrations embed.FS

//go:embed mariadb/migrations/*.sql
var mariadbMigrations embed.FS

// FileName is the SQLite database file name inside the data directory.
const FileName = "bedocu.db"

// maxTxRetries is how often WithTx / WithRawTx run a transaction again
// after a retryable error (IsRetryable).
const maxTxRetries = 3

// DB holds both connection pools and their query sets.
type DB struct {
	// Write and Read are the queries bound to the write pool (exactly one
	// connection; every INSERT, UPDATE, DELETE goes through it) and to the
	// read-only read pool.
	Write gen.Querier
	Read  gen.Querier

	engine Engine
	write  *sql.DB
	read   *sql.DB
}

// Open connects to the database described by o, applies all pending
// migrations and opens both pools. SQLite: the parent directory of o.Path is
// created if needed. Server engines: connecting is retried with exponential
// backoff (250 ms → 5 s) for up to o.ConnectTimeout; the error names the
// engine and host:port, never the password.
func Open(ctx context.Context, o Options) (*DB, error) {
	engine := o.engine()
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	var migrations fs.FS
	var dialect goose.Dialect
	switch engine {
	case EngineSQLite:
		if o.Path == "" {
			return nil, errors.New("db: empty database path")
		}
		if err := os.MkdirAll(filepath.Dir(o.Path), 0o750); err != nil {
			return nil, fmt.Errorf("db: create data directory: %w", err)
		}
		migrations, dialect = sqliteMigrations, goose.DialectSQLite3
	case EnginePostgres:
		migrations, dialect = postgresMigrations, goose.DialectPostgres
	case EngineMariaDB:
		migrations, dialect = mariadbMigrations, goose.DialectMySQL
	default:
		return nil, fmt.Errorf("db: unknown engine %q", o.Engine)
	}

	// The write pool is opened (and migrated) first: on SQLite,
	// journal_mode=WAL is persistent in the file, so read connections
	// inherit it.
	writeDB, err := connect(ctx, o, false, 1)
	if err != nil {
		return nil, fmt.Errorf("db: open write pool: %w", err)
	}
	if err := migrate(ctx, o, writeDB, migrations, dialect); err != nil {
		_ = writeDB.Close()
		return nil, err
	}
	readDB, err := connect(ctx, o, true, max(4, runtime.NumCPU()))
	if err != nil {
		_ = writeDB.Close()
		return nil, fmt.Errorf("db: open read pool: %w", err)
	}

	d := &DB{engine: engine, write: writeDB, read: readDB}
	if d.Write, err = newQuerier(engine, writeDB); err == nil {
		d.Read, err = newQuerier(engine, readDB)
	}
	if err != nil {
		_ = d.Close()
		return nil, fmt.Errorf("db: %w", err)
	}
	return d, nil
}

// Close closes both pools. Call it after the HTTP server and any background
// writers (audit log) have stopped.
func (d *DB) Close() error {
	return errors.Join(d.read.Close(), d.write.Close())
}

// Engine is the database engine.
func (d *DB) Engine() Engine { return d.engine }

// Writer is the write pool for hand-written SQL.
func (d *DB) Writer() Conn { return Conn{db: d.write, engine: d.engine} }

// Reader is the read-only read pool for hand-written SQL.
func (d *DB) Reader() Conn { return Conn{db: d.read, engine: d.engine} }

// Ping checks that the database answers, through the read pool.
func (d *DB) Ping(ctx context.Context) error {
	if err := d.read.PingContext(ctx); err != nil {
		return fmt.Errorf("db: ping %s: %w", d.engine, err)
	}
	return nil
}

// WithTx runs fn inside a write transaction (BEGIN IMMEDIATE on SQLite) and
// commits if fn returns nil, otherwise rolls back. A retryable failure
// (IsRetryable: busy, deadlock, serialization) runs fn again in a new
// transaction, up to 3 times, so fn must be safe to re-run: no effects
// outside the transaction that a second run would repeat wrongly.
func (d *DB) WithTx(ctx context.Context, fn func(q gen.Querier) error) error {
	return d.WithRawTx(ctx, func(_ *Tx, q gen.Querier) error { return fn(q) })
}

// WithRawTx is WithTx for code that also runs hand-written statements in the
// same transaction (FTS statements, which sqlc cannot parse): fn gets the
// *Tx as well as the queries bound to it. The retry rule of WithTx applies.
func (d *DB) WithRawTx(ctx context.Context, fn func(tx *Tx, q gen.Querier) error) error {
	backoff := 10 * time.Millisecond
	for attempt := 0; ; attempt++ {
		err := d.runTx(ctx, fn)
		if err == nil || attempt >= maxTxRetries || !IsRetryable(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return errors.Join(err, ctx.Err())
		case <-time.After(backoff):
		}
		backoff *= 2
	}
}

func (d *DB) runTx(ctx context.Context, fn func(tx *Tx, q gen.Querier) error) error {
	tx, err := d.write.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("db: begin: %w", err)
	}
	q, err := newQuerier(d.engine, tx)
	if err == nil {
		err = fn(&Tx{tx: tx, engine: d.engine}, q)
	}
	if err != nil {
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

// connect opens one pool and waits until it answers. SQLite gets one try;
// a server is retried with exponential backoff until o.ConnectTimeout,
// except for errors retrying can't fix (bad credentials, unknown database).
func connect(ctx context.Context, o Options, readOnly bool, maxConns int) (*sql.DB, error) {
	driver, dsn, err := DSN(o, readOnly)
	if err != nil {
		return nil, err
	}
	pool, err := sql.Open(driver, dsn)
	if err != nil {
		return nil, redact(err, o.Password)
	}
	pool.SetMaxOpenConns(maxConns)
	pool.SetMaxIdleConns(maxConns)
	if o.engine().Server() {
		// Drop idle connections before a server or proxy times them out.
		pool.SetConnMaxIdleTime(5 * time.Minute)
		pool.SetConnMaxLifetime(time.Hour)
	} else {
		pool.SetConnMaxIdleTime(0)
		pool.SetConnMaxLifetime(0)
	}

	if !o.engine().Server() {
		if err := pool.PingContext(ctx); err != nil {
			_ = pool.Close()
			return nil, err
		}
		return pool, nil
	}

	timeout := o.ConnectTimeout
	if timeout <= 0 {
		timeout = DefaultConnectTimeout
	}
	deadline := time.Now().Add(timeout)
	delay := 250 * time.Millisecond
	for attempt := 1; ; attempt++ {
		pctx, cancel := context.WithTimeout(ctx, min(dialTimeout, max(time.Until(deadline), time.Millisecond)))
		err := pool.PingContext(pctx)
		cancel()
		if err == nil {
			if attempt > 1 {
				o.Logger.Info("database connected", "engine", o.engine(), "addr", o.Addr(), "attempts", attempt)
			}
			return pool, nil
		}
		err = redact(err, o.Password)
		wait := min(delay, time.Until(deadline))
		if ctx.Err() != nil || isPermanentConnectError(err) || wait <= 0 {
			_ = pool.Close()
			return nil, fmt.Errorf("cannot connect to %s at %s (attempt %d, %s): %w",
				o.engine(), o.Addr(), attempt, timeout, err)
		}
		o.Logger.Warn("database not reachable, retrying", "engine", o.engine(), "addr", o.Addr(),
			"attempt", attempt, "retry_in", wait.String(), "err", err.Error())
		select {
		case <-ctx.Done():
			_ = pool.Close()
			return nil, fmt.Errorf("cannot connect to %s at %s: %w", o.engine(), o.Addr(), errors.Join(err, ctx.Err()))
		case <-time.After(wait):
		}
		delay = min(delay*2, 5*time.Second)
	}
}

// migrationsDir is the directory inside each engine's embedded FS.
func migrationsDir(engine Engine) string {
	switch engine {
	case EnginePostgres:
		return "postgres/migrations"
	case EngineMariaDB:
		return "mariadb/migrations"
	}
	return "migrations"
}

func migrate(ctx context.Context, o Options, writeDB *sql.DB, migrations fs.FS, dialect goose.Dialect) error {
	fsys, err := fs.Sub(migrations, migrationsDir(o.engine()))
	if err != nil {
		return fmt.Errorf("db: migrations fs: %w", err)
	}
	provider, err := goose.NewProvider(dialect, writeDB, fsys)
	if err != nil {
		return fmt.Errorf("db: goose provider: %w", err)
	}
	results, err := provider.Up(ctx)
	if err != nil {
		return fmt.Errorf("db: migrate %s: %w", o.engine(), err)
	}
	version, err := provider.GetDBVersion(ctx)
	if err != nil {
		return fmt.Errorf("db: migration version: %w", err)
	}
	o.Logger.Info("database migrated", "engine", o.engine(), "addr", o.Addr(), "applied", len(results), "version", version)
	return nil
}
