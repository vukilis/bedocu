package webhooks

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/rbac"
)

// The expected value was computed with Python's hmac module.
func TestSign(t *testing.T) {
	got := Sign("whsec_dGVzdC1zZWNyZXQ", "1766620800", `{"id":"1-2","type":"document.updated"}`)
	if want := "sha256=c789d73bb1efecff5e4a139745b9e56accb7f2b5e74f847cdb2a581b9c1cc9ca"; got != want {
		t.Errorf("Sign = %s, want %s", got, want)
	}
}

func TestOfferedTypes(t *testing.T) {
	user, instance := OfferedTypes(false), OfferedTypes(true)
	for _, typ := range events.Types {
		area, _, _ := strings.Cut(string(typ), ".")
		short := area == "lock" || area == "presence" || area == "presentation"
		if got := slices.Contains(user, typ); got == short {
			t.Errorf("%s offered to users: %v", typ, got)
		}
		if got := slices.Contains(instance, typ); got == (short || area == "notification") {
			t.Errorf("%s offered instance-wide: %v", typ, got)
		}
	}
}

// TestPayloadHoldsNoNames puts a name under every meta key events use and
// one the matcher doesn't know: only ids, counts and codes get through.
func TestPayloadHoldsNoNames(t *testing.T) {
	const name = "Secret Plan"
	keys := []string{
		"title", "old_title", "name", "old_name", "tag", "to", "from", "folder", "new_folder", "old_folder", "prev_folder",
		"project", "slug", "path", "username", "group", "role", "token", "future_key",
	}
	for _, typ := range OfferedTypes(false) {
		for _, k := range MetaKeys(typ) {
			if slices.Contains(keys, k) {
				t.Errorf("%s: meta key %q holds a name", typ, k)
			}
		}
		meta := map[string]any{"nested": map[string]any{"title": name}, "list": []string{name}}
		for _, k := range append(slices.Clone(keys), MetaKeys(typ)...) {
			meta[k] = name
		}
		e := events.Event{Seq: 1, Type: typ, ProjectID: 3, UserIDs: []int64{8, 9}, Fields: []string{"title"}, Meta: meta}
		body := payload(7, &e, hidden{})
		if strings.Contains(body, name) || strings.Contains(body, "Secret") || strings.Contains(body, "user_ids") {
			t.Errorf("%s: payload leaks: %s", typ, body)
		}
	}
	e := events.Event{
		Seq: 12, Time: 1766620800000, Type: events.AccessChanged, ActorID: 1, ProjectID: 2, CollectionID: 3,
		Meta: map[string]any{"subject": "group", "subject_id": int64(5), "access": "write", "name": "Ops"},
	}
	want := `{"id":"7-12","type":"access.changed","time":1766620800000,"actor_id":1,"project_id":2,"collection_id":3,"meta":{"access":"write","subject":"group"}}`
	if got := payload(7, &e, hidden{}); got != want {
		t.Errorf("payload = %s\nwant      %s", got, want)
	}
}

