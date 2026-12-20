// Package eventstest records published events in tests.
package eventstest

import (
	"sync"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/events"
)

// Recorder collects every event a bus publishes.
type Recorder struct {
	mu     sync.Mutex
	events []events.Event
	notify chan struct{}
}

// Record subscribes to b with a large buffer and collects its events on a
// goroutine until the test ends (t.Cleanup unsubscribes).
func Record(t testing.TB, b *events.Bus) *Recorder {
	t.Helper()
	r := &Recorder{notify: make(chan struct{}, 1)}
	sub := b.Subscribe("eventstest", 4096)
	if sub == nil {
		t.Fatal("eventstest: bus is nil or closed")
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for e := range sub.C {
			r.mu.Lock()
			r.events = append(r.events, e)
			r.mu.Unlock()
			select {
			case r.notify <- struct{}{}:
			default:
			}
		}
	}()
	t.Cleanup(func() {
		b.Unsubscribe(sub)
		<-done
	})
	return r
}

// Events returns a copy of the events recorded so far.
func (r *Recorder) Events() []events.Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]events.Event(nil), r.events...)
}

// Types returns the types of the events recorded so far, in order.
func (r *Recorder) Types() []events.Type {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]events.Type, len(r.events))
	for i, e := range r.events {
		out[i] = e.Type
	}
	return out
}

// Reset forgets the events recorded so far.
func (r *Recorder) Reset() {
	r.mu.Lock()
	r.events = nil
	r.mu.Unlock()
}

// Wait returns the first recorded event of type typ, waiting up to timeout
// for it to arrive; it fails the test when none does.
func (r *Recorder) Wait(t testing.TB, typ events.Type, timeout time.Duration) events.Event {
	t.Helper()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		r.mu.Lock()
		for _, e := range r.events {
			if e.Type == typ {
				r.mu.Unlock()
				return e
			}
		}
		r.mu.Unlock()
		select {
		case <-r.notify:
		case <-deadline.C:
			t.Fatalf("eventstest: no %s event within %s (got %v)", typ, timeout, r.Types())
			return events.Event{}
		}
	}
}
