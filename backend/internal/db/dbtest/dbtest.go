// Package dbtest opens a fresh database for a test: SQLite in t.TempDir()
// by default, or a new database on the server named by BEDOCU_TEST_DB
// (postgres://… or mariadb://… of a user that may create databases),
// dropped when the test ends.
package dbtest

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db"
)

// EnvVar names the database server tests run against; unset = SQLite.
const EnvVar = "BEDOCU_TEST_DB"

// Engine is the engine tests run against (from BEDOCU_TEST_DB). An
// unparsable URL counts as SQLite here; Options reports it.
func Engine() db.Engine {
	raw := os.Getenv(EnvVar)
	if raw == "" {
		return db.EngineSQLite
	}
	c, err := config.ParseDatabaseURL(raw)
	if err != nil {
		return db.EngineSQLite
	}
	return db.Engine(c.Driver)
}

// SkipUnlessSQLite skips a test that checks something only SQLite has
// (pragmas, sqlite_schema, FTS5 internals).
func SkipUnlessSQLite(t testing.TB) {
	t.Helper()
	if e := Engine(); e != db.EngineSQLite {
		t.Skipf("SQLite-specific test (BEDOCU_TEST_DB is %s)", e)
	}
}

// Open opens a fresh, migrated database, closed (and on a server dropped)
// when the test ends.
func Open(t testing.TB) *db.DB {
	t.Helper()
	o := Options(t)
	d, err := db.Open(t.Context(), o)
	if err != nil {
		t.Fatalf("dbtest: open %s database: %v", o.Engine, err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Errorf("dbtest: close: %v", err)
		}
	})
	return d
}

// Options returns the db.Options of a fresh, empty database without opening
// it: a SQLite file in t.TempDir(), or a new database on the BEDOCU_TEST_DB
// server that is dropped when the test ends.
func Options(t testing.TB) db.Options {
	t.Helper()
	raw := os.Getenv(EnvVar)
	if raw == "" {
		return db.Options{Engine: db.EngineSQLite, Path: filepath.Join(t.TempDir(), db.FileName)}
	}
	c, err := config.ParseDatabaseURL(raw)
	if err != nil {
		t.Fatalf("dbtest: %s: %v", EnvVar, err)
	}
	admin := db.Options{
		Engine: db.Engine(c.Driver), Host: c.Host, Port: c.Port, Name: c.Name,
		User: c.User, Password: c.Password, SSLMode: c.SSLMode, ConnectTimeout: 10 * time.Second,
	}
	if admin.Port == 0 {
		admin.Port = config.Database{Driver: c.Driver}.DefaultPort()
	}
	if admin.Engine == db.EnginePostgres && admin.Name == "" {
		admin.Name = "postgres"
	}

	name := "bedocu_test_" + randomHex(t)
	create := "CREATE DATABASE " + name
	drop := "DROP DATABASE IF EXISTS " + name + " WITH (FORCE)"
	if admin.Engine == db.EngineMariaDB {
		create += " CHARACTER SET utf8mb4"
		drop = "DROP DATABASE IF EXISTS " + name
	}
	if err := adminExec(t.Context(), admin, create); err != nil {
		t.Fatalf("dbtest: create database on %s at %s: %v", admin.Engine, admin.Addr(), err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := adminExec(ctx, admin, drop); err != nil {
			t.Errorf("dbtest: drop database %s: %v", name, err)
		}
	})

	o := admin
	o.Name = name
	if c.ConnectTimeout > 0 {
		o.ConnectTimeout = c.ConnectTimeout
	}
	return o
}

// adminExec runs one statement on the server's admin database.
func adminExec(ctx context.Context, o db.Options, stmt string) error {
	driver, dsn, err := db.DSN(o, false)
	if err != nil {
		return err
	}
	pool, err := sql.Open(driver, dsn)
	if err != nil {
		return err
	}
	defer func() { _ = pool.Close() }()
	if _, err := pool.ExecContext(ctx, stmt); err != nil {
		return fmt.Errorf("%s: %w", stmt, err)
	}
	return nil
}

func randomHex(t testing.TB) string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}