func TestDeliverySignedAndLogged(t *testing.T) {
	h := newHarness(t)
	alice := h.user("alice")
	p := h.project(alice, "docs")
	r := newReceiver(t)
	in := Input{Name: " My hook ", URL: r.URL + "/in?token=abc", EventTypes: []string{"document.updated", "document.created"}, Enabled: true}
	w, secret, err := h.svc.Create(t.Context(), alice, alice, in)
	h.must(err)
	if w.Name != "My hook" || !slices.Equal(w.EventTypes, []string{"document.created", "document.updated"}) || !strings.HasPrefix(secret, "whsec_") || len(secret) != 49 {
		t.Fatalf("created %+v, secret %q", w, secret)
	}
	var stored string
	h.must(h.db.Reader().QueryRowContext(t.Context(), "SELECT secret FROM webhooks WHERE id = ?", w.ID).Scan(&stored))
	if stored == "" || strings.Contains(stored, secret) || strings.Contains(stored, secret[6:]) {
		t.Error("the secret is stored in clear")
	}

	h.bus.Publish(events.Event{Type: events.DocumentArchived, ProjectID: p, DocumentID: 5}) // not subscribed
	h.bus.Publish(events.Event{Type: events.DocumentUpdated, ActorID: alice, ProjectID: p, DocumentID: 5, Fields: []string{"content"}, Meta: map[string]any{"title": "X"}})
	h.eventually("a delivered row", func() bool { d := h.log(alice, w.ID); return len(d) == 1 && d[0].Status == StatusOK })
	d := h.log(alice, w.ID)[0]
	if d.Attempts != 1 || d.StatusCode == nil || *d.StatusCode != 200 || d.DeliveredAt == nil || d.NextAttemptAt != nil || d.Error != "" {
		t.Errorf("logged %+v", d)
	}
	reqs := r.seen()
	if len(reqs) != 1 {
		t.Fatalf("%d requests: %s", len(reqs), r.types())
	}
	g := reqs[0]
	hd := g.header
	ts := hd.Get("X-Bedocu-Timestamp")
	if hd.Get("Content-Type") != "application/json" || hd.Get("User-Agent") != "bedocu-webhooks/test" ||
		hd.Get("X-Bedocu-Event") != "document.updated" || hd.Get("X-Bedocu-Delivery") != d.Key ||
		ts != strconv.FormatInt(h.clock.now().Unix(), 10) || hd.Get("X-Bedocu-Signature") != Sign(secret, ts, g.body) {
		t.Errorf("headers: %v", hd)
	}
	if g.body != d.Payload || g.DocumentID != 5 || g.ProjectID != p || g.ActorID != alice || g.Meta != nil {
		t.Errorf("body: %s", g.body)
	}

	// Rotating makes the old secret useless at once.
	_, fresh, err := h.svc.RotateSecret(t.Context(), alice, w.ID)
	h.must(err)
	if fresh == secret {
		t.Error("rotation kept the secret")
	}
	h.bus.Publish(events.Event{Type: events.DocumentCreated, ProjectID: p, DocumentID: 6})
	h.eventually("the second request", func() bool { return len(r.seen()) == 2 })
	g = r.seen()[1]
	if g.header.Get("X-Bedocu-Signature") != Sign(fresh, g.header.Get("X-Bedocu-Timestamp"), g.body) {
		t.Error("not signed with the new secret")
	}
}

// TestBackoff walks one delivery through its eight attempts.
func TestBackoff(t *testing.T) {
	h := newHarness(t)
	alice := h.user("alice")
	r := newReceiver(t)
	r.answer(http.StatusInternalServerError)
	w := h.hook(alice, r.URL, nil, events.TemplateCreated)
	h.bus.Publish(events.Event{Type: events.TemplateCreated})
	want := []time.Duration{10 * time.Second, 40 * time.Second, 2 * time.Minute, 8 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour}
	for n := 1; n <= MaxAttempts; n++ {
		h.eventually("attempt "+strconv.Itoa(n), func() bool { d := h.log(alice, w.ID); return len(d) == 1 && d[0].Attempts == int64(n) })
		d := h.log(alice, w.ID)[0]
		if n == MaxAttempts {
			if d.Status != StatusFailed || d.NextAttemptAt != nil || *d.StatusCode != 500 {
				t.Errorf("after the last attempt: %+v", d)
			}
			break
		}
		if d.Status != StatusPending || d.NextAttemptAt == nil || *d.NextAttemptAt != h.clock.now().Add(want[n-1]).UnixMilli() {
			t.Fatalf("after attempt %d: %+v, want the next in %v", n, d, want[n-1])
		}
		if n == 1 {
			if got := h.one(alice, w.ID); got.Pending != 1 || got.Retrying != 1 {
				t.Errorf("listed as %+v", got)
			}
		}
		// Not a moment before it is due.
		h.clock.advance(want[n-1] - time.Millisecond)
		h.svc.sender.poke([]int64{w.ID}, false)
		time.Sleep(20 * time.Millisecond)
		if got := len(r.seen()); got != n {
			t.Fatalf("%d requests before attempt %d was due", got, n+1)
		}
		h.clock.advance(time.Millisecond)
		h.svc.sender.poke([]int64{w.ID}, false)
	}
	seen := r.seen()
	if len(seen) != MaxAttempts {
		t.Fatalf("%d requests", len(seen))
	}
	stamps := map[string]bool{}
	for _, g := range seen {
		stamps[g.header.Get("X-Bedocu-Timestamp")] = true
		if g.header.Get("X-Bedocu-Delivery") != seen[0].header.Get("X-Bedocu-Delivery") || g.body != seen[0].body {
			t.Error("a retry is not the same delivery")
		}
	}
	if len(stamps) != MaxAttempts {
		t.Errorf("%d different timestamps", len(stamps))
	}
	if got := h.one(alice, w.ID); got.FailureCount != 1 || !got.Enabled || got.Pending != 0 {
		t.Errorf("webhook after one failed delivery: %+v", got)
	}

	// Sending it again starts over; success forgets the failures.
	r.answer(0)
	d := h.log(alice, w.ID)[0]
	_, again, err := h.svc.Redeliver(t.Context(), alice, w.ID, d.ID)
	h.must(err)
	if again.Status != StatusPending || again.Attempts != 0 || again.Key != d.Key {
		t.Errorf("requeued %+v", again)
	}
	h.eventually("the redelivery", func() bool { return h.log(alice, w.ID)[0].Status == StatusOK })
	if got := h.one(alice, w.ID); got.FailureCount != 0 {
		t.Errorf("failures after a success: %d", got.FailureCount)
	}
}

