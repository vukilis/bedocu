package insights

import (
	"cmp"
	"slices"
	"strings"
	"sync"
	"time"
)

// PresenceTTL is how long a read view counts as open without a heartbeat.
// The client beats every 30 s; a background tab whose timers are throttled
// to once a minute still stays online.
const PresenceTTL = 75 * time.Second

// MaxGuestsPerDocument caps the guests (public share page viewers) tracked
// per note, so an anonymous client can't grow the map without bound.
const MaxGuestsPerDocument = 500

// guestPrefix marks a guest's token in the per-note map; user tokens can't
// contain ':' (locks.ValidToken), so the two never collide.
const guestPrefix = "g:"

// OnlineUser is a user who has the note open right now (ID 0 = a guest).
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

// presenceState is what presence.changed is about: the distinct online
// users (sorted) and the guest count of a note.
type presenceState struct {
	users  []int64
	guests int
}

func (a presenceState) equal(b presenceState) bool {
	return a.guests == b.guests && slices.Equal(a.users, b.users)
}

// state returns documentID's live state. p.mu must be held.
func (p *presence) state(documentID int64, now time.Time) presenceState {
	var st presenceState
	for t, e := range p.docs[documentID] {
		if !now.Before(e.expires) {
			continue
		}
		if e.user.ID == 0 && strings.HasPrefix(t, guestPrefix) {
			st.guests++
			continue
		}
		if !slices.Contains(st.users, e.user.ID) {
			st.users = append(st.users, e.user.ID)
		}
	}
	slices.Sort(st.users)
	return st
}

// Touch marks the read view token of user u as open on documentID (a
// heartbeat). The caller checks access and that u has viewer insights on.
// changed reports whether the note's online users changed (u came online).
func (s *Service) Touch(documentID int64, token string, u OnlineUser) (changed bool) {
	now := s.now()
	p := &s.presence
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sweep(now)
	before := p.state(documentID, now)
	defer func() { changed = !before.equal(p.state(documentID, now)) }()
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
	return
}

// Leave drops the read view token of userID from documentID (the view
// closed). changed reports whether the note's online users changed.
func (s *Service) Leave(documentID int64, token string, userID int64) (changed bool) {
	now := s.now()
	p := &s.presence
	p.mu.Lock()
	defer p.mu.Unlock()
	before := p.state(documentID, now)
	defer func() { changed = !before.equal(p.state(documentID, now)) }()
	if e, ok := p.docs[documentID][token]; ok && e.user.ID == userID {
		delete(p.docs[documentID], token)
		if len(p.docs[documentID]) == 0 {
			delete(p.docs, documentID)
		}
	}
	return
}

// TouchGuest marks a public share page (a guest, no account) as open on
// documentID. The caller resolved a live share link for it. New guests past
// MaxGuestsPerDocument are not tracked. changed reports whether the guest
// count changed.
func (s *Service) TouchGuest(documentID int64, token string) (changed bool) {
	now := s.now()
	p := &s.presence
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sweep(now)
	before := p.state(documentID, now)
	defer func() { changed = !before.equal(p.state(documentID, now)) }()
	if p.docs == nil {
		p.docs = make(map[int64]map[string]presenceEntry)
	}
	m := p.docs[documentID]
	if m == nil {
		m = make(map[string]presenceEntry)
		p.docs[documentID] = m
	}
	key := guestPrefix + token
	if _, ok := m[key]; !ok && countGuests(m, now) >= MaxGuestsPerDocument {
		return
	}
	m[key] = presenceEntry{expires: now.Add(PresenceTTL)}
	return
}

// LeaveGuest drops a guest's token from documentID (the share page
// closed). changed reports whether the guest count changed.
func (s *Service) LeaveGuest(documentID int64, token string) (changed bool) {
	now := s.now()
	p := &s.presence
	p.mu.Lock()
	defer p.mu.Unlock()
	before := p.state(documentID, now)
	defer func() { changed = !before.equal(p.state(documentID, now)) }()
	delete(p.docs[documentID], guestPrefix+token)
	if len(p.docs[documentID]) == 0 {
		delete(p.docs, documentID)
	}
	return
}

// Guests returns how many guests have documentID open on its public share page.
func (s *Service) Guests(documentID int64) int {
	now := s.now()
	p := &s.presence
	p.mu.Lock()
	defer p.mu.Unlock()
	return countGuests(p.docs[documentID], now)
}

func countGuests(m map[string]presenceEntry, now time.Time) int {
	n := 0
	for t, e := range m {
		if e.user.ID == 0 && strings.HasPrefix(t, guestPrefix) && now.Before(e.expires) {
			n++
		}
	}
	return n
}

// LeaveAll takes userID offline everywhere (they turned viewer insights
// off) and returns the notes where they were online.
func (s *Service) LeaveAll(userID int64) (changed []int64) {
	now := s.now()
	p := &s.presence
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, m := range p.docs {
		online := false
		for t, e := range m {
			if e.user.ID == userID {
				online = online || now.Before(e.expires)
				delete(m, t)
			}
		}
		if online {
			changed = append(changed, id)
		}
		if len(m) == 0 {
			delete(p.docs, id)
		}
	}
	return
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
		if e.user.ID == 0 {
			continue // a guest (Guests)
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
