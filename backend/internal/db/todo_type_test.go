package db

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// TestMigrationTodoType: migration 00038 widens the documents.type and
// templates.type CHECKs in place (writable_schema) without breaking the
// schema: the same connection and a new one accept 'todo', the location
// triggers and indexes still work, integrity and foreign keys stay clean,
// and Down narrows the CHECK again.
func TestMigrationTodoType(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), FileName)
	pool, p := gooseAt(t, path)
	if _, err := p.UpTo(ctx, 37); err != nil {
		t.Fatalf("goose up to 37: %v", err)
	}
	execAll(t, pool,
		`INSERT INTO users (id, username, password_hash, created_at, updated_at, password_changed_at) VALUES (10, 'alice', 'x', 0, 0, 0)`,
		`INSERT INTO projects (id, owner_id, name, slug, created_at, updated_at) VALUES (1, 10, 'Ideas', 'ideas', 0, 0)`,
		`INSERT INTO documents (id, project_id, slug, title, path, created_at, updated_at, type) VALUES (100, 1, 'flow', 'Flow', 'ideas/flow.md', 0, 0, 'diagram')`,
	)
	insertTodo := `INSERT INTO documents (id, project_id, slug, title, path, created_at, updated_at, type) VALUES (101, 1, 'tasks', 'Tasks', 'ideas/tasks.md', 0, 0, 'todo')`
	if _, err := pool.ExecContext(ctx, insertTodo); err == nil {
		t.Fatal("todo accepted before 00038")
	}

	if _, err := p.UpTo(ctx, 38); err != nil {
		t.Fatalf("goose up to 38: %v", err)
	}
	// The migrating connection itself sees the new CHECK (writable_schema=RESET).
	execAll(t, pool, insertTodo,
		`INSERT INTO templates (project_id, slug, name, type, created_at, updated_at) VALUES (1, 'tasks', 'Tasks', 'todo', 0, 0)`)
	for _, q := range []string{
		`INSERT INTO documents (project_id, slug, title, path, created_at, updated_at, type) VALUES (1, 'bad', 'Bad', 'ideas/bad.md', 0, 0, 'recipe')`,
		`INSERT INTO templates (project_id, slug, name, type, created_at, updated_at) VALUES (1, 'bad', 'Bad', 'recipe', 0, 0)`,
		// documents_location_insert still aborts a folder without a collection.
		`INSERT INTO documents (project_id, slug, title, path, created_at, updated_at, folder) VALUES (1, 'x', 'X', 'ideas/f/x.md', 0, 0, 'f')`,
		// documents_location_slug (unique) still holds.
		`INSERT INTO documents (project_id, slug, title, path, created_at, updated_at) VALUES (1, 'tasks', 'Dup', 'ideas/tasks-2.md', 0, 0)`,
	} {
		if _, err := pool.ExecContext(ctx, q); err == nil {
			t.Errorf("accepted: %s", q)
		}
	}
	checkSchema(t, pool)
	var idx int
	if err := pool.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema WHERE type = 'index' AND name = 'documents_created'`).Scan(&idx); err != nil || idx != 1 {
		t.Fatalf("documents_created index = %d, %v", idx, err)
	}

	// A new connection reads the widened schema too.
	other, _ := gooseAt(t, path)
	execAll(t, other, `UPDATE documents SET type = 'todo' WHERE id = 100`)

	if _, err := p.DownTo(ctx, 37); err != nil {
		t.Fatalf("goose down to 37: %v", err)
	}
	var typ string
	if err := pool.QueryRowContext(ctx, `SELECT type FROM documents WHERE id = 101`).Scan(&typ); err != nil || typ != "documentation" {
		t.Fatalf("todo after down = %q, %v", typ, err)
	}
	if _, err := pool.ExecContext(ctx, `UPDATE documents SET type = 'todo' WHERE id = 101`); err == nil {
		t.Fatal("todo accepted after down")
	}
	if _, err := other.ExecContext(ctx, `UPDATE documents SET type = 'todo' WHERE id = 101`); err == nil {
		t.Fatal("todo accepted after down (other connection)")
	}
	checkSchema(t, pool)
}

func checkSchema(t *testing.T, pool *sql.DB) {
	t.Helper()
	var res string
	if err := pool.QueryRowContext(t.Context(), `PRAGMA integrity_check`).Scan(&res); err != nil || res != "ok" {
		t.Fatalf("integrity_check = %q, %v", res, err)
	}
	rows, err := pool.QueryContext(t.Context(), `PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() {
		t.Fatal("foreign_key_check reports violations")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}