func (h *harness) notifications(user int64) int {
	h.t.Helper()
	var n int
	h.must(h.db.Reader().QueryRowContext(h.t.Context(),
		"SELECT COUNT(*) FROM notifications WHERE user_id = ? AND kind = 'webhook_disabled'", user).Scan(&n))
	return n
}

func TestGoneSwitchesOff(t *testing.T) {
	h := newHarness(t)
	alice := h.user("alice")
	sub := h.bus.Subscribe("test", 100)
	r := newReceiver(t)
	r.answer(http.StatusGone)
	w := h.hook(alice, r.URL, nil, events.TemplateCreated)
	for range 3 {
		h.bus.Publish(events.Event{Type: events.TemplateCreated})
	}
	h.eventually("the webhook to be off", func() bool { return !h.one(alice, w.ID).Enabled })
	got := h.one(alice, w.ID)
	if got.DisabledReason != ReasonGone || got.Pending != 0 {
		t.Errorf("webhook: %+v", got)
	}
	for _, d := range h.log(alice, w.ID) {
		if d.Status != StatusFailed || d.NextAttemptAt != nil {
			t.Errorf("delivery left: %+v", d)
		}
	}
	if h.notifications(alice) != 1 {
		t.Error("the owner was not notified")
	}
	h.eventually("the notification event", func() bool {
		select {
		case e := <-sub.C:
			return e.Type == events.NotificationCreated && slices.Equal(e.UserIDs, []int64{alice}) && e.Meta["kind"] == NotificationKind
		default:
			return false
		}
	})
	h.mu.Lock()
	if len(h.off) != 1 || h.off[0].Webhook.ID != w.ID || h.off[0].Webhook.Owner != alice || h.off[0].Reason != ReasonGone {
		t.Errorf("OnDisabled: %+v", h.off)
	}
	h.mu.Unlock()

	// Nothing more is queued for it, sending again is refused and a test
	// still works.
	h.bus.Publish(events.Event{Type: events.TemplateCreated})
	time.Sleep(2 * batchWait)
	if n := len(h.log(alice, w.ID)); n != 3 {
		t.Errorf("%d deliveries of a webhook that is off", n)
	}
	if _, _, err := h.svc.Redeliver(t.Context(), alice, w.ID, h.log(alice, w.ID)[0].ID); !errors.Is(err, ErrDisabled) {
		t.Errorf("redeliver: %v", err)
	}
	r.answer(0)
	if _, d, err := h.svc.Test(t.Context(), alice, w.ID); err != nil || d.Status != StatusOK {
		t.Errorf("test: %+v, %v", d, err)
	}
	// Switched on again it starts clean.
	on := true
	_, after, err := h.svc.Update(t.Context(), alice, w.ID, Patch{Enabled: &on})
	h.must(err)
	if !after.Enabled || after.DisabledReason != "" || after.FailureCount != 0 {
		t.Errorf("switched on: %+v", after)
	}
	h.bus.Publish(events.Event{Type: events.TemplateCreated})
	h.eventually("a delivery after switching on", func() bool { return h.log(alice, w.ID)[0].Status == StatusOK })
}

