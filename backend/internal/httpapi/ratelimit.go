package httpapi

import (
	"sync"
	"time"
)

// ipLimiter is a fixed-window request limiter keyed by client IP, for the
// unauthenticated public share API. It is in memory (one process) and
// bounded: when maxKeys is reached, expired windows are dropped, and if none
// are, new keys are refused until a window ends.
type ipLimiter struct {
	max     int
	window  time.Duration
	maxKeys int
	now     func() time.Time

	mu      sync.Mutex
	buckets map[string]*ipBucket
}

type ipBucket struct {
	count int
	reset time.Time
}

func newIPLimiter(perWindow int, window time.Duration, now func() time.Time) *ipLimiter {
	if now == nil {
		now = time.Now
	}
	return &ipLimiter{max: perWindow, window: window, maxKeys: 50_000, now: now, buckets: map[string]*ipBucket{}}
}

// allow records a request from ip; false (with the time until the window
// resets) when ip is over the limit. max <= 0 disables limiting.
func (l *ipLimiter) allow(ip string) (bool, time.Duration) {
	if l.max <= 0 {
		return true, 0
	}
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.buckets[ip]
	if !ok || !now.Before(b.reset) {
		if !ok && len(l.buckets) >= l.maxKeys {
			for k, v := range l.buckets {
				if !now.Before(v.reset) {
					delete(l.buckets, k)
				}
			}
			if len(l.buckets) >= l.maxKeys {
				return false, l.window
			}
		}
		b = &ipBucket{reset: now.Add(l.window)}
		l.buckets[ip] = b
	}
	if b.count >= l.max {
		return false, max(b.reset.Sub(now), time.Second)
	}
	b.count++
	return true, 0
}
