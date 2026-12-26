package webhooks

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/dbtest"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/rbac"
)

const testKey = "0123456789abcdef0123456789abcdef"

// clock is a settable clock.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// harness is a database with users and projects, a bus and a service.
type harness struct {
	t     testing.TB
	db    *db.DB
	roles *rbac.Manager
	bus   *events.Bus
	clock *clock
	svc   *Service

	mu  sync.Mutex
	off []Disabled
}

func newHarness(t testing.TB) *harness {
	h := &harness{t: t, db: dbtest.Open(t), clock: &clock{t: time.Now()}}
	h.roles = rbac.NewManager(h.db)
	h.start(testKey)
	t.Cleanup(h.stop)
	return h
}

// build makes a service (and bus) on the harness's database, not started.
func (h *harness) build(key string) {
	h.t.Helper()
	h.bus = events.New(events.Options{Logger: slog.New(slog.DiscardHandler)})
	checker := rbac.New(h.db)
	svc, err := New(Options{
		DB: h.db, Bus: h.bus, SecretKey: key, AllowPrivate: true, Version: "test", Now: h.clock.now,
		Logger: slog.New(slog.DiscardHandler),
		Visible: func(ctx context.Context, u *auth.User) ([]int64, error) {
			ps, err := checker.Visible(ctx, u)
			ids := make([]int64, len(ps))
			for i, p := range ps {
				ids[i] = p.ID
			}
			return ids, err
		},
		OnDisabled: func(d Disabled) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.off = append(h.off, d)
		},
	})
	h.must(err)
	h.svc = svc
}

func (h *harness) start(key string) {
	h.t.Helper()
	h.build(key)
	h.svc.Start()
}

func (h *harness) stop() {
	h.bus.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := h.svc.Close(ctx); err != nil {
		h.t.Errorf("close: %v", err)
	}
}

func (h *harness) must(err error) {
	h.t.Helper()
	if err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) user(name string) int64 {
	h.t.Helper()
	u, err := h.db.Write.CreateUser(h.t.Context(), gen.CreateUserParams{Username: name, PasswordHash: "x", Now: 1})
	h.must(err)
	return u.ID
}

func (h *harness) project(owner int64, slug string) int64 {
	h.t.Helper()
	p, err := h.db.Write.CreateProject(h.t.Context(), gen.CreateProjectParams{OwnerID: owner, Name: slug, Slug: slug, Now: 1})
	h.must(err)
	return p.ID
}

func (h *harness) hook(owner int64, url string, project *int64, types ...events.Type) Webhook {
	h.t.Helper()
	in := Input{Name: "hook", URL: url, ProjectID: project, Enabled: true}
	if len(types) == 0 {
		types = OfferedTypes(owner == Instance)
	}
	for _, t := range types {
		in.EventTypes = append(in.EventTypes, string(t))
	}
	by := owner
	if by == Instance {
		by = 1
	}
	w, _, err := h.svc.Create(h.t.Context(), owner, by, in)
	h.must(err)
	return w
}

func (h *harness) exec(query string, args ...any) {
	h.t.Helper()
	_, err := h.db.Writer().ExecContext(h.t.Context(), query, args...)
	h.must(err)
}

// queued inserts a pending delivery that is due now.
func (h *harness) queued(webhook int64, attempts int) {
	h.t.Helper()
	now := h.clock.now().UnixMilli()
	h.exec(`INSERT INTO webhook_deliveries (webhook_id, event_seq, event_type, payload, status, attempts, next_attempt_at, created_at)
		VALUES (?, 1, 'document.updated', '{}', 'pending', ?, ?, ?)`, webhook, attempts, now, now)
	h.svc.sender.poke([]int64{webhook}, false)
}

func (h *harness) log(owner, id int64) []Delivery {
	h.t.Helper()
	ds, _, err := h.svc.Deliveries(h.t.Context(), owner, id, "", MaxPageSize)
	h.must(err)
	return ds
}

// one returns owner's webhook id as List shows it.
func (h *harness) one(owner, id int64) Webhook {
	h.t.Helper()
	ws, err := h.svc.List(h.t.Context(), owner)
	h.must(err)
	for _, w := range ws {
		if w.ID == id {
			return w
		}
	}
	h.t.Fatalf("webhook %d not listed", id)
	return Webhook{}
}

// eventually waits until ok answers true.
func (h *harness) eventually(what string, ok func() bool) {
	h.t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	h.t.Fatalf("timed out waiting for %s", what)
}

// got is a request a receiver saw.
type got struct {
	header http.Header
	body   string
	Payload
}

// receiver records requests and answers with status (0 = 200).
type receiver struct {
	*httptest.Server
	mu     sync.Mutex
	reqs   []got
	status int
	hold   chan struct{} // requests wait until it is closed
}

func newReceiver(t testing.TB) *receiver {
	r := &receiver{}
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		b, _ := io.ReadAll(req.Body)
		g := got{header: req.Header.Clone(), body: string(b)}
		_ = json.Unmarshal(b, &g.Payload)
		r.mu.Lock()
		r.reqs = append(r.reqs, g)
		status, hold := r.status, r.hold
		r.mu.Unlock()
		if hold != nil {
			select {
			case <-hold:
			case <-req.Context().Done():
			}
		}
		if status != 0 {
			w.WriteHeader(status)
		}
	}))
	t.Cleanup(r.Close)
	return r
}

func (r *receiver) answer(status int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.status = status
}

func (r *receiver) seen() []got {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]got(nil), r.reqs...)
}

func (r *receiver) types() string {
	s := ""
	for _, g := range r.seen() {
		s += fmt.Sprintf("%s/%d/%d ", g.Type, g.ProjectID, g.DocumentID)
	}
	return s
}

// marker publishes an event every webhook of a user gets (a workspace
// template) and waits until r has it, so what came before was handled.
func (h *harness) marker(r *receiver) {
	h.t.Helper()
	h.bus.Publish(events.Event{Type: events.TemplateCreated, Meta: map[string]any{"template_id": int64(99)}})
	n := 0
	h.eventually("the marker event", func() bool {
		n = 0
		for _, g := range r.seen() {
			if g.Type == string(events.TemplateCreated) {
				n++
			}
		}
		return n > 0
	})
	r.mu.Lock()
	defer r.mu.Unlock()
	kept := r.reqs[:0]
	for _, g := range r.reqs {
		if g.Type != string(events.TemplateCreated) {
			kept = append(kept, g)
		}
	}
	r.reqs = kept
}
