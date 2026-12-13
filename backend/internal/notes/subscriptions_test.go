package notes

import (
	"context"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/db/gen"
)

func TestSubscriptionNotifications(t *testing.T) {
	ctx := context.Background()
	e, bob := refsEnv(t)
	clock := time.UnixMilli(1_000_000_000)
	e.svc.now = func() time.Time { return clock }
	cat, err := e.svc.CreateProject(ctx, e.user, "Alice") // alice owns it; bob can't read it
	if err != nil {
		t.Fatal(err)
	}
	doc, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: cat.ID}, Title: "N", Content: "one"})
	if err != nil {
		t.Fatal(err)
	}
	for _, uid := range []int64{e.admin, bob, e.user} {
		if err := e.d.Write.SubscribeDocument(ctx, gen.SubscribeDocumentParams{UserID: uid, DocumentID: doc.ID, Now: 1}); err != nil {
			t.Fatal(err)
		}
	}
	type row struct {
		id     int64
		actor  int64
		seenAt *int64
	}
	changes := func(uid int64) []row {
		t.Helper()
		rows, err := e.d.Reader().QueryContext(context.Background(), `SELECT id, actor_id, seen_at FROM notifications WHERE user_id = ? AND kind = 'change' ORDER BY id`, uid)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.id, &r.actor, &r.seenAt); err != nil {
				t.Fatal(err)
			}
			out = append(out, r)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	save := func(uid int64, content string, quiet bool) {
		t.Helper()
		doc, err = e.svc.UpdateDocument(ctx, uid, doc.ID, doc.Version, UpdateInput{Title: doc.Title, Content: content, Quiet: quiet})
		if err != nil {
			t.Fatal(err)
		}
	}

	save(e.user, "two", false)
	if got := changes(e.admin); len(got) != 1 || got[0].actor != e.user {
		t.Fatalf("admin changes = %+v, want one by alice", got)
	}
	if got := changes(bob); len(got) != 0 {
		t.Errorf("bob (no read access) notified: %+v", got)
	}
	if got := changes(e.user); len(got) != 0 {
		t.Errorf("author notified about own change: %+v", got)
	}

	// The admin opens the panel; autosaves soon after fold into one row that stays seen.
	if _, err := e.d.Writer().ExecContext(context.Background(), `UPDATE notifications SET seen_at = 5 WHERE user_id = ?`, e.admin); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(time.Minute)
	save(e.user, "three", false)
	got := changes(e.admin)
	if len(got) != 1 || got[0].seenAt == nil {
		t.Fatalf("after a quick resave: %+v, want one seen row", got)
	}
	// An unchanged save and a quiet one (import) notify nobody.
	first := got[0].id
	save(e.user, "three", false)
	save(e.user, "four", true)
	if got := changes(e.admin); len(got) != 1 || got[0].id != first {
		t.Errorf("no-op/quiet save changed notifications: %+v", got)
	}
	// A later editing session lights the bell again.
	clock = clock.Add(ChangeNotifyGap + time.Minute)
	save(e.user, "five", false)
	if got := changes(e.admin); len(got) != 1 || got[0].seenAt != nil || got[0].id == first {
		t.Errorf("after the gap: %+v, want one new unseen row", got)
	}
	// Once read, the next change is a new notification next to the read one.
	if _, err := e.d.Writer().ExecContext(context.Background(), `UPDATE notifications SET read_at = 9 WHERE user_id = ?`, e.admin); err != nil {
		t.Fatal(err)
	}
	save(e.user, "six", false)
	if got := changes(e.admin); len(got) != 2 {
		t.Errorf("after read: %+v, want two rows", got)
	}
	// Unsubscribed: no more notifications.
	if err := e.d.Write.UnsubscribeDocument(ctx, gen.UnsubscribeDocumentParams{UserID: e.admin, DocumentID: doc.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.Writer().ExecContext(context.Background(), `DELETE FROM notifications`); err != nil {
		t.Fatal(err)
	}
	save(e.user, "seven", false)
	if n := e.notifications(t, e.admin); n != 0 {
		t.Errorf("unsubscribed admin notified: %d", n)
	}
}
