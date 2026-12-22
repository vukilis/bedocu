package httpapi

import (
	"fmt"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/events/eventstest"
	"github.com/vukilis/bedocu/internal/locks"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/notify"
	"github.com/vukilis/bedocu/internal/prefs"
	"github.com/vukilis/bedocu/internal/rbac"
	"github.com/vukilis/bedocu/internal/users"
)

// eventsEnv is newNotesEnv rebuilt with an event bus wired like serve.go:
// the notes service and the handlers publish on the same bus.
type eventsEnv struct {
	*notesEnv
	bus *events.Bus
	rec *eventstest.Recorder
	// busNotes is the notes service that publishes on bus.
	busNotes *notes.Service
}

func newEventsEnv(t *testing.T) *eventsEnv {
	t.Helper()
	e := newNotesEnv(t)
	logger := slog.New(slog.DiscardHandler)
	bus := events.New(events.Options{Logger: logger})
	t.Cleanup(bus.Close)
	store, err := notes.OpenStore(e.root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	ns := notes.NewService(e.db, store, notes.Options{MaxVersionsPerDoc: 10, Logger: logger, Events: bus})
	e.h = NewRouter(Deps{
		Logger: logger, DB: e.db, Auth: e.svc, Notes: ns, RBAC: rbac.New(e.db), Roles: rbac.NewManager(e.db),
		Users: users.NewService(users.Config{DB: e.db, Hasher: e.svc.Hasher(), Notes: ns, PasswordMinLength: 12}),
		Locks: locks.New(), Audit: e.audit,
		Notify: notify.NewService(e.db, logger),
		Prefs:  prefs.NewService(e.db, config.Default().Defaults),
		Events: bus,
	})
	return &eventsEnv{notesEnv: e, bus: bus, rec: eventstest.Record(t, bus), busNotes: ns}
}

// settle waits until every event published so far has been recorded (a
// sentinel goes through the same FIFO channel), returns them and resets.
func (e *eventsEnv) settle(t *testing.T) []events.Event {
	t.Helper()
	e.bus.Publish(events.Event{Type: events.ShareExpired, Meta: map[string]any{"sentinel": true}})
	e.rec.Wait(t, events.ShareExpired, 5*time.Second)
	var out []events.Event
	for _, ev := range e.rec.Events() {
		if ev.Type == events.ShareExpired && ev.Meta["sentinel"] == true {
			break
		}
		out = append(out, ev)
	}
	e.rec.Reset()
	return out
}

// only returns the single event of evs, failing unless it has type typ.
func only(t *testing.T, evs []events.Event, typ events.Type) events.Event {
	t.Helper()
	if len(evs) != 1 || evs[0].Type != typ {
		t.Fatalf("events = %+v, want one %s", evs, typ)
	}
	return evs[0]
}

func none(t *testing.T, evs []events.Event) {
	t.Helper()
	if len(evs) != 0 {
		t.Fatalf("events = %+v, want none", evs)
	}
}

func TestEventsDocumentCreateThroughAPI(t *testing.T) {
	e := newEventsEnv(t)
	p := e.createProject(t, "alice", "Docs")
	e.settle(t)
	doc := e.createDocument(t, "alice", p.ID, "Intro", "hello")
	ev := only(t, e.settle(t), events.DocumentCreated)
	if ev.DocumentID != doc.ID || ev.ProjectID != p.ID || ev.ActorID != e.ids["alice"] {
		t.Fatalf("document.created = %+v", ev)
	}
}

func TestEventsLocks(t *testing.T) {
	e := newEventsEnv(t)
	p := e.createProject(t, "alice", "Docs")
	doc := e.createDocument(t, "alice", p.ID, "Intro", "hello")
	e.grant(t, "bob", p.ID, true)
	e.settle(t)
	lockPath := fmt.Sprintf("/api/v1/documents/%d/lock", doc.ID)
	aliceTok, bobTok := "alice-tab-aaaaaaaaaa", "bob-tab-bbbbbbbbbbbb"

	// New lock: acquired, no takeover.
	wantStatus(t, e.as("alice", http.MethodPut, lockPath, `{"token":"`+aliceTok+`"}`), http.StatusOK, "")
	ev := only(t, e.settle(t), events.LockAcquired)
	if ev.DocumentID != doc.ID || ev.ProjectID != p.ID || ev.ActorID != e.ids["alice"] || ev.Meta["takeover"] != false {
		t.Fatalf("lock.acquired = %+v", ev)
	}
	// Renewal: nothing.
	wantStatus(t, e.as("alice", http.MethodPut, lockPath, `{"token":"`+aliceTok+`"}`), http.StatusOK, "")
	none(t, e.settle(t))
	// Refused (423): nothing.
	wantStatus(t, e.as("bob", http.MethodPut, lockPath, `{"token":"`+bobTok+`"}`), http.StatusLocked, CodeDocumentLocked)
	none(t, e.settle(t))
	// Takeover.
	wantStatus(t, e.as("bob", http.MethodPut, lockPath, `{"token":"`+bobTok+`","force":true}`), http.StatusOK, "")
	ev = only(t, e.settle(t), events.LockAcquired)
	if ev.ActorID != e.ids["bob"] || ev.Meta["takeover"] != true {
		t.Fatalf("takeover = %+v", ev)
	}
	// Release by a token that holds nothing: nothing; by the holder: released.
	wantStatus(t, e.as("alice", http.MethodDelete, lockPath, "", withHeader(LockTokenHeader, aliceTok)), http.StatusNoContent, "")
	none(t, e.settle(t))
	wantStatus(t, e.as("bob", http.MethodDelete, lockPath, "", withHeader(LockTokenHeader, bobTok)), http.StatusNoContent, "")
	ev = only(t, e.settle(t), events.LockReleased)
	if ev.DocumentID != doc.ID || ev.ProjectID != p.ID || ev.ActorID != e.ids["bob"] {
		t.Fatalf("lock.released = %+v", ev)
	}
	// Archiving drops a held lock: document.archived plus lock.released.
	wantStatus(t, e.as("alice", http.MethodPut, lockPath, `{"token":"`+aliceTok+`"}`), http.StatusOK, "")
	e.settle(t)
	wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("/api/v1/documents/%d", doc.ID), "", withHeader(LockTokenHeader, aliceTok)), http.StatusNoContent, "")
	evs := e.settle(t)
	if len(evs) != 2 || evs[0].Type != events.DocumentArchived || evs[1].Type != events.LockReleased {
		t.Fatalf("archive events = %+v", evs)
	}
}

