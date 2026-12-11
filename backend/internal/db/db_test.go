package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/pressly/goose/v3"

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
		"attachments", "audit_logs", "document_versions", "documents",
		"project_permissions", "projects", "roles", "sessions", "user_preferences",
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
		{"write implies read", "INSERT INTO project_permissions (role_id, project_id, can_read, can_write) VALUES (2, 1, 0, 1)", nil, true},
		{"project ok", "INSERT INTO projects (owner_id, name, slug, created_at, updated_at) VALUES (?, 'Ideas', 'ideas', 0, 0)", []any{uid}, false},
		{"project name unique per owner", "INSERT INTO projects (owner_id, name, slug, created_at, updated_at) VALUES (?, 'ideas', 'ideas-2', 0, 0)", []any{uid}, true},
		{"project slug unique globally", "INSERT INTO projects (owner_id, name, slug, created_at, updated_at) VALUES (?, 'Other', 'ideas', 0, 0)", []any{uid}, true},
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
	if _, err := d.WriteDB.ExecContext(ctx, "DELETE FROM projects"); err != nil {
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

// gooseAt opens the database at path without migrating it and returns a
// goose provider over its write pool (closed by the test cleanup).
func gooseAt(t *testing.T, path string) (*sql.DB, *goose.Provider) {
	t.Helper()
	pool, err := openPool(t.Context(), dsn(path, slices.Concat([]string{"journal_mode(WAL)"}, commonPragmas), true), 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	fsys, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, pool, fsys)
	if err != nil {
		t.Fatal(err)
	}
	return pool, p
}

func execAll(t *testing.T, pool *sql.DB, stmts ...string) {
	t.Helper()
	for _, q := range stmts {
		if _, err := pool.ExecContext(t.Context(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

func foreignKeyCheck(t *testing.T, pool *sql.DB) {
	t.Helper()
	rows, err := pool.QueryContext(t.Context(), "PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	if rows.Next() {
		t.Error("PRAGMA foreign_key_check reports violations")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

// v1 audit rows (category area, category target, admin transfer and the
// meta keys naming categories) and their v2 form after migration 00015.
var auditRename = []struct{ category, action, target, meta, wantCategory, wantAction, wantTarget, wantMeta string }{
	{"category", "create", "category", `{"name":"Ideas"}`, "project", "create", "project", `{"name":"Ideas"}`},
	{"admin", "category_transfer", "category", `{"name":"Ideas","new_owner_id":2}`, "admin", "project_transfer", "project", `{"name":"Ideas","new_owner_id":2}`},
	{"document", "update", "document", `{"title":"Plan","from_category_id":1,"from_folder":"","category_id":2,"folder":"api"}`,
		"document", "update", "document", `{"title":"Plan","from_folder":"","folder":"api","project_id":2,"from_project_id":1}`},
	{"admin", "user_delete", "user", `{"username":"bob","categories_transferred":3}`, "admin", "user_delete", "user", `{"username":"bob","projects_transferred":3}`},
	{"document", "backup_download", "", `{"categories":2,"documents":5}`, "document", "backup_download", "", `{"documents":5,"projects":2}`},
	{"document", "backup_import", "", `{"conflict":"skip","categories_created":1}`, "document", "backup_import", "", `{"conflict":"skip","projects_created":1}`},
	{"auth", "login", "user", `not json`, "auth", "login", "user", `not json`},
	{"auth", "category_transfer", "", `{}`, "auth", "category_transfer", "", `{}`}, // only the admin action is renamed
}

// TestMigrationRenameCategoryToProject: migration 00015 renames categories to
// projects without losing data, keeps foreign keys valid, rewrites the audit
// rows, and its Down restores the v1 schema.
func TestMigrationRenameCategoryToProject(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), FileName)
	pool, p := gooseAt(t, path)
	if _, err := p.UpTo(ctx, 14); err != nil {
		t.Fatalf("goose up to 14: %v", err)
	}
	execAll(t, pool,
		`INSERT INTO users (id, username, password_hash, created_at, updated_at, password_changed_at) VALUES (10, 'alice', 'x', 0, 0, 0)`,
		`INSERT INTO categories (id, owner_id, name, slug, created_at, updated_at) VALUES (1, 10, 'Ideas', 'ideas', 0, 0), (2, 10, 'Work', 'work', 0, 0)`,
		`INSERT INTO category_permissions (role_id, category_id, can_read, can_write) VALUES (2, 1, 1, 1), (2, 2, 0, 0)`,
		`INSERT INTO documents (id, category_id, slug, title, path, created_at, updated_at, folder) VALUES
			(100, 1, 'plan', 'Plan', 'ideas/api/plan.md', 0, 0, 'api'),
			(101, 2, 'todo', 'Todo', 'work/todo.md', 0, 0, '')`,
		`INSERT INTO documents (id, category_id, slug, title, path, created_at, updated_at, archived_at) VALUES (102, 1, 'old', 'Old', '.archive/ideas/old.md', 0, 0, 5)`,
		`INSERT INTO document_versions (document_id, version, title, content, content_hash, created_at, category_id, folder) VALUES (100, 1, 'Plan', 'body', 'h', 0, 1, 'api'), (101, 1, 'Todo', 'b', 'h', 0, NULL, NULL)`,
		`INSERT INTO attachments (id, category_id, document_id, stored_name, name, mime_type, size_bytes, created_at) VALUES (7, 1, 100, 'u-a.png', 'a.png', 'image/png', 3, 0)`,
	)
	for _, a := range auditRename {
		if _, err := pool.ExecContext(ctx, `INSERT INTO audit_logs (created_at, level, category, action, target_type, meta_json) VALUES (0, 'info', ?, ?, ?, ?)`,
			a.category, a.action, a.target, a.meta); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := p.UpTo(ctx, 15); err != nil {
		t.Fatalf("goose up to 15: %v", err)
	}
	foreignKeyCheck(t, pool)

	count := func(q string, want int) {
		t.Helper()
		var n int
		if err := pool.QueryRowContext(ctx, q).Scan(&n); err != nil || n != want {
			t.Errorf("%s = %d (%v), want %d", q, n, err, want)
		}
	}
	count(`SELECT count(*) FROM projects WHERE (id, owner_id, name, slug) IN (VALUES (1, 10, 'Ideas', 'ideas'), (2, 10, 'Work', 'work'))`, 2)
	count(`SELECT count(*) FROM project_permissions WHERE (role_id, project_id, can_read, can_write) IN (VALUES (2, 1, 1, 1), (2, 2, 0, 0))`, 2)
	count(`SELECT count(*) FROM documents WHERE (id, project_id) IN (VALUES (100, 1), (101, 2), (102, 1))`, 3)
	count(`SELECT count(*) FROM document_versions WHERE (document_id = 100 AND project_id = 1) OR (document_id = 101 AND project_id IS NULL)`, 2)
	count(`SELECT count(*) FROM attachments WHERE id = 7 AND project_id = 1`, 1)
	for _, idx := range []string{"project_permissions_project_id", "documents_project_id", "documents_project_title",
		"documents_project_folder_slug", "attachments_project_created", "document_versions_project_id"} {
		count(`SELECT count(*) FROM sqlite_schema WHERE type = 'index' AND name = '`+idx+`'`, 1)
	}
	// The recreated unique index still holds per (project, folder) for active documents.
	if _, err := pool.ExecContext(ctx, `INSERT INTO documents (project_id, slug, title, path, created_at, updated_at, folder) VALUES (1, 'plan', 'X', 'ideas/api/plan-x.md', 0, 0, 'api')`); err == nil {
		t.Error("duplicate (project, folder, slug) accepted")
	}
	// Foreign keys follow the renamed tables.
	if _, err := pool.ExecContext(ctx, `INSERT INTO documents (project_id, slug, title, path, created_at, updated_at) VALUES (99, 'x', 'X', 'x/x.md', 0, 0)`); err == nil {
		t.Error("document in a missing project accepted")
	}
	// Deleting a project still cascades to its permission rows.
	execAll(t, pool, `DELETE FROM documents WHERE id = 101`, `DELETE FROM projects WHERE id = 2`)
	count(`SELECT count(*) FROM project_permissions WHERE project_id = 2`, 0)

	checkAudit := func() int {
		rows, err := pool.QueryContext(ctx, `SELECT category, action, target_type, meta_json FROM audit_logs ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		i := 0
		for ; rows.Next(); i++ {
			var c, a, tt, m string
			if err := rows.Scan(&c, &a, &tt, &m); err != nil {
				t.Fatal(err)
			}
			w := auditRename[i]
			if c != w.wantCategory || a != w.wantAction || tt != w.wantTarget || m != w.wantMeta {
				t.Errorf("audit row %d = %q %q %q %s, want %q %q %q %s", i, c, a, tt, m, w.wantCategory, w.wantAction, w.wantTarget, w.wantMeta)
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return i
	}
	if i := checkAudit(); i != len(auditRename) {
		t.Fatalf("audit rows = %d, want %d", i, len(auditRename))
	}

	// Down restores the v1 names, and the data still lines up.
	if _, err := p.DownTo(ctx, 14); err != nil {
		t.Fatalf("goose down to 14: %v", err)
	}
	foreignKeyCheck(t, pool)
	count(`SELECT count(*) FROM documents d JOIN categories c ON c.id = d.category_id`, 2)
	count(`SELECT count(*) FROM category_permissions WHERE category_id = 1`, 1)
	count(`SELECT count(*) FROM sqlite_schema WHERE type = 'index' AND name IN ('documents_category_folder_slug', 'document_versions_category_id', 'category_permissions_category_id')`, 3)
	count(`SELECT count(*) FROM audit_logs WHERE category = 'project' OR target_type = 'project' OR action = 'project_transfer' OR meta_json LIKE '%project%'`, 0)
	count(`SELECT count(*) FROM audit_logs WHERE action = 'category_transfer' AND category = 'admin'`, 1)
	count(`SELECT count(*) FROM audit_logs WHERE json_valid(meta_json) AND json_extract(meta_json, '$.from_category_id') = 1 AND json_extract(meta_json, '$.category_id') = 2`, 1)
}

// TestSchemaHasNoCategory: after all migrations only audit_logs (whose
// category column is the log area) still says "category" anywhere in the
// schema: tables, columns, indexes, triggers.
func TestSchemaHasNoCategory(t *testing.T) {
	d, _ := openTest(t)
	rows, err := d.ReadDB.QueryContext(t.Context(),
		`SELECT type, name FROM sqlite_schema
		 WHERE (lower(name) LIKE '%categor%' OR lower(coalesce(sql, '')) LIKE '%categor%') AND name <> 'audit_logs'`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var typ, name string
		if err := rows.Scan(&typ, &name); err != nil {
			t.Fatal(err)
		}
		t.Errorf("%s %s still mentions category", typ, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

// countRows fails the test unless query q returns want.
func countRows(t *testing.T, pool *sql.DB, q string, want int) {
	t.Helper()
	var n int
	if err := pool.QueryRowContext(t.Context(), q).Scan(&n); err != nil || n != want {
		t.Errorf("%s = %d (%v), want %d", q, n, err, want)
	}
}

// TestMigrationHierarchy: migration 00016 turns every first-level folder of a
// v1 project (active and archived notes) into a collection, keeps the rest
// of the path in folder, leaves paths and versions alone, and its Down
// restores the v1 folders.
func TestMigrationHierarchy(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), FileName)
	pool, p := gooseAt(t, path)
	if _, err := p.UpTo(ctx, 15); err != nil {
		t.Fatalf("goose up to 15: %v", err)
	}
	execAll(t, pool,
		`INSERT INTO users (id, username, password_hash, created_at, updated_at, password_changed_at) VALUES (10, 'alice', 'x', 0, 0, 0)`,
		`INSERT INTO projects (id, owner_id, name, slug, created_at, updated_at) VALUES (1, 10, 'Ideas', 'ideas', 0, 0), (2, 10, 'Work', 'work', 0, 0)`,
		`INSERT INTO documents (id, project_id, slug, title, path, created_at, updated_at, folder) VALUES
			(100, 1, 'root', 'Root', 'ideas/root.md', 0, 0, ''),
			(101, 1, 'plan', 'Plan', 'ideas/api-docs/plan.md', 0, 0, 'api-docs'),
			(102, 1, 'deep', 'Deep', 'ideas/a/b/c/deep.md', 0, 0, 'a/b/c'),
			(103, 1, 'plan', 'Plan', 'ideas/a/plan.md', 0, 0, 'a'),
			(104, 2, 'plan', 'Plan', 'work/a/b/plan.md', 0, 0, 'a/b')`,
		`INSERT INTO documents (id, project_id, slug, title, path, created_at, updated_at, folder, archived_at) VALUES
			(105, 1, 'old', 'Old', '.archive/ideas/z/y/old.md', 0, 0, 'z/y', 5),
			(106, 2, 'gone', 'Gone', '.archive/work/gone.md', 0, 0, '', 5)`,
		`INSERT INTO document_versions (document_id, version, title, content, content_hash, created_at, project_id, folder) VALUES
			(102, 1, 'Deep', 'body', 'h', 0, 1, 'a/b/c'), (100, 1, 'Root', 'b', 'h', 0, 1, ''), (101, 1, 'Plan', 'b', 'h', 0, NULL, NULL)`,
	)

	if _, err := p.UpTo(ctx, 16); err != nil {
		t.Fatalf("goose up to 16: %v", err)
	}
	foreignKeyCheck(t, pool)

	count := func(q string, want int) { t.Helper(); countRows(t, pool, q, want) }
	// One collection per (project, first segment), named after the slug.
	count(`SELECT count(*) FROM collections`, 4)
	count(`SELECT count(*) FROM collections WHERE (project_id, slug, name, position) IN (VALUES
		(1, 'a', 'A', 0), (1, 'api-docs', 'Api docs', 1), (1, 'z', 'Z', 2), (2, 'a', 'A', 0))`, 4)
	count(`SELECT count(*) FROM collections WHERE project_id = 1 AND slug = 'z' AND created_at > 0 AND updated_at = created_at`, 1)
	// Documents: collection set, first segment stripped, paths unchanged.
	for _, c := range []struct {
		id                 int
		collection, folder string // collection slug, "" = project root
		path               string
	}{
		{100, "", "", "ideas/root.md"},
		{101, "api-docs", "", "ideas/api-docs/plan.md"},
		{102, "a", "b/c", "ideas/a/b/c/deep.md"},
		{103, "a", "", "ideas/a/plan.md"},
		{104, "a", "b", "work/a/b/plan.md"},
		{105, "z", "y", ".archive/ideas/z/y/old.md"},
		{106, "", "", ".archive/work/gone.md"},
	} {
		var coll, folder, p string
		err := pool.QueryRowContext(ctx, `SELECT COALESCE(c.slug, ''), d.folder, d.path FROM documents d
			LEFT JOIN collections c ON c.id = d.collection_id AND c.project_id = d.project_id WHERE d.id = ?`, c.id).Scan(&coll, &folder, &p)
		if err != nil || coll != c.collection || folder != c.folder || p != c.path {
			t.Errorf("document %d = %q %q %q (%v), want %q %q %q", c.id, coll, folder, p, err, c.collection, c.folder, c.path)
		}
	}
	count(`SELECT count(*) FROM documents d JOIN collections c ON c.id = d.collection_id WHERE c.project_id <> d.project_id`, 0)
	// Versions keep their project-relative directory, now called dir.
	count(`SELECT count(*) FROM document_versions WHERE (document_id = 102 AND dir = 'a/b/c') OR (document_id = 100 AND dir = '')
		OR (document_id = 101 AND dir IS NULL)`, 3)
	count(`SELECT count(*) FROM pragma_table_info('projects') WHERE name IN ('icon', 'color')`, 2)

	// The location triggers reject a folder without a collection and a
	// collection of another project, on insert and update.
	for _, q := range []string{
		`INSERT INTO documents (project_id, slug, title, path, created_at, updated_at, folder) VALUES (1, 'x', 'X', 'ideas/f/x.md', 0, 0, 'f')`,
		`INSERT INTO documents (project_id, collection_id, slug, title, path, created_at, updated_at) VALUES (1, (SELECT id FROM collections WHERE project_id = 2), 'x', 'X', 'ideas/a/x.md', 0, 0)`,
		`INSERT INTO documents (project_id, collection_id, slug, title, path, created_at, updated_at) VALUES (1, 999, 'x', 'X', 'ideas/q/x.md', 0, 0)`,
		`UPDATE documents SET folder = 'f' WHERE id = 100`,
		`UPDATE documents SET collection_id = NULL WHERE id = 102`,
		`UPDATE documents SET project_id = 2 WHERE id = 103`,
	} {
		_, err := pool.ExecContext(ctx, q)
		if err == nil || !strings.Contains(err.Error(), "invalid document location") {
			t.Errorf("%s: err = %v, want invalid document location", q, err)
		}
	}
	// Valid locations pass: project root, collection root, folder.
	execAll(t, pool,
		`INSERT INTO documents (project_id, slug, title, path, created_at, updated_at) VALUES (1, 'n1', 'N', 'ideas/n1.md', 0, 0)`,
		`INSERT INTO documents (project_id, collection_id, slug, title, path, created_at, updated_at) VALUES (1, (SELECT id FROM collections WHERE project_id = 1 AND slug = 'a'), 'n2', 'N', 'ideas/a/n2.md', 0, 0)`,
		`INSERT INTO documents (project_id, collection_id, folder, slug, title, path, created_at, updated_at) VALUES (1, (SELECT id FROM collections WHERE project_id = 1 AND slug = 'a'), 'x/y', 'n3', 'N', 'ideas/a/x/y/n3.md', 0, 0)`,
		`UPDATE documents SET collection_id = NULL, folder = '' WHERE id = 102`,
	)
	// One active slug per (project, collection, folder); the project root is one key.
	for _, q := range []string{
		`INSERT INTO documents (project_id, slug, title, path, created_at, updated_at) VALUES (1, 'root', 'R', 'ideas/root-x.md', 0, 0)`,
		`INSERT INTO documents (project_id, collection_id, slug, title, path, created_at, updated_at) VALUES (1, (SELECT id FROM collections WHERE project_id = 1 AND slug = 'a'), 'plan', 'P', 'ideas/a/plan-x.md', 0, 0)`,
	} {
		if _, err := pool.ExecContext(ctx, q); err == nil {
			t.Errorf("%s: duplicate slug accepted", q)
		}
	}
	execAll(t, pool, `INSERT INTO documents (project_id, slug, title, path, created_at, updated_at) VALUES (1, 'plan', 'P', 'ideas/plan.md', 0, 0)`)
	execAll(t, pool, `DELETE FROM documents WHERE id > 106`, `UPDATE documents SET collection_id = (SELECT id FROM collections WHERE project_id = 1 AND slug = 'a'), folder = 'b/c' WHERE id = 102`)

	// Down restores the v1 folders and schema.
	if _, err := p.DownTo(ctx, 15); err != nil {
		t.Fatalf("goose down to 15: %v", err)
	}
	foreignKeyCheck(t, pool)
	count(`SELECT count(*) FROM documents WHERE (id, folder) IN (VALUES (100, ''), (101, 'api-docs'), (102, 'a/b/c'), (103, 'a'), (104, 'a/b'), (105, 'z/y'), (106, ''))`, 7)
	count(`SELECT count(*) FROM sqlite_schema WHERE name IN ('collections', 'documents_location_insert', 'documents_location_update')`, 0)
	count(`SELECT count(*) FROM document_versions WHERE document_id = 102 AND folder = 'a/b/c'`, 1)
}
