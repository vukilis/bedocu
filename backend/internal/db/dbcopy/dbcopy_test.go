package dbcopy_test

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/dbcopy"
	"github.com/vukilis/bedocu/internal/db/dbtest"
	"github.com/vukilis/bedocu/internal/db/gen"
)

func openSQLite(t *testing.T) *db.DB {
	t.Helper()
	d, err := db.Open(t.Context(), db.Options{Engine: db.EngineSQLite, Path: filepath.Join(t.TempDir(), db.FileName)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

// Tables come in foreign-key order and leave out goose's table, SQLite's
// internal tables and the FTS5 index.
func TestTablesOrder(t *testing.T) {
	tables, err := dbcopy.Tables(t.Context(), openSQLite(t))
	if err != nil {
		t.Fatal(err)
	}
	pos := func(name string) int {
		i := slices.Index(tables, name)
		if i < 0 {
			t.Fatalf("table %s missing from %v", name, tables)
		}
		return i
	}
	for _, edge := range [][2]string{
		{"users", "projects"}, {"projects", "collections"}, {"collections", "documents"}, {"roles", "user_roles"},
		{"documents", "document_paths"}, {"documents", "document_versions"}, {"collections", "collection_permissions"},
		{"groups", "group_members"}, {"projects", "project_acl"}, {"groups", "project_acl"}, {"collections", "collection_acl"},
		{"blacklist_rules", "blacklist_flags"}, {"documents", "blacklist_flags"},
	} {
		if pos(edge[0]) > pos(edge[1]) {
			t.Errorf("%s comes after %s: %v", edge[0], edge[1], tables)
		}
	}
	for _, name := range tables {
		if name == "goose_db_version" || strings.HasPrefix(name, "sqlite_") || strings.HasPrefix(name, "documents_fts") || strings.HasPrefix(name, "acl_") {
			t.Errorf("%s should not be copied", name)
		}
	}
}

func TestCopyRefusesWrongEngines(t *testing.T) {
	src := openSQLite(t)
	if _, err := dbcopy.Copy(t.Context(), src, src); err == nil {
		t.Fatal("copy into sqlite succeeded")
	}
}

// A copy that fails halfway leaves the target as the migrations made it.
func TestCopyRollsBack(t *testing.T) {
	if !dbtest.Engine().Server() {
		t.Skip("needs BEDOCU_TEST_DB (postgres or mariadb)")
	}
	ctx := context.Background()
	src := openSQLite(t)
	if _, err := src.Write.CreateUser(ctx, gen.CreateUserParams{Username: "root", PasswordHash: "x", Now: 1}); err != nil {
		t.Fatal(err)
	}
	// A table the target doesn't have; it sorts last, so everything else
	// is inserted before the copy fails.
	if _, err := src.Writer().ExecContext(ctx, `CREATE TABLE zz_extra (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	dst := dbtest.Open(t)
	_, err := dbcopy.Copy(ctx, src, dst)
	if err == nil || !strings.Contains(err.Error(), "zz_extra") {
		t.Fatalf("copy = %v, want an error about zz_extra", err)
	}
	var users, roles int
	if err := dst.Reader().QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM users), (SELECT COUNT(*) FROM roles WHERE builtin)`).Scan(&users, &roles); err != nil {
		t.Fatal(err)
	}
	if users != 0 || roles != 2 {
		t.Fatalf("after a failed copy: %d users, %d built-in roles", users, roles)
	}
	// The source is fixed: the next copy goes through.
	if _, err := src.Writer().ExecContext(ctx, `DROP TABLE zz_extra`); err != nil {
		t.Fatal(err)
	}
	res, err := dbcopy.Copy(ctx, src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if res.Rows() != 3 { // the user and the two built-in roles
		t.Fatalf("rows = %d", res.Rows())
	}
}