func TestEventsNothingOnFailure(t *testing.T) {
	e := newEventsEnv(t)
	p := e.createProject(t, "alice", "Docs")
	doc := e.createDocument(t, "alice", p.ID, "Intro", "hello")
	e.grantView(t, "bob", p.ID)
	e.settle(t)
	docURL := fmt.Sprintf("/api/v1/documents/%d", doc.ID)

	// Stale save: 409, nothing published.
	wantStatus(t, e.as("alice", http.MethodPut, docURL, `{"title":"Intro","content":"v2"}`, withHeader("If-Match", fmt.Sprint(doc.Version))), http.StatusOK, "")
	e.settle(t)
	rec := e.as("alice", http.MethodPut, docURL, `{"title":"Intro","content":"stale"}`, withHeader("If-Match", fmt.Sprint(doc.Version)))
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale save: %d %s", rec.Code, rec.Body.String())
	}
	none(t, e.settle(t))

	// View-only user: 403 on the lock and on a permission change.
	wantStatus(t, e.as("bob", http.MethodPut, docURL+"/lock", `{"token":"bob-tab-bbbbbbbbbbbb"}`), http.StatusForbidden, "")
	wantStatus(t, e.as("bob", http.MethodPut, fmt.Sprintf("/api/v1/projects/%d/permissions/users/%d", p.ID, e.ids["bob"]), `{"access":"write"}`), http.StatusForbidden, "")
	none(t, e.settle(t))
}

