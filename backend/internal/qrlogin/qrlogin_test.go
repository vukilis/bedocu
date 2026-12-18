package qrlogin

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func newStore() (*Store, *clock) {
	c := &clock{t: time.UnixMilli(1_700_000_000_000)}
	return New(c.now), c
}

func start(t *testing.T, s *Store) (Request, string) {
	t.Helper()
	req, key, err := s.Start(Info{IP: "192.0.2.1", Browser: "Firefox", OS: "Linux"})
	if err != nil {
		t.Fatal(err)
	}
	return req, key
}

func TestApproveFlow(t *testing.T) {
	s, c := newStore()
	req, key := start(t, s)
	if len(req.ID) != 43 || !strings.HasPrefix(key, req.ID+".") || req.Status != StatusPending {
		t.Fatalf("start = %+v %q", req, key)
	}
	if !req.ExpiresAt.Equal(req.CreatedAt.Add(TTL)) {
		t.Errorf("expires = %v", req.ExpiresAt)
	}
	if _, st := s.Poll(key); st != StatusPending {
		t.Errorf("poll = %s", st)
	}
	got, err := s.Scan(req.ID)
	if err != nil || got.Status != StatusScanned || got.Browser != "Firefox" {
		t.Fatalf("scan = %+v %v", got, err)
	}
	if _, st := s.Poll(key); st != StatusScanned {
		t.Errorf("poll = %s", st)
	}
	c.add(time.Minute)
	if _, err := s.Approve(req.ID, 7, 9); err != nil {
		t.Fatal(err)
	}
	// Decided: no second decision, no scan.
	if _, err := s.Deny(req.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deny after approve = %v", err)
	}
	if _, err := s.Scan(req.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("scan after approve = %v", err)
	}
	r, st := s.Poll(key)
	if st != StatusApproved || r.UserID != 7 || r.SessionID != 9 {
		t.Fatalf("poll = %s %+v", st, r)
	}
	// Single use.
	if _, st := s.Poll(key); st != StatusExpired {
		t.Errorf("second poll = %s", st)
	}
	if s.Len() != 0 {
		t.Errorf("len = %d", s.Len())
	}
}

func TestDeny(t *testing.T) {
	s, _ := newStore()
	req, key := start(t, s)
	if _, err := s.Deny(req.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Approve(req.ID, 1, 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("approve after deny = %v", err)
	}
	if _, st := s.Poll(key); st != StatusDenied {
		t.Errorf("poll = %s", st)
	}
	if _, st := s.Poll(key); st != StatusExpired {
		t.Errorf("second poll = %s", st)
	}
}

func TestExpiry(t *testing.T) {
	s, c := newStore()
	req, key := start(t, s)
	c.add(TTL)
	if _, err := s.Scan(req.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("scan = %v", err)
	}
	req, key2 := start(t, s)
	if _, err := s.Approve(req.ID, 1, 1); err != nil {
		t.Fatal(err)
	}
	c.add(TTL)
	if _, st := s.Poll(key2); st != StatusExpired {
		t.Errorf("approved but expired = %s", st)
	}
	if _, st := s.Poll(key); st != StatusExpired {
		t.Errorf("poll = %s", st)
	}
}

func TestKeys(t *testing.T) {
	s, _ := newStore()
	req, key := start(t, s)
	id, _, _ := strings.Cut(key, ".")
	for _, k := range []string{"", req.ID, id + ".", id + ".wrong", "x." + strings.Repeat("a", 43), "nodot"} {
		if _, st := s.Poll(k); st != StatusExpired {
			t.Errorf("poll(%q) = %s", k, st)
		}
	}
	// A wrong key does not drop the request.
	if _, st := s.Poll(key); st != StatusPending {
		t.Errorf("poll = %s", st)
	}
	s.Cancel(id + ".wrong")
	if s.Len() != 1 {
		t.Fatal("cancel with a wrong secret removed the request")
	}
	s.Cancel(key)
	if _, err := s.Scan(req.ID); !errors.Is(err, ErrNotFound) || s.Len() != 0 {
		t.Errorf("after cancel: %v len %d", err, s.Len())
	}
}

func TestCapAndSweep(t *testing.T) {
	s, c := newStore()
	for range MaxPending {
		start(t, s)
	}
	if _, _, err := s.Start(Info{}); !errors.Is(err, ErrBusy) {
		t.Fatalf("over cap = %v", err)
	}
	c.add(TTL)
	if _, _, err := s.Start(Info{}); err != nil {
		t.Fatalf("after expiry = %v", err)
	}
	if s.Len() != 1 {
		t.Errorf("len after sweep = %d", s.Len())
	}
	// The periodic sweep also runs below the cap.
	c.add(TTL)
	start(t, s)
	if s.Len() != 1 {
		t.Errorf("len after periodic sweep = %d", s.Len())
	}
}
