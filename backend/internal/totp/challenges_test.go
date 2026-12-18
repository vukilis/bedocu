package totp

import (
	"testing"
	"time"
)

func TestChallenges(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	c := NewChallenges(func() time.Time { return now })

	id, err := c.Put(Challenge{UserID: 7, Method: "password", Key: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if ch, ok := c.Get(id); !ok || ch.UserID != 7 || ch.Method != "password" {
		t.Fatalf("get = %+v %v", ch, ok)
	}
	if _, ok := c.Get("unknown"); ok {
		t.Error("unknown id found")
	}

	// Wrong codes: the fifth drops it.
	for i := 1; i < MaxChallengeFailures; i++ {
		if !c.Fail(id) {
			t.Fatalf("dropped after %d failures", i)
		}
	}
	if c.Fail(id) {
		t.Error("still open after MaxChallengeFailures")
	}
	if _, ok := c.Get(id); ok {
		t.Error("dropped challenge found")
	}

	// Take is single use.
	id, _ = c.Put(Challenge{UserID: 8})
	if !c.Take(id) || c.Take(id) {
		t.Error("take not single use")
	}

	// Expiry.
	id, _ = c.Put(Challenge{UserID: 9})
	now = now.Add(ChallengeTTL)
	if _, ok := c.Get(id); ok {
		t.Error("expired challenge found")
	}
}
