// Package events is bedocu's in-process event bus: services and handlers
// publish what changed, subscribers (live events, later webhooks) consume it.
//
// Rules:
//   - Publish only after the change is committed (after WithTx returned nil
//     and the file step succeeded), never inside a transaction callback, and
//     only on success.
//   - Events carry ids and changed field names, never note content or
//     secrets.
//   - No subscriber code runs inside Publish: it assigns Seq and Time under
//     one mutex and does a non-blocking send to each subscriber's own
//     buffered channel. A full channel drops the event for that subscriber
//     (counted and logged); a Seq gap tells the subscriber to resync.
//     Subscribers filter and do I/O on their own goroutines.
//   - A nil *Bus is a valid no-op bus (tests, CLI commands).
//
// Events are ephemeral and process-local; the audit log stays the persistent,
// user-visible record.
package events

import (
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// Options configures a Bus.
type Options struct {
	Logger *slog.Logger     // nil: slog.Default()
	Now    func() time.Time // nil: time.Now
}

// Bus fans events out to subscribers. Safe for concurrent use.
type Bus struct {
	logger *slog.Logger
	now    func() time.Time
	epoch  int64

	mu     sync.Mutex
	seq    uint64
	subs   []*Subscription
	closed bool
}

// Subscription is one subscriber's buffered channel. C is closed when the bus
// closes or the subscription is removed with Unsubscribe.
type Subscription struct {
	C <-chan Event

	ch      chan Event
	name    string
	dropped atomic.Int64
}

// New returns a running bus whose epoch is the current time.
func New(opts Options) *Bus {
	b := &Bus{logger: opts.Logger, now: opts.Now}
	if b.logger == nil {
		b.logger = slog.Default()
	}
	if b.now == nil {
		b.now = time.Now
	}
	b.epoch = b.now().UnixMilli()
	return b
}

// Epoch is the bus's start time in unix ms. Seq restarts from 1 in every
// process, so a client's Last-Event-ID from another epoch means resync.
// A nil bus answers 0.
func (b *Bus) Epoch() int64 {
	if b == nil {
		return 0
	}
	return b.epoch
}

// Subscribe adds a subscriber with a channel buffer of size (at least 1).
// On a nil or closed bus it returns nil; the nil Subscription's methods are
// safe (Name "", Dropped 0), but it has no channel to read.
func (b *Bus) Subscribe(name string, size int) *Subscription {
	if b == nil {
		return nil
	}
	if size < 1 {
		size = 1
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return nil
	}
	ch := make(chan Event, size)
	s := &Subscription{C: ch, ch: ch, name: name}
	b.subs = append(b.subs, s)
	return s
}

// Unsubscribe removes s and closes its channel. Unknown, already removed or
// nil subscriptions are ignored.
func (b *Bus) Unsubscribe(s *Subscription) {
	if b == nil || s == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for i, sub := range b.subs {
		if sub == s {
			b.subs = append(b.subs[:i], b.subs[i+1:]...)
			close(s.ch)
			return
		}
	}
}

// Publish assigns e the next Seq (and Time when zero) and offers it to every
// subscriber without blocking. Publishing on a nil or closed bus does nothing.
func (b *Bus) Publish(e Event) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.seq++
	e.Seq = b.seq
	if e.Time == 0 {
		e.Time = b.now().UnixMilli()
	}
	for _, s := range b.subs {
		select {
		case s.ch <- e:
		default:
			if n := s.dropped.Add(1); n%100 == 1 {
				b.logger.Warn("event subscriber buffer full, dropping events",
					"subscriber", s.name, "type", string(e.Type), "seq", e.Seq, "dropped_total", n)
			}
		}
	}
}

// Close closes every subscriber channel; later Publish and Subscribe calls are
// no-ops. Safe to call more than once.
func (b *Bus) Close() {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.closed = true
	for _, s := range b.subs {
		close(s.ch)
	}
	b.subs = nil
}

// Name is the name given to Subscribe ("" for nil).
func (s *Subscription) Name() string {
	if s == nil {
		return ""
	}
	return s.name
}

// Dropped counts the events this subscriber missed because its buffer was
// full (0 for nil).
func (s *Subscription) Dropped() int64 {
	if s == nil {
		return 0
	}
	return s.dropped.Load()
}