func TestTooManyFailuresSwitchOff(t *testing.T) {
	h := newHarness(t)
	admin, other := h.user("root"), h.user("other")
	h.must(h.db.Write.AddUserRole(t.Context(), gen.AddUserRoleParams{UserID: admin, RoleID: 1}))
	r := newReceiver(t)
	r.answer(http.StatusBadGateway)
	w := h.hook(Instance, r.URL, nil, events.TemplateCreated)
	h.exec("UPDATE webhooks SET failure_count = ? WHERE id = ?", MaxFailures-2, w.ID)

	// Failed attempts don't count, a delivery that is given up does.
	h.queued(w.ID, 0)
	h.queued(w.ID, MaxAttempts-1)
	h.eventually("the failure count", func() bool { return h.one(Instance, w.ID).FailureCount == MaxFailures-1 })
	if !h.one(Instance, w.ID).Enabled {
		t.Fatal("switched off too early")
	}
	h.queued(w.ID, MaxAttempts-1)
	h.eventually("the webhook to be off", func() bool { return !h.one(Instance, w.ID).Enabled })
	if got := h.one(Instance, w.ID); got.DisabledReason != ReasonFailures || got.Pending != 0 {
		t.Errorf("webhook: %+v", got)
	}
	if h.notifications(admin) != 1 || h.notifications(other) != 0 {
		t.Errorf("notified: admin %d, other %d", h.notifications(admin), h.notifications(other))
	}
}

// TestVisibility: a user's webhook gets exactly what that user may know.
func TestVisibility(t *testing.T) {
	h := newHarness(t)
	ctx := t.Context()
	alice, bob := h.user("alice"), h.user("bob")
	mine, shared, hiddenID := h.project(alice, "mine"), h.project(bob, "shared"), h.project(bob, "hidden")
	h.must(h.roles.SetProjectACL(ctx, rbac.SubjectUser, alice, shared, rbac.LevelView))
	r, ri := newReceiver(t), newReceiver(t)
	h.hook(alice, r.URL, nil)
	h.hook(Instance, ri.URL, nil)
	doc := func(p, id int64) events.Event {
		return events.Event{Type: events.DocumentUpdated, ActorID: bob, ProjectID: p, DocumentID: id}
	}
	expect := func(what string, want ...string) {
		t.Helper()
		h.marker(r)
		if got := strings.TrimSpace(r.types()); got != strings.Join(want, " ") {
			t.Errorf("%s: got %q, want %q", what, got, strings.Join(want, " "))
		}
		r.mu.Lock()
		r.reqs = nil
		r.mu.Unlock()
	}
	key := func(typ events.Type, p, d int64) string {
		return string(typ) + "/" + strconv.FormatInt(p, 10) + "/" + strconv.FormatInt(d, 10)
	}

	h.bus.Publish(doc(mine, 1))
	h.bus.Publish(doc(shared, 2)) // view only: ids are fine
	h.bus.Publish(doc(hiddenID, 3))
	expect("documents", key(events.DocumentUpdated, mine, 1), key(events.DocumentUpdated, shared, 2))

	h.bus.Publish(events.Event{Type: events.NotificationCreated, UserIDs: []int64{bob}, DocumentID: 4, ProjectID: mine})
	h.bus.Publish(events.Event{Type: events.NotificationCreated, UserIDs: []int64{alice}, DocumentID: 5, ProjectID: mine})
	h.bus.Publish(events.Event{Type: events.TagRenamed, ActorID: bob, Meta: map[string]any{"tag": "a"}})
	h.bus.Publish(events.Event{Type: events.TagRemoved, ActorID: alice, Meta: map[string]any{"tag": "a", "changed": 2}})
	h.bus.Publish(events.Event{Type: events.ProjectCreated, ActorID: bob, ProjectID: hiddenID})
	h.bus.Publish(events.Event{Type: events.LockAcquired, ActorID: alice, ProjectID: mine, DocumentID: 1})
	expect("user-scoped", key(events.NotificationCreated, mine, 5), key(events.TagRemoved, 0, 0))

	// A move across the border names only the side alice can see.
	h.bus.Publish(events.Event{Type: events.DocumentMoved, ProjectID: hiddenID, CollectionID: 8, PrevProjectID: mine, PrevCollectionID: 9, DocumentID: 1})
	h.bus.Publish(events.Event{Type: events.DocumentMoved, ProjectID: mine, CollectionID: 9, PrevProjectID: hiddenID, PrevCollectionID: 8, DocumentID: 6})
	h.marker(r)
	if seen := r.seen(); len(seen) != 2 ||
		seen[0].ProjectID != 0 || seen[0].CollectionID != 0 || seen[0].PrevProjectID != mine || seen[0].PrevCollectionID != 9 ||
		seen[1].ProjectID != mine || seen[1].CollectionID != 9 || seen[1].PrevProjectID != 0 || seen[1].PrevCollectionID != 0 {
		t.Errorf("moves: %+v", seen)
	}
	expect("nothing else", key(events.DocumentMoved, 0, 1), key(events.DocumentMoved, mine, 6))

	// Losing access: the change itself is still told, then nothing.
	h.must(h.roles.DeleteProjectACL(ctx, rbac.SubjectUser, alice, shared))
	h.bus.Publish(events.Event{Type: events.AccessChanged, ActorID: bob, ProjectID: shared, Meta: map[string]any{"subject": "user", "access": ""}})
	h.bus.Publish(doc(shared, 7))
	expect("lost access", key(events.AccessChanged, shared, 0))

	// A project alice deletes is told, also right after creating it.
	fresh := h.project(alice, "fresh")
	h.bus.Publish(events.Event{Type: events.ProjectCreated, ActorID: alice, ProjectID: fresh})
	h.exec("DELETE FROM projects WHERE id = ?", fresh)
	h.bus.Publish(events.Event{Type: events.ProjectDeleted, ActorID: alice, ProjectID: fresh})
	expect("own project", key(events.ProjectCreated, fresh, 0), key(events.ProjectDeleted, fresh, 0))

	// A disabled account, and one that must set a new password, get nothing.
	h.exec("UPDATE users SET disabled_at = 1 WHERE id = ?", alice)
	h.bus.Publish(doc(mine, 8))
	time.Sleep(2 * batchWait)
	h.exec("UPDATE users SET disabled_at = NULL, must_change_password = true WHERE id = ?", alice)
	h.bus.Publish(doc(mine, 9))
	time.Sleep(2 * batchWait)
	h.exec("UPDATE users SET must_change_password = false WHERE id = ?", alice)
	h.bus.Publish(doc(mine, 10))
	expect("blocked account", key(events.DocumentUpdated, mine, 10))

	// The instance-wide webhook got everything except notifications.
	types := ri.types()
	if !strings.Contains(types, key(events.DocumentUpdated, hiddenID, 3)) || !strings.Contains(types, "tag.renamed") ||
		!strings.Contains(types, key(events.DocumentMoved, hiddenID, 1)) || strings.Contains(types, "notification") || strings.Contains(types, "lock") {
		t.Errorf("instance-wide: %s", types)
	}
}

