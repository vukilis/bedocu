package shares

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db/dbtest"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/events/eventstest"
	"github.com/vukilis/bedocu/internal/notes"
)

type testEnv struct {
	svc     *Service
	user    int64
	project int64
	doc     int64
	clock   *time.Time
}

func newTestEnv(t *testing.T, bus *events.Bus) *testEnv {
	t.Helper()
	ctx := context.Background()
	d := dbtest.Open(t)
	st, err := notes.OpenStore(filepath.Join(t.TempDir(), "notes"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	logger := slog.New(slog.DiscardHandler)
	clock := time.UnixMilli(1_700_000_000_000)
	now := func() time.Time { return clock }
	ns := notes.NewService(d, st, notes.Options{MaxVersionsPerDoc: 3, Logger: logger, Now: now})
	u, err := d.Write.CreateUser(ctx, gen.CreateUserParams{Username: "alice", PasswordHash: "x", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	p, err := ns.CreateProject(ctx, u.ID, "Notes")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := ns.CreateDocument(ctx, u.ID, notes.CreateInput{Location: notes.Location{ProjectID: p.ID}, Title: "Plan", Content: "body"})
	if err != nil {
		t.Fatal(err)
	}
	e := &testEnv{user: u.ID, project: p.ID, doc: doc.ID, clock: &clock}
	e.svc = NewService(d, ns, Options{Logger: logger, Now: func() time.Time { return *e.clock }, Events: bus})
	return e
}

// one waits for the single event the last call published and checks that
// nothing else arrived.
func one(t *testing.T, rec *eventstest.Recorder, typ events.Type) events.Event {
	t.Helper()
	e := rec.Wait(t, typ, 2*time.Second)
	if got := rec.Types(); len(got) != 1 {
		t.Fatalf("events: %v, want only %s", got, typ)
	}
	rec.Reset()
	return e
}

// none checks that the bus stayed quiet; a probe event published after the
// call proves earlier ones would have arrived first.
func none(t *testing.T, bus *events.Bus, rec *eventstest.Recorder) {
	t.Helper()
	bus.Publish(events.Event{Type: events.TagRemoved})
	rec.Wait(t, events.TagRemoved, 2*time.Second)
	if got := rec.Types(); !slices.Equal(got, []events.Type{events.TagRemoved}) {
		t.Fatalf("events: %v, want none", got)
	}
	rec.Reset()
}

func TestShareEvents(t *testing.T) {
	bus := events.New(events.Options{})
	t.Cleanup(bus.Close)
	rec := eventstest.Record(t, bus)
	e := newTestEnv(t, bus)
	ctx := auth.WithUser(context.Background(), &auth.User{ID: e.user})

	check := func(ev events.Event, actor, shareID int64) {
		t.Helper()
		if ev.ActorID != actor || ev.DocumentID != e.doc || ev.ProjectID != e.project || ev.Meta["share_id"] != shareID {
			t.Fatalf("event: %+v", ev)
		}
		if _, ok := ev.Meta["token"]; ok || len(ev.Meta) != 1 {
			t.Fatalf("meta: %+v", ev.Meta)
		}
	}

	// Create: share.created with the creator.
	sh, err := e.svc.Create(context.Background(), e.user, e.doc, 1)
	if err != nil {
		t.Fatal(err)
	}
	check(one(t, rec, events.ShareCreated), e.user, sh.ID)

	// A second live link fails and publishes nothing.
	if _, err := e.svc.Create(ctx, e.user, e.doc, 0); !errors.Is(err, ErrExists) {
		t.Fatalf("second create: %v", err)
	}
	none(t, bus, rec)

	// SetExpiry: share.updated with the changed field.
	later := e.clock.Add(48 * time.Hour).UnixMilli()
	if _, err := e.svc.SetExpiry(ctx, sh.ID, &later); err != nil {
		t.Fatal(err)
	}
	ev := one(t, rec, events.ShareUpdated)
	check(ev, e.user, sh.ID)
	if !slices.Equal(ev.Fields, []string{"expires_at"}) {
		t.Fatalf("fields: %v", ev.Fields)
	}
	if _, err := e.svc.SetExpiry(ctx, 9999, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("set expiry unknown: %v", err)
	}
	none(t, bus, rec)

	// Revoke: share.revoked; again or unknown publishes nothing.
	if err := e.svc.Revoke(ctx, sh.ID); err != nil {
		t.Fatal(err)
	}
	check(one(t, rec, events.ShareRevoked), e.user, sh.ID)
	if err := e.svc.Revoke(ctx, sh.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoke again: %v", err)
	}
	if err := e.svc.Revoke(ctx, 9999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoke unknown: %v", err)
	}
	none(t, bus, rec)

	// ExpireDue: share.expired per ended link, system actor; nothing due = quiet.
	sh2, err := e.svc.Create(ctx, e.user, e.doc, 1)
	if err != nil {
		t.Fatal(err)
	}
	one(t, rec, events.ShareCreated)
	if rows, err := e.svc.ExpireDue(ctx); err != nil || len(rows) != 0 {
		t.Fatalf("expire early: %v %v", rows, err)
	}
	none(t, bus, rec)
	*e.clock = e.clock.Add(25 * time.Hour)
	if rows, err := e.svc.ExpireDue(ctx); err != nil || len(rows) != 1 {
		t.Fatalf("expire: %v %v", rows, err)
	}
	check(one(t, rec, events.ShareExpired), 0, sh2.ID)
	if _, err := e.svc.ExpireDue(ctx); err != nil {
		t.Fatal(err)
	}
	none(t, bus, rec)
}

func TestShareEventsNilBus(t *testing.T) {
	e := newTestEnv(t, nil)
	ctx := context.Background()
	sh, err := e.svc.Create(ctx, e.user, e.doc, 1)
	if err != nil {
		t.Fatal(err)
	}
	later := e.clock.Add(48 * time.Hour).UnixMilli()
	if _, err := e.svc.SetExpiry(ctx, sh.ID, &later); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Revoke(ctx, sh.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ExpireDue(ctx); err != nil {
		t.Fatal(err)
	}
}
