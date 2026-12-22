package live

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/events"
)

var (
	alice = &auth.User{ID: 1, Username: "alice", Roles: []string{"user"}}
	bob   = &auth.User{ID: 2, Username: "bob", Roles: []string{"user"}}
	admin = &auth.User{ID: 3, Username: "admin", Roles: []string{auth.RoleAdmin}}
)

// visibility is a mutable visible-set source that counts its calls.
type visibility struct {
	sets  map[int64][]int64
	calls atomic.Int64
}

func (v *visibility) fn(_ context.Context, u *auth.User) ([]int64, error) {
	v.calls.Add(1)
	return v.sets[u.ID], nil
}

func newHub(t *testing.T, opts Options) (*Hub, *events.Bus) {
	t.Helper()
	bus := events.New(events.Options{Logger: slog.New(slog.DiscardHandler)})
	opts.Bus = bus
	opts.Logger = slog.New(slog.DiscardHandler)
	h := New(opts)
	t.Cleanup(func() { h.Close(); bus.Close(); h.Wait() })
	return h, bus
}

// next reads the next item of s or fails after a second.
func next(t *testing.T, s *Stream) (Item, bool) {
	t.Helper()
	select {
	case it, ok := <-s.C():
		return it, ok
	case <-time.After(time.Second):
		t.Fatal("no item")
	}
	return Item{}, false
}

// received publishes evs and returns the types s may receive of them.
func received(t *testing.T, bus *events.Bus, s *Stream, evs ...events.Event) []events.Type {
	t.Helper()
	var out []events.Type
	for _, e := range evs {
		bus.Publish(e)
		it, ok := next(t, s)
		if !ok {
			t.Fatal("stream closed")
		}
		allowed, err := s.Allow(context.Background(), it.Event)
		if err != nil {
			t.Fatal(err)
		}
		if allowed {
			out = append(out, it.Event.Type)
		}
	}
	return out
}

func TestAllowFilters(t *testing.T) {
	vis := &visibility{sets: map[int64][]int64{1: {10}, 2: {20}}}
	h, bus := newHub(t, Options{Visible: vis.fn})
	sa, err := h.Open(alice, "")
	if err != nil {
		t.Fatal(err)
	}
	sAdmin, err := h.Open(admin, "")
	if err != nil {
		t.Fatal(err)
	}
	evs := []events.Event{
		{Type: events.DocumentUpdated, ProjectID: 10, DocumentID: 1},                      // alice
		{Type: events.DocumentUpdated, ProjectID: 20, DocumentID: 2},                      // no
		{Type: events.DocumentMoved, ProjectID: 20, PrevProjectID: 10, DocumentID: 3},     // alice (prev)
		{Type: events.NotificationCreated, ProjectID: 10, UserIDs: []int64{2}},            // no: bob's
		{Type: events.NotificationSeen, UserIDs: []int64{1}},                              // alice
		{Type: events.PresentationSlide, ProjectID: 10, UserIDs: []int64{2}},              // no
		{Type: events.TagRenamed, ActorID: 2},                                             // no
		{Type: events.TagRemoved, ActorID: 1},                                             // alice
		{Type: events.ProjectCreated, ActorID: 2, ProjectID: 30},                          // no (admin yes)
		{Type: events.TemplateCreated, ProjectID: 0},                                      // everyone
		{Type: events.TemplateCreated, ProjectID: 20},                                     // no
		{Type: events.AccessChanged},                                                      // global: everyone
		{Type: events.AccessChanged, UserIDs: []int64{2}},                                 // no
		{Type: events.PresenceChanged, ProjectID: 10, DocumentID: 1},                      // alice
		{Type: events.PresentationStarted, ProjectID: 20, DocumentID: 2},                  // no
		{Type: events.LockAcquired, ProjectID: 0, DocumentID: 9},                          // no project: nobody
		{Type: events.ShareCreated, ProjectID: 10, DocumentID: 1},                         // alice
		{Type: events.AccessChanged, ProjectID: 20, Meta: map[string]any{"x": 1}},         // no
		{Type: events.CollectionMoved, ProjectID: 20, PrevProjectID: 10, CollectionID: 4}, // alice
	}
	var got []events.Type
	for _, e := range evs {
		bus.Publish(e)
	}
	for range evs {
		it, _ := next(t, sa)
		if ok, err := sa.Allow(context.Background(), it.Event); err != nil {
			t.Fatal(err)
		} else if ok {
			got = append(got, it.Event.Type)
		}
	}
	want := []events.Type{
		events.DocumentUpdated, events.DocumentMoved, events.NotificationSeen, events.TagRemoved,
		events.TemplateCreated, events.AccessChanged, events.PresenceChanged, events.ShareCreated, events.CollectionMoved,
	}
	if !slices.Equal(got, want) {
		t.Fatalf("alice got %v, want %v", got, want)
	}
	// The admin sees every project-scoped event, project.created included.
	var adminGot int
	for range evs {
		it, _ := next(t, sAdmin)
		if ok, _ := sAdmin.Allow(context.Background(), it.Event); ok {
			adminGot++
		}
	}
	// Not: both notifications, bob's slide, both tags, bob's access, the lock without a project.
	if adminGot != len(evs)-7 {
		t.Fatalf("admin got %d of %d", adminGot, len(evs))
	}
}