// TestProjectFilter: a webhook limited to a project stays limited, also
// when the project is deleted.
func TestProjectFilter(t *testing.T) {
	h := newHarness(t)
	alice := h.user("alice")
	a, b := h.project(alice, "a"), h.project(alice, "b")
	r := newReceiver(t)
	w := h.hook(alice, r.URL, &a)
	h.hook(alice, r.URL+"/marker", nil, events.TemplateCreated)
	doc := func(p, id int64) {
		h.bus.Publish(events.Event{Type: events.DocumentUpdated, ProjectID: p, DocumentID: id})
	}
	doc(b, 1)
	doc(a, 2)
	h.bus.Publish(events.Event{Type: events.DocumentMoved, ProjectID: b, PrevProjectID: a, DocumentID: 3})
	h.bus.Publish(events.Event{Type: events.TagRemoved, ActorID: alice})
	h.marker(r)
	want := "document.updated/" + strconv.FormatInt(a, 10) + "/2 document.moved/" + strconv.FormatInt(b, 10) + "/3 "
	h.eventually("the filtered events", func() bool { return r.types() == want })

	h.exec("DELETE FROM projects WHERE id = ?", a)
	h.bus.Publish(events.Event{Type: events.ProjectDeleted, ActorID: alice, ProjectID: a})
	want += "project.deleted/" + strconv.FormatInt(a, 10) + "/0 "
	h.eventually("the delete", func() bool { return r.types() == want })
	doc(b, 4)
	h.marker(r)
	if got := r.types(); got != want {
		t.Errorf("widened: %q", got)
	}
	got := h.one(alice, w.ID)
	if !got.ProjectLimited || got.ProjectID != nil || got.Problem != ProblemProject || !got.Enabled {
		t.Errorf("webhook: %+v", got)
	}
	// Until its owner picks another limit, or none.
	_, _, err := h.svc.Update(t.Context(), alice, w.ID, Patch{Project: &ProjectLimit{ID: &b}})
	h.must(err)
	doc(b, 5)
	h.eventually("the new project", func() bool { return strings.HasSuffix(r.types(), "/5 ") })
}

