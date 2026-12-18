package totp

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"sync"
	"time"
)

// ChallengeTTL is how long a sign-in waits for its second factor.
const ChallengeTTL = 5 * time.Minute

// MaxChallengeFailures wrong codes drop a challenge.
const MaxChallengeFailures = 5

// maxChallenges caps the open challenges (each needs a correct first factor).
const maxChallenges = 20_000

// ErrBusy: too many open challenges.
var ErrBusy = errors.New("too many pending sign-ins")

// Challenge is a sign-in whose first factor passed and that waits for
// the second (in memory only: one process, like passkey ceremonies).
type Challenge struct {
	UserID int64
	// Method is the first factor (session method).
	Method string
	// Key is what the first factor named (username or email), for the
	// rate limiter and the audit log.
	Key string
	// Data is what the first factor's answer needs besides the user (e.g.
	// the magic link's response shape); opaque here.
	Data any

	failures int
	expires  time.Time
}

// Challenges holds the open challenges keyed by a random id (the
// bedocu_mfa cookie). Expired ones are swept lazily.
type Challenges struct {
	mu        sync.Mutex
	now       func() time.Time
	items     map[string]*Challenge
	lastSweep time.Time
}

// NewChallenges returns an empty store.
func NewChallenges(now func() time.Time) *Challenges {
	if now == nil {
		now = time.Now
	}
	return &Challenges{now: now, items: map[string]*Challenge{}}
}

// Put stores a challenge and returns its id.
func (c *Challenges) Put(ch Challenge) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("challenge id: %w", err)
	}
	id := base64.RawURLEncoding.EncodeToString(raw)
	now := c.now()
	ch.failures = 0
	ch.expires = now.Add(ChallengeTTL)
	c.mu.Lock()
	defer c.mu.Unlock()
	if now.Sub(c.lastSweep) > time.Minute || len(c.items) >= maxChallenges {
		c.sweepLocked(now)
	}
	if len(c.items) >= maxChallenges {
		return "", ErrBusy
	}
	c.items[id] = &ch
	return id, nil
}

// Get returns a copy of a live challenge.
func (c *Challenges) Get(id string) (Challenge, bool) {
	if id == "" {
		return Challenge{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	ch, ok := c.items[id]
	if !ok {
		return Challenge{}, false
	}
	if !c.now().Before(ch.expires) {
		delete(c.items, id)
		return Challenge{}, false
	}
	return *ch, true
}

// Fail counts a wrong code; reports whether the challenge is still open
// (false: dropped after MaxChallengeFailures).
func (c *Challenges) Fail(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch, ok := c.items[id]
	if !ok {
		return false
	}
	ch.failures++
	if ch.failures >= MaxChallengeFailures {
		delete(c.items, id)
		return false
	}
	return true
}

// Take drops a challenge once its second factor passed; false when it was
// gone already (a parallel request finished it).
func (c *Challenges) Take(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.items[id]
	delete(c.items, id)
	return ok
}

func (c *Challenges) sweepLocked(now time.Time) {
	for k, ch := range c.items {
		if !now.Before(ch.expires) {
			delete(c.items, k)
		}
	}
	c.lastSweep = now
}
