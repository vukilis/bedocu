package httpapi

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"testing"
)

func tagCounts(t *testing.T, e *notesEnv, user, query string) map[string]int64 {
	t.Helper()
	rec := e.as(user, http.MethodGet, "/api/v1/tags"+query, "")
	wantStatus(t, rec, http.StatusOK, "")
	out := map[string]int64{}
	for _, it := range decodeBody[TagList](t, rec).Items {
		out[it.Tag] = it.Count
	}
	return out
}

func tagDocTitles(t *testing.T, e *notesEnv, user, tag string) []string {
	t.Helper()
	rec := e.as(user, http.MethodGet, "/api/v1/tags/documents?tag="+url.QueryEscape(tag), "")
	wantStatus(t, rec, http.StatusOK, "")
	var titles []string
	for _, it := range decodeBody[TagDocumentsPage](t, rec).Items {
		titles = append(titles, it.Title)
	}
	return titles
}

func (e *notesEnv) content(t *testing.T, user string, id int64) string {
	t.Helper()
	rec := e.as(user, http.MethodGet, fmt.Sprintf("/api/v1/documents/%d", id), "")
	wantStatus(t, rec, http.StatusOK, "")
	return decodeBody[DocumentResponse](t, rec).Content
}

func TestTagsListAndDocuments(t *testing.T) {
	e := newNotesEnv(t)
	p := e.createProject(t, "alice", "Ops")
	e.createDocument(t, "alice", p.ID, "Arch", "Install #Linux and #linux/arch\n\n`#code`")
	e.createDocument(t, "alice", p.ID, "Debian", "#linux server")
	hidden := e.createProject(t, "alice", "Hidden")
	e.createDocument(t, "alice", hidden.ID, "Secret", "#linux #secret")

	got := tagCounts(t, e, "alice", "")
	want := map[string]int64{"linux": 3, "linux/arch": 1, "secret": 1}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("alice tags = %v, want %v", got, want)
	}
	if got := tagCounts(t, e, "alice", fmt.Sprintf("?project_id=%d&q=li", p.ID)); fmt.Sprint(got) != fmt.Sprint(map[string]int64{"linux": 2, "linux/arch": 1}) {
		t.Fatalf("filtered tags = %v", got)
	}

	// Tags are content: bob sees none until he can read, view-only counts nothing.
	if got := tagCounts(t, e, "bob", ""); len(got) != 0 {
		t.Fatalf("bob tags = %v", got)
	}
	e.grantView(t, "bob", p.ID)
	if got := tagCounts(t, e, "bob", ""); len(got) != 0 {
		t.Fatalf("view-only tags = %v", got)
	}
	e.grant(t, "bob", p.ID, false)
	if got := tagCounts(t, e, "bob", ""); fmt.Sprint(got) != fmt.Sprint(map[string]int64{"linux": 2, "linux/arch": 1}) {
		t.Fatalf("reader tags = %v", got)
	}

	// Notes with exactly that tag, sorted by title; "#Linux/" means "linux".
	if got := tagDocTitles(t, e, "bob", "#Linux/"); !slices.Equal(got, []string{"Arch", "Debian"}) {
		t.Fatalf("linux notes = %v", got)
	}
	if got := tagDocTitles(t, e, "bob", "linux/arch"); !slices.Equal(got, []string{"Arch"}) {
		t.Fatalf("linux/arch notes = %v", got)
	}
	if got := tagDocTitles(t, e, "bob", "secret"); len(got) != 0 {
		t.Fatalf("hidden tag notes = %v", got)
	}

	// Search filtered by tag.
	rec := e.as("alice", http.MethodGet, "/api/v1/search?q=install&tag=linux/arch", "")
	wantStatus(t, rec, http.StatusOK, "")
	if items := decodeBody[SearchPage](t, rec).Items; len(items) != 1 || items[0].Title != "Arch" {
		t.Fatalf("search by tag = %+v", items)
	}
	rec = e.as("alice", http.MethodGet, "/api/v1/search?q=server&tag=linux/arch", "")
	wantStatus(t, rec, http.StatusOK, "")
	if items := decodeBody[SearchPage](t, rec).Items; len(items) != 0 {
		t.Fatalf("search other tag = %+v", items)
	}

	// Bad input.
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/tags/documents", ""), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/tags/documents?tag=a%20b", ""), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("bob", http.MethodGet, fmt.Sprintf("/api/v1/tags?project_id=%d", hidden.ID), ""), http.StatusNotFound, "")
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/tags?type=recipe", ""), http.StatusBadRequest, CodeInvalidType)

	// Archived notes drop out.
	rec = e.as("alice", http.MethodGet, "/api/v1/tags/documents?tag=linux", "")
	var debianID int64
	for _, it := range decodeBody[TagDocumentsPage](t, rec).Items {
		if it.Title == "Debian" {
			debianID = it.ID
		}
	}
	wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("/api/v1/documents/%d", debianID), ""), http.StatusNoContent, "")
	if got := tagCounts(t, e, "alice", ""); got["linux"] != 2 {
		t.Fatalf("after archive linux = %d", got["linux"])
	}
}