// TestRestartResumes: what one process queued the next one sends.
func TestRestartResumes(t *testing.T) {
	h := newHarness(t)
	alice := h.user("alice")
	r := newReceiver(t)
	r.answer(http.StatusServiceUnavailable)
	w := h.hook(alice, r.URL, nil, events.TemplateCreated)
	h.bus.Publish(events.Event{Type: events.TemplateCreated})
	h.eventually("the first attempt", func() bool { d := h.log(alice, w.ID); return len(d) == 1 && d[0].Attempts == 1 })
	// Published right before the shutdown: still written to the queue.
	h.bus.Publish(events.Event{Type: events.TemplateCreated})
	h.stop()
	if d := h.log(alice, w.ID); len(d) != 2 || d[0].Status != StatusPending || d[1].Status != StatusPending {
		t.Fatalf("after the shutdown: %+v", d)
	}
	h.clock.advance(time.Hour)
	r.answer(0)
	h.start(testKey)
	h.eventually("both deliveries", func() bool {
		d := h.log(alice, w.ID)
		return d[0].Status == StatusOK && d[1].Status == StatusOK
	})
}

// TestShutdownLeavesHangingRequestsPending: a receiver that doesn't answer
// can't hold up the shutdown, and its delivery isn't lost.
func TestShutdownLeavesHangingRequestsPending(t *testing.T) {
	h := newHarness(t)
	alice := h.user("alice")
	r := newReceiver(t)
	r.hold = make(chan struct{})
	w := h.hook(alice, r.URL, nil, events.TemplateCreated)
	h.bus.Publish(events.Event{Type: events.TemplateCreated})
	h.eventually("the request", func() bool { return len(r.seen()) == 1 })
	start := time.Now()
	h.stop()
	if took := time.Since(start); took > shutdownWait+2*time.Second {
		t.Errorf("shutdown took %v", took)
	}
	if d := h.log(alice, w.ID)[0]; d.Status != StatusPending || d.Attempts != 0 {
		t.Errorf("cut off delivery: %+v", d)
	}
	close(r.hold)
}

// TestLateAnswerOfDeletedWebhook: the answer to a request of a deleted
// webhook doesn't count for one made since (ids are never reused).
func TestLateAnswerOfDeletedWebhook(t *testing.T) {
	h := newHarness(t)
	alice, bob := h.user("alice"), h.user("bob")
	slow, r := newReceiver(t), newReceiver(t)
	slow.answer(http.StatusGone)
	slow.hold = make(chan struct{})
	old := h.hook(alice, slow.URL, nil, events.TemplateCreated)
	h.bus.Publish(events.Event{Type: events.TemplateCreated})
	h.eventually("the request", func() bool { return len(slow.seen()) == 1 })
	_, err := h.svc.Delete(t.Context(), alice, old.ID)
	h.must(err)
	w := h.hook(bob, r.URL, nil, events.TemplateCreated)
	if w.ID == old.ID {
		t.Errorf("id %d is reused", w.ID)
	}
	close(slow.hold)
	time.Sleep(2 * saveWait)
	h.marker(r)
	h.eventually("the log", func() bool { return h.one(bob, w.ID).Pending == 0 })
	if got := h.one(bob, w.ID); !got.Enabled {
		t.Errorf("switched off by another webhook's answer: %+v", got)
	}
}

// TestSlowReceiverDoesNotBlock: webhooks of a host that hangs use a few
// requests, the others go on.
func TestSlowReceiverDoesNotBlock(t *testing.T) {
	h := newHarness(t)
	alice, bob := h.user("alice"), h.user("bob")
	slow, fast := newReceiver(t), newReceiver(t)
	slow.hold = make(chan struct{})
	t.Cleanup(func() { close(slow.hold) })
	for range 6 {
		h.hook(alice, slow.URL, nil, events.TemplateCreated)
		h.hook(Instance, slow.URL, nil, events.TemplateCreated)
	}
	w := h.hook(bob, fast.URL, nil, events.TemplateCreated)
	const n = 120 // more than one read of the queue
	for range n {
		h.bus.Publish(events.Event{Type: events.TemplateCreated})
	}
	h.eventually("the fast receiver", func() bool { return len(fast.seen()) == n })
	if got := len(slow.seen()); got != maxPerHost {
		t.Errorf("%d requests to one host at the same time, want %d", got, maxPerHost)
	}
	// In order, as nothing failed.
	last := int64(0)
	for _, g := range fast.seen() {
		_, seq, _ := strings.Cut(g.ID, "-")
		k, _ := strconv.ParseInt(seq, 10, 64)
		if k <= last {
			t.Fatalf("event %d after %d", k, last)
		}
		last = k
	}
	h.eventually("the log", func() bool { return h.one(bob, w.ID).Pending == 0 })
}