func TestAllowRecomputesAfterAccessAndProjectEvents(t *testing.T) {
	vis := &visibility{sets: map[int64][]int64{1: {10}}}
	h, bus := newHub(t, Options{Visible: vis.fn})
	s, err := h.Open(alice, "")
	if err != nil {
		t.Fatal(err)
	}
	doc20 := events.Event{Type: events.DocumentUpdated, ProjectID: 20}
	if got := received(t, bus, s, doc20); len(got) != 0 {
		t.Fatalf("hidden project delivered: %v", got)
	}
	calls := vis.calls.Load()
	// Cached: another event needs no query.
	received(t, bus, s, events.Event{Type: events.DocumentUpdated, ProjectID: 10})
	if vis.calls.Load() != calls {
		t.Fatal("visible set recomputed without a reason")
	}
	// Access granted on project 20: delivered (seen after the change), then cached.
	vis.sets[1] = []int64{10, 20}
	if got := received(t, bus, s, events.Event{Type: events.AccessChanged, ProjectID: 20}, doc20); len(got) != 2 {
		t.Fatalf("after grant got %v", got)
	}
	// Revoked: the access event still arrives (seen before), later ones don't.
	vis.sets[1] = []int64{10}
	if got := received(t, bus, s, events.Event{Type: events.AccessChanged, ProjectID: 20}, doc20); len(got) != 1 {
		t.Fatalf("after revoke got %v", got)
	}
	// project.deleted is judged with the set from before the delete.
	vis.sets[1] = []int64{10, 20}
	received(t, bus, s, events.Event{Type: events.ProjectUpdated, ProjectID: 99}) // marks stale
	received(t, bus, s, doc20)                                                    // recomputes: sees 20
	vis.sets[1] = []int64{10}
	if got := received(t, bus, s, events.Event{Type: events.ProjectDeleted, ProjectID: 20}, doc20); len(got) != 1 || got[0] != events.ProjectDeleted {
		t.Fatalf("project.deleted got %v", got)
	}
}

func TestReplayAndResync(t *testing.T) {
	h, bus := newHub(t, Options{RingSize: 4})
	first, err := h.Open(alice, "")
	if err != nil {
		t.Fatal(err)
	}
	for i := range 6 {
		bus.Publish(events.Event{Type: events.DocumentUpdated, DocumentID: int64(i + 1)})
	}
	for range 6 {
		next(t, first) // the hub has dispatched all six
	}
	id := func(seq uint64) string { return h.EventID(seq) }
	cases := []struct {
		name   string
		last   string
		resync bool
		replay []uint64
	}{
		{"first connect", "", false, nil},
		{"in ring", id(4), false, []uint64{5, 6}},
		{"oldest boundary", id(2), false, []uint64{3, 4, 5, 6}},
		{"up to date", id(6), false, nil},
		{"older than ring", id(1), true, nil},
		{"other epoch", strconv.FormatInt(h.Epoch()+1, 10) + "-4", true, nil},
		{"future seq", id(9), true, nil},
		{"garbage", "abc", true, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, err := h.Open(bob, c.last)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			var seqs []uint64
			for _, e := range s.Replay {
				seqs = append(seqs, e.Seq)
			}
			if s.Resync != c.resync || !slices.Equal(seqs, c.replay) {
				t.Fatalf("resync %v replay %v, want %v %v", s.Resync, seqs, c.resync, c.replay)
			}
			if s.Seq != 6 {
				t.Fatalf("seq %d", s.Seq)
			}
		})
	}
}

