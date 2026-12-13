package db_test

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/dbtest"
)

// TestOpenServer connects to the BEDOCU_TEST_DB server (skipped without
// it), applies the engine's migrations into a fresh database and opens it
// twice (the second run applies nothing). Until the engine's queries are
// wired, Open stops with ErrNotWired after migrating.
func TestOpenServer(t *testing.T) {
	if dbtest.Engine() == db.EngineSQLite {
		t.Skip("set BEDOCU_TEST_DB to a postgres:// or mariadb:// server")
	}
	o := dbtest.Options(t)
	for run := 1; run <= 2; run++ {
		var logs bytes.Buffer
		o.Logger = slog.New(slog.NewTextHandler(&logs, nil))
		d, err := db.Open(t.Context(), o)
		if !strings.Contains(logs.String(), "database migrated") {
			t.Fatalf("run %d: no migration log; err = %v\n%s", run, err, logs.String())
		}
		t.Logf("run %d: %s", run, strings.TrimSpace(logs.String()))
		if errors.Is(err, db.ErrNotWired) {
			t.Logf("run %d: %v", run, err)
			continue
		}
		if err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		if err := d.Ping(t.Context()); err != nil {
			t.Error(err)
		}
		if _, err := d.Reader().ExecContext(t.Context(), "CREATE TABLE ro_probe (id INT)"); err == nil {
			t.Error("read pool accepted a write")
		}
		_ = d.Close()
	}
}

// TestServerPools: on a server the write pool takes writes and the read
// pool refuses them (default_transaction_read_only / tx_read_only).
func TestServerPools(t *testing.T) {
	if dbtest.Engine() == db.EngineSQLite {
		t.Skip("set BEDOCU_TEST_DB to a postgres:// or mariadb:// server")
	}
	ctx := t.Context()
	o := dbtest.Options(t)
	w, err := db.Connect(ctx, o, false, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	r, err := db.Connect(ctx, o, true, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	if _, err := w.ExecContext(ctx, "CREATE TABLE probe (id INT)"); err != nil {
		t.Fatalf("write pool: %v", err)
	}
	if _, err := r.ExecContext(ctx, "INSERT INTO probe (id) VALUES (1)"); err == nil {
		t.Error("read pool accepted a write")
	}
	// The same `?` statement runs on both engines through a Conn-like rebind.
	if _, err := w.ExecContext(ctx, db.Rebind(o.Engine, "INSERT INTO probe (id) VALUES (?)"), 7); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := r.QueryRowContext(ctx, db.Rebind(o.Engine, "SELECT count(*) FROM probe WHERE id = ? AND '?' = '?'"), 7).Scan(&n); err != nil || n != 1 {
		t.Errorf("count = %d, %v", n, err)
	}
	// Unique violations are classified.
	if _, err := w.ExecContext(ctx, "CREATE UNIQUE INDEX probe_id ON probe (id)"); err != nil {
		t.Fatal(err)
	}
	_, err = w.ExecContext(ctx, db.Rebind(o.Engine, "INSERT INTO probe (id) VALUES (?)"), 7)
	if !db.IsUniqueViolation(err) {
		t.Errorf("IsUniqueViolation(%v) = false", err)
	}
}
