package present

import (
	"slices"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }
func newManager() (*Manager, *clock) {
	c := &clock{t: time.UnixMilli(1_000_000)}
	return NewWithClock(c.now), c
}
func owner(tok string, uid int64) Owner { return Owner{Token: tok, UserID: uid, Username: "u"} }

func TestStartRenewTakeover(t *testing.T) {
	m, c := newManager()
	r := m.Start(1, owner("tab-a", 1), 0, 5, false)
	if r.Outcome != Started || r.Session.Slide != 0 || r.Session.Slides != 5 {
		t.Fatalf("start %+v", r)
	}
	r = m.Start(1, owner("tab-a", 1), 0, 5, false)
	if r.Outcome != Renewed || r.SlideChanged {
		t.Fatalf("heartbeat %+v", r)
	}
	r = m.Start(1, owner("tab-a", 1), 2, 5, false)
	if r.Outcome != Renewed || !r.SlideChanged || r.Session.Slide != 2 {
		t.Fatalf("move %+v", r)
	}
	// Another user: refused, even with force.
	for _, force := range []bool{false, true} {
		if r = m.Start(1, owner("tab-b", 2), 0, 5, force); r.Outcome != Refused || r.Session.UserID != 1 {
			t.Fatalf("other user force=%v: %+v", force, r)
		}
	}
	// Same user, other tab: refused without force, taken over with it.
	if r = m.Start(1, owner("tab-c", 1), 0, 5, false); r.Outcome != Refused {
		t.Fatalf("same user without force: %+v", r)
	}
	m.Follow(1, "viewer-1", 2)
	r = m.Start(1, owner("tab-c", 1), 3, 5, true)
	if r.Outcome != TakenOver || r.Session.Token != "tab-c" || r.Session.Followers != 1 {
		t.Fatalf("takeover %+v", r)
	}
	// The old tab can't end it any more.
	if _, ok := m.End(1, "tab-a", 1); ok {
		t.Fatal("old tab ended the session")
	}
	// Lapse after TTL: a new presenter starts.
	c.advance(TTL)
	if _, ok := m.Get(1); ok {
		t.Fatal("session outlived TTL")
	}
	if r = m.Start(1, owner("tab-b", 2), 0, 1, false); r.Outcome != Started {
		t.Fatalf("after lapse %+v", r)
	}
	if s, ok := m.End(1, "tab-b", 2); !ok || s.UserID != 2 {
		t.Fatalf("end %+v %v", s, ok)
	}
	if _, ok := m.Get(1); ok {
		t.Fatal("session left after End")
	}
}

func TestFollowers(t *testing.T) {
	m, c := newManager()
	if _, ok := m.Follow(1, "v1", 2); ok {
		t.Fatal("followed a note without a session")
	}
	m.Start(1, owner("p", 1), 0, 3, false)
	m.Follow(1, "v1", 2)
	m.Follow(1, "v2", 2) // second tab of the same user
	s, ok := m.Follow(1, "v3", 3)
	if !ok || s.Followers != 2 {
		t.Fatalf("followers %+v", s)
	}
	// A token stays bound to its first user.
	if s, _ = m.Follow(1, "v3", 4); s.Followers != 2 {
		t.Fatalf("stolen token counted: %+v", s)
	}
	r := m.Start(1, owner("p", 1), 1, 3, false)
	if !slices.Equal(r.Followers, []int64{2, 3}) {
		t.Fatalf("slide followers %v", r.Followers)
	}
	m.Unfollow(1, "v3", 3)
	m.Unfollow(1, "v1", 99) // not the owner: ignored
	if s, _ = m.Get(1); s.Followers != 1 {
		t.Fatalf("after unfollow %+v", s)
	}
	// Followers lapse after ViewerTTL while the presenter keeps beating.
	c.advance(ViewerTTL)
	if r = m.Start(1, owner("p", 1), 1, 3, false); len(r.Followers) != 0 || r.Session.Followers != 0 {
		t.Fatalf("lapsed followers %+v", r)
	}
}

func TestSweep(t *testing.T) {
	m, c := newManager()
	m.Start(1, owner("p", 1), 0, 1, false)
	m.Start(2, owner("p", 1), 0, 1, false)
	c.advance(TTL + time.Second)
	m.Start(3, owner("p", 1), 0, 1, false) // sweeps 1 and 2
	if n := len(m.sessions); n != 1 {
		t.Fatalf("%d sessions after sweep, want 1", n)
	}
}
