package insights

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

func TestRecordCountsAfterGap(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	u, err := d.Write.CreateUser(ctx, gen.CreateUserParams{Username: "alice", PasswordHash: "x", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.WriteDB.ExecContext(ctx, `INSERT INTO categories (id, name, slug, owner_id, created_at, updated_at) VALUES (1, 'C', 'c', ?, 1, 1)`, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.WriteDB.ExecContext(ctx, `INSERT INTO documents (id, category_id, slug, title, path, created_by, updated_by, created_at, updated_at, content_hash, version)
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
