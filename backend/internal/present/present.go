// Package present holds live presentation sessions: a presenter shows a
// note as slides and followers see the presenter's current slide.
//
// One session per note, in memory only like edit locks (one process; a
// restart drops sessions that would lapse anyway). A session belongs to one
// presenter tab (a random token), renewed by a heartbeat; one not renewed
// within TTL lapses silently. Followers register with their own heartbeat
// and lapse after ViewerTTL.
package present

import (
	"slices"
	"sync"
	"time"
)

// TTL is how long a session lasts without a presenter heartbeat (30 s).
const TTL = 2 * time.Minute

// ViewerTTL is how long a follower counts without a heartbeat (30 s), like
// read view presence.
const ViewerTTL = 75 * time.Second

// MaxSlides bounds the slide count a presenter may report.
const MaxSlides = 10000

// MaxViewers bounds the follower tabs tracked per session.
const MaxViewers = 2000

// Session is a live presentation.
type Session struct {
	DocumentID int64
	Token      string
	UserID     int64
	Username   string
	Slide      int
	Slides     int
	StartedAt  time.Time
	Expires    time.Time
	// Followers is the number of distinct users following right now.
	Followers int
}

// Owner identifies the presenter tab asking.
type Owner struct {
	Token    string
	UserID   int64
	Username string
}

// Outcome is what Start did.
type Outcome int

// Outcomes of Start.
const (
	// Refused: another tab's session is live (and force could not take it).
	Refused Outcome = iota
	// Started: a new session.
	Started
	// Renewed: the same tab's heartbeat (the slide may have moved).
	Renewed
	// TakenOver: force took the same user's session from another tab.
	TakenOver
)

type viewer struct {
	userID  int64
	expires time.Time
}

type session struct {
	Session
	viewers map[string]viewer // token → follower
}

// Manager holds the sessions of all notes. Use New.
type Manager struct {
	mu        sync.Mutex
	sessions  map[int64]*session
	now       func() time.Time
	lastSweep time.Time
}

// New returns an empty Manager.
func New() *Manager { return NewWithClock(time.Now) }

// NewWithClock is New with a custom clock (tests).
func NewWithClock(now func() time.Time) *Manager {
	return &Manager{sessions: map[int64]*session{}, now: now}
}

// live returns docID's session unless it lapsed (a lapsed one is dropped).
// m.mu must be held.
func (m *Manager) live(docID int64, now time.Time) *session {
	s := m.sessions[docID]
	if s == nil {
		return nil
	}
	if !now.Before(s.Expires) {
		delete(m.sessions, docID)
		return nil
	}
	return s
}

// sweep drops lapsed sessions at most once per TTL. m.mu must be held.
func (m *Manager) sweep(now time.Time) {
	if now.Sub(m.lastSweep) < TTL {
		return
	}
	m.lastSweep = now
	for id, s := range m.sessions {
		if !now.Before(s.Expires) {
			delete(m.sessions, id)
		}
	}
}

// followers drops lapsed viewers and returns the distinct users following.
func (s *session) followers(now time.Time) []int64 {
	var ids []int64
	for t, v := range s.viewers {
		if !now.Before(v.expires) {
			delete(s.viewers, t)
			continue
		}
		if !slices.Contains(ids, v.userID) {
			ids = append(ids, v.userID)
		}
	}
	slices.Sort(ids)
	return ids
}

func (s *session) snapshot(now time.Time) Session {
	out := s.Session
	out.Followers = len(s.followers(now))
	return out
}

// Get returns docID's live session.
func (m *Manager) Get(docID int64) (Session, bool) {
	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.live(docID, now)
	if s == nil {
		return Session{}, false
	}
	return s.snapshot(now), true
}

// StartResult is the answer of Start.
type StartResult struct {
	// Session is the live session: o's on success, the other tab's when
	// Refused.
	Session Session
	Outcome Outcome
	// SlideChanged: a renewal moved the slide (or the slide count).
	SlideChanged bool
	// Followers are the distinct users following (for presentation.slide).
	Followers []int64
}

// Start starts, renews or moves o's session on docID. Another tab's live
// session refuses, unless force and it belongs to the same user (a takeover
// keeps the followers). slide and slides are checked by the caller.
func (m *Manager) Start(docID int64, o Owner, slide, slides int, force bool) StartResult {
	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sweep(now)
	s := m.live(docID, now)
	switch {
	case s == nil:
		s = &session{
			Session: Session{
				DocumentID: docID, Token: o.Token, UserID: o.UserID, Username: o.Username,
				Slide: slide, Slides: slides, StartedAt: now, Expires: now.Add(TTL),
			},
			viewers: map[string]viewer{},
		}
		m.sessions[docID] = s
		return StartResult{Session: s.snapshot(now), Outcome: Started}
	case s.Token == o.Token && s.UserID == o.UserID:
		changed := s.Slide != slide || s.Slides != slides
		s.Slide, s.Slides, s.Expires = slide, slides, now.Add(TTL)
		f := s.followers(now)
		out := s.Session
		out.Followers = len(f)
		return StartResult{Session: out, Outcome: Renewed, SlideChanged: changed, Followers: f}
	case force && s.UserID == o.UserID:
		s.Token, s.Username = o.Token, o.Username
		s.Slide, s.Slides, s.StartedAt, s.Expires = slide, slides, now, now.Add(TTL)
		f := s.followers(now)
		out := s.Session
		out.Followers = len(f)
		return StartResult{Session: out, Outcome: TakenOver, Followers: f}
	}
	return StartResult{Session: s.snapshot(now), Outcome: Refused}
}

// End ends docID's session if it belongs to the tab (token, userID).
// It returns the ended session.
func (m *Manager) End(docID int64, token string, userID int64) (Session, bool) {
	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.live(docID, now)
	if s == nil || s.Token != token || s.UserID != userID {
		return Session{}, false
	}
	delete(m.sessions, docID)
	return s.snapshot(now), true
}

// Follow registers (or renews) a follower tab of docID's session and
// returns the session; ok is false when none is live. A token stays bound
// to the user who first sent it.
func (m *Manager) Follow(docID int64, token string, userID int64) (Session, bool) {
	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sweep(now)
	s := m.live(docID, now)
	if s == nil {
		return Session{}, false
	}
	v, known := s.viewers[token]
	if known && v.userID != userID {
		return s.snapshot(now), true
	}
	if !known && len(s.viewers) >= MaxViewers {
		s.followers(now) // drop lapsed ones first
		if len(s.viewers) >= MaxViewers {
			return s.snapshot(now), true
		}
	}
	s.viewers[token] = viewer{userID: userID, expires: now.Add(ViewerTTL)}
	return s.snapshot(now), true
}

// Unfollow drops a follower tab.
func (m *Manager) Unfollow(docID int64, token string, userID int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.sessions[docID]; s != nil {
		if v, ok := s.viewers[token]; ok && v.userID == userID {
			delete(s.viewers, token)
		}
	}
}
