package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/vukilis/bedocu/internal/db/gen"
)

func openTest(t *testing.T) (*DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "nested", "dir", FileName)
	d, err := Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return d, path
}

func pragma(t *testing.T, pool *sql.DB, name string) string {
	t.Helper()
	var v string
	if err := pool.QueryRowContext(t.Context(), "PRAGMA "+name).Scan(&v); err != nil {
		t.Fatalf("PRAGMA %s: %v", name, err)
	}
	return v
}

func TestOpenPragmas(t *testing.T) {
	d, _ := openTest(t)

	tests := []struct {
		pool string
		db   *sql.DB
		name string
		want string
	}{
		{"write", d.WriteDB, "journal_mode", "wal"},
		{"write", d.WriteDB, "busy_timeout", "5000"},
		{"write", d.WriteDB, "foreign_keys", "1"},
		{"write", d.WriteDB, "synchronous", "1"}, // NORMAL
		{"write", d.WriteDB, "query_only", "0"},
		{"read", d.ReadDB, "journal_mode", "wal"},
		{"read", d.ReadDB, "busy_timeout", "5000"},
		{"read", d.ReadDB, "foreign_keys", "1"},
		{"read", d.ReadDB, "synchronous", "1"},
		{"read", d.ReadDB, "query_only", "1"},
	}
	for _, tt := range tests {
		t.Run(tt.pool+"/"+tt.name, func(t *testing.T) {
			if got := pragma(t, tt.db, tt.name); !strings.EqualFold(got, tt.want) {
				t.Errorf("PRAGMA %s = %q, want %q", tt.name, got, tt.want)
			}
		})
	}
}

func TestMigrationsApplied(t *testing.T) {
	d, path := openTest(t)

	want := []string{
		"attachments", "audit_logs", "categories", "category_permissions",
		"document_versions", "documents", "roles", "sessions", "user_preferences",
		"user_roles", "users",
	}
	for _, table := range want {
		var n int
		err := d.ReadDB.QueryRowContext(t.Context(),
			"SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name = ?", table).Scan(&n)
		if err != nil || n != 1 {
			t.Errorf("table %s missing (n=%d, err=%v)", table, n, err)
		}
	}

	// Re-opening an already migrated database is a no-op.
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	d2, err := Open(t.Context(), path)
	if err != nil {
		t.Fatalf("re-Open: %v", err)
	}
	*d = *d2 // let the cleanup close the new handle
}

func TestBuiltinRoles(t *testing.T) {
	d, _ := openTest(t)
	ctx := t.Context()

	for _, tt := range []struct {
		name string
		id   int64
	}{{"admin", 1}, {"user", 2}} {
		r, err := d.Read.GetRoleByName(ctx, tt.name)
		if err != nil {
			t.Fatalf("GetRoleByName(%q): %v", tt.name, err)
		}
		if r.ID != tt.id || !r.Builtin || r.CreatedAt <= 0 {
			t.Errorf("role %q = %+v, want id %d, builtin, created_at set", tt.name, r, tt.id)
		}
	}
	// Role names are case-insensitive.
	if _, err := d.Read.GetRoleByName(ctx, "ADMIN"); err != nil {
		t.Errorf("GetRoleByName(ADMIN): %v", err)
	}
}

func insertUser(t *testing.T, ctx context.Context, q *sql.DB, username string) int64 {
	t.Helper()
	now := NowMillis()
	res, err := q.ExecContext(ctx,
		`INSERT INTO users (username, password_hash, created_at, updated_at, password_changed_at)
		 VALUES (?, 'x', ?, ?, ?)`, username, now, now, now)
	if err != nil {
		t.Fatalf("insert user: %v", err)
	}
	id, _ := res.LastInsertId()
	return id
}

