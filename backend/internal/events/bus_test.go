package events_test

import (
	"encoding/json"
	"log/slog"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/events/eventstest"
)

func newBus(now func() time.Time) *events.Bus {
	return events.New(events.Options{Logger: slog.New(slog.DiscardHandler), Now: now})
}

func drain(s *events.Subscription, n int) []events.Event {
	out := make([]events.Event, 0, n)
	for range n {
		out = append(out, <-s.C)
	}
	return out
}

func TestTypes(t *testing.T) {
	re := regexp.MustCompile(`^[a-z]+\.[a-z_]+$`)
	seen := map[events.Type]bool{}
	for _, typ := range events.Types {
		if !re.MatchString(string(typ)) {
			t.Errorf("type %q does not match %s", typ, re)
		}
		if seen[typ] {
			t.Errorf("type %q listed twice", typ)
		}
		seen[typ] = true
	}
	if len(events.Types) != 31 {
		t.Errorf("catalogue has %d types, want 31", len(events.Types))
	}
}

func TestPublish(t *testing.T) {
	fixed := time.UnixMilli(1_700_000_000_000)
	tests := []struct {
		name     string
		in       []events.Event
		wantSeq  []uint64
		wantTime []int64
	}{
		{
			name:     "seq from 1 and time filled",
			in:       []events.Event{{Type: events.DocumentCreated}, {Type: events.DocumentUpdated}, {Type: events.DocumentDeleted}},
			wantSeq:  []uint64{1, 2, 3},
			wantTime: []int64{fixed.UnixMilli(), fixed.UnixMilli(), fixed.UnixMilli()},
		},
		{
			name:     "given time kept, given seq overwritten",
			in:       []events.Event{{Type: events.ShareExpired, Time: 42, Seq: 99}},
			wantSeq:  []uint64{1},
			wantTime: []int64{42},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := newBus(func() time.Time { return fixed })
			if b.Epoch() != fixed.UnixMilli() {
				t.Fatalf("epoch = %d", b.Epoch())
			}
			s := b.Subscribe("test", 10)
			for _, e := range tc.in {
				b.Publish(e)
			}
			got := drain(s, len(tc.in))
			for i, e := range got {
				if e.Seq != tc.wantSeq[i] || e.Time != tc.wantTime[i] || e.Type != tc.in[i].Type {
					t.Errorf("event %d = %+v, want seq %d time %d type %s", i, e, tc.wantSeq[i], tc.wantTime[i], tc.in[i].Type)
				}
			}
		})
	}
}

func TestFanOutAndDrops(t *testing.T) {
	b := newBus(nil)
	big := b.Subscribe("big", 10)
	small := b.Subscribe("small", 2)
	if small.Name() != "small" {
		t.Fatalf("name = %q", small.Name())
	}
	done := make(chan struct{})
	go func() {
		for range 5 {
			b.Publish(events.Event{Type: events.LockAcquired})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Publish blocked on a full subscriber")
	}
	if got := drain(big, 5); got[4].Seq != 5 {
		t.Errorf("big subscriber last seq = %d", got[4].Seq)
	}
	if got := drain(small, 2); got[0].Seq != 1 || got[1].Seq != 2 {
		t.Errorf("small subscriber got %+v", got)
	}
	if big.Dropped() != 0 || small.Dropped() != 3 {
		t.Errorf("dropped big=%d small=%d, want 0 and 3", big.Dropped(), small.Dropped())
	}
}

func TestCloseAndUnsubscribe(t *testing.T) {
	b := newBus(nil)
	s1 := b.Subscribe("a", 1)
	s2 := b.Subscribe("b", 1)
	b.Unsubscribe(s2)
	b.Unsubscribe(s2) // second time ignored
	if _, ok := <-s2.C; ok {
		t.Fatal("unsubscribed channel not closed")
	}
	b.Close()
	b.Close()
	b.Publish(events.Event{Type: events.ProjectCreated})
	if _, ok := <-s1.C; ok {
		t.Fatal("channel not closed after Close, or got an event published after Close")
	}
	if b.Subscribe("late", 1) != nil {
		t.Fatal("Subscribe after Close returned a subscription")
	}
}

func TestNilBus(t *testing.T) {
	var b *events.Bus
	b.Publish(events.Event{Type: events.DocumentCreated})
	b.Close()
	b.Unsubscribe(nil)
	s := b.Subscribe("x", 1)
	if s != nil || b.Epoch() != 0 || s.Name() != "" || s.Dropped() != 0 {
		t.Fatal("nil bus is not a no-op")
	}
}

func TestConcurrentPublishers(t *testing.T) {
	const pubs, each = 8, 200
	b := newBus(nil)
	s := b.Subscribe("all", pubs*each)
	var wg sync.WaitGroup
	for range pubs {
		wg.Go(func() {
			for range each {
				b.Publish(events.Event{Type: events.DocumentUpdated})
			}
		})
	}
	wg.Wait()
	got := drain(s, pubs*each)
	for i, e := range got {
		if e.Seq != uint64(i+1) {
			t.Fatalf("event %d has seq %d: channel order is not seq order", i, e.Seq)
		}
	}
	if s.Dropped() != 0 {
		t.Fatalf("dropped %d", s.Dropped())
	}
}

func TestJSON(t *testing.T) {
	raw, err := json.Marshal(events.Event{Type: events.DocumentMoved, DocumentID: 7, PrevProjectID: 2})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"seq":0,"time":0,"type":"document.moved","document_id":7,"prev_project_id":2}`
	if string(raw) != want {
		t.Fatalf("json = %s, want %s", raw, want)
	}
}

func TestRecorder(t *testing.T) {
	b := newBus(nil)
	r := eventstest.Record(t, b)
	b.Publish(events.Event{Type: events.TagRenamed})
	b.Publish(events.Event{Type: events.TagRemoved, Meta: map[string]any{"tag": "x"}})
	if e := r.Wait(t, events.TagRemoved, 2*time.Second); e.Seq != 2 {
		t.Fatalf("waited event seq = %d", e.Seq)
	}
	if got := r.Types(); len(got) != 2 || got[0] != events.TagRenamed {
		t.Fatalf("types = %v", got)
	}
	r.Reset()
	if len(r.Events()) != 0 {
		t.Fatal("Reset kept events")
	}
}
