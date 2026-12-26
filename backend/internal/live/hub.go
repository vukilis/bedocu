// Package live streams the event bus to browsers (GET /api/v1/events, SSE).
//
// One Hub holds one bus subscription ("live"), a ring buffer of the last
// events for reconnects (Last-Event-ID) and the open streams. The bus
// goroutine only appends to the ring and offers each event to every
// stream's buffered channel without blocking; a stream whose buffer is full
// is closed (the browser reconnects and replays from the ring). Filtering
// per user (RBAC, user-scoped events) runs on each stream's own goroutine
// (the HTTP handler), so a slow query never holds up the bus.
//
// Everything is in memory: one process, like edit locks. A Last-Event-ID
// from another process (another epoch) or older than the ring means resync.
package live

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/events"
)

// Defaults of Options.
const (
	DefaultRingSize     = 2048
	DefaultClientBuffer = 256
	DefaultMaxPerUser   = 20
	DefaultMaxTotal     = 5000
	DefaultHeartbeat    = 25 * time.Second
	// busBuffer is the hub's own bus channel; the hub only copies events
	// into the ring and the stream channels, so it rarely fills.
	busBuffer = 4096
)

// Errors of Open.
var (
	// ErrTooManyStreams: the user or the process has too many open streams.
	ErrTooManyStreams = errors.New("live: too many streams")
	// ErrClosed: the hub is shutting down.
	ErrClosed = errors.New("live: hub closed")
)

// VisibleFunc returns the ids of the projects u can view (rbac.Visible).
type VisibleFunc func(ctx context.Context, u *auth.User) ([]int64, error)

// Options configures a Hub. Zero values take the defaults.
type Options struct {
	Bus          *events.Bus
	Visible      VisibleFunc
	Logger       *slog.Logger
	RingSize     int
	ClientBuffer int
	MaxPerUser   int
	MaxTotal     int
	Heartbeat    time.Duration
}

// Item is what a stream receives: an event, or a resync marker (the hub
// missed bus events, so the client must refetch everything).
type Item struct {
	Event  *events.Event // read-only, shared by every stream
	Resync bool
}

// Hub fans bus events out to SSE streams. Safe for concurrent use.
type Hub struct {
	bus       *events.Bus
	sub       *events.Subscription
	visible   VisibleFunc
	logger    *slog.Logger
	bufSize   int
	maxUser   int
	maxTotal  int
	heartbeat time.Duration
	epoch     int64
	done      chan struct{}

	mu      sync.Mutex
	ring    []*events.Event // circular, len = capacity
	start   int             // index of the oldest event
	n       int             // events in the ring
	lastSeq uint64          // last bus Seq the hub saw
	streams map[*Stream]struct{}
	perUser map[int64]int
	closed  bool
}

// New subscribes to opts.Bus and starts the hub's goroutine. With a nil bus
// the hub serves streams that never receive an event (tests).
func New(opts Options) *Hub {
	h := &Hub{
		bus: opts.Bus, visible: opts.Visible, logger: opts.Logger,
		bufSize: opts.ClientBuffer, maxUser: opts.MaxPerUser, maxTotal: opts.MaxTotal,
		heartbeat: opts.Heartbeat, epoch: opts.Bus.Epoch(), done: make(chan struct{}),
		streams: map[*Stream]struct{}{}, perUser: map[int64]int{},
	}
	if h.logger == nil {
		h.logger = slog.Default()
	}
	size := opts.RingSize
	if size <= 0 {
		size = DefaultRingSize
	}
	h.ring = make([]*events.Event, size)
	if h.bufSize <= 0 {
		h.bufSize = DefaultClientBuffer
	}
	if h.maxUser <= 0 {
		h.maxUser = DefaultMaxPerUser
	}
	if h.maxTotal <= 0 {
		h.maxTotal = DefaultMaxTotal
	}
	if h.heartbeat <= 0 {
		h.heartbeat = DefaultHeartbeat
	}
	if h.visible == nil {
		h.visible = func(context.Context, *auth.User) ([]int64, error) { return nil, nil }
	}
	h.sub = opts.Bus.Subscribe("live", busBuffer)
	if h.sub == nil {
		close(h.done)
		return h
	}
	go h.run()
	return h
}

// Epoch is the bus epoch the event ids carry.
func (h *Hub) Epoch() int64 { return h.epoch }

// Heartbeat is the interval of the streams' ": ping" comments.
func (h *Hub) Heartbeat() time.Duration { return h.heartbeat }

