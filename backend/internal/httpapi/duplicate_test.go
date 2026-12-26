package httpapi

import (
	"fmt"
	"net/http"
	"testing"
)

func TestDuplicateDocumentAPI(t *testing.T) {
	e := newNotesEnv(t)
	cat := e.createProject(t, "alice", "Docs")
	rec := e.as("alice", http.MethodPost, "/api/v1/documents",
		fmt.Sprintf(`{%s,"title":"Guide","content":"hello @bob","type":"install"}`, e.locationJSON(t, cat.ID, "api/v2")))
	wantStatus(t, rec, http.StatusCreated, "")
	src := decodeBody[DocumentResponse](t, rec)
	url := fmt.Sprintf("/api/v1/documents/%d/duplicate", src.ID)

	// Hidden → 404, view-only and read-only → 403.
	wantStatus(t, e.as("bob", http.MethodPost, url, ""), http.StatusNotFound, CodeNotFound)
	e.grantView(t, "bob", cat.ID)
	wantStatus(t, e.as("bob", http.MethodPost, url, ""), http.StatusForbidden, CodeForbidden)
	e.grant(t, "bob", cat.ID, false)
	wantStatus(t, e.as("bob", http.MethodPost, url, ""), http.StatusForbidden, CodeForbidden)
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/documents/999/duplicate", ""), http.StatusNotFound, CodeNotFound)

	dup := func(user string) DocumentResponse {
		t.Helper()
		rec := e.as(user, http.MethodPost, url, "")
		wantStatus(t, rec, http.StatusCreated, "")
		return decodeBody[DocumentResponse](t, rec)
	}
	first := dup("alice")
	if first.ID == src.ID || first.Title != "Guide (copy)" || first.Content != "hello @bob" || first.Type != "install" ||
		first.Dir != src.Dir || first.CollectionID == nil || *first.CollectionID != *src.CollectionID || first.Version != 1 ||
		first.Slug == src.Slug {
		t.Fatalf("duplicate = %+v", first)
	}
	if !e.exists("docs/api/v2/" + first.Slug + ".md") {
		t.Fatal("duplicate file missing")
	}

	// A writer may duplicate; taken titles get "(copy N)".
	e.grant(t, "bob", cat.ID, true)
	if second := dup("bob"); second.Title != "Guide (copy 2)" || second.CreatedBy == nil || second.CreatedBy.Username != "bob" {
		t.Fatalf("second duplicate = %+v", second)
	}
	if third := dup("alice"); third.Title != "Guide (copy 3)" {
		t.Fatalf("third duplicate = %q", third.Title)
	}
	// Duplicates notify no mentioned user.
	var notified int
	if err := e.db.Reader().QueryRowContext(t.Context(), "SELECT COUNT(*) FROM notifications").Scan(&notified); err != nil || notified != 0 {
		t.Fatalf("notifications = %d (%v), want none", notified, err)
	}
	// A note with the same title elsewhere doesn't count.
	e.createDocument(t, "alice", cat.ID, "Other (copy)", "x")
	other := e.createDocument(t, "alice", cat.ID, "Other", "x")
	rec = e.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/documents/%d/duplicate", other.ID), "")
	wantStatus(t, rec, http.StatusCreated, "")
	if got := decodeBody[DocumentResponse](t, rec).Title; got != "Other (copy 2)" {
		t.Fatalf("root duplicate = %q", got)
	}
}
