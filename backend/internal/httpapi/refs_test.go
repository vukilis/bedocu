package httpapi

import (
	"fmt"
	"log/slog"
	"net/http"
	"testing"

	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/locks"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/notify"
	"github.com/vukilis/bedocu/internal/prefs"
	"github.com/vukilis/bedocu/internal/rbac"
)

// newRefsEnv is newNotesEnv plus notifications.
func newRefsEnv(t *testing.T) *notesEnv {
	t.Helper()
	e := newNotesEnv(t)
	logger := slog.New(slog.DiscardHandler)
	store, err := notes.OpenStore(e.root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	e.h = NewRouter(Deps{
		Logger: logger, DB: e.db, Auth: e.svc, RBAC: rbac.New(e.db), Locks: locks.New(),
		Notes:  notes.NewService(e.db, store, notes.Options{MaxVersionsPerDoc: 10, Logger: logger}),
		Notify: notify.NewService(e.db, logger),
		Prefs:  prefs.NewService(e.db, config.Default().Defaults),
	})
	return e
}

func TestBacklinksAndMembersAPI(t *testing.T) {
	e := newRefsEnv(t)
	docs := e.createProject(t, "alice", "Docs")
	priv := e.createProject(t, "alice", "Private")
	target := e.createDocument(t, "alice", docs.ID, "Guide", "# Guide")
	e.createDocument(t, "alice", docs.ID, "Intro", "Read the [guide](guide.md).")
	e.createDocument(t, "alice", priv.ID, "Secret", "[guide](../docs/guide.md)")

	backlinks := func(user string) []Backlink {
		t.Helper()
		rec := e.as(user, http.MethodGet, fmt.Sprintf("/api/v1/documents/%d/backlinks", target.ID), "")
		wantStatus(t, rec, http.StatusOK, "")
		return decodeBody[BacklinksResponse](t, rec).Items
	}
	if got := backlinks("alice"); len(got) != 2 || got[0].Title != "Intro" || got[1].Title != "Secret" {
		t.Fatalf("alice backlinks = %+v", got)
	}
	// Bob reads Docs only: the note in Private stays hidden.
	path := fmt.Sprintf("/api/v1/documents/%d/backlinks", target.ID)
	wantStatus(t, e.as("bob", http.MethodGet, path, ""), http.StatusNotFound, CodeNotFound)
	e.grant(t, "bob", docs.ID, false)
	if got := backlinks("bob"); len(got) != 1 || got[0].Title != "Intro" {
		t.Fatalf("bob backlinks = %+v", got)
	}

	// Members: who can read the project.
	members := func(user string, catID int64) []ProjectMember {
		t.Helper()
		rec := e.as(user, http.MethodGet, fmt.Sprintf("/api/v1/projects/%d/members", catID), "")
		wantStatus(t, rec, http.StatusOK, "")
		return decodeBody[ProjectMembersResponse](t, rec).Items
	}
	names := func(ms []ProjectMember) string {
		s := ""
		for _, m := range ms {
			s += m.Username + " "
		}
		return s
	}
	if got := names(members("bob", docs.ID)); got != "admin alice bob " {
		t.Errorf("docs members = %q", got)
	}
	if got := names(members("alice", priv.ID)); got != "admin alice " {
		t.Errorf("private members = %q", got)
	}
	wantStatus(t, e.as("bob", http.MethodGet, fmt.Sprintf("/api/v1/projects/%d/members", priv.ID), ""), http.StatusNotFound, CodeNotFound)
}

func TestNotificationsAPI(t *testing.T) {
	e := newRefsEnv(t)
	cat := e.createProject(t, "alice", "Docs")
	e.grant(t, "bob", cat.ID, false)
	doc := e.createDocument(t, "alice", cat.ID, "Guide", "Hey @bob, see this.")
	e.createDocument(t, "alice", cat.ID, "Other", "@Bob again")

	page := func() NotificationPage {
		t.Helper()
		rec := e.as("bob", http.MethodGet, "/api/v1/me/notifications", "")
		wantStatus(t, rec, http.StatusOK, "")
		return decodeBody[NotificationPage](t, rec)
	}
	counts := func() UnreadResponse {
		t.Helper()
		rec := e.as("bob", http.MethodGet, "/api/v1/me/notifications/unread", "")
		wantStatus(t, rec, http.StatusOK, "")
		return decodeBody[UnreadResponse](t, rec)
	}
	unread := func() int64 { t.Helper(); return counts().Unread }
	p := page()
	if p.Unseen != 2 || len(p.Items) != 2 || p.Items[0].Document.Title != "Other" ||
		p.Items[0].Kind != "mention" || p.Items[0].Actor == nil || p.Items[0].Actor.Username != "alice" {
		t.Fatalf("page = %+v", p)
	}
	// Paging.
	rec := e.as("bob", http.MethodGet, "/api/v1/me/notifications?limit=1", "")
	wantStatus(t, rec, http.StatusOK, "")
	if p1 := decodeBody[NotificationPage](t, rec); len(p1.Items) != 1 || p1.NextCursor == nil {
		t.Fatalf("page 1 = %+v", p1)
	}
	wantStatus(t, e.as("bob", http.MethodGet, "/api/v1/me/notifications?cursor=x", ""), http.StatusBadRequest, CodeBadRequest)

	// Opening the panel marks everything seen: the badge clears, unread stays.
	wantStatus(t, e.as("bob", http.MethodPost, "/api/v1/me/notifications/seen", ""), http.StatusNoContent, "")
	if c := counts(); c.Unread != 2 || c.Unseen != 0 {
		t.Fatalf("after seen = %+v", c)
	}
	// A new mention is unseen again.
	third := e.createDocument(t, "alice", cat.ID, "Third", "@bob")
	if c := counts(); c.Unread != 3 || c.Unseen != 1 {
		t.Fatalf("after new mention = %+v", c)
	}
	// Opening the note marks it read but keeps the bell's "new" badge.
	wantStatus(t, e.as("bob", http.MethodPost, "/api/v1/me/notifications/read", fmt.Sprintf(`{"document_id":%d}`, third.ID)), http.StatusNoContent, "")
	if c := counts(); c.Unread != 2 || c.Unseen != 1 {
		t.Fatalf("after reading the note = %+v", c)
	}
	// Dismissing deletes it; someone else's is 404.
	var thirdID int64
	for _, n := range page().Items {
		if n.Document.ID == third.ID {
			thirdID = n.ID
		}
	}
	del := fmt.Sprintf("/api/v1/me/notifications/%d", thirdID)
	wantStatus(t, e.as("alice", http.MethodDelete, del, ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("bob", http.MethodDelete, del, ""), http.StatusNoContent, "")
	wantStatus(t, e.as("bob", http.MethodDelete, del, ""), http.StatusNotFound, CodeNotFound)
	if c := counts(); c.Unread != 2 || c.Unseen != 0 {
		t.Fatalf("after delete = %+v", c)
	}

	// Opening a note marks its notifications read.
	wantStatus(t, e.as("bob", http.MethodPost, "/api/v1/me/notifications/read", fmt.Sprintf(`{"documentId":%d}`, doc.ID)), http.StatusNoContent, "")
	if n := unread(); n != 1 {
		t.Fatalf("unread = %d, want 1", n)
	}
	// Losing read access hides them.
	if _, err := e.db.Writer().ExecContext(t.Context(), `DELETE FROM user_roles WHERE user_id = ? AND role_id > 2`, e.ids["bob"]); err != nil {
		t.Fatal(err)
	}
	if n := unread(); n != 0 {
		t.Fatalf("unread without read access = %d", n)
	}
	if p := page(); len(p.Items) != 0 {
		t.Fatalf("items without read access = %+v", p.Items)
	}
	e.grant(t, "bob", cat.ID, true)
	// Mark all read.
	wantStatus(t, e.as("bob", http.MethodPost, "/api/v1/me/notifications/read", `{}`), http.StatusNoContent, "")
	if n := unread(); n != 0 {
		t.Fatalf("unread after mark all = %d", n)
	}
	// Other users see none of bob's.
	rec = e.as("alice", http.MethodGet, "/api/v1/me/notifications", "")
	wantStatus(t, rec, http.StatusOK, "")
	if p := decodeBody[NotificationPage](t, rec); len(p.Items) != 0 {
		t.Fatalf("alice sees %+v", p.Items)
	}
}

func TestSilentNotificationsAPI(t *testing.T) {
	e := newRefsEnv(t)
	cat := e.createProject(t, "alice", "Docs")
	e.grant(t, "bob", cat.ID, false)
	counts := func() UnreadResponse {
		t.Helper()
		rec := e.as("bob", http.MethodGet, "/api/v1/me/notifications/unread", "")
		wantStatus(t, rec, http.StatusOK, "")
		return decodeBody[UnreadResponse](t, rec)
	}
	setSilent := func(on bool) {
		t.Helper()
		rec := e.as("bob", http.MethodPatch, "/api/v1/me/preferences", fmt.Sprintf(`{"silent_notifications":%t}`, on))
		wantStatus(t, rec, http.StatusOK, "")
	}

	// Silent: the notification arrives (listed, unread) but nothing is unseen.
	setSilent(true)
	e.createDocument(t, "alice", cat.ID, "Guide", "Hey @bob")
	if c := counts(); c.Unread != 1 || c.Unseen != 0 {
		t.Fatalf("silent counts = %+v", c)
	}
	rec := e.as("bob", http.MethodGet, "/api/v1/me/notifications", "")
	wantStatus(t, rec, http.StatusOK, "")
	if p := decodeBody[NotificationPage](t, rec); len(p.Items) != 1 || p.Unseen != 0 || p.Unread != 1 {
		t.Fatalf("silent page = %+v", p)
	}
	// Turning it off does not light the bell for what arrived while silent...
	setSilent(false)
	if c := counts(); c.Unread != 1 || c.Unseen != 0 {
		t.Fatalf("after silent off = %+v", c)
	}
	// ...but new ones do.
	e.createDocument(t, "alice", cat.ID, "Other", "@bob again")
	if c := counts(); c.Unread != 2 || c.Unseen != 1 {
		t.Fatalf("after new mention = %+v", c)
	}
}

func TestSubscriptionAPI(t *testing.T) {
	e := newRefsEnv(t)
	cat := e.createProject(t, "alice", "Docs")
	doc := e.createDocument(t, "alice", cat.ID, "Guide", "v1")
	sub := fmt.Sprintf("/api/v1/documents/%d/subscription", doc.ID)
	state := func(user string) bool {
		t.Helper()
		rec := e.as(user, http.MethodGet, sub, "")
		wantStatus(t, rec, http.StatusOK, "")
		return decodeBody[SubscriptionResponse](t, rec).Subscribed
	}

	// Hidden from bob: 404 until he can view, 403 while view-only.
	wantStatus(t, e.as("bob", http.MethodPut, sub, ""), http.StatusNotFound, CodeNotFound)
	e.bind(t, "bob", cat.ID, false, false)
	wantStatus(t, e.as("bob", http.MethodPut, sub, ""), http.StatusForbidden, "")
	e.grant(t, "bob", cat.ID, false)

	if state("bob") {
		t.Fatal("subscribed before subscribing")
	}
	wantStatus(t, e.as("bob", http.MethodPut, sub, ""), http.StatusOK, "")
	wantStatus(t, e.as("bob", http.MethodPut, sub, ""), http.StatusOK, "") // idempotent
	if !state("bob") {
		t.Fatal("not subscribed after PUT")
	}

	// alice changes the note: bob is notified with kind "change".
	wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("/api/v1/documents/%d", doc.ID),
		`{"title":"Guide","content":"v2"}`, withHeader("If-Match", fmt.Sprint(doc.Version))), http.StatusOK, "")
	rec := e.as("bob", http.MethodGet, "/api/v1/me/notifications", "")
	wantStatus(t, rec, http.StatusOK, "")
	p := decodeBody[NotificationPage](t, rec)
	if len(p.Items) != 1 || p.Items[0].Kind != "change" || p.Items[0].Actor == nil ||
		p.Items[0].Actor.Username != "alice" || p.Items[0].Document.ID != doc.ID || p.Unseen != 1 {
		t.Fatalf("page = %+v", p)
	}

	wantStatus(t, e.as("bob", http.MethodDelete, sub, ""), http.StatusOK, "")
	if state("bob") {
		t.Fatal("still subscribed after DELETE")
	}
}