func TestEventsAccessChanged(t *testing.T) {
	e := newEventsEnv(t)
	p := e.createProject(t, "alice", "Docs")
	e.settle(t)
	entry := fmt.Sprintf("/api/v1/projects/%d/permissions/users/%d", p.ID, e.ids["bob"])

	wantStatus(t, e.as("alice", http.MethodPut, entry, `{"access":"read"}`), http.StatusOK, "")
	ev := only(t, e.settle(t), events.AccessChanged)
	if ev.ProjectID != p.ID || ev.CollectionID != 0 || ev.ActorID != e.ids["alice"] ||
		ev.Meta["subject"] != "user" || ev.Meta["subject_id"] != e.ids["bob"] || ev.Meta["access"] != "read" {
		t.Fatalf("set = %+v", ev)
	}
	// Same level again: no change, no event.
	wantStatus(t, e.as("alice", http.MethodPut, entry, `{"access":"read"}`), http.StatusOK, "")
	none(t, e.settle(t))
	wantStatus(t, e.as("alice", http.MethodDelete, entry, ""), http.StatusOK, "")
	ev = only(t, e.settle(t), events.AccessChanged)
	if ev.ProjectID != p.ID || ev.Meta["access"] != "" {
		t.Fatalf("delete = %+v", ev)
	}

	// Group member add (admin): a global access change naming the user.
	rec := e.as("admin", http.MethodPost, "/api/v1/admin/groups", `{"name":"Ops"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	group := decodeBody[GroupResponse](t, rec).ID
	only(t, e.settle(t), events.AccessChanged)
	member := fmt.Sprintf("/api/v1/admin/groups/%d/members/%d", group, e.ids["bob"])
	wantStatus(t, e.as("admin", http.MethodPut, member, ""), http.StatusNoContent, "")
	ev = only(t, e.settle(t), events.AccessChanged)
	if ev.ProjectID != 0 || ev.ActorID != e.ids["admin"] || len(ev.UserIDs) != 1 || ev.UserIDs[0] != e.ids["bob"] ||
		ev.Meta["subject"] != "group" || ev.Meta["subject_id"] != group || ev.Meta["member"] != true {
		t.Fatalf("member add = %+v", ev)
	}
	// Already a member: nothing.
	wantStatus(t, e.as("admin", http.MethodPut, member, ""), http.StatusNoContent, "")
	none(t, e.settle(t))
}

func TestEventsTagRename(t *testing.T) {
	e := newEventsEnv(t)
	p := e.createProject(t, "alice", "Docs")
	e.createDocument(t, "alice", p.ID, "A", "about #go")
	e.createDocument(t, "alice", p.ID, "B", "more #go here")
	e.settle(t)
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/tags/rename", `{"from":"go","to":"golang"}`), http.StatusOK, "")
	var summary []events.Event
	updated := 0
	for _, ev := range e.settle(t) {
		switch ev.Type {
		case events.DocumentUpdated:
			updated++
		case events.TagRenamed:
			summary = append(summary, ev)
		default:
			t.Fatalf("unexpected %+v", ev)
		}
	}
	if updated != 2 || len(summary) != 1 {
		t.Fatalf("updated=%d summaries=%+v", updated, summary)
	}
	if s := summary[0]; s.ActorID != e.ids["alice"] || s.Meta["tag"] != "go" || s.Meta["to"] != "golang" || s.Meta["changed"] != 2 {
		t.Fatalf("tag.renamed = %+v", s)
	}
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/tags/remove", `{"tag":"golang"}`), http.StatusOK, "")
	var removed int
	for _, ev := range e.settle(t) {
		if ev.Type == events.TagRemoved {
			removed++
			if ev.Meta["to"] != nil {
				t.Fatalf("tag.removed = %+v", ev)
			}
		}
	}
	if removed != 1 {
		t.Fatalf("tag.removed events = %d", removed)
	}
}

func TestEventsNotificationReadState(t *testing.T) {
	e := newEventsEnv(t)
	bob := e.ids["bob"]
	cases := []struct {
		body string
		key  string
		val  any
	}{
		{`{}`, "all", true},
		{`{"id":5}`, "id", int64(5)},
		{`{"document_id":7}`, "document_id", int64(7)},
	}
	for _, c := range cases {
		wantStatus(t, e.as("bob", http.MethodPost, "/api/v1/me/notifications/read", c.body), http.StatusNoContent, "")
		ev := only(t, e.settle(t), events.NotificationRead)
		if len(ev.UserIDs) != 1 || ev.UserIDs[0] != bob || ev.ActorID != bob || ev.Meta[c.key] != c.val {
			t.Fatalf("%s: notification.read = %+v", c.body, ev)
		}
	}
	wantStatus(t, e.as("bob", http.MethodPost, "/api/v1/me/notifications/seen", ""), http.StatusNoContent, "")
	ev := only(t, e.settle(t), events.NotificationSeen)
	if len(ev.UserIDs) != 1 || ev.UserIDs[0] != bob {
		t.Fatalf("notification.seen = %+v", ev)
	}
	// Unknown notification: 404, nothing.
	wantStatus(t, e.as("bob", http.MethodDelete, "/api/v1/me/notifications/999", ""), http.StatusNotFound, CodeNotFound)
	none(t, e.settle(t))
}
