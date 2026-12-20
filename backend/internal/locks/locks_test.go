package locks

import (
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newTest() (*Manager, *clock) {
	c := &clock{t: time.UnixMilli(1_700_000_000_000)}
	return NewWithClock(c.now), c
}

var (
	ana1 = Owner{Token: "ana-tab-1-aaaaaaaaaa", UserID: 1, Username: "ana"}
	ana2 = Owner{Token: "ana-tab-2-bbbbbbbbbb", UserID: 1, Username: "ana"}
	bob  = Owner{Token: "bob-tab-1-cccccccccc", UserID: 2, Username: "bob"}
)

func TestAcquire(t *testing.T) {
	m, c := newTest()
	l, prev, out := m.Acquire(7, ana1, false)
	if out != Acquired || prev != nil || l.Username != "ana" {
		t.Fatalf("first acquire: %+v %v %v", l, prev, out)
	}
	since := l.Since

	// Renewal keeps Since and extends Expires.
	c.t = c.t.Add(time.Minute)
	l, _, out = m.Acquire(7, ana1, false)
	if out != Renewed || !l.Since.Equal(since) || !l.Expires.Equal(c.t.Add(TTL)) {
		t.Fatalf("renew: %+v %v", l, out)
	}

	// Another tab of the same user and another user are refused.
	for _, o := range []Owner{ana2, bob} {
		if l, _, out := m.Acquire(7, o, false); out != Refused || l.Token != ana1.Token {
			t.Fatalf("%s acquire: got %+v out=%v", o.Token, l, out)
		}
	}
	// A matching token of another user doesn't count as the holder.
	if _, _, out := m.Acquire(7, Owner{Token: ana1.Token, UserID: 2}, false); out != Refused {
		t.Fatal("token of another user accepted")
	}

	// Takeover.
	l, prev, out = m.Acquire(7, bob, true)
	if out != TakenOver || prev == nil || prev.Username != "ana" || l.Username != "bob" || !l.Since.Equal(c.t) {
		t.Fatalf("takeover: %+v %+v %v", l, prev, out)
	}

	// Lapse: after TTL without a heartbeat anyone may take it.
	c.t = c.t.Add(TTL)
	if _, ok := m.Get(7); ok {
		t.Fatal("lock still live after TTL")
	}
	if _, prev, out := m.Acquire(7, ana1, false); out != Acquired || prev != nil {
		t.Fatalf("acquire after lapse: %v %v", prev, out)
	}
}

func TestReleaseAndDrop(t *testing.T) {
	m, _ := newTest()
	m.Acquire(1, ana1, false)
	if m.Release(1, bob) { // not the holder: no-op
		t.Fatal("release by someone else reported true")
	}
	if _, ok := m.Get(1); !ok {
		t.Fatal("released by someone else")
	}
	if !m.Release(1, ana1) {
		t.Fatal("release reported false")
	}
	if _, ok := m.Get(1); ok {
		t.Fatal("not released")
	}
	if m.Release(1, ana1) {
		t.Fatal("second release reported true")
	}
	m.Acquire(1, ana1, false)
	if l, ok := m.Drop(1); !ok || l.Token != ana1.Token {
		t.Fatalf("drop: %+v %v", l, ok)
	}
	if _, ok := m.Get(1); ok {
		t.Fatal("not dropped")
	}
	if _, ok := m.Drop(1); ok {
		t.Fatal("drop of nothing reported true")
	}
}

func TestCheck(t *testing.T) {
	m, c := newTest()
	tests := []struct {
		name string
		o    Owner
		want bool
	}{
		{"holder", ana1, true},
		{"same user, other tab", ana2, false},
		{"same user, no editor", Owner{UserID: 1}, true},
		{"other user", bob, false},
		{"other user, no editor", Owner{UserID: 2}, false},
	}
	m.Acquire(3, ana1, false)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l, ok := m.Check(3, tt.o)
			if ok != tt.want {
				t.Fatalf("Check = %v, want %v", ok, tt.want)
			}
			if !ok && l.Username != "ana" {
				t.Fatalf("holder = %+v", l)
			}
		})
	}
	if _, ok := m.Check(99, bob); !ok {
		t.Fatal("unlocked document refused")
	}

	// The holder's save renews the lock.
	c.t = c.t.Add(TTL - time.Second)
	m.Check(3, ana1)
	c.t = c.t.Add(time.Minute)
	if _, ok := m.Get(3); !ok {
		t.Fatal("save did not renew the lock")
	}
}

func TestSweep(t *testing.T) {
	m, c := newTest()
	m.Acquire(1, ana1, false)
	m.Acquire(2, bob, false)
	c.t = c.t.Add(2 * TTL)
	m.Acquire(3, ana1, false)
	if n := len(m.held); n != 1 {
		t.Fatalf("held after sweep = %d, want 1", n)
	}
}

func TestValidToken(t *testing.T) {
	for tok, want := range map[string]bool{
		"0123456789abcdef0123456789abcdef": true,
		"short":                            false,
		"has space 0123456789abcdef":       false,
		"Ab-_0123456789xyz":                true,
		string(make([]byte, 65)):           false,
	} {
		if got := ValidToken(tok); got != want {
			t.Errorf("ValidToken(%q) = %v, want %v", tok, got, want)
		}
	}
}

func TestCount(t *testing.T) {
	m, c := newTest()
	if n := m.Count(); n != 0 {
		t.Fatalf("empty: %d", n)
	}
	m.Acquire(1, ana1, false)
	c.t = c.t.Add(time.Minute)
	m.Acquire(2, bob, false)
	if n := m.Count(); n != 2 {
		t.Fatalf("two locks: %d", n)
	}
	// The first lapses, the second is still live.
	c.t = c.t.Add(TTL - 30*time.Second)
	if n := m.Count(); n != 1 {
		t.Fatalf("after one lapsed: %d", n)
	}
	m.Release(2, bob)
	if n := m.Count(); n != 0 {
		t.Fatalf("after release: %d", n)
	}
}
