package httpapi

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"testing"
)

type archivePage struct {
	Items      []ArchivedDocumentResponse `json:"items"`
	NextCursor *string                    `json:"next_cursor"`
}

type attachmentPage struct {
	Items      []AttachmentListItem `json:"items"`
	NextCursor *string              `json:"next_cursor"`
}

func archiveTitles(p archivePage) []string {
	out := make([]string, len(p.Items))
	for i, it := range p.Items {
		out[i] = it.Title
	}
	return out
}

func TestArchiveAPI(t *testing.T) {
	e := newAccountEnv(t)
	cat := e.createProject(t, "alice", "Specs")
	other := e.createProject(t, "alice", "Private")
	a := e.createDocument(t, "alice", cat.ID, "Alpha", "a")
	b := e.createDocument(t, "alice", cat.ID, "Beta", "b")
	c := e.createDocument(t, "alice", other.ID, "Gamma", "c")
	for _, id := range []int64{a.ID, b.ID, c.ID} {
		wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("/api/v1/documents/%d", id), ""), http.StatusNoContent, "")
	}

	list := func(user, query string) archivePage {
		t.Helper()
		rec := e.as(user, http.MethodGet, "/api/v1/archive"+query, "")
		wantStatus(t, rec, http.StatusOK, "")
		return decodeBody[archivePage](t, rec)
	}

	// Newest archived first; keyset pagination; project filter.
	p := list("alice", "?limit=2")
	if got := archiveTitles(p); !slices.Equal(got, []string{"Gamma", "Beta"}) || p.NextCursor == nil ||
		!p.Items[0].CanWrite || p.Items[0].ProjectName != "Private" || p.Items[0].ArchivedBy == nil ||
		p.Items[0].ArchivedBy.Username != "alice" || p.Items[0].ArchivedAt == 0 {
		t.Fatalf("page 1: %+v", p)
	}
	if p2 := list("alice", "?limit=2&cursor="+*p.NextCursor); !slices.Equal(archiveTitles(p2), []string{"Alpha"}) || p2.NextCursor != nil {
		t.Fatalf("page 2: %+v", p2)
	}
	if got := archiveTitles(list("alice", "?project_id="+strconv.FormatInt(cat.ID, 10))); !slices.Equal(got, []string{"Beta", "Alpha"}) {
		t.Fatalf("filtered: %v", got)
	}
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/archive?cursor=bad", ""), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/archive?limit=0", ""), http.StatusBadRequest, CodeBadRequest)

	// Visibility: bob sees nothing and hidden projects are 404; a read
	// grant lists Specs without write; the admin sees everything.
	if got := list("bob", ""); len(got.Items) != 0 {
		t.Fatalf("bob: %+v", got)
	}
	wantStatus(t, e.as("bob", http.MethodGet, "/api/v1/archive?project_id="+strconv.FormatInt(cat.ID, 10), ""), http.StatusNotFound, CodeNotFound)
	restoreA := fmt.Sprintf("/api/v1/archive/%d/restore", a.ID)
	wantStatus(t, e.as("bob", http.MethodPost, restoreA, ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("bob", http.MethodDelete, fmt.Sprintf("/api/v1/archive/%d", a.ID), ""), http.StatusNotFound, CodeNotFound)
	e.grant(t, "bob", cat.ID, false)
	if p := list("bob", ""); !slices.Equal(archiveTitles(p), []string{"Beta", "Alpha"}) || p.Items[0].CanWrite {
		t.Fatalf("bob read grant: %+v", p)
	}
	wantStatus(t, e.as("bob", http.MethodPost, restoreA, ""), http.StatusForbidden, CodeForbidden)
	wantStatus(t, e.as("bob", http.MethodDelete, fmt.Sprintf("/api/v1/archive/%d", a.ID), ""), http.StatusForbidden, CodeForbidden)
	if got := list("admin", ""); len(got.Items) != 3 || !got.Items[0].CanWrite {
		t.Fatalf("admin: %+v", got)
	}

	// Restore: the slug was taken meanwhile → suffix; the file moves back.
	e.createDocument(t, "alice", cat.ID, "Alpha", "new alpha")
	rec := e.as("alice", http.MethodPost, restoreA, "")
	wantStatus(t, rec, http.StatusOK, "")
	restored := decodeBody[DocumentResponse](t, rec)
	if restored.Slug != "alpha-2" || restored.Content != "a" || restored.Version != a.Version+1 ||
		!e.exists("specs/alpha-2.md") || e.exists(".archive/specs/alpha.md") {
		t.Fatalf("restored: %+v", restored)
	}
	wantStatus(t, e.as("alice", http.MethodGet, fmt.Sprintf("/api/v1/documents/%d", a.ID), ""), http.StatusOK, "")
	// Active documents are not in the archive: restore/delete again is 404.
	wantStatus(t, e.as("alice", http.MethodPost, restoreA, ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("/api/v1/archive/%d", a.ID), ""), http.StatusNotFound, CodeNotFound)

	// Permanent delete: a write grant is enough; row, versions and file go.
	e.grant(t, "bob", cat.ID, true)
	if !e.exists(".archive/specs/beta.md") {
		t.Fatal("archived file missing before purge")
	}
	wantStatus(t, e.as("bob", http.MethodDelete, fmt.Sprintf("/api/v1/archive/%d", b.ID), ""), http.StatusNoContent, "")
	if e.exists(".archive/specs/beta.md") {
		t.Fatal("archived file still there after purge")
	}
	var n int
	if err := e.db.Reader().QueryRowContext(t.Context(), "SELECT COUNT(*) FROM document_versions WHERE document_id = ?", b.ID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("versions left: %d %v", n, err)
	}
	wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("/api/v1/archive/%d", b.ID), ""), http.StatusNotFound, CodeNotFound)
	if got := archiveTitles(list("alice", "")); !slices.Equal(got, []string{"Gamma"}) {
		t.Fatalf("after restore + purge: %v", got)
	}
	wantStatus(t, e.as("alice", http.MethodDelete, "/api/v1/archive/abc", ""), http.StatusNotFound, CodeNotFound)

	// With the last archived document gone, the project can be deleted.
	wantStatus(t, e.as("admin", http.MethodDelete, fmt.Sprintf("/api/v1/archive/%d", c.ID), ""), http.StatusNoContent, "")
	wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("/api/v1/projects/%d", other.ID), ""), http.StatusNoContent, "")

	// Audit: restore by alice, delete by bob.
	if got := actions(e.logs(t, "alice", "category=document")); !slices.Contains(got, "document/restore") {
		t.Fatalf("alice log: %v", got)
	}
	if got := actions(e.logs(t, "bob", "category=document")); !slices.Equal(got, []string{"document/delete"}) {
		t.Fatalf("bob log: %v", got)
	}
}

