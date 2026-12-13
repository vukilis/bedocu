package httpapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pressly/goose/v3"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/dbcopy"
	"github.com/vukilis/bedocu/internal/db/dbtest"
)

// v2SchemaVersion is the last SQLite migration of v2.6.0 (commit fb117d1),
// the newest v2 release.
const v2SchemaVersion = 22

// writeFile writes rel under dir, creating its parents.
func writeFile(t *testing.T, dir, rel string, b []byte) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// v2Fixture builds a v2.6.0 data directory in dir: data/bedocu.db migrated
// to v2SchemaVersion only, with rows written as v2 wrote them, and the
// matching notes/ and data/emojis/ files.
func v2Fixture(t *testing.T, dir string, png []byte) {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(dir, "data", db.FileName)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	provider, err := goose.NewProvider(goose.DialectSQLite3, raw, os.DirFS(filepath.Join("..", "db", "migrations")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, v2SchemaVersion); err != nil {
		t.Fatal(err)
	}

	hash, err := auth.NewHasher(auth.Argon2Params{Memory: 64, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32}).Hash(testPassword)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"handbook/master-plan.md":          "# Master plan\n\nThe zebra migration, @bob.\n",
		"handbook/guides/api/endpoints.md": "# Endpoints\n\n![d](../../_attachments/0f1e2d3c-d.png)\n\nThe okapi [plan](../../master-plan.md).\n",
		".archive/handbook/old.md":         "obsolete",
		"_templates/meeting.md":            "# {{title}}",
	}
	sum := func(rel string) string {
		s := sha256.Sum256([]byte(files[rel]))
		return hex.EncodeToString(s[:])
	}
	for rel, content := range files {
		writeFile(t, filepath.Join(dir, "notes"), rel, []byte(content))
	}
	writeFile(t, filepath.Join(dir, "notes"), "handbook/_attachments/0f1e2d3c-d.png", png)
	writeFile(t, filepath.Join(dir, "data", "emojis"), "a1b2c3.png", png)

	const ts = 1765000000000 // 2025-12-06, v2 era
	stmts := []string{
		fmt.Sprintf(`INSERT INTO users (id, username, password_hash, created_at, updated_at, password_changed_at) VALUES
			(1, 'admin', '%[1]s', %[2]d, %[2]d, %[2]d), (2, 'alice', '%[1]s', %[2]d, %[2]d, %[2]d), (3, 'bob', '%[1]s', %[2]d, %[2]d, %[2]d)`, hash, ts),
		fmt.Sprintf(`INSERT INTO roles (id, name, description, builtin, created_at) VALUES (3, 'team', 'Doc team', 0, %d)`, ts),
		`INSERT INTO user_roles (user_id, role_id) VALUES (1, 1), (2, 2), (3, 2), (3, 3)`,
		fmt.Sprintf(`INSERT INTO projects (id, owner_id, name, slug, created_at, updated_at, icon, color) VALUES (1, 2, 'Handbook', 'handbook', %[1]d, %[1]d, 'book', 'blue')`, ts),
		fmt.Sprintf(`INSERT INTO collections (id, project_id, name, slug, created_at, updated_at) VALUES (1, 1, 'Guides', 'guides', %[1]d, %[1]d)`, ts),
		fmt.Sprintf(`INSERT INTO documents (id, project_id, collection_id, folder, slug, title, path, type, created_by, updated_by, created_at, updated_at, archived_at, content_hash, version) VALUES
			(1, 1, NULL, '', 'master-plan', 'Master plan', 'handbook/master-plan.md', 'documentation', 2, 2, %[1]d, %[1]d, NULL, '%[2]s', 3),
			(2, 1, 1, 'api', 'endpoints', 'Endpoints', 'handbook/guides/api/endpoints.md', 'install', 2, 2, %[1]d, %[1]d, NULL, '%[3]s', 1),
			(3, 1, NULL, '', 'old', 'Old notes', '.archive/handbook/old.md', 'documentation', 2, 2, %[1]d, %[1]d, %[1]d, '%[4]s', 2)`,
			ts, sum("handbook/master-plan.md"), sum("handbook/guides/api/endpoints.md"), sum(".archive/handbook/old.md")),
		fmt.Sprintf(`INSERT INTO document_versions (id, document_id, version, title, content, content_hash, created_by, created_at, dir, project_id) VALUES
			(1, 1, 1, 'Plan', '# Plan', 'x', 2, %[1]d, '', 1), (2, 1, 2, 'Master plan', '# Master plan', 'y', 2, %[1]d, '', 1)`, ts),
		fmt.Sprintf(`INSERT INTO document_paths (path, document_id, created_at) VALUES ('handbook/plan.md', 1, %d)`, ts),
		fmt.Sprintf(`INSERT INTO attachments (id, project_id, document_id, stored_name, name, mime_type, size_bytes, uploaded_by, created_at) VALUES
			(1, 1, 2, '0f1e2d3c-d.png', 'd.png', 'image/png', %d, 2, %d)`, len(png), ts),
		fmt.Sprintf(`INSERT INTO document_shares (id, document_id, token, created_by, created_at) VALUES (1, 2, 'v2-share-token-AAAAAAAAAAAAAAAAAAAAAAAAAAAA', 2, %d)`, ts),
		`INSERT INTO project_permissions (role_id, project_id, can_read, can_write) VALUES (3, 1, 1, 0)`,
		`INSERT INTO collection_permissions (role_id, collection_id, can_read, can_write) VALUES (3, 1, 1, 1)`,
		fmt.Sprintf(`INSERT INTO user_preferences (user_id, theme, shortcuts, updated_at) VALUES (2, 'dark', '{"bold":"Mod+Alt+1"}', %d)`, ts),
		fmt.Sprintf(`INSERT INTO templates (id, project_id, slug, name, type, created_by, updated_by, created_at, updated_at) VALUES (1, NULL, 'meeting', 'Meeting', 'install', 1, 1, %[1]d, %[1]d)`, ts),
		fmt.Sprintf(`INSERT INTO custom_emojis (id, name, file, created_by, created_at) VALUES (1, 'party', 'a1b2c3.png', 1, %d)`, ts),
	}
	for _, s := range stmts {
		if _, err := raw.ExecContext(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

// TestUpgradeFromV2 opens a v2.6.0 data directory with the current code
// (pending migrations, startup reconcile) and checks that notes, versions,
// attachments, share links, permissions, old URLs, preferences, templates
// and emojis still work. With BEDOCU_TEST_DB it then copies the upgraded
// instance to that server (bedocu migrate-db) and checks the same there.
func TestUpgradeFromV2(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	png := testPNG(t, 8)
	v2Fixture(t, dir, png)

	d, err := db.Open(ctx, db.Options{Engine: db.EngineSQLite, Path: filepath.Join(dir, "data", db.FileName)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	e := newFullEnv(t, dir, d, false)
	nst, err := e.notesSvc.Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if nst.Indexed != 0 || nst.MarkedMissing != 0 || nst.ProjectsCreated != 0 || nst.CollectionsCreated != 0 || nst.SearchIndexed != 2 {
		t.Fatalf("notes reconcile = %+v", nst)
	}
	ast, err := e.atts.Reconcile(ctx)
	if err != nil || ast.Indexed != 0 || ast.Skipped != 0 {
		t.Fatalf("attachments reconcile = %+v, %v", ast, err)
	}
	checkV2Instance(t, e, png)

	if !dbtest.Engine().Server() {
		checkV2Writes(t, e)
		return
	}
	dst := dbtest.Open(t)
	if _, err := dbcopy.Copy(ctx, d, dst); err != nil {
		t.Fatal(err)
	}
	de := newFullEnv(t, dir, dst, false)
	if nst, err = de.notesSvc.Reconcile(ctx); err != nil || nst.SearchIndexed != 2 {
		t.Fatalf("reconcile after the copy = %+v, %v", nst, err)
	}
	checkV2Instance(t, de, png)
	checkV2Writes(t, de)
}

func checkV2Instance(t *testing.T, e *fullEnv, png []byte) {
	t.Helper()
	// Notes and their content; bob reads the root (project binding) and
	// writes the collection (override).
	rec := e.as("alice", http.MethodGet, "/api/v1/documents/1", "")
	wantStatus(t, rec, http.StatusOK, "")
	if doc := decodeBody[DocumentResponse](t, rec); doc.Title != "Master plan" || !strings.Contains(doc.Content, "zebra") || doc.Version != 3 {
		t.Fatalf("doc 1 = %+v", doc.DocumentSummary)
	}
	rec = e.as("bob", http.MethodGet, "/api/v1/documents/2", "")
	wantStatus(t, rec, http.StatusOK, "")
	doc := decodeBody[DocumentResponse](t, rec)
	if !doc.CanWrite || doc.Type != "install" || doc.Dir != "guides/api" {
		t.Fatalf("bob's doc 2 = %+v", doc.DocumentSummary)
	}
	rec = e.as("bob", http.MethodGet, "/api/v1/documents/1", "")
	wantStatus(t, rec, http.StatusOK, "")
	if decodeBody[DocumentResponse](t, rec).CanWrite {
		t.Fatal("bob can write the project root")
	}
	wantStatus(t, e.as("bob", http.MethodPost, "/api/v1/documents", `{"project_id":1,"title":"Nope","content":""}`), http.StatusForbidden, CodeForbidden)

	// Versions, the old URL, the archive, search.
	if vp := decodeBody[VersionPage](t, e.as("alice", http.MethodGet, "/api/v1/documents/1/versions", "")); len(vp.Items) != 2 {
		t.Fatalf("versions = %+v", vp.Items)
	}
	for path, id := range map[string]int64{"handbook/plan": 1, "handbook/master-plan.md": 1, "handbook/guides/api/endpoints": 2} {
		rec := e.as("alice", http.MethodGet, "/api/v1/documents/resolve?path="+path, "")
		wantStatus(t, rec, http.StatusOK, "")
		if got := decodeBody[ResolvedDocumentResponse](t, rec).ID; got != id {
			t.Fatalf("%s → %d, want %d", path, got, id)
		}
	}
	arch := decodeBody[struct {
		Items []ArchivedDocumentResponse `json:"items"`
	}](t, e.as("alice", http.MethodGet, "/api/v1/archive", ""))
	if len(arch.Items) != 1 || arch.Items[0].Title != "Old notes" {
		t.Fatalf("archive = %+v", arch.Items)
	}
	for word, title := range map[string]string{"zebra": "Master plan", "okapi": "Endpoints"} {
		page := decodeBody[SearchPage](t, e.as("bob", http.MethodGet, "/api/v1/search?q="+word, ""))
		if len(page.Items) != 1 || page.Items[0].Title != title {
			t.Fatalf("search %q = %+v", word, page.Items)
		}
	}
	if bl := e.as("alice", http.MethodGet, "/api/v1/documents/1/backlinks", ""); bl.Code != http.StatusOK {
		t.Fatalf("backlinks: %d %s", bl.Code, bl.Body.String())
	}

	// Attachments, the public link, preferences, templates, emojis.
	rec = e.as("alice", http.MethodGet, "/api/v1/projects/1/attachments/0f1e2d3c-d.png", "")
	wantStatus(t, rec, http.StatusOK, "")
	if !strings.HasPrefix(rec.Header().Get("Content-Type"), "image/png") || rec.Body.Len() != len(png) {
		t.Fatalf("attachment: %q, %d bytes", rec.Header().Get("Content-Type"), rec.Body.Len())
	}
	rec = e.do(http.MethodGet, "/api/v1/public/shares/v2-share-token-AAAAAAAAAAAAAAAAAAAAAAAAAAAA", "")
	wantStatus(t, rec, http.StatusOK, "")
	if p := decodeBody[PublicDocumentResponse](t, rec); p.Title != "Endpoints" {
		t.Fatalf("public share = %+v", p)
	}
	wantStatus(t, e.do(http.MethodGet, "/api/v1/public/shares/v2-share-token-AAAAAAAAAAAAAAAAAAAAAAAAAAAA/attachments/0f1e2d3c-d.png", ""), http.StatusOK, "")
	rec = e.as("alice", http.MethodGet, "/api/v1/me/preferences", "")
	wantStatus(t, rec, http.StatusOK, "")
	if b := rec.Body.String(); !strings.Contains(b, `"bold":"Mod+Alt+1"`) || !strings.Contains(b, `"theme":"dark"`) {
		t.Fatalf("preferences = %s", b)
	}
	if l := decodeBody[TemplateList](t, e.as("alice", http.MethodGet, "/api/v1/templates", "")); len(l.Items) != 1 || l.Items[0].Name != "Meeting" {
		t.Fatalf("templates = %+v", l.Items)
	}
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/emojis/party", ""), http.StatusOK, "")

}

// checkV2Writes: the upgraded instance takes new writes (and ids don't
// collide with the old rows).
func checkV2Writes(t *testing.T, e *fullEnv) {
	t.Helper()
	v := e.put(t, "alice", 1, 3, `{"title":"Master plan","content":"# Master plan\n\nEdited after the upgrade."}`)
	if v != 4 {
		t.Fatalf("version after the edit = %d", v)
	}
	if vp := decodeBody[VersionPage](t, e.as("alice", http.MethodGet, "/api/v1/documents/1/versions", "")); len(vp.Items) != 3 {
		t.Fatalf("versions after the edit = %d", len(vp.Items))
	}
	if np := e.createProject(t, "alice", "After upgrade"); np.ID <= 1 {
		t.Fatalf("new project id = %d", np.ID)
	}
	if nd := e.createDocument(t, "alice", 1, "After upgrade", "x"); nd.ID <= 3 {
		t.Fatalf("new document id = %d", nd.ID)
	}
}
