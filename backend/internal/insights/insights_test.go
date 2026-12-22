package insights

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/db/dbtest"
	"github.com/vukilis/bedocu/internal/db/gen"
)

func TestRecordCountsAfterGap(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	u, err := d.Write.CreateUser(ctx, gen.CreateUserParams{Username: "alice", PasswordHash: "x", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Writer().ExecContext(ctx, `INSERT INTO projects (id, name, slug, owner_id, created_at, updated_at) VALUES (1, 'C', 'c', ?, 1, 1)`, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Writer().ExecContext(ctx, `INSERT INTO documents (id, project_id, slug, title, path, created_by, updated_by, created_at, updated_at, content_hash, version)
		VALUES (1, 1, 'd', 'D', 'c/d.md', ?, ?, 1, 1, '', 1)`, u.ID, u.ID); err != nil {
		t.Fatal(err)
	}

	clock := time.UnixMilli(1_000_000_000)
	s := NewService(d, true)
	s.now = func() time.Time { return clock }
	for _, step := range []struct {
		advance time.Duration
		want    int64
	}{
		{0, 1},
		{time.Minute, 1},           // reload: not counted
		{ViewGap - time.Minute, 1}, // still within the gap of the last view
		{ViewGap, 2},               // a gap since the last view
		{ViewGap + time.Second, 3},
	} {
		clock = clock.Add(step.advance)
		if err := s.Record(ctx, 1, u.ID); err != nil {
			t.Fatal(err)
		}
		tot, err := s.Totals(ctx, 1)
		if err != nil {
			t.Fatal(err)
		}
		if tot.Views != step.want || tot.Viewers != 1 {
			t.Fatalf("after +%v: %+v, want %d views", step.advance, tot, step.want)
		}
	}
	rows, _, err := s.Viewers(ctx, 1, "", 0)
	if err != nil || len(rows) != 1 || rows[0].FirstViewedAt != 1_000_000_000 || rows[0].LastViewedAt != clock.UnixMilli() {
		t.Fatalf("viewers = %+v, %v", rows, err)
	}
}

func TestPresenceLapses(t *testing.T) {
	clock := time.UnixMilli(1_000_000_000)
	s := NewService(nil, true)
	s.now = func() time.Time { return clock }
	alice, bob := OnlineUser{ID: 1, Username: "alice"}, OnlineUser{ID: 2, Username: "bob"}
	s.Touch(7, "tab1", bob)
	s.Touch(7, "tab2", bob) // second tab: still one user
	s.Touch(7, "a", alice)
	s.Touch(7, "a", bob) // a token stays with its first user
	if got := s.Online(7); len(got) != 2 || got[0] != alice || got[1] != bob {
		t.Fatalf("online = %+v", got)
	}
	s.Leave(7, "tab1", bob.ID)
	if got := s.Online(7); len(got) != 2 {
		t.Fatalf("bob left one tab, online = %+v", got)
	}
	clock = clock.Add(PresenceTTL - time.Second)
	s.Touch(7, "a", alice)
	clock = clock.Add(time.Second)
	if got := s.Online(7); len(got) != 1 || got[0] != alice {
		t.Fatalf("after bob's lease lapsed: %+v", got)
	}
	s.LeaveAll(alice.ID)
	if got := s.Online(7); len(got) != 0 {
		t.Fatalf("after LeaveAll: %+v", got)
	}
}

// Guests are counted apart from users, lapse like them and are capped.
func TestGuestPresence(t *testing.T) {
	clock := time.Unix(1_700_000_000, 0)
	s := NewService(nil, true)
	s.now = func() time.Time { return clock }
	s.Touch(1, "user-token-0000000000", OnlineUser{ID: 7, Username: "alice"})
	s.TouchGuest(1, "guest-a")
	s.TouchGuest(1, "guest-a")
	s.TouchGuest(1, "guest-b")
	if g, on := s.Guests(1), s.Online(1); g != 2 || len(on) != 1 || on[0].ID != 7 {
		t.Fatalf("guests %d, online %+v", g, on)
	}
	s.LeaveGuest(1, "guest-a")
	if g := s.Guests(1); g != 1 {
		t.Fatalf("after leave: %d", g)
	}
	clock = clock.Add(PresenceTTL)
	if g := s.Guests(1); g != 0 {
		t.Fatalf("after TTL: %d", g)
	}
	for i := range MaxGuestsPerDocument + 10 {
		s.TouchGuest(2, fmt.Sprint("g", i))
	}
	if g := s.Guests(2); g != MaxGuestsPerDocument {
		t.Fatalf("cap: %d", g)
	}
}
