package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/dbtest"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/notes"
)

func TestMigrateDBUsage(t *testing.T) {
	cfgPath, _ := testConfig(t)
	lookup := func(k string) (string, bool) {
		if k == "BEDOCU_CONFIG" {
			return cfgPath, true
		}
		return "", false
	}
	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{"no target", nil, "--to must be"},
		{"bad target", []string{"--to", "sqlite"}, "--to must be"},
		{"bad source", []string{"--from", "postgres", "--to", "mariadb"}, "--from must be sqlite"},
		{"driver mismatch", []string{"--to", "postgres"}, "BEDOCU_DB_DRIVER=postgres"},
		{"extra args", []string{"--to", "postgres", "x"}, "unexpected arguments"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			err := migrateDB(context.Background(), tt.args, &out, lookup, nil)
			if err == nil || !errors.Is(err, errUsage) || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want usage error %q", err, tt.wantErr)
			}
		})
	}
}

// TestMigrateDBCommand runs `bedocu migrate-db` against the BEDOCU_TEST_DB
// server: rows copied, search index built, a second run refused.
func TestMigrateDBCommand(t *testing.T) {
	if !dbtest.Engine().Server() {
		t.Skip("needs BEDOCU_TEST_DB (postgres or mariadb)")
	}
	ctx := context.Background()
	cfgPath, dataDir := testConfig(t)
	notesDir := filepath.Join(filepath.Dir(dataDir), "notes")
	target := dbtest.Options(t)
	env := map[string]string{
		"BEDOCU_CONFIG":      cfgPath,
		"BEDOCU_DB_DRIVER":   string(target.Engine),
		"BEDOCU_DB_HOST":     target.Host,
		"BEDOCU_DB_PORT":     strconv.Itoa(target.Port),
		"BEDOCU_DB_NAME":     target.Name,
		"BEDOCU_DB_USER":     target.User,
		"BEDOCU_DB_PASSWORD": target.Password,
		"BEDOCU_DB_SSLMODE":  target.SSLMode,
	}
	lookup := func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok && v != ""
	}
	var out bytes.Buffer

	// No SQLite file yet: refused, nothing created.
	if err := migrateDB(ctx, []string{"--to", string(target.Engine)}, &out, lookup, nil); err == nil || !strings.Contains(err.Error(), "no SQLite database") {
		t.Fatalf("missing source: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, db.FileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("source file created: %v", err)
	}

	// A small SQLite instance: an admin and a note found on disk.
	src, err := db.Open(ctx, db.Options{Path: filepath.Join(dataDir, db.FileName)})
	if err != nil {
		t.Fatal(err)
	}
	u, err := src.Write.CreateUser(ctx, gen.CreateUserParams{Username: "root", PasswordHash: "x", Now: 1})
	if err == nil {
		err = src.Write.AddUserRole(ctx, gen.AddUserRoleParams{UserID: u.ID, RoleID: 1})
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(notesDir, "docs"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(notesDir, "docs", "guide.md"), []byte("# Guide\n\nThe wombat burrow.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := notes.OpenStore(notesDir)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.DiscardHandler)
	if _, err := notes.NewService(src, store, notes.Options{Logger: logger}).Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	_ = store.Close()
	if err := src.Close(); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	if err := migrateDB(ctx, []string{"--from", "sqlite", "--to", string(target.Engine)}, &out, lookup, logger); err != nil {
		t.Fatalf("migrate-db: %v\n%s", err, out.String())
	}
	for _, want := range []string{"documents", "search index: 1 notes indexed", "done:"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("output lacks %q:\n%s", want, out.String())
		}
	}

	dst, err := db.Open(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dst.Close() }()
	store, err = notes.OpenStore(notesDir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	projects, err := dst.Read.ListProjects(ctx)
	if err != nil || len(projects) != 1 {
		t.Fatalf("projects = %+v, %v", projects, err)
	}
	hits, _, err := notes.NewService(dst, store, notes.Options{Logger: logger}).Search(ctx,
		notes.SearchInput{Query: "wombat", ProjectIDs: []int64{projects[0].ID}, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Title != "Guide" {
		t.Fatalf("search after migrate-db = %+v", hits)
	}
	var n int
	if err := dst.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_logs WHERE action = 'migrate_db'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("audit entries = %d, %v", n, err)
	}

	// The target is no longer empty: a second run is refused.
	out.Reset()
	if err := migrateDB(ctx, []string{"--to", string(target.Engine)}, &out, lookup, logger); err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Fatalf("second run: %v", err)
	}
}
