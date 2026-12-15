package passkeys

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
)

// CeremonyTTL is how long a started registration or sign-in stays valid.
const CeremonyTTL = 5 * time.Minute

// maxCeremonies caps the open ceremonies (sign-in starts need no session;
// the per-IP limit keeps one client far below this).
const maxCeremonies = 20_000

type ceremonyKind int

const (
	kindRegister ceremonyKind = iota + 1
	kindLogin
)

// ceremony is the state between a start and its finish.
type ceremony struct {
	kind    ceremonyKind
	userID  int64 // registering user; 0 for sign-in
	data    webauthn.SessionData
	expires time.Time
}

// ceremonies holds the open ceremonies in memory, keyed by a random id (the
// bedocu_wa cookie). Expired ones are swept lazily.
type ceremonies struct {
	mu        sync.Mutex
	now       func() time.Time
	items     map[string]ceremony
	lastSweep time.Time
}

func newCeremonies(now func() time.Time) *ceremonies {
	return &ceremonies{now: now, items: map[string]ceremony{}}
}

// put stores a ceremony and returns its key.
func (c *ceremonies) put(cer ceremony) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("ceremony key: %w", err)
	}
	key := base64.RawURLEncoding.EncodeToString(raw)
	now := c.now()
	cer.expires = now.Add(CeremonyTTL)
	c.mu.Lock()
	defer c.mu.Unlock()
	if now.Sub(c.lastSweep) > time.Minute || len(c.items) >= maxCeremonies {
		c.sweepLocked(now)
	}
	if len(c.items) >= maxCeremonies {
		return "", ErrBusy
	}
	c.items[key] = cer
	return key, nil
}

// take removes and returns a live ceremony of the kind (single use).
func (c *ceremonies) take(key string, kind ceremonyKind) (ceremony, bool) {
	if key == "" {
		return ceremony{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	cer, ok := c.items[key]
	if !ok {
		return ceremony{}, false
	}
	delete(c.items, key)
	if cer.kind != kind || !c.now().Before(cer.expires) {
		return ceremony{}, false
	}
	return cer, true
}

func (c *ceremonies) sweepLocked(now time.Time) {
	for k, cer := range c.items {
		if !now.Before(cer.expires) {
			delete(c.items, k)
		}
	}
	c.lastSweep = now
}
