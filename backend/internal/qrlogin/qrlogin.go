// Package qrlogin holds pending QR sign-in requests (v5.1.0): the login page
// starts one and shows its URL as a QR code, a signed-in device scans it and
// approves or denies, and the waiting browser polls until it is signed in.
// Requests live in memory only (one process, like edit locks): they expire
// after TTL, are single use and capped in number.
package qrlogin

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// TTL is how long a started request can be scanned, approved and polled.
const TTL = 2 * time.Minute

// MaxPending caps the open requests (starts need no session; the per-IP
// limit keeps one client far below this).
const MaxPending = 10_000

// sweepEvery is how often a Start sweeps expired requests.
const sweepEvery = time.Minute

// Status is the state of a request.
type Status string

// Request states; Expired is only ever answered, never stored.
const (
	StatusPending  Status = "pending"
	StatusScanned  Status = "scanned"
	StatusApproved Status = "approved"
	StatusDenied   Status = "denied"
	StatusExpired  Status = "expired"
)

var (
	// ErrBusy: too many open requests.
	ErrBusy = errors.New("qrlogin: too many pending requests")
	// ErrNotFound: the request is unknown, expired, used or decided.
	ErrNotFound = errors.New("qrlogin: request not found")
)

// Info describes the browser that asks to be signed in.
type Info struct {
	IP       string
	Browser  string
	OS       string
	Location string // "" when unknown
}

// Request is a snapshot of one pending request.
type Request struct {
	Info
	ID        string
	CreatedAt time.Time
	ExpiresAt time.Time
	Status    Status
	// UserID and SessionID: the approving user and the session they
	// approved from (0 until approved).
	UserID    int64
	SessionID int64
}

type entry struct {
	Request
	secretHash [sha256.Size]byte
}

// Store holds the pending requests. The zero value is not usable; use New.
type Store struct {
	mu        sync.Mutex
	now       func() time.Time
	items     map[string]*entry
	lastSweep time.Time
}

// New returns an empty store; now nil = time.Now.
func New(now func() time.Time) *Store {
	if now == nil {
		now = time.Now
	}
	return &Store{now: now, items: map[string]*entry{}}
}

// Start opens a request for the browser described by info. It returns the
// request and the browser key (id "." secret) for its cookie.
func (s *Store) Start(info Info) (Request, string, error) {
	id, err := randomToken()
	if err != nil {
		return Request{}, "", err
	}
	secret, err := randomToken()
	if err != nil {
		return Request{}, "", err
	}
	now := s.now()
	e := &entry{
		Request:    Request{Info: info, ID: id, CreatedAt: now, ExpiresAt: now.Add(TTL), Status: StatusPending},
		secretHash: sha256.Sum256([]byte(secret)),
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.Sub(s.lastSweep) >= sweepEvery || len(s.items) >= MaxPending {
		s.sweepLocked(now)
	}
	if len(s.items) >= MaxPending {
		return Request{}, "", ErrBusy
	}
	s.items[id] = e
	return e.Request, id + "." + secret, nil
}

// Cancel drops the request of a browser key (a new start replaces it).
func (s *Store) Cancel(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.byKeyLocked(key); e != nil {
		delete(s.items, e.ID)
	}
}

// Poll answers the status of the browser key's request. Approved and denied
// are answered once (the request is gone afterwards); approved carries the
// request with the approving user. Unknown keys and expired requests answer
// StatusExpired.
func (s *Store) Poll(key string) (Request, Status) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.byKeyLocked(key)
	if e == nil {
		return Request{}, StatusExpired
	}
	if !s.liveLocked(e) {
		delete(s.items, e.ID)
		return Request{}, StatusExpired
	}
	if e.Status == StatusApproved || e.Status == StatusDenied {
		delete(s.items, e.ID)
	}
	return e.Request, e.Status
}

// Scan returns a pending request for the approving device and marks it
// scanned; ErrNotFound when it is unknown, expired, approved or denied.
func (s *Store) Scan(id string) (Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, err := s.openLocked(id)
	if err != nil {
		return Request{}, err
	}
	e.Status = StatusScanned
	return e.Request, nil
}

// Approve lets the waiting browser sign in as userID (approved from session
// sessionID).
func (s *Store) Approve(id string, userID, sessionID int64) (Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, err := s.openLocked(id)
	if err != nil {
		return Request{}, err
	}
	e.Status, e.UserID, e.SessionID = StatusApproved, userID, sessionID
	return e.Request, nil
}

// Deny refuses the request; the waiting browser is told once.
func (s *Store) Deny(id string) (Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, err := s.openLocked(id)
	if err != nil {
		return Request{}, err
	}
	e.Status = StatusDenied
	return e.Request, nil
}

// Len is the number of stored requests (expired ones included until swept).
func (s *Store) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.items)
}

// openLocked is a live request still waiting for a decision.
func (s *Store) openLocked(id string) (*entry, error) {
	e, ok := s.items[id]
	if !ok {
		return nil, ErrNotFound
	}
	if !s.liveLocked(e) {
		delete(s.items, id)
		return nil, ErrNotFound
	}
	if e.Status != StatusPending && e.Status != StatusScanned {
		return nil, ErrNotFound
	}
	return e, nil
}

func (s *Store) liveLocked(e *entry) bool { return s.now().Before(e.ExpiresAt) }

// byKeyLocked finds the request of a browser key, comparing the secret's
// hash in constant time.
func (s *Store) byKeyLocked(key string) *entry {
	id, secret, ok := strings.Cut(key, ".")
	if !ok || id == "" || secret == "" {
		return nil
	}
	e, ok := s.items[id]
	if !ok {
		return nil
	}
	h := sha256.Sum256([]byte(secret))
	if subtle.ConstantTimeCompare(h[:], e.secretHash[:]) != 1 {
		return nil
	}
	return e
}

func (s *Store) sweepLocked(now time.Time) {
	for id, e := range s.items {
		if !now.Before(e.ExpiresAt) {
			delete(s.items, id)
		}
	}
	s.lastSweep = now
}

// randomToken is 32 random bytes, base64url without padding.
func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("qrlogin token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