func TestConstraints(t *testing.T) {
	d, _ := openTest(t)
	ctx := t.Context()
	uid := insertUser(t, ctx, d.WriteDB, "alice")

	tests := []struct {
		name    string
		query   string
		args    []any
		wantErr bool
	}{
		{"fk user_roles unknown user", "INSERT INTO user_roles (user_id, role_id) VALUES (9999, 1)", nil, true},
		{"fk sessions unknown user", "INSERT INTO sessions (token_hash, user_id, created_at, last_seen_at, expires_at) VALUES (x'00', 9999, 0, 0, 0)", nil, true},
		{"username unique nocase", "INSERT INTO users (username, password_hash, created_at, updated_at, password_changed_at) VALUES ('ALICE', 'x', 0, 0, 0)", nil, true},
		{"strict type check", "INSERT INTO users (username, password_hash, created_at, updated_at, password_changed_at) VALUES ('bob', 'x', 'now', 0, 0)", nil, true},
		{"bad audit level", "INSERT INTO audit_logs (created_at, level, category, action) VALUES (0, 'fatal', 'auth', 'login')", nil, true},
		{"write implies read", "INSERT INTO category_permissions (role_id, category_id, can_read, can_write) VALUES (2, 1, 0, 1)", nil, true},
		{"category ok", "INSERT INTO categories (owner_id, name, slug, created_at, updated_at) VALUES (?, 'Ideas', 'ideas', 0, 0)", []any{uid}, false},
		{"category name unique per owner", "INSERT INTO categories (owner_id, name, slug, created_at, updated_at) VALUES (?, 'ideas', 'ideas-2', 0, 0)", []any{uid}, true},
		{"category slug unique globally", "INSERT INTO categories (owner_id, name, slug, created_at, updated_at) VALUES (?, 'Other', 'ideas', 0, 0)", []any{uid}, true},
		{"user_roles ok", "INSERT INTO user_roles (user_id, role_id) VALUES (?, 1)", []any{uid}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := d.WriteDB.ExecContext(ctx, tt.query, tt.args...)
			if (err != nil) != tt.wantErr {
				t.Errorf("err = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}

	// ON DELETE CASCADE removes the user's role links.
	if _, err := d.WriteDB.ExecContext(ctx, "DELETE FROM categories"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.WriteDB.ExecContext(ctx, "DELETE FROM users WHERE id = ?", uid); err != nil {
		t.Fatal(err)
	}
	names, err := d.Read.ListUserRoleNames(ctx, uid)
	if err != nil || len(names) != 0 {
		t.Errorf("roles after user delete = %v, %v; want none", names, err)
	}
}

func TestReadPoolIsQueryOnly(t *testing.T) {
	d, _ := openTest(t)
	_, err := d.ReadDB.ExecContext(t.Context(),
		"INSERT INTO roles (name, created_at) VALUES ('x', 0)")
	if err == nil {
		t.Fatal("write through read pool succeeded, want error")
	}
}

func TestWritePoolSerialized(t *testing.T) {
	d, _ := openTest(t)
	ctx := t.Context()

	if got := d.WriteDB.Stats().MaxOpenConnections; got != 1 {
		t.Fatalf("write pool MaxOpenConnections = %d, want 1", got)
	}

	// Many concurrent write transactions must all succeed (no SQLITE_BUSY)
	// because they queue on the single write connection, while reads proceed
	// in parallel on the read pool.
	const n = 50
	var wg sync.WaitGroup
	errs := make(chan error, 2*n)
	for i := range n {
		wg.Go(func() {
			errs <- d.WithTx(ctx, func(q *gen.Queries) error {
				_, err := q.CreateRole(ctx, gen.CreateRoleParams{
					Name: fmt.Sprintf("role-%d", i), CreatedAt: NowMillis(),
				})
				return err
			})
		})
		wg.Go(func() {
			_, err := d.Read.ListRoles(ctx)
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent access: %v", err)
		}
	}
	roles, err := d.Read.ListRoles(ctx)
	if err != nil || len(roles) != n+2 {
		t.Fatalf("ListRoles = %d roles, %v; want %d", len(roles), err, n+2)
	}
}

func TestWithTxRollback(t *testing.T) {
	d, _ := openTest(t)
	ctx := t.Context()
	boom := errors.New("boom")
	err := d.WithTx(ctx, func(q *gen.Queries) error {
		if _, err := q.CreateRole(ctx, gen.CreateRoleParams{Name: "temp", CreatedAt: NowMillis()}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("WithTx err = %v, want boom", err)
	}
	if _, err := d.Read.GetRoleByName(ctx, "temp"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("role after rollback: err = %v, want sql.ErrNoRows", err)
	}
}
