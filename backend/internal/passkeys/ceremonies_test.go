package passkeys

import (
	"testing"
	"time"
)

func TestCeremonies(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	c := newCeremonies(func() time.Time { return now })
	put := func(k ceremonyKind) string {
		t.Helper()
		key, err := c.put(ceremony{kind: k, userID: 7})
		if err != nil {
			t.Fatal(err)
		}
		return key
	}

	tests := []struct {
		name    string
		kind    ceremonyKind
		take    ceremonyKind
		advance time.Duration
		ok      bool
	}{
		{"live", kindLogin, kindLogin, 0, true},
		{"just before expiry", kindRegister, kindRegister, CeremonyTTL - time.Second, true},
		{"expired", kindLogin, kindLogin, CeremonyTTL, false},
		{"other kind", kindLogin, kindRegister, 0, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			key := put(tc.kind)
			now = now.Add(tc.advance)
			got, ok := c.take(key, tc.take)
			if ok != tc.ok || (ok && got.userID != 7) {
				t.Errorf("take = %+v %v, want ok=%v", got, ok, tc.ok)
			}
			if _, again := c.take(key, tc.take); again {
				t.Error("ceremony usable twice")
			}
		})
	}
	if _, ok := c.take("", kindLogin); ok {
		t.Error("empty key accepted")
	}

	// Expired ceremonies are swept on a later put.
	put(kindLogin)
	now = now.Add(CeremonyTTL + 2*time.Minute)
	put(kindLogin)
	if n := len(c.items); n != 1 {
		t.Errorf("%d ceremonies after sweep, want 1", n)
	}
}

func TestUserHandle(t *testing.T) {
	for _, id := range []int64{1, 42, 1 << 40} {
		got, ok := userFromHandle(UserHandle(id))
		if !ok || got != id || len(UserHandle(id)) != 8 {
			t.Errorf("handle of %d → %d %v", id, got, ok)
		}
	}
	for _, h := range [][]byte{nil, {1, 2, 3}, make([]byte, 8)} {
		if _, ok := userFromHandle(h); ok {
			t.Errorf("handle %x accepted", h)
		}
	}
}