func TestRestoreIntoFolder(t *testing.T) {
	e := newAccountEnv(t)
	cat := e.createProject(t, "alice", "Docs")
	rec := e.as("alice", http.MethodPost, "/api/v1/documents",
		fmt.Sprintf(`{%s,"title":"Ref","content":"x"}`, e.locationJSON(t, cat.ID, "api/v2")))
	wantStatus(t, rec, http.StatusCreated, "")
	doc := decodeBody[DocumentResponse](t, rec)
	wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("/api/v1/documents/%d", doc.ID), ""), http.StatusNoContent, "")
	if e.exists("docs/api/v2") || !e.exists("docs/api") || !e.exists(".archive/docs/api/v2/ref.md") {
		t.Fatal("archive layout")
	}
	rec = e.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/archive/%d/restore", doc.ID), "")
	wantStatus(t, rec, http.StatusOK, "")
	if got := decodeBody[DocumentResponse](t, rec); got.Folder != "v2" || got.Dir != "api/v2" || !e.exists("docs/api/v2/ref.md") || e.exists(".archive/docs/api") {
		t.Fatalf("restored: %+v", got)
	}
}

func TestAttachmentsListAPI(t *testing.T) {
	e := newAccountEnv(t)
	cat := e.createProject(t, "alice", "Pics")
	doc := e.createDocument(t, "alice", cat.ID, "Gallery", "")
	other := e.createProject(t, "alice", "Other")
	upload := func(catID int64, docID int64, name, content string) AttachmentResponse {
		t.Helper()
		path := fmt.Sprintf("/api/v1/projects/%d/attachments", catID)
		if docID > 0 {
			path += "?document_id=" + strconv.FormatInt(docID, 10)
		}
		body, ct := multipartBody(t, "file", name, []byte(content))
		rec := e.as("alice", http.MethodPost, path, body, withHeader("Content-Type", ct))
		wantStatus(t, rec, http.StatusCreated, "")
		return decodeBody[AttachmentResponse](t, rec)
	}
	one := upload(cat.ID, doc.ID, "one.txt", "1")
	upload(cat.ID, 0, "two.txt", "22")
	three := upload(other.ID, 0, "three.txt", "333")

	list := func(user, query string) attachmentPage {
		t.Helper()
		rec := e.as(user, http.MethodGet, "/api/v1/attachments"+query, "")
		wantStatus(t, rec, http.StatusOK, "")
		return decodeBody[attachmentPage](t, rec)
	}
	names := func(p attachmentPage) []string {
		out := make([]string, len(p.Items))
		for i, it := range p.Items {
			out[i] = it.Name
		}
		return out
	}

	p := list("alice", "?limit=2")
	if got := names(p); !slices.Equal(got, []string{"three.txt", "two.txt"}) || p.NextCursor == nil ||
		p.Items[0].ProjectName != "Other" || p.Items[0].UploadedBy == nil || p.Items[0].UploadedBy.Username != "alice" ||
		!p.Items[0].CanDelete || p.Items[0].SizeBytes != 3 || p.Items[0].URL != three.URL || p.Items[0].Document != nil {
		t.Fatalf("page 1: %+v", p)
	}
	p2 := list("alice", "?limit=2&cursor="+*p.NextCursor)
	if got := names(p2); !slices.Equal(got, []string{"one.txt"}) || p2.NextCursor != nil ||
		p2.Items[0].Document == nil || p2.Items[0].Document.Title != "Gallery" || p2.Items[0].Document.Archived {
		t.Fatalf("page 2: %+v", p2)
	}
	if got := names(list("alice", "?project_id="+strconv.FormatInt(cat.ID, 10))); !slices.Equal(got, []string{"two.txt", "one.txt"}) {
		t.Fatalf("filtered: %v", got)
	}
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/attachments?cursor=bad", ""), http.StatusBadRequest, CodeBadRequest)

	// An archived document is flagged.
	wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("/api/v1/documents/%d", doc.ID), ""), http.StatusNoContent, "")
	if p := list("alice", "?project_id="+strconv.FormatInt(cat.ID, 10)); p.Items[1].Document == nil || !p.Items[1].Document.Archived {
		t.Fatalf("archived document: %+v", p.Items[1])
	}

	// Visibility and delete permissions.
	if got := list("bob", ""); len(got.Items) != 0 {
		t.Fatalf("bob: %+v", got)
	}
	wantStatus(t, e.as("bob", http.MethodGet, "/api/v1/attachments?project_id="+strconv.FormatInt(cat.ID, 10), ""), http.StatusNotFound, CodeNotFound)
	del := fmt.Sprintf("/api/v1/attachments/%d", one.ID)
	wantStatus(t, e.as("bob", http.MethodDelete, del, ""), http.StatusNotFound, CodeNotFound)
	e.grant(t, "bob", cat.ID, false)
	if p := list("bob", ""); !slices.Equal(names(p), []string{"two.txt", "one.txt"}) || p.Items[0].CanDelete {
		t.Fatalf("bob read grant: %+v", p)
	}
	wantStatus(t, e.as("bob", http.MethodDelete, del, ""), http.StatusForbidden, CodeForbidden)

	// Delete removes the row and the file; a second delete is 404.
	if !e.exists("pics/" + one.Path) {
		t.Fatal("file missing before delete")
	}
	wantStatus(t, e.as("alice", http.MethodDelete, del, ""), http.StatusNoContent, "")
	if e.exists("pics/" + one.Path) {
		t.Fatal("file still there after delete")
	}
	wantStatus(t, e.as("alice", http.MethodGet, one.URL, ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("alice", http.MethodDelete, del, ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("alice", http.MethodDelete, "/api/v1/attachments/0", ""), http.StatusNotFound, CodeNotFound)
	if got := actions(e.logs(t, "alice", "category=attachment")); !slices.Equal(got, []string{"attachment/delete", "attachment/upload", "attachment/upload", "attachment/upload"}) {
		t.Fatalf("log: %v", got)
	}
}

func TestAboutAPI(t *testing.T) {
	e := newNotesEnv(t)
	rec := e.as("bob", http.MethodGet, "/api/v1/about", "")
	wantStatus(t, rec, http.StatusOK, "")
	got := decodeBody[AboutResponse](t, rec)
	if got.Version != "dev" || got.BuildDate != "unknown" || got.GoVersion == "" || got.OS == "" || got.Arch == "" {
		t.Fatalf("about: %+v", got)
	}
	// Needs a session like every other API route.
	wantStatus(t, e.do(http.MethodGet, "/api/v1/about", ""), http.StatusUnauthorized, "")
}
