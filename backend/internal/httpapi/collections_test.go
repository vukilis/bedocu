package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vukilis/bedocu/internal/db/gen"
)

func (e *notesEnv) createCollection(t *testing.T, user string, projectID int64, name string) gen.Collection {
	t.Helper()
	rec := e.as(user, http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/collections", projectID), `{"name":`+jsonString(name)+`}`)
	wantStatus(t, rec, http.StatusCreated, "")
	return decodeBody[gen.Collection](t, rec)
}

// auditEntry is a row of audit_logs as the tests read it.
type auditEntry struct {
	Category, Action, TargetType string
	TargetID                     string
	Meta                         map[string]any
}

// auditEntries flushes the audit writer and returns the entries of
// target type targetType, oldest first.
func (e *notesEnv) auditEntries(t *testing.T, targetType string) []auditEntry {
	t.Helper()
	ctx := context.Background()
	if err := e.audit.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := e.db.Reader().QueryContext(ctx,
		"SELECT category, action, target_type, COALESCE(target_id, ''), meta_json FROM audit_logs WHERE target_type = ? ORDER BY id", targetType)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []auditEntry
	for rows.Next() {
		var a auditEntry
		var meta string
		if err := rows.Scan(&a.Category, &a.Action, &a.TargetType, &a.TargetID, &meta); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(meta), &a.Meta); err != nil {
			t.Fatal(err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestCollectionsAPI(t *testing.T) {
	e := newNotesEnv(t)
	p := e.createProject(t, "alice", "Docs")
	listURL := fmt.Sprintf("/api/v1/projects/%d/collections", p.ID)
	list := func(user string) []CollectionResponse {
		t.Helper()
		rec := e.as(user, http.MethodGet, listURL, "")
		wantStatus(t, rec, http.StatusOK, "")
		return decodeBody[CollectionList](t, rec).Items
	}

	// Empty list is [], not null.
	rec := e.as("alice", http.MethodGet, listURL, "")
	wantStatus(t, rec, http.StatusOK, "")
	if body := rec.Body.String(); body != `{"items":[]}`+"\n" && body != `{"items":[]}` {
		t.Fatalf("empty list = %s", body)
	}

	guide := e.createCollection(t, "alice", p.ID, "User Guide")
	if guide.Name != "User Guide" || guide.Slug != "user-guide" || guide.ProjectID != p.ID {
		t.Fatalf("created = %+v", guide)
	}
	if !e.exists("docs/user-guide") {
		t.Fatal("collection directory not created")
	}
	api := e.createCollection(t, "alice", p.ID, "API")
	if got := list("alice"); len(got) != 2 || got[0].ID != guide.ID || got[1].ID != api.ID {
		t.Fatalf("list = %+v", got)
	}

	// Validation and name clashes (case-insensitive).
	for _, tc := range []struct {
		body   string
		status int
		code   string
	}{
		{`{"name":""}`, http.StatusBadRequest, CodeBadRequest},
		{`{"name":"user guide"}`, http.StatusConflict, CodeCollectionNameTaken},
		{`not json`, http.StatusBadRequest, CodeBadRequest},
	} {
		wantStatus(t, e.as("alice", http.MethodPost, listURL, tc.body), tc.status, tc.code)
	}
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/projects/999/collections", `{"name":"X"}`), http.StatusNotFound, CodeNotFound)

	// Rename: slug and directory follow; a taken name is 409.
	collURL := fmt.Sprintf("/api/v1/collections/%d", guide.ID)
	wantStatus(t, e.as("alice", http.MethodPatch, collURL, `{"name":"api"}`), http.StatusConflict, CodeCollectionNameTaken)
	rec = e.as("alice", http.MethodPatch, collURL, `{"name":"Handbook"}`)
	wantStatus(t, rec, http.StatusOK, "")
	if c := decodeBody[gen.Collection](t, rec); c.Name != "Handbook" || c.Slug != "handbook" || c.ID != guide.ID {
		t.Fatalf("renamed = %+v", c)
	}
	if !e.exists("docs/handbook") || e.exists("docs/user-guide") {
		t.Fatal("collection directory not renamed")
	}
	wantStatus(t, e.as("alice", http.MethodPatch, "/api/v1/collections/999", `{"name":"X"}`), http.StatusNotFound, CodeNotFound)

	// Delete: refused while a note (even an archived one) is in it.
	rec = e.as("alice", http.MethodPost, "/api/v1/documents",
		fmt.Sprintf(`{"project_id":%d,"collection_id":%d,"title":"Intro","content":"hi"}`, p.ID, guide.ID))
	wantStatus(t, rec, http.StatusCreated, "")
	doc := decodeBody[DocumentResponse](t, rec)
	wantStatus(t, e.as("alice", http.MethodDelete, collURL, ""), http.StatusConflict, CodeCollectionNotEmpty)
	wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("/api/v1/documents/%d", doc.ID), ""), http.StatusNoContent, "")
	wantStatus(t, e.as("alice", http.MethodDelete, collURL, ""), http.StatusConflict, CodeCollectionNotEmpty)

	apiURL := fmt.Sprintf("/api/v1/collections/%d", api.ID)
	wantStatus(t, e.as("alice", http.MethodDelete, apiURL, ""), http.StatusNoContent, "")
	if e.exists("docs/api") {
		t.Fatal("collection directory not removed")
	}
	wantStatus(t, e.as("alice", http.MethodDelete, apiURL, ""), http.StatusNotFound, CodeNotFound)
	if got := list("alice"); len(got) != 1 || got[0].ID != guide.ID {
		t.Fatalf("list after delete = %+v", got)
	}

	// Audit: area project, target collection, names and project ids in Meta.
	logs := e.auditEntries(t, "collection")
	want := []string{"collection_create", "collection_create", "collection_rename", "collection_delete"}
	if len(logs) != len(want) {
		t.Fatalf("audit = %+v", logs)
	}
	for i, l := range logs {
		if l.Category != "project" || l.Action != want[i] {
			t.Fatalf("audit[%d] = %+v, want project/%s", i, l, want[i])
		}
		if l.Meta["project_id"] != float64(p.ID) || l.Meta["project"] != "Docs" {
			t.Fatalf("audit[%d] meta = %v", i, l.Meta)
		}
	}
	if logs[2].Meta["old_name"] != "User Guide" || logs[2].Meta["name"] != "Handbook" || logs[2].TargetID != fmt.Sprint(guide.ID) {
		t.Fatalf("rename audit = %+v", logs[2])
	}
	if logs[3].Meta["name"] != "API" || logs[3].TargetID != fmt.Sprint(api.ID) {
		t.Fatalf("delete audit = %+v", logs[3])
	}
}

// Collections inherit their project's access: hidden → 404, view-only (or
// read-only) → may list, not change (403).
func TestCollectionsAccess(t *testing.T) {
	e := newNotesEnv(t)
	p := e.createProject(t, "alice", "Docs")
	c := e.createCollection(t, "alice", p.ID, "Guide")
	other := e.createProject(t, "bob", "Bob")

	listURL := fmt.Sprintf("/api/v1/projects/%d/collections", p.ID)
	collURL := fmt.Sprintf("/api/v1/collections/%d", c.ID)
	moveBody := fmt.Sprintf(`{"project_id":%d}`, other.ID)
	type call struct{ method, path, body string }
	calls := []call{
		{http.MethodPost, listURL, `{"name":"New"}`},
		{http.MethodPatch, collURL, `{"name":"Renamed"}`},
		{http.MethodPost, collURL + "/move", moveBody},
		{http.MethodDelete, collURL, ""},
	}

	// Hidden: everything is 404, the list included.
	wantStatus(t, e.as("bob", http.MethodGet, listURL, ""), http.StatusNotFound, CodeNotFound)
	for _, cl := range calls {
		wantStatus(t, e.as("bob", cl.method, cl.path, cl.body), http.StatusNotFound, CodeNotFound)
	}

	for _, tc := range []struct {
		name  string
		grant func()
	}{
		{"view-only", func() { e.grantView(t, "bob", p.ID) }},
		{"read-only", func() { e.grant(t, "bob", p.ID, false) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.grant()
			rec := e.as("bob", http.MethodGet, listURL, "")
			wantStatus(t, rec, http.StatusOK, "")
			if got := decodeBody[CollectionList](t, rec).Items; len(got) != 1 || got[0].ID != c.ID {
				t.Fatalf("list = %+v", got)
			}
			for _, cl := range calls {
				wantStatus(t, e.as("bob", cl.method, cl.path, cl.body), http.StatusForbidden, CodeForbidden)
			}
		})
	}

	// A writer may manage collections of the project.
	e.grant(t, "bob", p.ID, true)
	rec := e.as("bob", http.MethodPatch, collURL, `{"name":"Bob's guide"}`)
	wantStatus(t, rec, http.StatusOK, "")
	created := e.createCollection(t, "bob", p.ID, "From Bob")
	wantStatus(t, e.as("bob", http.MethodDelete, fmt.Sprintf("/api/v1/collections/%d", created.ID), ""), http.StatusNoContent, "")
}

func TestMoveCollectionAPI(t *testing.T) {
	e := newNotesEnv(t)
	src := e.createProject(t, "alice", "Docs")
	dst := e.createProject(t, "alice", "Archive")
	hidden := e.createProject(t, "admin", "Admin only")
	c := e.createCollection(t, "alice", src.ID, "Guide")
	rec := e.as("alice", http.MethodPost, "/api/v1/documents",
		fmt.Sprintf(`{"project_id":%d,"collection_id":%d,"folder":"api","title":"Intro","content":"hi"}`, src.ID, c.ID))
	wantStatus(t, rec, http.StatusCreated, "")
	doc := decodeBody[DocumentResponse](t, rec)
	moveURL := fmt.Sprintf("/api/v1/collections/%d/move", c.ID)
	move := func(user string, projectID int64) *httptest.ResponseRecorder {
		return e.as(user, http.MethodPost, moveURL, fmt.Sprintf(`{"project_id":%d}`, projectID))
	}

	wantStatus(t, e.as("alice", http.MethodPost, moveURL, `{}`), http.StatusBadRequest, CodeBadRequest)
	// A target the user can't see is 404; a hidden collection too.
	wantStatus(t, move("alice", hidden.ID), http.StatusNotFound, CodeNotFound)
	wantStatus(t, move("alice", 999), http.StatusNotFound, CodeNotFound)
	wantStatus(t, move("bob", dst.ID), http.StatusNotFound, CodeNotFound)

	// Write on the source alone is not enough: the target needs write too.
	e.grant(t, "bob", src.ID, true)
	wantStatus(t, move("bob", dst.ID), http.StatusNotFound, CodeNotFound)
	e.grant(t, "bob", dst.ID, false)
	wantStatus(t, move("bob", dst.ID), http.StatusForbidden, CodeForbidden)
	e.grant(t, "bob", dst.ID, true)
	// Write on the target but not on the source is refused too.
	bobOwn := e.createProject(t, "bob", "Bob")
	bobColl := e.createCollection(t, "bob", bobOwn.ID, "Bobs")
	e.grant(t, "alice", bobOwn.ID, false)
	wantStatus(t, e.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/collections/%d/move", bobColl.ID), fmt.Sprintf(`{"project_id":%d}`, dst.ID)),
		http.StatusForbidden, CodeForbidden)

	// A note another user is editing blocks the move (423 with the holder).
	lockURL := fmt.Sprintf("/api/v1/documents/%d/lock", doc.ID)
	wantStatus(t, e.as("alice", http.MethodPut, lockURL, `{"token":"alice-editor-token-0123456789"}`), http.StatusOK, "")
	rec = move("bob", dst.ID)
	wantStatus(t, rec, http.StatusLocked, CodeDocumentLocked)
	if got := decodeBody[LockedBody](t, rec); got.Lock.User.Username != "alice" {
		t.Fatalf("lock = %+v", got.Lock)
	}
	if !e.exists("docs/guide/api/intro.md") {
		t.Fatal("refused move changed the disk")
	}
	wantStatus(t, e.as("alice", http.MethodDelete, lockURL, "", withHeader(LockTokenHeader, "alice-editor-token-0123456789")), http.StatusNoContent, "")

	// A name the target already has is 409.
	clash := e.createCollection(t, "alice", dst.ID, "guide")
	wantStatus(t, move("bob", dst.ID), http.StatusConflict, CodeCollectionNameTaken)
	wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("/api/v1/collections/%d", clash.ID), ""), http.StatusNoContent, "")

	rec = move("bob", dst.ID)
	wantStatus(t, rec, http.StatusOK, "")
	if got := decodeBody[gen.Collection](t, rec); got.ProjectID != dst.ID || got.ID != c.ID || got.Name != "Guide" {
		t.Fatalf("moved = %+v", got)
	}
	if !e.exists("archive/guide/api/intro.md") || e.exists("docs/guide") {
		t.Fatal("collection not moved on disk")
	}
	rec = e.as("alice", http.MethodGet, fmt.Sprintf("/api/v1/documents/%d", doc.ID), "")
	wantStatus(t, rec, http.StatusOK, "")
	if d := decodeBody[DocumentResponse](t, rec); d.ProjectID != dst.ID || d.CollectionID == nil || *d.CollectionID != c.ID || d.Folder != "api" {
		t.Fatalf("document after move = %+v", d)
	}

	// Moving to its own project changes nothing and logs nothing.
	wantStatus(t, move("alice", dst.ID), http.StatusOK, "")

	var moves []auditEntry
	for _, l := range e.auditEntries(t, "collection") {
		if l.Action == "collection_move" {
			moves = append(moves, l)
		}
	}
	if len(moves) != 1 {
		t.Fatalf("move audit = %+v", moves)
	}
	m := moves[0].Meta
	if moves[0].Category != "project" || m["name"] != "Guide" || m["from_project_id"] != float64(src.ID) || m["from_project"] != "Docs" ||
		m["project_id"] != float64(dst.ID) || m["project"] != "Archive" {
		t.Fatalf("move audit = %+v", moves[0])
	}
}

