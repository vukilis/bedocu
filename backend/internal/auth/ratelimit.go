package auth

import (
	"context"
	"strings"
	"sync"
	"time"
)

// LoginWindow is the default rate-limit window for login attempts.
const LoginWindow = 15 * time.Minute

// defaultMaxLimiterKeys bounds limiter memory (~100 B per key).
const defaultMaxLimiterKeys = 50_000

type bucket struct {
	count int
	reset time.Time // end of the current window
}

// LoginLimiter is an in-memory fixed-window limiter keyed by client IP and by
// lowercased username. An attempt is reserved before the password check (so
// parallel requests cannot slip past the limit); a successful login refunds
// the IP reservation and clears the username bucket, so effectively only
// failed attempts count.
type LoginLimiter struct {
	max     int
	window  time.Duration
	maxKeys int
	now     func() time.Time

	mu    sync.Mutex
	ip    map[string]*bucket
	users map[string]*bucket
}

// NewLoginLimiter returns a limiter allowing max attempts per window per IP
// and per username. max <= 0 disables limiting.
func NewLoginLimiter(maxAttempts int, window time.Duration, now func() time.Time) *LoginLimiter {
	if now == nil {
		now = time.Now
	}
	return &LoginLimiter{
		max:     maxAttempts,
		window:  window,
		maxKeys: defaultMaxLimiterKeys,
		now:     now,
		ip:      make(map[string]*bucket),
		users:   make(map[string]*bucket),
	}
}

// Reserve records an attempt for ip and username. If either is over the
// limit it returns allowed=false and the time until the blocking window
// resets; nothing is recorded in that case.
func (l *LoginLimiter) Reserve(ip, username string) (allowed bool, retryAfter time.Duration) {
	if l.max <= 0 {
		return true, 0
	}
	user := normalizeUsername(username)
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()

	bi := l.get(l.ip, ip, now)
	bu := l.get(l.users, user, now)
	if bi.count >= l.max || bu.count >= l.max {
		var wait time.Duration
		if bi.count >= l.max {
			wait = bi.reset.Sub(now)
		}
		if bu.count >= l.max {
			wait = max(wait, bu.reset.Sub(now))
		}
		return false, max(wait, time.Second)
	}
	bi.count++
	bu.count++
	return true, 0
}

// Success clears the username bucket and refunds the IP reservation.
func (l *LoginLimiter) Success(ip, username string) {
	if l.max <= 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.users, normalizeUsername(username))
	if b, ok := l.ip[ip]; ok && b.count > 0 {
		b.count--
	}
}

// get returns the live bucket for key, creating or resetting it as needed.
func (l *LoginLimiter) get(m map[string]*bucket, key string, now time.Time) *bucket {
	b, ok := m[key]
	if ok && now.Before(b.reset) {
		return b
	}
	if !ok && len(l.ip)+len(l.users) >= l.maxKeys {
		l.sweepLocked(now)
		if len(l.ip)+len(l.users) >= l.maxKeys {
			// Still full: drop an arbitrary entry from this map. An attacker who
			// floods keys can at worst reset someone's counter, not block logins.
			for k := range m {
				delete(m, k)
				break
			}
		}
	}
	b = &bucket{reset: now.Add(l.window)}
	m[key] = b
	return b
}

// Sweep removes expired buckets.
func (l *LoginLimiter) Sweep() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sweepLocked(l.now())
}

func (l *LoginLimiter) sweepLocked(now time.Time) {
	for k, b := range l.ip {
		if !now.Before(b.reset) {
			delete(l.ip, k)
		}
	}
	for k, b := range l.users {
		if !now.Before(b.reset) {
			delete(l.users, k)
		}
	}
}

// Run sweeps expired buckets every interval until ctx is done.
func (l *LoginLimiter) Run(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			l.Sweep()
		}
	}
}

func (l *LoginLimiter) len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.ip) + len(l.users)
}

func normalizeUsername(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}