// EventID is the SSE id of the event with seq: "<epoch>-<seq>".
func (h *Hub) EventID(seq uint64) string {
	return strconv.FormatInt(h.epoch, 10) + "-" + strconv.FormatUint(seq, 10)
}

// Streams returns how many streams are open.
func (h *Hub) Streams() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.streams)
}

func (h *Hub) run() {
	defer close(h.done)
	for e := range h.sub.C {
		h.dispatch(e)
	}
	h.Close()
}

// dispatch stores e in the ring and offers it to every stream.
func (h *Hub) dispatch(e events.Event) {
	ev := &e
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	gap := h.lastSeq != 0 && e.Seq != h.lastSeq+1
	h.lastSeq = e.Seq
	if gap {
		// The bus dropped events for the hub: what the ring holds no longer
		// replays cleanly, and every open stream missed something.
		h.logger.Warn("live: missed bus events, streams resync", "seq", e.Seq)
		h.start, h.n = 0, 0
		clear(h.ring)
		for s := range h.streams {
			h.offerLocked(s, Item{Resync: true})
		}
	}
	h.pushLocked(ev)
	for s := range h.streams {
		h.offerLocked(s, Item{Event: ev})
	}
}

func (h *Hub) pushLocked(ev *events.Event) {
	size := len(h.ring)
	if h.n < size {
		h.ring[(h.start+h.n)%size] = ev
		h.n++
		return
	}
	h.ring[h.start] = ev
	h.start = (h.start + 1) % size
}

// offerLocked sends it to s without blocking; a full buffer closes s.
func (h *Hub) offerLocked(s *Stream, it Item) {
	if s.removed {
		return
	}
	select {
	case s.ch <- it:
	default:
		s.Overflowed = true
		h.removeLocked(s)
	}
}

func (h *Hub) removeLocked(s *Stream) {
	if s.removed {
		return
	}
	s.removed = true
	delete(h.streams, s)
	if h.perUser[s.userID]--; h.perUser[s.userID] <= 0 {
		delete(h.perUser, s.userID)
	}
	close(s.ch)
}

// parseID splits "<epoch>-<seq>"; ok is false for anything else.
func parseID(id string) (epoch int64, seq uint64, ok bool) {
	a, b, found := strings.Cut(strings.TrimSpace(id), "-")
	if !found {
		return 0, 0, false
	}
	epoch, err := strconv.ParseInt(a, 10, 64)
	if err != nil {
		return 0, 0, false
	}
	seq, err = strconv.ParseUint(b, 10, 64)
	if err != nil {
		return 0, 0, false
	}
	return epoch, seq, true
}

// Open registers a stream for u. lastEventID is the client's Last-Event-ID
// ("" on a first connect): when it names this epoch and the ring still holds
// every event after it, those events are the stream's Replay; otherwise
// Resync is set. Errors: ErrTooManyStreams, ErrClosed.
func (h *Hub) Open(u *auth.User, lastEventID string) (*Stream, error) {
	if u == nil {
		return nil, errors.New("live: open without a user")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, ErrClosed
	}
	if len(h.streams) >= h.maxTotal || h.perUser[u.ID] >= h.maxUser {
		return nil, ErrTooManyStreams
	}
	s := &Stream{
		Filter: NewFilter(u, h.visible), hub: h, userID: u.ID, ch: make(chan Item, h.bufSize),
		Seq: h.lastSeq,
	}
	if lastEventID != "" {
		epoch, seq, ok := parseID(lastEventID)
		switch {
		case !ok || epoch != h.epoch || seq > h.lastSeq:
			s.Resync = true
		case seq == h.lastSeq:
			// Nothing missed.
		default:
			oldest := h.lastSeq + 1 // empty ring: nothing to replay from
			if h.n > 0 {
				oldest = h.ring[h.start].Seq
			}
			if seq+1 < oldest {
				s.Resync = true
				break
			}
			for i := range h.n {
				ev := h.ring[(h.start+i)%len(h.ring)]
				if ev.Seq > seq {
					s.Replay = append(s.Replay, ev)
				}
			}
			s.From = seq
		}
	}
	h.streams[s] = struct{}{}
	h.perUser[u.ID]++
	return s, nil
}

// Close ends every stream (their channels close) and refuses new ones.
// Safe to call more than once; used when HTTP shutdown starts.
func (h *Hub) Close() {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	for s := range h.streams {
		h.removeLocked(s)
	}
	h.mu.Unlock()
	h.bus.Unsubscribe(h.sub)
}

// Wait blocks until the hub's goroutine has stopped (after Close or the
// bus closing). Tests use it.
func (h *Hub) Wait() { <-h.done }