func TestSearchCollectionFilter(t *testing.T) {
	e := newNotesEnv(t)
	p := e.createProject(t, "alice", "Docs")
	guide := e.createCollection(t, "alice", p.ID, "Guide")
	other := e.createCollection(t, "alice", p.ID, "Other")
	for _, n := range []struct {
		coll  int64
		title string
	}{{guide.ID, "Zebra in guide"}, {other.ID, "Zebra in other"}, {0, "Zebra at root"}} {
		loc := fmt.Sprintf(`"project_id":%d`, p.ID)
		if n.coll != 0 {
			loc += fmt.Sprintf(`,"collection_id":%d`, n.coll)
		}
		wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/documents",
			fmt.Sprintf(`{%s,"title":%s,"content":"striped"}`, loc, jsonString(n.title))), http.StatusCreated, "")
	}
	search := func(user, query string) *httptest.ResponseRecorder {
		return e.as(user, http.MethodGet, "/api/v1/search?q=zebra"+query, "")
	}
	titles := func(rec *httptest.ResponseRecorder) []string {
		t.Helper()
		wantStatus(t, rec, http.StatusOK, "")
		var out []string
		for _, h := range decodeBody[SearchPage](t, rec).Items {
			out = append(out, h.Title)
		}
		return out
	}

	if got := titles(search("alice", "")); len(got) != 3 {
		t.Fatalf("all = %v", got)
	}
	rec := search("alice", fmt.Sprintf("&collection=%d", guide.ID))
	wantStatus(t, rec, http.StatusOK, "")
	hits := decodeBody[SearchPage](t, rec).Items
	if len(hits) != 1 || hits[0].Title != "Zebra in guide" || hits[0].CollectionName != "Guide" {
		t.Fatalf("collection filter = %+v", hits)
	}
	if got := titles(search("alice", fmt.Sprintf("&collection=%d&project=%d", other.ID, p.ID))); len(got) != 1 || got[0] != "Zebra in other" {
		t.Fatalf("collection + project = %v", got)
	}
	// A collection of another project than ?project= gives nothing.
	bobs := e.createProject(t, "alice", "Second")
	if got := titles(search("alice", fmt.Sprintf("&collection=%d&project=%d", other.ID, bobs.ID))); len(got) != 0 {
		t.Fatalf("mismatched project = %v", got)
	}

	// Hidden, unknown or view-only (not readable): 404. Bad ids: 400.
	wantStatus(t, search("bob", fmt.Sprintf("&collection=%d", guide.ID)), http.StatusNotFound, CodeNotFound)
	wantStatus(t, search("alice", "&collection=999"), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("bob", http.MethodGet, fmt.Sprintf("/api/v1/search?q=&collection=%d", guide.ID), ""), http.StatusNotFound, CodeNotFound)
	e.grantView(t, "bob", p.ID)
	wantStatus(t, search("bob", fmt.Sprintf("&collection=%d", guide.ID)), http.StatusNotFound, CodeNotFound)
	wantStatus(t, search("alice", "&collection=abc"), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, search("alice", "&collection=0"), http.StatusBadRequest, CodeBadRequest)
	e.grant(t, "bob", p.ID, false)
	if got := titles(search("bob", fmt.Sprintf("&collection=%d", guide.ID))); len(got) != 1 {
		t.Fatalf("reader = %v", got)
	}
}