func TestTagRenameAndRemove(t *testing.T) {
	e := newNotesEnv(t)
	p := e.createProject(t, "alice", "Ops")
	a := e.createDocument(t, "alice", p.ID, "A", "#go and #golang and #go/x\n\n```\n#go\n```")
	b := e.createDocument(t, "alice", p.ID, "B", "only #go here")
	other := e.createProject(t, "bob", "Bobs")
	c := e.createDocument(t, "bob", other.ID, "C", "bob writes #go")
	e.grant(t, "alice", other.ID, false) // alice can read C, not write it

	// Validation.
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/tags/rename", `{"from":"go","to":"go"}`), http.StatusBadRequest, "invalid_tag")
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/tags/rename", `{"from":"go","to":"123"}`), http.StatusBadRequest, "invalid_tag")
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/tags/rename", `{"from":"go","to":"a b"}`), http.StatusBadRequest, "invalid_tag")
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/tags/rename", `{"from":"","to":"rust"}`), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/tags/remove", `{"tag":""}`), http.StatusBadRequest, CodeBadRequest)

	// Bob holds the edit lock on B: B is skipped as locked, C as read-only.
	e.grant(t, "bob", p.ID, true)
	wantStatus(t, e.as("bob", http.MethodPut, fmt.Sprintf("/api/v1/documents/%d/lock", b.ID), `{"token":"bob-tab-0123456789"}`), http.StatusOK, "")

	// Rename onto a tag in use merges them.
	rec := e.as("alice", http.MethodPost, "/api/v1/tags/rename", `{"from":"#Go","to":"golang"}`)
	wantStatus(t, rec, http.StatusOK, "")
	res := decodeBody[TagRewriteResult](t, rec)
	reasons := map[int64]string{}
	for _, s := range res.Skipped {
		reasons[s.ID] = s.Reason
	}
	if res.Changed != 1 || res.Remaining || reasons[b.ID] != "locked" || reasons[c.ID] != "read_only" || len(reasons) != 2 {
		t.Fatalf("rename = %+v", res)
	}
	if got := e.content(t, "alice", a.ID); got != "#golang and #golang and #go/x\n\n```\n#go\n```" {
		t.Fatalf("A content = %q", got)
	}
	if got := tagCounts(t, e, "alice", fmt.Sprintf("?project_id=%d", p.ID)); fmt.Sprint(got) != fmt.Sprint(map[string]int64{"go": 1, "go/x": 1, "golang": 1}) {
		t.Fatalf("tags after rename = %v", got)
	}
	// A rename is an edit: a new version.
	rec = e.as("alice", http.MethodGet, fmt.Sprintf("/api/v1/documents/%d", a.ID), "")
	if v := decodeBody[DocumentResponse](t, rec).Version; v != 2 {
		t.Fatalf("A version = %d", v)
	}

	// Lock released: remove drops the '#' and keeps the word.
	wantStatus(t, e.as("bob", http.MethodDelete, fmt.Sprintf("/api/v1/documents/%d/lock", b.ID), "", withHeader(LockTokenHeader, "bob-tab-0123456789")), http.StatusNoContent, "")
	rec = e.as("alice", http.MethodPost, "/api/v1/tags/remove", `{"tag":"go"}`)
	wantStatus(t, rec, http.StatusOK, "")
	res = decodeBody[TagRewriteResult](t, rec)
	if res.Changed != 1 || len(res.Skipped) != 1 || res.Skipped[0].ID != c.ID {
		t.Fatalf("remove = %+v", res)
	}
	if got := e.content(t, "alice", b.ID); got != "only go here" {
		t.Fatalf("B content = %q", got)
	}
	if got := e.content(t, "bob", c.ID); got != "bob writes #go" {
		t.Fatalf("C content = %q", got)
	}

	// Nothing carries the tag any more for alice to change: no-op answer.
	rec = e.as("admin", http.MethodPost, "/api/v1/tags/remove", `{"tag":"nothing"}`)
	wantStatus(t, rec, http.StatusOK, "")
	if res := decodeBody[TagRewriteResult](t, rec); res.Changed != 0 || len(res.Skipped) != 0 {
		t.Fatalf("no-op = %+v", res)
	}

	if n := e.auditCount(t, "document", "tag_rename"); n != 1 {
		t.Fatalf("tag_rename audit = %d", n)
	}
	if n := e.auditCount(t, "document", "tag_remove"); n != 2 {
		t.Fatalf("tag_remove audit = %d", n)
	}
}
