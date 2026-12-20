// Package locks holds the edit locks of documents: short in-memory leases
// that tell other editors "someone is editing this note".
//
// A lock belongs to one open editor (a random token the client makes per
// editor, so two tabs of the same user are told apart), not to a user. The
// editor renews it with a heartbeat; a lock not renewed within TTL lapses.
// Another editor may take a lock over (force), so a forgotten tab never
// blocks a note for long. Locks live only in memory: bedocu is one process,
// and a restart just drops leases that would lapse within TTL anyway.
//
// Locks are advisory on top of the document version check (If-Match): a save
// by another editor while a lock is held is refused (423), and a save that
// slips through after a lapse still gets 409 if it is stale.
package locks

import (
	"sync"
	"time"
)

// TTL is how long a lock lasts without a heartbeat. The client renews it
// every 30 s, so a background tab whose timers are throttled to once a
// minute keeps its lock.
const TTL = 2 * time.Minute

// Lock is a live edit lock.
type Lock struct {
	Token    string
	UserID   int64
	Username string
	Since    time.Time // when this editor took the lock (kept on renewal)
	Expires  time.Time
}

// Owner identifies the editor asking for a lock.
type Owner struct {
	Token    string
	UserID   int64
	Username string
}

func (l Lock) ownedBy(o Owner) bool { return l.Token == o.Token && l.UserID == o.UserID }

// Manager holds the locks of all documents. The zero value is not usable;
// call New.
type Manager struct {
	mu        sync.Mutex
	held      map[int64]Lock
	now       func() time.Time
	lastSweep time.Time
}

// New returns an empty Manager.
func New() *Manager { return NewWithClock(time.Now) }

// NewWithClock is New with a custom clock (tests).
func NewWithClock(now func() time.Time) *Manager {
	return &Manager{held: make(map[int64]Lock), now: now}
}

// live returns docID's lock if it has not lapsed; a lapsed one is dropped.
// m.mu must be held.
func (m *Manager) live(docID int64, now time.Time) (Lock, bool) {
	l, ok := m.held[docID]
	if !ok {
		return Lock{}, false
	}
	if !now.Before(l.Expires) {
		delete(m.held, docID)
		return Lock{}, false
	}
	return l, true
}

// sweep drops lapsed locks of documents nobody asked about again, at most
// once per TTL. m.mu must be held.
func (m *Manager) sweep(now time.Time) {
	if now.Sub(m.lastSweep) < TTL {
		return
	}
	m.lastSweep = now
	for id, l := range m.held {
		if !now.Before(l.Expires) {
			delete(m.held, id)
		}
	}
}

// Outcome is what Acquire did.
type Outcome int

const (
	Refused   Outcome = iota // another editor holds the lock (no force)
	Acquired                 // the lock was free (or had lapsed) and is now o's
	Renewed                  // o already held it; Expires moved on
	TakenOver                // force took it from another editor (prev)
)

// Acquire takes or renews docID's lock for o. If another editor holds it,
// Acquire is Refused (lock = the holder's) unless force is set, in which
// case o takes it over (TakenOver) and prev is the lock it replaced. A
// renewal (Renewed) keeps Since.
func (m *Manager) Acquire(docID int64, o Owner, force bool) (lock Lock, prev *Lock, out Outcome) {
	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sweep(now)
	cur, held := m.live(docID, now)
	out = Acquired
	switch {
	case held && cur.ownedBy(o):
		cur.Expires = now.Add(TTL)
		m.held[docID] = cur
		return cur, nil, Renewed
	case held && !force:
		return cur, nil, Refused
	case held:
		prev = &cur
		out = TakenOver
	}
	lock = Lock{Token: o.Token, UserID: o.UserID, Username: o.Username, Since: now, Expires: now.Add(TTL)}
	m.held[docID] = lock
	return lock, prev, out
}

// Release drops docID's lock if o holds it, and reports whether a live lock
// was released.
func (m *Manager) Release(docID int64, o Owner) bool {
	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	if l, ok := m.live(docID, now); ok && l.ownedBy(o) {
		delete(m.held, docID)
		return true
	}
	return false
}

// Drop removes docID's lock whoever holds it (the document was archived)
// and returns the live lock it removed, if any.
func (m *Manager) Drop(docID int64) (Lock, bool) {
	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.live(docID, now)
	delete(m.held, docID)
	return l, ok
}

// Get returns docID's live lock, if any.
func (m *Manager) Get(docID int64) (Lock, bool) {
	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.live(docID, now)
}

// Count is how many documents have a live lock right now (admin dashboard).
func (m *Manager) Count() int {
	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, l := range m.held {
		if now.Before(l.Expires) {
			n++
		}
	}
	return n
}

// Check reports whether o may change docID, and renews o's own lock.
//
// With a token (a save from the editor), only the editor holding the lock
// may write, so a second tab of the same user is refused too. Without one
// (sidebar move, archive, version restore from the read view) the request
// comes from no editor, so only a lock of another user blocks it. When the
// change is refused, the holder's lock is returned.
func (m *Manager) Check(docID int64, o Owner) (Lock, bool) {
	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, held := m.live(docID, now)
	if !held {
		return Lock{}, true
	}
	if o.Token == "" {
		return cur, cur.UserID == o.UserID
	}
	if !cur.ownedBy(o) {
		return cur, false
	}
	cur.Expires = now.Add(TTL)
	m.held[docID] = cur
	return cur, true
}

// ValidToken reports whether t is an acceptable lock token: 16–64 characters
// of [A-Za-z0-9_-] (the client sends 32 hex characters).
func ValidToken(t string) bool {
	if len(t) < 16 || len(t) > 64 {
		return false
	}
	for i := 0; i < len(t); i++ {
		c := t[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' && c != '_' {
			return false
		}
	}
	return true
}