func TestOverflowClosesStream(t *testing.T) {
	h, bus := newHub(t, Options{ClientBuffer: 2})
	slow, err := h.Open(alice, "")
	if err != nil {
		t.Fatal(err)
	}
	fast, err := h.Open(bob, "")
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		bus.Publish(events.Event{Type: events.DocumentUpdated, DocumentID: int64(i)})
		next(t, fast)
	}
	n := 0
	for range slow.C() {
		n++
	}
	if n != 2 || !slow.Overflowed {
		t.Fatalf("slow stream read %d items, overflowed %v", n, slow.Overflowed)
	}
	if h.Streams() != 1 {
		t.Fatalf("%d streams open, want 1", h.Streams())
	}
}

func TestLimits(t *testing.T) {
	h, _ := newHub(t, Options{MaxPerUser: 2, MaxTotal: 3})
	a1, err := h.Open(alice, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Open(alice, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Open(alice, ""); !errors.Is(err, ErrTooManyStreams) {
		t.Fatalf("third stream of alice: %v", err)
	}
	if _, err := h.Open(bob, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Open(admin, ""); !errors.Is(err, ErrTooManyStreams) {
		t.Fatalf("fourth stream: %v", err)
	}
	a1.Close()
	a1.Close() // idempotent
	if _, err := h.Open(admin, ""); err != nil {
		t.Fatalf("after close: %v", err)
	}
	h.Close()
	if _, err := h.Open(admin, ""); !errors.Is(err, ErrClosed) {
		t.Fatalf("after hub close: %v", err)
	}
}

func TestCloseEndsStreams(t *testing.T) {
	h, _ := newHub(t, Options{})
	s, err := h.Open(alice, "")
	if err != nil {
		t.Fatal(err)
	}
	h.Close()
	if _, ok := next(t, s); ok {
		t.Fatal("stream still open after hub close")
	}
}

func TestBusGapResyncs(t *testing.T) {
	bus := events.New(events.Options{Logger: slog.New(slog.DiscardHandler)})
	defer bus.Close()
	h := New(Options{Bus: bus, Logger: slog.New(slog.DiscardHandler)})
	defer h.Close()
	s, err := h.Open(alice, "")
	if err != nil {
		t.Fatal(err)
	}
	// Feed the hub directly with a gap in Seq.
	h.dispatch(events.Event{Seq: 1, Type: events.DocumentUpdated})
	h.dispatch(events.Event{Seq: 5, Type: events.DocumentUpdated})
	if it, _ := next(t, s); it.Resync || it.Event.Seq != 1 {
		t.Fatalf("first item %+v", it)
	}
	if it, _ := next(t, s); !it.Resync {
		t.Fatalf("want resync, got %+v", it)
	}
	if it, _ := next(t, s); it.Event == nil || it.Event.Seq != 5 {
		t.Fatalf("third item %+v", it)
	}
	// The ring restarted at 5: an id before it resyncs.
	s2, err := h.Open(bob, h.EventID(1))
	if err != nil {
		t.Fatal(err)
	}
	if !s2.Resync {
		t.Fatal("replay across a gap")
	}
}

func TestToWireWhitelistsMeta(t *testing.T) {
	e := &events.Event{
		Seq: 7, Type: events.AccessChanged, ProjectID: 3, UserIDs: []int64{1, 2},
		Meta: map[string]any{"subject": "group", "subject_id": 9, "access": "read", "name": "Secret group"},
	}
	w := ToWire(e)
	if _, ok := w.Meta["name"]; ok {
		t.Fatal("name passed through")
	}
	if w.Meta["subject"] != "group" || w.Meta["access"] != "read" || len(w.Meta) != 2 {
		t.Fatalf("meta %v", w.Meta)
	}
	var buf bytes.Buffer
	if err := WriteFrame(&buf, "1-7", string(e.Type), w); err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	if !strings.HasPrefix(got, "id: 1-7\nevent: access.changed\ndata: {") || !strings.HasSuffix(got, "}\n\n") {
		t.Fatalf("frame %q", got)
	}
	if strings.Contains(got, "user_ids") || strings.Contains(got, "Secret") {
		t.Fatalf("frame leaks: %q", got)
	}
	// Every catalogue type is either whitelisted or has no meta.
	for typ := range metaKeys {
		if !slices.Contains(events.Types, typ) {
			t.Errorf("whitelist names unknown type %s", typ)
		}
	}
	if w := ToWire(&events.Event{Type: events.TagRenamed, Meta: map[string]any{"tag": "x", "to": "y", "changed": 2}}); len(w.Meta) != 1 {
		t.Fatalf("tag meta %v", w.Meta)
	}
}