// A document's collection_id is checked through its project: a collection
// of a project the user can't write (or see) is refused without telling
// whether it exists.
func TestDocumentCollectionAccess(t *testing.T) {
	e := newNotesEnv(t)
	mine := e.createProject(t, "bob", "Mine")
	theirs := e.createProject(t, "alice", "Theirs")
	hiddenColl := e.createCollection(t, "alice", theirs.ID, "Secret")
	doc := e.createDocument(t, "bob", mine.ID, "Note", "x")

	// The collection of a hidden project, named for bob's own project.
	wantStatus(t, e.as("bob", http.MethodPost, "/api/v1/documents",
		fmt.Sprintf(`{"project_id":%d,"collection_id":%d,"title":"N","content":""}`, mine.ID, hiddenColl.ID)),
		http.StatusBadRequest, CodeInvalidLocation)
	wantStatus(t, e.as("bob", http.MethodPost, "/api/v1/documents",
		fmt.Sprintf(`{"project_id":%d,"collection_id":999,"title":"N","content":""}`, mine.ID)),
		http.StatusBadRequest, CodeInvalidLocation)
	// Naming the hidden project itself is 404.
	wantStatus(t, e.as("bob", http.MethodPost, "/api/v1/documents",
		fmt.Sprintf(`{"project_id":%d,"collection_id":%d,"title":"N","content":""}`, theirs.ID, hiddenColl.ID)),
		http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("bob", http.MethodPost, fmt.Sprintf("/api/v1/documents/%d/move", doc.ID),
		fmt.Sprintf(`{"project_id":%d,"collection_id":%d}`, theirs.ID, hiddenColl.ID), withHeader("If-Match", "1")),
		http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("bob", http.MethodPut, fmt.Sprintf("/api/v1/documents/%d", doc.ID),
		fmt.Sprintf(`{"title":"Note","content":"x","project_id":%d,"collection_id":%d}`, theirs.ID, hiddenColl.ID), withHeader("If-Match", "1")),
		http.StatusNotFound, CodeNotFound)
	// Read-only on the target project is 403 for a move or a save.
	e.grant(t, "bob", theirs.ID, false)
	wantStatus(t, e.as("bob", http.MethodPost, fmt.Sprintf("/api/v1/documents/%d/move", doc.ID),
		fmt.Sprintf(`{"project_id":%d,"collection_id":%d}`, theirs.ID, hiddenColl.ID), withHeader("If-Match", "1")),
		http.StatusForbidden, CodeForbidden)
	wantStatus(t, e.as("bob", http.MethodPut, fmt.Sprintf("/api/v1/documents/%d", doc.ID),
		fmt.Sprintf(`{"title":"Note","content":"x","project_id":%d,"collection_id":%d}`, theirs.ID, hiddenColl.ID), withHeader("If-Match", "1")),
		http.StatusForbidden, CodeForbidden)
	// The collection without its project keeps bob's project: invalid.
	wantStatus(t, e.as("bob", http.MethodPost, fmt.Sprintf("/api/v1/documents/%d/move", doc.ID),
		fmt.Sprintf(`{"collection_id":%d}`, hiddenColl.ID), withHeader("If-Match", "1")),
		http.StatusBadRequest, CodeInvalidLocation)
}

// The v1 /categories aliases are gone: they answer like any unknown API route.
func TestCategoryAliasesRemoved(t *testing.T) {
	e := newNotesEnv(t)
	p := e.createProject(t, "admin", "Docs")
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/categories"},
		{http.MethodPost, "/api/v1/categories"},
		{http.MethodGet, fmt.Sprintf("/api/v1/categories/%d/documents", p.ID)},
		{http.MethodGet, "/api/v1/admin/categories"},
		{http.MethodPut, fmt.Sprintf("/api/v1/admin/roles/1/categories/%d", p.ID)},
	} {
		rec := e.as("admin", tc.method, tc.path, `{}`)
		wantStatus(t, rec, http.StatusNotFound, CodeNotFound)
		if rec.Header().Get("Deprecation") != "" {
			t.Fatalf("%s %s still marked deprecated", tc.method, tc.path)
		}
	}
}
