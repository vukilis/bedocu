package audit

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/dbtest"
	"github.com/vukilis/bedocu/internal/db/gen"
)

func newTestDB(t *testing.T) *db.DB {
	t.Helper()
	d := dbtest.Open(t)
	return d
}

func createUser(t *testing.T, d *db.DB, name string) int64 {
	t.Helper()
	u, err := d.Write.CreateUser(context.Background(), gen.CreateUserParams{Username: name, PasswordHash: "x", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	return u.ID
}

func newService(t *testing.T, d *db.DB, opts Options) *Service {
	t.Helper()
	opts.Logger = slog.New(slog.DiscardHandler)
	s := New(d, opts)
	t.Cleanup(func() { _ = s.Close(context.Background()) })
	return s
}

func countRows(t *testing.T, d *db.DB) int {
	t.Helper()
	var n int
	if err := d.Reader().QueryRowContext(context.Background(), "SELECT COUNT(*) FROM audit_logs").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestWriterBatchesAndFlushesOnClose(t *testing.T) {
	d := newTestDB(t)
	uid := createUser(t, d, "ana")
	// A long interval and a large batch: nothing is written until Close.
	s := New(d, Options{Logger: slog.New(slog.DiscardHandler), FlushInterval: time.Hour, BatchSize: 1000})
	for range 250 {
		s.Log(Entry{UserID: uid, Category: CatDocument, Action: "update"})
	}
	if n := countRows(t, d); n != 0 {
		t.Fatalf("rows before close: %d, want 0 (batched)", n)
	}
	if err := s.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, d); n != 250 {
		t.Fatalf("rows after close: %d, want 250", n)
	}
	// Close is idempotent and Log after Close is a silent no-op.
	if err := s.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.Log(Entry{Category: CatAuth, Action: "login"})
}

func TestWriterBatchSizeTriggersInsert(t *testing.T) {
	d := newTestDB(t)
	s := newService(t, d, Options{FlushInterval: time.Hour, BatchSize: 10})
	for range 10 {
		s.Log(Entry{Category: CatAuth, Action: "login"})
	}
	deadline := time.Now().Add(5 * time.Second)
	for countRows(t, d) != 10 {
		if time.Now().After(deadline) {
			t.Fatalf("a full batch was not written without a flush (rows: %d)", countRows(t, d))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestWriterDeletedUserBecomesNull(t *testing.T) {
	d := newTestDB(t)
	uid := createUser(t, d, "gone")
	s := newService(t, d, Options{FlushInterval: time.Hour})
	s.Log(Entry{UserID: uid, Category: CatSettings, Action: "account_delete"})
	s.Log(Entry{UserID: 999, Category: CatAuth, Action: "login"}) // never existed
	if _, err := d.Write.DeleteUser(context.Background(), uid); err != nil {
		t.Fatal(err)
	}
	if err := s.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	recs, _, err := s.List(context.Background(), Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 {
		t.Fatalf("got %d entries, want 2 (the batch must survive the missing user)", len(recs))
	}
	for _, r := range recs {
		if r.UserID != nil || r.Username != "" {
			t.Errorf("entry %s: user %v %q, want NULL", r.Action, r.UserID, r.Username)
		}
	}
}

func TestWriterDropsWhenFull(t *testing.T) {
	d := newTestDB(t)
	s := newService(t, d, Options{FlushInterval: time.Hour, BatchSize: 1000, BufferSize: 1})
	// Log must never block, even with a full buffer.
	done := make(chan struct{})
	go func() {
		for range 10_000 {
			s.Log(Entry{Category: CatAuth, Action: "login"})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Log blocked")
	}
}

func TestNilServiceLogIsNoop(t *testing.T) {
	var s *Service
	s.Log(Entry{Category: CatAuth, Action: "login"})
}

func TestListFiltersAndPagination(t *testing.T) {
	d := newTestDB(t)
	ana := createUser(t, d, "ana")
	bob := createUser(t, d, "bob")
	s := newService(t, d, Options{FlushInterval: time.Hour})
	base := time.UnixMilli(1_700_000_000_000)
	// 30 entries for ana (every 3rd a warn), 5 for bob; all one minute apart.
	for i := range 30 {
		lvl := Info
		if i%3 == 0 {
			lvl = Warn
		}
		s.Log(Entry{UserID: ana, Level: lvl, Category: CatDocument, Action: "update", At: base.Add(time.Duration(i) * time.Minute),
			Meta: map[string]any{"i": i}})
	}
	for i := range 5 {
		s.Log(Entry{UserID: bob, Category: CatAuth, Action: "login", At: base.Add(time.Duration(i) * time.Minute)})
	}
	// Two entries at the same millisecond: the id breaks the tie.
	s.Log(Entry{UserID: ana, Category: CatSession, Action: "revoke", At: base.Add(100 * time.Minute)})
	s.Log(Entry{UserID: ana, Category: CatSession, Action: "revoke_others", At: base.Add(100 * time.Minute)})
	if err := s.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	all := func(f Filter) []Record {
		t.Helper()
		var out []Record
		f.Limit = 7
		for page := 0; ; page++ {
			recs, next, err := s.List(ctx, f)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, recs...)
			if next == "" {
				return out
			}
			if page > 20 {
				t.Fatal("pagination does not end")
			}
			f.Cursor = next
		}
	}

	if got := len(all(Filter{})); got != 37 {
		t.Errorf("all users: %d, want 37", got)
	}
	anaAll := all(Filter{UserID: ana})
	if len(anaAll) != 32 {
		t.Fatalf("ana: %d, want 32", len(anaAll))
	}
	if anaAll[0].Action != "revoke_others" || anaAll[1].Action != "revoke" {
		t.Errorf("newest first with id tie-break: got %s, %s", anaAll[0].Action, anaAll[1].Action)
	}
	for i := 1; i < len(anaAll); i++ {
		a, b := anaAll[i-1], anaAll[i]
		if a.CreatedAt < b.CreatedAt || (a.CreatedAt == b.CreatedAt && a.ID < b.ID) {
			t.Fatalf("not sorted at %d", i)
		}
	}
	if anaAll[0].Username != "ana" {
		t.Errorf("username %q, want ana", anaAll[0].Username)
	}
	var meta map[string]int
	if err := json.Unmarshal(anaAll[len(anaAll)-1].Meta, &meta); err != nil || meta["i"] != 0 {
		t.Errorf("meta of the oldest entry: %s (%v)", anaAll[len(anaAll)-1].Meta, err)
	}
	if got := len(all(Filter{UserID: ana, Level: Warn})); got != 10 {
		t.Errorf("ana warn: %d, want 10", got)
	}
	if got := len(all(Filter{Category: CatAuth})); got != 5 {
		t.Errorf("category auth: %d, want 5", got)
	}
	// Inclusive time range: minutes 10..19 → 10 entries of ana.
	got := all(Filter{UserID: ana, Category: CatDocument,
		From: base.Add(10 * time.Minute).UnixMilli(), To: base.Add(19 * time.Minute).UnixMilli()})
	if len(got) != 10 {
		t.Errorf("range: %d, want 10", len(got))
	}

	// Action filter, alone and with a user.
	if got := len(all(Filter{Action: "revoke"})); got != 1 {
		t.Errorf("action revoke: %d, want 1", got)
	}
	if got := len(all(Filter{UserID: bob, Action: "login"})); got != 5 {
		t.Errorf("bob login: %d, want 5", got)
	}
	if got := len(all(Filter{UserID: ana, Action: "login"})); got != 0 {
		t.Errorf("ana login: %d, want 0", got)
	}

	// Each walks every matching entry across batches, newest first.
	var each []Record
	batches := 0
	if err := s.Each(ctx, Filter{UserID: ana}, func() { batches++ }, func(r Record) error {
		each = append(each, r)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(each) != len(anaAll) || each[0].ID != anaAll[0].ID || batches != 1 {
		t.Errorf("Each: %d entries in %d batches, want %d in 1", len(each), batches, len(anaAll))
	}
	stop := errors.New("stop")
	if err := s.Each(ctx, Filter{}, nil, func(Record) error { return stop }); !errors.Is(err, stop) {
		t.Errorf("Each error = %v, want stop", err)
	}

	for _, f := range []Filter{
		{Level: "fatal"}, {Category: "nope"}, {Cursor: "garbage"}, {Cursor: "1.0"}, {From: 10, To: 5}, {From: -1},
		{Action: "Login"}, {Action: "a b"}, {Action: string(make([]byte, 65))},
	} {
		if _, _, err := s.List(ctx, f); !errors.Is(err, ErrInvalidFilter) {
			t.Errorf("List(%+v) err = %v, want ErrInvalidFilter", f, err)
		}
	}
}

func TestRetention(t *testing.T) {
	d := newTestDB(t)
	now := time.UnixMilli(1_700_000_000_000)
	s := newService(t, d, Options{FlushInterval: time.Hour, Now: func() time.Time { return now }})
	for i := range 20 {
		s.Log(Entry{Category: CatAuth, Action: "login", At: now.Add(-time.Duration(i) * 24 * time.Hour)})
	}
	if err := s.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Older than 10 days: days 11..19 (day 10 is exactly at the cutoff and stays).
	n, err := s.DeleteOlderThan(context.Background(), now.Add(-10*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if n != 9 || countRows(t, d) != 11 {
		t.Fatalf("deleted %d (want 9), left %d (want 11)", n, countRows(t, d))
	}

	// RunRetention runs once immediately and stops with its context.
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Go(func() { s.RunRetention(ctx, 5*24*time.Hour, time.Hour) })
	deadline := time.Now().Add(5 * time.Second)
	for countRows(t, d) != 6 {
		if time.Now().After(deadline) {
			t.Fatalf("retention left %d rows, want 6", countRows(t, d))
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	wg.Wait()
}
