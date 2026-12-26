package webhooks

// Fan-out benchmark and load test.
//
//	go test ./internal/webhooks -run '^$' -bench . -benchmem
//	BEDOCU_LOAD_WEBHOOKS=1 go test ./internal/webhooks -run TestLoadFanOut -v

import (
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/rbac"
)

const (
	fanHooks  = 200 // 10 users with 20 each
	fanEvents = 500
)

// fanOut makes fanHooks webhooks of users who may view one project and
// returns fanEvents events in it.
func (h *harness) fanOut(url string) []events.Event {
	h.t.Helper()
	admin := h.user("owner")
	p := h.project(admin, "docs")
	for i := range fanHooks / MaxPerOwner {
		u := h.user(fmt.Sprintf("user%d", i))
		h.must(h.roles.SetProjectACL(h.t.Context(), rbac.SubjectUser, u, p, rbac.LevelView))
		for range MaxPerOwner {
			h.hook(u, url, nil)
		}
	}
	out := make([]events.Event, fanEvents)
	for i := range out {
		out[i] = events.Event{
			Seq: uint64(i + 1), Time: h.clock.now().UnixMilli(), Type: events.DocumentUpdated,
			ActorID: admin, ProjectID: p, DocumentID: int64(i + 1), Fields: []string{"content"},
		}
	}
	return out
}

// BenchmarkFanOut: 500 events for 200 webhooks, matched (with the owners'
// visibility) and written to the queue: 100,000 deliveries per op.
func BenchmarkFanOut(b *testing.B) {
	h := newHarness(b)
	h.stop()
	h.build(testKey) // no sender: only the queue is measured
	evs := h.fanOut("https://hooks.example.com/")
	m := &matcher{s: h.svc, owners: map[int64]*owner{}, stale: true}
	m.settle(b.Context())
	b.ReportAllocs()
	for b.Loop() {
		m.seq = 0
		m.handle(b.Context(), evs)
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N*fanHooks*fanEvents)/b.Elapsed().Seconds(), "deliveries/s")
	if n := h.svc.Dropped(); n != 0 {
		b.Fatalf("%d dropped", n)
	}
}

// TestLoadFanOut publishes 500 events for 200 webhooks at once, all to one
// fast receiver, and reports how long it takes until they are queued, how
// long other writes wait meanwhile and how fast they are sent.
func TestLoadFanOut(t *testing.T) {
	if os.Getenv("BEDOCU_LOAD_WEBHOOKS") == "" {
		t.Skip("load test: set BEDOCU_LOAD_WEBHOOKS=1")
	}
	h := newHarness(t)
	r := newReceiver(t)
	evs := h.fanOut(r.URL)
	count := func(where string) (n int) {
		h.must(h.db.Reader().QueryRowContext(t.Context(), "SELECT COUNT(*) FROM webhook_deliveries "+where).Scan(&n))
		return n
	}
	start := time.Now()
	for _, e := range evs {
		h.bus.Publish(e)
	}
	published := time.Since(start)
	var waits []time.Duration
	var queued time.Duration
	for queued == 0 {
		s := time.Now()
		h.exec("UPDATE users SET updated_at = updated_at + 1 WHERE username = ?", "owner")
		waits = append(waits, time.Since(s))
		if count("") == fanHooks*fanEvents {
			queued = time.Since(start)
		}
		time.Sleep(5 * time.Millisecond)
	}
	slices.Sort(waits)
	t.Logf("published in %v, %d deliveries queued after %v; another write meanwhile: median %v, max %v (%d writes)",
		published, fanHooks*fanEvents, queued.Round(time.Millisecond), waits[len(waits)/2].Round(time.Microsecond),
		waits[len(waits)-1].Round(time.Microsecond), len(waits))
	sent := count("WHERE status = 'ok'")
	s := time.Now()
	time.Sleep(10 * time.Second)
	n := count("WHERE status = 'ok'") - sent
	t.Logf("sent %.0f deliveries/s to one host (at most %d requests at a time)", float64(n)/time.Since(s).Seconds(), maxPerHost)
	if d := h.svc.Dropped(); d != 0 {
		t.Errorf("%d dropped", d)
	}
}
