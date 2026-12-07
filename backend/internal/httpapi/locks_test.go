package httpapi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

const (
	aliceTab1 = "alice-tab-1-0123456789"
	aliceTab2 = "alice-tab-2-0123456789"
	bobTab    = "bob-tab-1-0123456789ab"
)

// Edit locks: one editor holds a note; others (also a second tab of the same
// user) are refused with 423 until it is released, lapses or is taken over.
func TestDocumentLocks(t *testing.T) {
	e := newNotesEnv(t)
	cat := e.createCategory(t, "alice", "Team")
	e.grant(t, "bob", cat.ID, true)
	e.grantView(t, "admin", cat.ID) // admins see everything anyway
	doc := e.createDocument(t, "alice", cat.ID, "Plan", "v1")
	lockPath := fmt.Sprintf("/api/v1/documents/%d/lock", doc.ID)
	docPath := fmt.Sprintf("/api/v1/documents/%d", doc.ID)
	acquire := func(user, token string, force bool) *httptest.ResponseRecorder {
		return e.as(user, http.MethodPut, lockPath, fmt.Sprintf(`{"token":%q,"force":%v}`, token, force))
	}
	save := func(user, token string, version int64, content string) *httptest.ResponseRecorder {
		opts := []reqOpt{withHeader("If-Match", fmt.Sprint(version))}
		if token != "" {
			opts = append(opts, withHeader(LockTokenHeader, token))
		}
		return e.as(user, http.MethodPut, docPath, fmt.Sprintf(`{"title":"Plan","content":%q}`, content), opts...)
	}

	// Nobody editing.
	rec := e.as("bob", http.MethodGet, lockPath, "")
	wantStatus(t, rec, http.StatusOK, "")
	if got := decodeBody[LockResponse](t, rec); got.Lock != nil {
		t.Fatalf("lock = %+v, want null", got.Lock)
	}

	wantStatus(t, acquire("alice", "short", false), http.StatusBadRequest, CodeBadRequest)
	rec = acquire("alice", aliceTab1, false)
	wantStatus(t, rec, http.StatusOK, "")
	if got := decodeBody[LockResponse](t, rec); got.Lock == nil || got.Lock.User.Username != "alice" {
		t.Fatalf("acquire = %+v", got.Lock)
	}
	wantStatus(t, acquire("alice", aliceTab1, false), http.StatusOK, "") // heartbeat

	// Bob and Alice's second tab are refused, with the holder in the body.
	for _, c := range []struct{ user, token string }{{"bob", bobTab}, {"alice", aliceTab2}} {
		rec = acquire(c.user, c.token, false)
		wantStatus(t, rec, http.StatusLocked, CodeDocumentLocked)
		if got := decodeBody[LockedBody](t, rec); got.Lock.User.Username != "alice" {
			t.Fatalf("holder = %+v", got.Lock)
		}
		wantStatus(t, save(c.user, c.token, doc.Version, "x"), http.StatusLocked, CodeDocumentLocked)
	}
	rec = e.as("bob", http.MethodGet, lockPath, "")
	if got := decodeBody[LockResponse](t, rec); got.Lock == nil || got.Lock.User.Username != "alice" {
		t.Fatalf("get = %+v", got.Lock)
	}

	// The category's document list (sidebar) shows who is editing.
	rec = e.as("bob", http.MethodGet, fmt.Sprintf("/api/v1/categories/%d/documents", cat.ID), "")
	if page := decodeBody[DocumentPage](t, rec); len(page.Items) != 1 || page.Items[0].Editing == nil || page.Items[0].Editing.Username != "alice" {
		t.Fatalf("list = %+v", page.Items)
	}

	// Requests from no editor (sidebar move, archive) by another user are
	// refused too (the same user passes: see locks.TestCheck).
	moveBody := fmt.Sprintf(`{"category_id":%d,"folder":"x"}`, cat.ID)
	wantStatus(t, e.as("bob", http.MethodPost, docPath+"/move", moveBody, withHeader("If-Match", fmt.Sprint(doc.Version))),
		http.StatusLocked, CodeDocumentLocked)
	wantStatus(t, e.as("bob", http.MethodDelete, docPath, ""), http.StatusLocked, CodeDocumentLocked)

	// The holder saves.
	rec = save("alice", aliceTab1, doc.Version, "v2")
	wantStatus(t, rec, http.StatusOK, "")
	v2 := decodeBody[DocumentResponse](t, rec).Version

	// Bob can't release Alice's lock; he takes it over instead.
	wantStatus(t, e.as("bob", http.MethodDelete, lockPath, "", withHeader(LockTokenHeader, aliceTab1)), http.StatusNoContent, "")
	wantStatus(t, acquire("bob", bobTab, false), http.StatusLocked, CodeDocumentLocked)
	rec = acquire("bob", bobTab, true)
	wantStatus(t, rec, http.StatusOK, "")
	if got := decodeBody[LockResponse](t, rec); got.Lock.User.Username != "bob" {
		t.Fatalf("takeover = %+v", got.Lock)
	}
	// Alice's editor lost it: its save and heartbeat are refused.
	wantStatus(t, save("alice", aliceTab1, v2, "v3"), http.StatusLocked, CodeDocumentLocked)
	wantStatus(t, acquire("alice", aliceTab1, false), http.StatusLocked, CodeDocumentLocked)

	// Bob closes the editor; anyone may edit again.
	wantStatus(t, e.as("bob", http.MethodDelete, lockPath, "", withHeader(LockTokenHeader, bobTab)), http.StatusNoContent, "")
	wantStatus(t, save("alice", aliceTab2, v2, "v3"), http.StatusOK, "")

	// Archiving drops the lock.
	wantStatus(t, acquire("alice", aliceTab1, false), http.StatusOK, "")
	wantStatus(t, e.as("alice", http.MethodDelete, docPath, ""), http.StatusNoContent, "")
	wantStatus(t, e.as("alice", http.MethodGet, lockPath, ""), http.StatusNotFound, CodeNotFound)
}

// Taking or seeing a lock needs the same access as editing or seeing the note.
func TestDocumentLockAccess(t *testing.T) {
	e := newNotesEnv(t)
	cat := e.createCategory(t, "alice", "Private")
	doc := e.createDocument(t, "alice", cat.ID, "Plan", "")
	lockPath := fmt.Sprintf("/api/v1/documents/%d/lock", doc.ID)
	body := fmt.Sprintf(`{"token":%q}`, bobTab)

	wantStatus(t, e.as("bob", http.MethodGet, lockPath, ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("bob", http.MethodPut, lockPath, body), http.StatusNotFound, CodeNotFound)

	e.grant(t, "bob", cat.ID, false) // read only
	wantStatus(t, e.as("bob", http.MethodGet, lockPath, ""), http.StatusOK, "")
	wantStatus(t, e.as("bob", http.MethodPut, lockPath, body), http.StatusForbidden, CodeForbidden)
}
