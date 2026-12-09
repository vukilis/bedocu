package insights

import (
	"cmp"
	"slices"
	"sync"
	"time"
)

// PresenceTTL is how long a read view counts as open without a heartbeat.
// The client beats every 30 s; a background tab whose timers are throttled
// to once a minute still stays online.
const PresenceTTL = 75 * time.Second

// OnlineUser is a user who has the note open right now.
type OnlineUser struct {
	ID       int64
	Username string
}

type presenceEntry struct {
	user    OnlineUser
	expires time.Time
}

// presence holds who has which note's read view open: in memory only, like
// edit locks (one process; a restart drops entries that lapse anyway). An
// entry belongs to one open read view (a random token per view), so closing
// one tab doesn't take a user offline while another tab still shows the note.
type presence struct {
	mu        sync.Mutex
	docs      map[int64]map[string]presenceEntry // document → token → entry
	lastSweep time.Time
}

// Touch marks the read view token of user u as open on documentID (a
// heartbeat). The caller checks access and that u has viewer insights on.
func (s *Service) Touch(documentID int64, token string, u OnlineUser) {
	now := s.now()
	p := &s.presence
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sweep(now)
	if p.docs == nil {
		p.docs = make(map[int64]map[string]presenceEntry)
	}
	m := p.docs[documentID]
	if m == nil {
		m = make(map[string]presenceEntry)
		p.docs[documentID] = m
	}
	// A token is bound to the user who first sent it.
	if e, ok := m[token]; ok && e.user.ID != u.ID {
		return
	}
	m[token] = presenceEntry{user: u, expires: now.Add(PresenceTTL)}
}

// Leave drops the read view token of userID from documentID (the view closed).
func (s *Service) Leave(documentID int64, token string, userID int64) {
	p := &s.presence
	p.mu.Lock()
	defer p.mu.Unlock()
	if e, ok := p.docs[documentID][token]; ok && e.user.ID == userID {
		delete(p.docs[documentID], token)
		if len(p.docs[documentID]) == 0 {
			delete(p.docs, documentID)
		}
	}
}

// LeaveAll takes userID offline everywhere (they turned viewer insights off).
func (s *Service) LeaveAll(userID int64) {
	p := &s.presence
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, m := range p.docs {
		for t, e := range m {
			if e.user.ID == userID {
				delete(m, t)
			}
		}
		if len(m) == 0 {
			delete(p.docs, id)
		}
	}
}

// Online returns the users who have documentID open, once each, by username.
func (s *Service) Online(documentID int64) []OnlineUser {
	now := s.now()
	p := &s.presence
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []OnlineUser
	for t, e := range p.docs[documentID] {
		if !now.Before(e.expires) {
			delete(p.docs[documentID], t)
			continue
		}
		if !slices.ContainsFunc(out, func(o OnlineUser) bool { return o.ID == e.user.ID }) {
			out = append(out, e.user)
		}
	}
	if len(p.docs[documentID]) == 0 {
		delete(p.docs, documentID)
	}
	slices.SortFunc(out, func(a, b OnlineUser) int {
		return cmp.Or(cmp.Compare(a.Username, b.Username), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// sweep drops lapsed entries of notes nobody asked about again, at most once
// per PresenceTTL. p.mu must be held.
func (p *presence) sweep(now time.Time) {
	if now.Sub(p.lastSweep) < PresenceTTL {
		return
	}
	p.lastSweep = now
	for id, m := range p.docs {
		for t, e := range m {
			if !now.Before(e.expires) {
				delete(m, t)
			}
		}
		if len(m) == 0 {
			delete(p.docs, id)
		}
	}
}