// TestUnreadableSecret: after BEDOCU_SECRET_KEY changed (or went away)
// nothing is sent, least of all unsigned.
func TestUnreadableSecret(t *testing.T) {
	h := newHarness(t)
	alice := h.user("alice")
	r := newReceiver(t)
	w := h.hook(alice, r.URL, nil, events.TemplateCreated)
	for _, key := range []string{"another key, also 32 characters!!", ""} {
		h.stop()
		h.start(key)
		h.queued(w.ID, 0)
		h.bus.Publish(events.Event{Type: events.TemplateCreated})
		h.eventually("the queue to be given up", func() bool { return h.log(alice, w.ID)[0].Status == StatusFailed })
		time.Sleep(2 * batchWait)
		d := h.log(alice, w.ID)
		if d[0].Error != errNoSecret || d[0].Attempts != 0 {
			t.Errorf("key %q: %+v", key, d)
		}
		if got := h.one(alice, w.ID); got.Problem != ProblemSecret || !got.Enabled {
			t.Errorf("key %q: %+v", key, got)
		}
		if _, d, err := h.svc.Test(t.Context(), alice, w.ID); err != nil || d.Status != StatusFailed || d.Error != errNoSecret {
			t.Errorf("key %q: test = %+v, %v", key, d, err)
		}
	}
	if len(r.seen()) != 0 {
		t.Errorf("sent %d requests", len(r.seen()))
	}
	if _, _, err := h.svc.Create(t.Context(), alice, alice, Input{Name: "x", URL: r.URL, EventTypes: []string{"document.created"}}); !errors.Is(err, ErrNoSecretKey) {
		t.Errorf("create without a key: %v", err)
	}
	if _, _, err := h.svc.RotateSecret(t.Context(), alice, w.ID); !errors.Is(err, ErrNoSecretKey) {
		t.Errorf("rotate without a key: %v", err)
	}
}

