package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/locks"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/rbac"
)

type notesEnv struct {
	*authEnv
	root    string
	cookies map[string]string // username → session cookie value
	ids     map[string]int64
	audit   *audit.Service // flush before reading audit_logs
}

func newNotesEnv(t *testing.T) *notesEnv {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	d, err := db.Open(ctx, filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	logger := slog.New(slog.DiscardHandler)
	opts := auth.DefaultOptions()
	opts.BaseURL = testOrigin
	hasher := auth.NewHasher(auth.Argon2Params{Memory: 64, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32})
	svc := auth.NewService(auth.ServiceConfig{DB: d, Options: opts, Hasher: hasher, Logger: logger})

	root := filepath.Join(dir, "notes")
	store, err := notes.OpenStore(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	notesSvc := notes.NewService(d, store, notes.Options{MaxVersionsPerDoc: 10, Logger: logger})
	auditLog := audit.New(d, audit.Options{Logger: logger, FlushInterval: time.Hour})
	t.Cleanup(func() { _ = auditLog.Close(context.Background()) })

	e := &notesEnv{
		authEnv: &authEnv{
			h: NewRouter(Deps{
				Logger: logger, DB: d, Auth: svc, Notes: notesSvc, RBAC: rbac.New(d), Roles: rbac.NewManager(d), Locks: locks.New(), Audit: auditLog,
			}),
			db: d, svc: svc,
		},
		root: root, cookies: map[string]string{}, ids: map[string]int64{}, audit: auditLog,
	}
	hash, err := hasher.Hash(testPassword)
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []struct {
		name string
		role int64
	}{{"admin", 1}, {"alice", 2}, {"bob", 2}} {
		row, err := d.Write.CreateUser(ctx, gen.CreateUserParams{Username: u.name, PasswordHash: hash, Now: 1})
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Write.AddUserRole(ctx, gen.AddUserRoleParams{UserID: row.ID, RoleID: u.role}); err != nil {
			t.Fatal(err)
		}
		e.ids[u.name] = row.ID
		rec := e.do(http.MethodPost, "/api/v1/auth/login", `{"username":"`+u.name+`","password":"`+testPassword+`"}`)
		c := sessionCookie(t, rec)
		if rec.Code != http.StatusOK || c == nil {
			t.Fatalf("login %s: %d %s", u.name, rec.Code, rec.Body.String())
		}
		e.cookies[u.name] = c.Value
	}
	return e
}

// as performs a request as user (cookie + CSRF headers).
func (e *notesEnv) as(user, method, path, body string, opts ...reqOpt) *httptest.ResponseRecorder {
	return e.do(method, path, body, append([]reqOpt{withCookie(e.cookies[user])}, opts...)...)
}

func withHeader(k, v string) reqOpt { return func(r *http.Request) { r.Header.Set(k, v) } }

func decodeBody[T any](t testing.TB, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return v
}

func wantStatus(t testing.TB, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status %d, want %d: %s", rec.Code, status, rec.Body.String())
	}
	if code != "" {
		if got := errorCode(t, rec); got != code {
			t.Fatalf("code %q, want %q", got, code)
		}
	}
}

func (e *notesEnv) exists(rel string) bool {
	_, err := os.Stat(filepath.Join(e.root, filepath.FromSlash(rel)))
	return err == nil
}

func (e *notesEnv) createProject(t *testing.T, user, name string) ProjectResponse {
	t.Helper()
	rec := e.as(user, http.MethodPost, "/api/v1/projects", `{"name":`+jsonString(name)+`}`)
	wantStatus(t, rec, http.StatusCreated, "")
	return decodeBody[ProjectResponse](t, rec)
}

func (e *notesEnv) createDocument(t *testing.T, user string, catID int64, title, content string) DocumentResponse {
	t.Helper()
	rec := e.as(user, http.MethodPost, "/api/v1/documents",
		fmt.Sprintf(`{"project_id":%d,"title":%s,"content":%s}`, catID, jsonString(title), jsonString(content)))
	wantStatus(t, rec, http.StatusCreated, "")
	return decodeBody[DocumentResponse](t, rec)
}

// collection returns the id of collection slug in project projectID,
// creating it (row and directory) directly until the collections API exists.
func (e *notesEnv) collection(t *testing.T, projectID int64, slug string) int64 {
	t.Helper()
	ctx := context.Background()
	if c, err := e.db.Read.GetCollectionBySlug(ctx, gen.GetCollectionBySlugParams{ProjectID: projectID, Slug: slug}); err == nil {
		return c.ID
	}
	p, err := e.db.Read.GetProject(ctx, projectID)
	if err != nil {
		t.Fatal(err)
	}
	c, err := e.db.Write.CreateCollection(ctx, gen.CreateCollectionParams{
		ProjectID: projectID, Name: notes.CollectionNameFromSlug(slug), Slug: slug, Now: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(e.root, p.Slug, slug), 0o750); err != nil {
		t.Fatal(err)
	}
	return c.ID
}

// locationJSON is the JSON fields that place a note at dir inside project
// projectID ([<collection>/][<folder>]; the collection is created if needed).
func (e *notesEnv) locationJSON(t *testing.T, projectID int64, dir string) string {
	t.Helper()
	if dir == "" {
		return fmt.Sprintf(`"project_id":%d`, projectID)
	}
	coll, folder, _ := strings.Cut(dir, "/")
	return fmt.Sprintf(`"project_id":%d,"collection_id":%d,"folder":%s`, projectID, e.collection(t, projectID, coll), jsonString(folder))
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func (e *notesEnv) grant(t *testing.T, user string, catID int64, write bool) {
	t.Helper()
	e.bind(t, user, catID, true, write)
}

// grantView gives user a view-only binding on catID (titles, no content).
func (e *notesEnv) grantView(t *testing.T, user string, catID int64) {
	t.Helper()
	e.bind(t, user, catID, false, false)
}

func (e *notesEnv) bind(t *testing.T, user string, catID int64, read, write bool) {
	t.Helper()
	ctx := context.Background()
	role, err := e.db.Write.CreateRole(ctx, gen.CreateRoleParams{Name: fmt.Sprintf("r-%s-%d-%v-%v", user, catID, read, write), CreatedAt: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.db.Write.AddUserRole(ctx, gen.AddUserRoleParams{UserID: e.ids[user], RoleID: role.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.WriteDB.ExecContext(ctx,
		"INSERT INTO project_permissions (role_id, project_id, can_read, can_write) VALUES (?, ?, ?, ?)",
		role.ID, catID, read, write); err != nil {
		t.Fatal(err)
	}
}

// A view-only binding shows the project and its document titles; content,
// versions, search hits and edits stay off limits.
func TestViewOnlyAccess(t *testing.T) {
	e := newNotesEnv(t)
	cat := e.createProject(t, "alice", "Handbook")
	doc := e.createDocument(t, "alice", cat.ID, "Onboarding", "secret onboarding steps")
	docPath := fmt.Sprintf("/api/v1/documents/%d", doc.ID)
	listPath := fmt.Sprintf("/api/v1/projects/%d/documents", cat.ID)

	wantStatus(t, e.as("bob", http.MethodGet, listPath, ""), http.StatusNotFound, CodeNotFound)
	e.grantView(t, "bob", cat.ID)

	rec := e.as("bob", http.MethodGet, "/api/v1/projects", "")
	wantStatus(t, rec, http.StatusOK, "")
	cats := decodeBody[struct{ Items []ProjectResponse }](t, rec)
	if len(cats.Items) != 1 || !cats.Items[0].Shared || cats.Items[0].CanRead || cats.Items[0].CanWrite || cats.Items[0].CanManage {
		t.Fatalf("projects = %+v", cats.Items)
	}

	rec = e.as("bob", http.MethodGet, listPath, "")
	wantStatus(t, rec, http.StatusOK, "")
	if p := decodeBody[DocumentPage](t, rec); len(p.Items) != 1 || p.Items[0].Title != "Onboarding" {
		t.Fatalf("documents = %+v", p.Items)
	}

	rec = e.as("bob", http.MethodGet, docPath, "")
	wantStatus(t, rec, http.StatusForbidden, CodeViewOnly)
	if strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("view-only body leaks content: %s", rec.Body.String())
	}
	if b := decodeBody[ViewOnlyBody](t, rec); b.Document.ID != doc.ID || b.Document.Title != "Onboarding" || b.Document.ProjectID != cat.ID {
		t.Fatalf("view-only body = %+v", b)
	}

	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, docPath + "/versions", ""},
		{http.MethodPut, docPath, `{"title":"x","content":"y"}`},
		{http.MethodDelete, docPath, ""},
		{http.MethodPost, "/api/v1/documents", fmt.Sprintf(`{"project_id":%d,"title":"x"}`, cat.ID)},
		{http.MethodPatch, fmt.Sprintf("/api/v1/projects/%d", cat.ID), `{"name":"x"}`},
	} {
		rec := e.as("bob", c.method, c.path, c.body, withHeader("If-Match", fmt.Sprint(doc.Version)))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s: %d, want 403: %s", c.method, c.path, rec.Code, rec.Body.String())
		}
	}

	rec = e.as("bob", http.MethodGet, "/api/v1/search?q=onboarding", "")
	wantStatus(t, rec, http.StatusOK, "")
	if p := decodeBody[SearchPage](t, rec); len(p.Items) != 0 {
		t.Fatalf("search leaks view-only documents: %+v", p.Items)
	}

	// A read grant on top lifts the restriction.
	e.grant(t, "bob", cat.ID, false)
	rec = e.as("bob", http.MethodGet, docPath, "")
	wantStatus(t, rec, http.StatusOK, "")
	if d := decodeBody[DocumentResponse](t, rec); d.Content != "secret onboarding steps" {
		t.Fatalf("content = %q", d.Content)
	}
}

func TestProjectsAPI(t *testing.T) {
	e := newNotesEnv(t)

	// New user: empty list.
	rec := e.as("alice", http.MethodGet, "/api/v1/projects", "")
	wantStatus(t, rec, http.StatusOK, "")
	if got := rec.Body.String(); strings.TrimSpace(got) != `{"items":[]}` {
		t.Fatalf("empty list = %s", got)
	}

	ideas := e.createProject(t, "alice", "Ideas")
	if ideas.Slug != "ideas" || !ideas.Owned || ideas.Shared || !ideas.CanWrite || !ideas.CanManage || ideas.OwnerUsername != "alice" {
		t.Fatalf("created = %+v", ideas)
	}
	if !e.exists("ideas") {
		t.Fatal("directory not created")
	}
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/projects", `{"name":"IDEAS"}`), http.StatusConflict, CodeProjectNameTaken)
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/projects", `{"name":"  "}`), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/projects", `{`), http.StatusBadRequest, CodeBadRequest)

	// Bob can't see Alice's project: absent from his list, 404 everywhere.
	bobIdeas := e.createProject(t, "bob", "Ideas")
	if bobIdeas.Slug != "ideas-2" {
		t.Fatalf("slug collision with a hidden project: %q", bobIdeas.Slug)
	}
	list := decodeBody[struct{ Items []ProjectResponse }](t, e.as("bob", http.MethodGet, "/api/v1/projects", ""))
	if len(list.Items) != 1 || list.Items[0].ID != bobIdeas.ID {
		t.Fatalf("bob sees %+v", list.Items)
	}
	hidden := fmt.Sprintf("/api/v1/projects/%d", ideas.ID)
	wantStatus(t, e.as("bob", http.MethodPatch, hidden, `{"name":"Mine"}`), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("bob", http.MethodDelete, hidden, ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("bob", http.MethodGet, hidden+"/documents", ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("bob", http.MethodGet, "/api/v1/projects/9999/documents", ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("bob", http.MethodGet, "/api/v1/projects/abc/documents", ""), http.StatusNotFound, CodeNotFound)

	// Admin sees everything, owned first.
	e.createProject(t, "admin", "Zeta")
	list = decodeBody[struct{ Items []ProjectResponse }](t, e.as("admin", http.MethodGet, "/api/v1/projects", ""))
	if len(list.Items) != 3 || list.Items[0].Name != "Zeta" || !list.Items[1].CanManage || list.Items[1].Owned {
		t.Fatalf("admin list = %+v", list.Items)
	}

	// Read-only role: visible as shared, but not manageable.
	e.grant(t, "bob", ideas.ID, false)
	list = decodeBody[struct{ Items []ProjectResponse }](t, e.as("bob", http.MethodGet, "/api/v1/projects", ""))
	if len(list.Items) != 2 || list.Items[0].ID != bobIdeas.ID || !list.Items[1].Shared || list.Items[1].CanWrite || list.Items[1].CanManage {
		t.Fatalf("bob with role = %+v", list.Items)
	}
	wantStatus(t, e.as("bob", http.MethodPatch, hidden, `{"name":"Mine"}`), http.StatusForbidden, CodeForbidden)
	wantStatus(t, e.as("bob", http.MethodGet, hidden+"/documents", ""), http.StatusOK, "")

	// Rename moves the directory and the documents.
	doc := e.createDocument(t, "alice", ideas.ID, "Plan", "# Plan")
	rec = e.as("alice", http.MethodPatch, hidden, `{"name":"Projects"}`)
	wantStatus(t, rec, http.StatusOK, "")
	if c := decodeBody[ProjectResponse](t, rec); c.Slug != "projects" || c.Name != "Projects" || c.DocumentCount != 1 {
		t.Fatalf("renamed = %+v", c)
	}
	if e.exists("ideas") || !e.exists("projects/plan.md") {
		t.Fatal("files not moved on rename")
	}
	got := decodeBody[DocumentResponse](t, e.as("alice", http.MethodGet, fmt.Sprintf("/api/v1/documents/%d", doc.ID), ""))
	if got.Content != "# Plan" {
		t.Fatalf("doc after rename = %+v", got)
	}

	// Delete only when empty (archived documents count).
	wantStatus(t, e.as("alice", http.MethodDelete, hidden, ""), http.StatusConflict, CodeProjectNotEmpty)
	wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("/api/v1/documents/%d", doc.ID), ""), http.StatusNoContent, "")
	wantStatus(t, e.as("alice", http.MethodDelete, hidden, ""), http.StatusConflict, CodeProjectNotEmpty)
	wantStatus(t, e.as("bob", http.MethodDelete, fmt.Sprintf("/api/v1/projects/%d", bobIdeas.ID), ""), http.StatusNoContent, "")
	if e.exists("ideas-2") {
		t.Fatal("directory not removed")
	}
	wantStatus(t, e.as("bob", http.MethodDelete, fmt.Sprintf("/api/v1/projects/%d", bobIdeas.ID), ""), http.StatusNotFound, CodeNotFound)
}

func TestDocumentsAPI(t *testing.T) {
	e := newNotesEnv(t)
	cat := e.createProject(t, "alice", "Docs")
	other := e.createProject(t, "alice", "Other")

	doc := e.createDocument(t, "alice", cat.ID, "Read Me", "hello")
	if doc.Slug != "read-me" || doc.Version != 1 || doc.Content != "hello" || doc.Missing ||
		doc.CreatedBy == nil || doc.CreatedBy.Username != "alice" || doc.UpdatedBy == nil {
		t.Fatalf("created = %+v", doc)
	}
	if b, err := os.ReadFile(filepath.Join(e.root, "docs", "read-me.md")); err != nil || string(b) != "hello" {
		t.Fatalf("file = %q, %v", b, err)
	}
	docURL := fmt.Sprintf("/api/v1/documents/%d", doc.ID)

	// Hidden from bob: 404 for every verb, also when creating in the project.
	wantStatus(t, e.as("bob", http.MethodGet, docURL, ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("bob", http.MethodPut, docURL, `{"title":"x","content":"x"}`, withHeader("If-Match", "1")), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("bob", http.MethodDelete, docURL, ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("bob", http.MethodPost, "/api/v1/documents", fmt.Sprintf(`{"project_id":%d,"title":"x"}`, cat.ID)), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("bob", http.MethodGet, "/api/v1/documents/999", ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("admin", http.MethodGet, docURL, ""), http.StatusOK, "")

	// List.
	e.createDocument(t, "alice", cat.ID, "another", "")
	page := decodeBody[DocumentPage](t, e.as("alice", http.MethodGet, fmt.Sprintf("/api/v1/projects/%d/documents?limit=1", cat.ID), ""))
	if len(page.Items) != 1 || page.Items[0].Title != "another" || page.NextCursor == nil {
		t.Fatalf("page 1 = %+v", page)
	}
	page = decodeBody[DocumentPage](t, e.as("alice", http.MethodGet, fmt.Sprintf("/api/v1/projects/%d/documents?limit=1&cursor=%s", cat.ID, *page.NextCursor), ""))
	if len(page.Items) != 1 || page.Items[0].Title != "Read Me" || page.NextCursor != nil {
		t.Fatalf("page 2 = %+v", page)
	}

	// Optimistic concurrency.
	body := fmt.Sprintf(`{"project_id":%d,"title":"Read Me","content":"v2"}`, cat.ID)
	wantStatus(t, e.as("alice", http.MethodPut, docURL, body), http.StatusPreconditionRequired, CodePreconditionRequired)
	wantStatus(t, e.as("alice", http.MethodPut, docURL, body, withHeader("If-Match", "abc")), http.StatusBadRequest, CodeBadRequest)
	rec := e.as("alice", http.MethodPut, docURL, body, withHeader("If-Match", `"1"`))
	wantStatus(t, rec, http.StatusOK, "")
	if u := decodeBody[DocumentResponse](t, rec); u.Version != 2 || u.Content != "v2" || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("updated = %+v etag %q", u, rec.Header().Get("ETag"))
	}
	rec = e.as("alice", http.MethodPut, docURL, strings.Replace(body, "v2", "mine", 1), withHeader("If-Match", "1"))
	wantStatus(t, rec, http.StatusConflict, CodeVersionConflict)
	if c := decodeBody[VersionConflictBody](t, rec); c.Current.Version != 2 || c.Current.Content != "v2" {
		t.Fatalf("conflict body = %+v", c)
	}

	// Title change renames the file; move needs write on both projects.
	rec = e.as("alice", http.MethodPut, docURL, fmt.Sprintf(`{"project_id":%d,"title":"Guide","content":"v3"}`, cat.ID), withHeader("If-Match", "2"))
	wantStatus(t, rec, http.StatusOK, "")
	if e.exists("docs/read-me.md") || !e.exists("docs/guide.md") {
		t.Fatal("title change did not rename the file")
	}
	bobCat := e.createProject(t, "bob", "Bob")
	rec = e.as("alice", http.MethodPut, docURL, fmt.Sprintf(`{"project_id":%d,"title":"Guide","content":"v3"}`, bobCat.ID), withHeader("If-Match", "3"))
	wantStatus(t, rec, http.StatusNotFound, CodeNotFound)
	rec = e.as("alice", http.MethodPut, docURL, fmt.Sprintf(`{"project_id":%d,"title":"Guide","content":"v3"}`, other.ID), withHeader("If-Match", "3"))
	wantStatus(t, rec, http.StatusOK, "")
	if !e.exists("other/guide.md") || e.exists("docs/guide.md") {
		t.Fatal("move did not move the file")
	}

	// Role-based access: read-only → 403 on writes; write → allowed.
	e.grant(t, "bob", other.ID, false)
	wantStatus(t, e.as("bob", http.MethodGet, docURL, ""), http.StatusOK, "")
	wantStatus(t, e.as("bob", http.MethodPut, docURL, `{"title":"x","content":"x"}`, withHeader("If-Match", "4")), http.StatusForbidden, CodeForbidden)
	wantStatus(t, e.as("bob", http.MethodDelete, docURL, ""), http.StatusForbidden, CodeForbidden)
	wantStatus(t, e.as("bob", http.MethodPost, "/api/v1/documents", fmt.Sprintf(`{"project_id":%d,"title":"x"}`, other.ID)), http.StatusForbidden, CodeForbidden)
	e.grant(t, "bob", other.ID, true)
	rec = e.as("bob", http.MethodPut, docURL, fmt.Sprintf(`{"project_id":%d,"title":"Guide","content":"bob was here"}`, other.ID), withHeader("If-Match", "4"))
	wantStatus(t, rec, http.StatusOK, "")
	if u := decodeBody[DocumentResponse](t, rec); u.UpdatedBy == nil || u.UpdatedBy.Username != "bob" || u.CreatedBy.Username != "alice" {
		t.Fatalf("authors = %+v / %+v", u.UpdatedBy, u.CreatedBy)
	}

	// Archive moves the file; the document is gone from the API.
	wantStatus(t, e.as("alice", http.MethodDelete, docURL, ""), http.StatusNoContent, "")
	if e.exists("other/guide.md") || !e.exists(".archive/other/guide.md") {
		t.Fatal("archive did not move the file")
	}
	wantStatus(t, e.as("alice", http.MethodGet, docURL, ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("alice", http.MethodDelete, docURL, ""), http.StatusNotFound, CodeNotFound)

	// Validation.
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/documents", `{"title":"x"}`), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/documents", fmt.Sprintf(`{"project_id":%d,"title":"a\nb"}`, cat.ID)), http.StatusBadRequest, CodeBadRequest)

	// Anonymous: 401.
	wantStatus(t, e.do(http.MethodGet, docURL, ""), http.StatusUnauthorized, CodeUnauthorized)
}

func TestMoveDocumentAPI(t *testing.T) {
	e := newNotesEnv(t)
	cat := e.createProject(t, "alice", "Docs")
	other := e.createProject(t, "alice", "Other")
	bobCat := e.createProject(t, "bob", "Bob")
	doc := e.createDocument(t, "alice", cat.ID, "Guide", "hello")
	moveURL := fmt.Sprintf("/api/v1/documents/%d/move", doc.ID)
	move := func(user string, catID int64, folder, version string) *httptest.ResponseRecorder {
		body := fmt.Sprintf(`{"project_id":%d,"folder":%s}`, catID, jsonString(folder))
		return e.as(user, http.MethodPost, moveURL, body, withHeader("If-Match", version))
	}

	wantStatus(t, e.as("alice", http.MethodPost, moveURL, `{"folder":"x"}`), http.StatusPreconditionRequired, CodePreconditionRequired)
	wantStatus(t, move("bob", cat.ID, "x", "1"), http.StatusNotFound, CodeNotFound)
	wantStatus(t, move("alice", bobCat.ID, "", "1"), http.StatusNotFound, CodeNotFound)

	// A folder needs a collection; a collection must be the target project's.
	apiDocs := e.collection(t, cat.ID, "api-docs")
	wantStatus(t, e.as("alice", http.MethodPost, moveURL, `{"folder":"x"}`, withHeader("If-Match", "1")), http.StatusBadRequest, CodeInvalidLocation)
	wantStatus(t, e.as("alice", http.MethodPost, moveURL, fmt.Sprintf(`{"project_id":%d,"collection_id":%d}`, other.ID, apiDocs),
		withHeader("If-Match", "1")), http.StatusBadRequest, CodeInvalidLocation)

	// Into a folder of a collection of the same project (project_id absent = keep).
	rec := e.as("alice", http.MethodPost, moveURL, fmt.Sprintf(`{"collection_id":%d,"folder":"API v2"}`, apiDocs), withHeader("If-Match", "1"))
	wantStatus(t, rec, http.StatusOK, "")
	if m := decodeBody[DocumentResponse](t, rec); m.Folder != "api-v2" || m.Dir != "api-docs/api-v2" || m.CollectionID == nil || *m.CollectionID != apiDocs ||
		m.Version != 2 || m.Content != "hello" || m.Title != "Guide" {
		t.Fatalf("moved = %+v", m)
	}
	if !e.exists("docs/api-docs/api-v2/guide.md") || e.exists("docs/guide.md") {
		t.Fatal("file not moved into the folder")
	}

	// Stale version.
	wantStatus(t, move("alice", other.ID, "", "1"), http.StatusConflict, CodeVersionConflict)

	// To another project: read-only access there → 403; write → allowed.
	e.grant(t, "bob", cat.ID, true)
	e.grant(t, "bob", other.ID, false)
	wantStatus(t, move("bob", other.ID, "", "2"), http.StatusForbidden, CodeForbidden)
	e.grant(t, "bob", other.ID, true)
	rec = move("bob", other.ID, "", "2")
	wantStatus(t, rec, http.StatusOK, "")
	if m := decodeBody[DocumentResponse](t, rec); m.ProjectID != other.ID || m.CollectionID != nil || m.Folder != "" || m.UpdatedBy == nil || m.UpdatedBy.Username != "bob" {
		t.Fatalf("moved = %+v", m)
	}
	if !e.exists("other/guide.md") || e.exists("docs/api-docs/api-v2") || !e.exists("docs/api-docs") {
		t.Fatal("file not moved to the other project, or the collection directory was removed")
	}

	// Invalid folder.
	wantStatus(t, move("alice", other.ID, "a/b/c/d/e/f/g/h/i", "3"), http.StatusBadRequest, CodeBadRequest)
}

func TestRenameFolderAPI(t *testing.T) {
	e := newNotesEnv(t)
	cat := e.createProject(t, "alice", "Docs")
	rec := e.as("alice", http.MethodPost, "/api/v1/documents",
		fmt.Sprintf(`{%s,"title":"Auth","content":"a"}`, e.locationJSON(t, cat.ID, "api/v2")))
	wantStatus(t, rec, http.StatusCreated, "")
	doc := decodeBody[DocumentResponse](t, rec)
	e.createDocument(t, "alice", cat.ID, "Root", "r")
	url := fmt.Sprintf("/api/v1/collections/%d/folders/rename", *doc.CollectionID)
	rename := func(user, folder, name string) *httptest.ResponseRecorder {
		return e.as(user, http.MethodPost, url, fmt.Sprintf(`{"folder":%s,"name":%s}`, jsonString(folder), jsonString(name)))
	}

	// Hidden → 404, view-only and read-only → 403.
	wantStatus(t, rename("bob", "v2", "x"), http.StatusNotFound, CodeNotFound)
	e.grantView(t, "bob", cat.ID)
	wantStatus(t, rename("bob", "v2", "x"), http.StatusForbidden, CodeForbidden)
	e.grant(t, "bob", cat.ID, false)
	wantStatus(t, rename("bob", "v2", "x"), http.StatusForbidden, CodeForbidden)

	wantStatus(t, rename("alice", "nope", "x"), http.StatusNotFound, CodeNotFound)
	wantStatus(t, rename("alice", "v2", "a/b"), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, rename("alice", "", "x"), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/collections/999/folders/rename", `{"folder":"v2","name":"x"}`), http.StatusNotFound, CodeNotFound)

	// A writer may rename; the document follows with a new version.
	e.grant(t, "bob", cat.ID, true)
	rec = rename("bob", "v2", "V 3")
	wantStatus(t, rec, http.StatusOK, "")
	if got := decodeBody[RenameFolderResponse](t, rec); got.Folder != "v-3" {
		t.Fatalf("folder = %q", got.Folder)
	}
	if !e.exists("docs/api/v-3/auth.md") || e.exists("docs/api/v2") {
		t.Fatal("folder not renamed on disk")
	}
	rec = e.as("alice", http.MethodGet, fmt.Sprintf("/api/v1/documents/%d", doc.ID), "")
	if d := decodeBody[DocumentResponse](t, rec); d.Folder != "v-3" || d.Dir != "api/v-3" || d.Version != doc.Version+1 {
		t.Fatalf("document after rename = %q v%d", d.Folder, d.Version)
	}

	// Onto an existing folder → 409.
	e.as("alice", http.MethodPost, "/api/v1/documents",
		fmt.Sprintf(`{%s,"title":"Old","content":"o"}`, e.locationJSON(t, cat.ID, "api/old")))
	wantStatus(t, rename("alice", "old", "v-3"), http.StatusConflict, CodeFolderTaken)
}

func TestResolveDocumentPathAPI(t *testing.T) {
	e := newNotesEnv(t)
	cat := e.createProject(t, "alice", "Docs")
	doc := e.createDocument(t, "alice", cat.ID, "Guide", "hello")
	resolve := func(user, path string) *httptest.ResponseRecorder {
		return e.as(user, http.MethodGet, "/api/v1/documents/resolve?path="+path, "")
	}
	wantID := func(user, path string, id int64) {
		t.Helper()
		rec := resolve(user, path)
		wantStatus(t, rec, http.StatusOK, "")
		if got := decodeBody[ResolvedDocumentResponse](t, rec).ID; got != id {
			t.Fatalf("%s → %d, want %d", path, got, id)
		}
	}
	docURL := fmt.Sprintf("/api/v1/documents/%d", doc.ID)
	version := doc.Version
	update := func(body string) {
		t.Helper()
		rec := e.as("alice", http.MethodPut, docURL, body, withHeader("If-Match", strconv.FormatInt(version, 10)))
		wantStatus(t, rec, http.StatusOK, "")
		version = decodeBody[DocumentResponse](t, rec).Version
	}

	wantID("alice", "docs/guide", doc.ID)
	wantID("alice", "docs/guide.md", doc.ID)
	for _, p := range []string{"", "docs", "docs/nope", "../etc/passwd", "Docs/Guide", "docs/a/b/c/d/e/f/g/h/i/guide"} {
		wantStatus(t, resolve("alice", p), http.StatusNotFound, CodeNotFound)
	}
	// Hidden project: 404, as if the path didn't exist.
	wantStatus(t, resolve("bob", "docs/guide"), http.StatusNotFound, CodeNotFound)

	// Rename, then move into a folder: every old path still finds the note.
	update(`{"title":"Handbook","content":"hello"}`)
	update(fmt.Sprintf(`{"title":"Handbook","content":"hello",%s}`, e.locationJSON(t, cat.ID, "api/v2")))
	for _, p := range []string{"docs/guide", "docs/handbook", "docs/api/v2/handbook"} {
		wantID("alice", p, doc.ID)
	}

	// Folder and project renames (bulk path rewrites) are recorded too.
	wantStatus(t, e.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/collections/%d/folders/rename", e.collection(t, cat.ID, "api")),
		`{"folder":"v2","name":"v3"}`), http.StatusOK, "")
	wantStatus(t, e.as("alice", http.MethodPatch, fmt.Sprintf("/api/v1/projects/%d", cat.ID),
		`{"name":"Manual"}`), http.StatusOK, "")
	for _, p := range []string{"docs/guide", "docs/api/v2/handbook", "docs/api/v3/handbook", "manual/api/v3/handbook"} {
		wantID("alice", p, doc.ID)
	}

	// A note created at an old path takes it over; view access is enough.
	other := e.createDocument(t, "alice", cat.ID, "Guide", "new")
	e.grantView(t, "bob", cat.ID)
	wantID("bob", "manual/guide", other.ID)
	wantID("bob", "docs/guide", doc.ID) // the old project slug is history only

	// Archived: the links stop working.
	wantStatus(t, e.as("alice", http.MethodDelete, docURL, ""), http.StatusNoContent, "")
	wantStatus(t, resolve("alice", "docs/guide"), http.StatusNotFound, CodeNotFound)
	wantStatus(t, resolve("alice", "manual/api/v3/handbook"), http.StatusNotFound, CodeNotFound)
}
