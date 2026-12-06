package auth

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newFakeClock() *fakeClock { return &fakeClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func TestLoginLimiter(t *testing.T) {
	type step struct {
		ip, user  string
		advance   time.Duration
		success   bool // call Success instead of Reserve
		wantAllow bool
		wantRetry time.Duration
	}
	tests := []struct {
		name  string
		steps []step
	}{
		{"per username across IPs", []step{
			{ip: "1", user: "Bob", wantAllow: true},
			{ip: "2", user: "bob", wantAllow: true},
			{ip: "3", user: " BOB ", wantAllow: true},
			{ip: "4", user: "bob", wantRetry: LoginWindow},
			{ip: "4", user: "alice", wantAllow: true},
		}},
		{"per IP across usernames", []step{
			{ip: "1", user: "a", wantAllow: true},
			{ip: "1", user: "b", wantAllow: true},
			{ip: "1", user: "c", wantAllow: true},
			{ip: "1", user: "d", advance: 5 * time.Minute, wantRetry: 10 * time.Minute},
			{ip: "2", user: "d", wantAllow: true},
		}},
		{"window resets", []step{
			{ip: "1", user: "a", wantAllow: true},
			{ip: "1", user: "a", wantAllow: true},
			{ip: "1", user: "a", wantAllow: true},
			{ip: "1", user: "a", wantRetry: LoginWindow},
			{ip: "1", user: "a", advance: LoginWindow, wantAllow: true},
		}},
		{"success resets username and refunds IP", []step{
			{ip: "1", user: "a", wantAllow: true},
			{ip: "1", user: "a", wantAllow: true},
			{ip: "1", user: "a", wantAllow: true},
			{ip: "1", user: "a", success: true},
			{ip: "1", user: "a", wantAllow: true},
			{ip: "1", user: "a", wantRetry: LoginWindow},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clk := newFakeClock()
			l := NewLoginLimiter(3, LoginWindow, clk.Now)
			for i, s := range tt.steps {
				clk.Advance(s.advance)
				if s.success {
					l.Success(s.ip, s.user)
					continue
				}
				allowed, retry := l.Reserve(s.ip, s.user)
				if allowed != s.wantAllow || retry != s.wantRetry {
					t.Fatalf("step %d: got (%v, %v), want (%v, %v)", i, allowed, retry, s.wantAllow, s.wantRetry)
				}
			}
		})
	}
}

func TestLoginLimiterDisabled(t *testing.T) {
	l := NewLoginLimiter(0, LoginWindow, nil)
	for range 100 {
		if ok, _ := l.Reserve("ip", "u"); !ok {
			t.Fatal("disabled limiter blocked")
		}
	}
}

func TestLoginLimiterBoundedMemory(t *testing.T) {
	clk := newFakeClock()
	l := NewLoginLimiter(3, LoginWindow, clk.Now)
	l.maxKeys = 100
	for i := range 1000 {
		l.Reserve(fmt.Sprint("ip", i), fmt.Sprint("user", i))
	}
	if n := l.len(); n > 100 {
		t.Fatalf("limiter holds %d keys, cap 100", n)
	}
	clk.Advance(LoginWindow)
	l.Sweep()
	if n := l.len(); n != 0 {
		t.Fatalf("sweep left %d keys", n)
	}
}

func TestLoginLimiterRunStops(t *testing.T) {
	l := NewLoginLimiter(3, LoginWindow, nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { l.Run(ctx, time.Millisecond); close(done) }()
	time.Sleep(5 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run did not stop on ctx cancel")
	}
}