func TestLimitsAndOwnership(t *testing.T) {
	h := newHarness(t)
	ctx := t.Context()
	alice, bob := h.user("alice"), h.user("bob")
	in := Input{Name: "x", URL: "https://hooks.example.com/", EventTypes: []string{"document.created"}}
	var w Webhook
	for range MaxPerOwner {
		var err error
		w, _, err = h.svc.Create(ctx, alice, alice, in)
		h.must(err)
	}
	if _, _, err := h.svc.Create(ctx, alice, alice, in); !errors.Is(err, ErrLimit) {
		t.Errorf("one too many: %v", err)
	}
	for _, owner := range []int64{bob, Instance} {
		if _, _, err := h.svc.Create(ctx, owner, bob, in); err != nil {
			t.Errorf("another owner: %v", err)
		}
		name := "stolen"
		_, _, uerr := h.svc.Update(ctx, owner, w.ID, Patch{Name: &name})
		_, derr := h.svc.Delete(ctx, owner, w.ID)
		_, _, rerr := h.svc.RotateSecret(ctx, owner, w.ID)
		_, _, terr := h.svc.Test(ctx, owner, w.ID)
		_, _, lerr := h.svc.Deliveries(ctx, owner, w.ID, "", 0)
		_, _, eerr := h.svc.Redeliver(ctx, owner, w.ID, 1)
		for i, err := range []error{uerr, derr, rerr, terr, lerr, eerr} {
			if !errors.Is(err, ErrNotFound) {
				t.Errorf("owner %d, call %d: %v", owner, i, err)
			}
		}
	}
	for _, bad := range []Input{
		{Name: "", URL: in.URL, EventTypes: in.EventTypes},
		{Name: strings.Repeat("x", MaxNameLen+1), URL: in.URL, EventTypes: in.EventTypes},
		{Name: "a\nb", URL: in.URL, EventTypes: in.EventTypes},
		{Name: "x", URL: in.URL},
		{Name: "x", URL: in.URL, EventTypes: []string{"document.created", "lock.acquired"}},
		{Name: "x", URL: in.URL, EventTypes: []string{"ping"}},
	} {
		var inv *InvalidError
		if _, _, err := h.svc.Create(ctx, bob, bob, bad); !errors.As(err, &inv) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	var inv *InvalidError
	if _, _, err := h.svc.Create(ctx, Instance, bob, Input{Name: "x", URL: in.URL, EventTypes: []string{"notification.created"}}); !errors.As(err, &inv) {
		t.Errorf("instance-wide notifications: %v", err)
	}
}

func TestLogPagesAndRetention(t *testing.T) {
	h := newHarness(t)
	ctx := t.Context()
	alice := h.user("alice")
	w, _, err := h.svc.Create(ctx, alice, alice, Input{Name: "x", URL: "https://hooks.example.com/", EventTypes: []string{"document.created"}})
	h.must(err)
	now := h.clock.now()
	for i := range 5 {
		at := now.Add(-Retention - time.Hour + time.Duration(i)*30*time.Minute).UnixMilli()
		h.exec(`INSERT INTO webhook_deliveries (webhook_id, event_seq, event_type, payload, status, created_at) VALUES (?, ?, 'document.created', '{}', 'ok', ?)`, w.ID, i, at)
	}
	var ids []int64
	cursor := ""
	for {
		page, next, err := h.svc.Deliveries(ctx, alice, w.ID, cursor, 2)
		h.must(err)
		for _, d := range page {
			ids = append(ids, d.ID)
		}
		if cursor = next; next == "" {
			break
		}
	}
	if len(ids) != 5 || !slices.IsSortedFunc(ids, func(a, b int64) int { return int(b - a) }) {
		t.Errorf("pages: %v", ids)
	}
	if _, _, err := h.svc.Deliveries(ctx, alice, w.ID, "x", 2); !errors.Is(err, ErrInvalidCursor) {
		t.Errorf("bad cursor: %v", err)
	}
	n, err := h.svc.DeleteOld(ctx)
	if err != nil || n != 2 {
		t.Errorf("DeleteOld = %d, %v, want 2", n, err)
	}
	if got := len(h.log(alice, w.ID)); got != 3 {
		t.Errorf("%d left", got)
	}
	_, err = h.svc.Delete(ctx, alice, w.ID)
	h.must(err)
	var left int
	h.must(h.db.Reader().QueryRowContext(ctx, "SELECT COUNT(*) FROM webhook_deliveries").Scan(&left))
	if left != 0 {
		t.Errorf("%d deliveries of a deleted webhook", left)
	}
}

// TestSwitchingOffGivesUp: nothing waits for a webhook that is off.
func TestSwitchingOffGivesUp(t *testing.T) {
	h := newHarness(t)
	alice := h.user("alice")
	r := newReceiver(t)
	r.answer(http.StatusInternalServerError)
	w := h.hook(alice, r.URL, nil, events.TemplateCreated)
	h.bus.Publish(events.Event{Type: events.TemplateCreated})
	h.eventually("the first attempt", func() bool { d := h.log(alice, w.ID); return len(d) == 1 && d[0].Attempts == 1 })
	off := false
	_, after, err := h.svc.Update(t.Context(), alice, w.ID, Patch{Enabled: &off})
	h.must(err)
	if after.Enabled || after.DisabledReason != "" {
		t.Errorf("switched off: %+v", after)
	}
	if d := h.log(alice, w.ID)[0]; d.Status != StatusFailed || d.Error != errSwitchedOff || d.NextAttemptAt != nil {
		t.Errorf("waiting delivery: %+v", d)
	}
	h.clock.advance(time.Hour)
	h.svc.sender.poke([]int64{w.ID}, false)
	time.Sleep(50 * time.Millisecond)
	if n := len(r.seen()); n != 1 {
		t.Errorf("%d requests", n)
	}
}

func TestDroppedEventsAreCounted(t *testing.T) {
	h := newHarness(t)
	h.stop()
	h.build(testKey)
	h.svc.sub = h.bus.Subscribe("webhooks", 1) // nobody reads it
	for range 3 {
		h.bus.Publish(events.Event{Type: events.TemplateCreated})
	}
	if n := h.svc.Dropped(); n != 2 {
		t.Errorf("Dropped = %d, want 2", n)
	}
	// The queue can't be written: counted, not retried for ever.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	h.svc.enqueue(ctx, []delivery{{webhook: 1, seq: 1, typ: events.TemplateCreated, payload: "{}"}})
	if n := h.svc.Dropped(); n != 3 {
		t.Errorf("Dropped = %d, want 3", n)
	}
	m := &matcher{s: h.svc}
	seqs := func(s ...uint64) (out []events.Event) {
		for _, n := range s {
			out = append(out, events.Event{Seq: n})
		}
		return out
	}
	if n := m.gap(seqs(4, 5)); n != 0 {
		t.Errorf("first batch: gap %d", n)
	}
	if n := m.gap(seqs(7, 8, 11)); n != 3 {
		t.Errorf("gap = %d, want 3", n)
	}
	var none *Service
	if none.Dropped() != 0 {
		t.Error("nil service")
	}
}
