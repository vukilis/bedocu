package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A rename that rewrites links in other notes leaves a marker in their
// version history (audit document/links_rewrite), without a new version.
func TestVersionHistoryLinkMarkers(t *testing.T) {
	e := newNotesEnv(t)
	ctx := context.Background()
	docs := e.createProject(t, "alice", "Docs")
	target := e.createDocument(t, "alice", docs.ID, "Guide", "# Guide")
	src := e.createDocument(t, "alice", docs.ID, "Intro", "Read the [guide](guide.md) and `[code](guide.md)`.")

	rec := e.as("alice", http.MethodPut, fmt.Sprintf("/api/v1/documents/%d", target.ID),
		`{"title":"Manual","content":"# Guide"}`, withHeader("If-Match", fmt.Sprint(target.Version)))
	wantStatus(t, rec, http.StatusOK, "")
	if err := e.audit.Flush(ctx); err != nil {
		t.Fatal(err)
	}

	// The link was rewritten, the inline code span was not.
	if got := e.content(t, "alice", src.ID); got != "Read the [manual](manual.md) and `[code](guide.md)`." &&
		got != "Read the [guide](manual.md) and `[code](guide.md)`." {
		t.Fatalf("content = %q", got)
	}
	versions := func(user, query string) VersionPage {
		t.Helper()
		rec := e.as(user, http.MethodGet, fmt.Sprintf("/api/v1/documents/%d/versions%s", src.ID, query), "")
		wantStatus(t, rec, http.StatusOK, "")
		return decodeBody[VersionPage](t, rec)
	}
	p := versions("alice", "")
	if len(p.Items) != 1 {
		t.Fatalf("versions = %+v (a link rewrite makes no version)", p.Items)
	}
	if p.Items[0].Type == nil || *p.Items[0].Type != "documentation" {
		t.Errorf("version type = %v", p.Items[0].Type)
	}
	if len(p.Markers) != 1 {
		t.Fatalf("markers = %+v", p.Markers)
	}
	m := p.Markers[0]
	if m.Reason != "rename" || m.TargetType != "document" || m.Name != "Manual" ||
		m.From != "docs/guide.md" || m.To != "docs/manual.md" || m.User == nil || m.User.Username != "alice" {
		t.Errorf("marker = %+v", m)
	}

	// Read access is required, as for the versions themselves.
	wantStatus(t, e.as("bob", http.MethodGet, fmt.Sprintf("/api/v1/documents/%d/versions", src.ID), ""), http.StatusNotFound, CodeNotFound)
	e.grant(t, "bob", docs.ID, false)
	if p := versions("bob", ""); len(p.Markers) != 1 {
		t.Errorf("bob markers = %+v", p.Markers)
	}
}

// A file edited outside bedocu is marked until the next save from the app,
// whose version carries the mark.
func TestExternalEditMark(t *testing.T) {
	e := newNotesEnv(t)
	docs := e.createProject(t, "alice", "Docs")
	doc := e.createDocument(t, "alice", docs.ID, "Guide", "one")

	p := filepath.Join(e.root, "docs", "guide.md")
	if err := os.WriteFile(p, []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Minute)
	if err := os.Chtimes(p, future, future); err != nil {
		t.Fatal(err)
	}
	if _, err := e.ns.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	url := fmt.Sprintf("/api/v1/documents/%d", doc.ID)
	rec := e.as("alice", http.MethodGet, url, "")
	wantStatus(t, rec, http.StatusOK, "")
	got := decodeBody[DocumentResponse](t, rec)
	if got.ExternalEditAt == nil || *got.ExternalEditAt != future.UnixMilli() || got.Content != "two" {
		t.Fatalf("after outside edit = %+v", got)
	}

	rec = e.as("alice", http.MethodPut, url, `{"title":"Guide","content":"three","autosave":true}`,
		withHeader("If-Match", fmt.Sprint(got.Version)))
	wantStatus(t, rec, http.StatusOK, "")
	if saved := decodeBody[DocumentResponse](t, rec); saved.ExternalEditAt != nil {
		t.Fatalf("after save external_edit_at = %v", *saved.ExternalEditAt)
	}
	rec = e.as("alice", http.MethodGet, url+"/versions", "")
	wantStatus(t, rec, http.StatusOK, "")
	vs := decodeBody[VersionPage](t, rec).Items
	// The autosave right after creation still makes a version: it is the
	// first save after the outside edit.
	if len(vs) != 2 || vs[0].ExternalEditAt == nil || *vs[0].ExternalEditAt != future.UnixMilli() || vs[1].ExternalEditAt != nil {
		t.Fatalf("versions = %+v", vs)
	}
}
