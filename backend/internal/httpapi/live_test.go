package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/insights"
	"github.com/vukilis/bedocu/internal/live"
	"github.com/vukilis/bedocu/internal/locks"
	"github.com/vukilis/bedocu/internal/notify"
	"github.com/vukilis/bedocu/internal/prefs"
	"github.com/vukilis/bedocu/internal/present"
	"github.com/vukilis/bedocu/internal/rbac"
	"github.com/vukilis/bedocu/internal/users"
)

// liveEnv is eventsEnv with the live hub, presentations and presence wired
// like serve.go, served by a real HTTP server for the streams.
type liveEnv struct {
	*eventsEnv
	hub *live.Hub
	srv *httptest.Server
}

func newLiveEnv(t *testing.T, opts live.Options) *liveEnv {
	t.Helper()
	e := newEventsEnv(t)
	logger := slog.New(slog.DiscardHandler)
	r := rbac.New(e.db)
	opts.Bus, opts.Logger, opts.Visible = e.bus, logger, LiveVisible(r)
	hub := live.New(opts)
	t.Cleanup(hub.Close)
	defaults := config.Default().Defaults
	defaults.ViewerInsights = true
	e.h = NewRouter(Deps{
		Logger: logger, DB: e.db, Auth: e.svc, Notes: e.busNotes, RBAC: r, Roles: rbac.NewManager(e.db),
		Users: users.NewService(users.Config{DB: e.db, Hasher: e.svc.Hasher(), Notes: e.busNotes, PasswordMinLength: 12}),
		Locks: locks.New(), Audit: e.audit, Notify: notify.NewService(e.db, logger),
		Prefs: prefs.NewService(e.db, defaults), Insights: insights.NewService(e.db, defaults.ViewerInsights),
		Events: e.bus, Live: hub, Present: present.New(),
	})
	srv := httptest.NewServer(e.h)
	t.Cleanup(srv.Close)
	return &liveEnv{eventsEnv: e, hub: hub, srv: srv}
}

type frame struct {
	ID, Event, Data string
	Comment         bool
}

type sseStream struct {
	resp   *http.Response
	frames chan frame
	cancel context.CancelFunc
}

// open starts an event stream as user; lastID "" sends no Last-Event-ID.
func (e *liveEnv) open(t *testing.T, user, lastID string) (*sseStream, *http.Response) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.srv.URL+"/api/v1/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: e.cookies[user]})
	if lastID != "" {
		req.Header.Set("Last-Event-ID", lastID)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Cleanup(func() { cancel(); _ = resp.Body.Close() })
		return nil, resp
	}
	s := &sseStream{resp: resp, frames: make(chan frame, 256), cancel: cancel}
	t.Cleanup(s.close)
	go s.read(resp.Body)
	return s, resp
}

func (s *sseStream) close() { s.cancel(); _ = s.resp.Body.Close() }

func (s *sseStream) read(body io.Reader) {
	defer close(s.frames)
	br := bufio.NewReader(body)
	var f frame
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimSuffix(line, "\n")
		switch {
		case line == "":
			if f.Event != "" || f.Comment {
				s.frames <- f
			}
			f = frame{}
		case strings.HasPrefix(line, ":"):
			f.Comment = true
		case strings.HasPrefix(line, "id: "):
			f.ID = strings.TrimPrefix(line, "id: ")
		case strings.HasPrefix(line, "event: "):
			f.Event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			f.Data = strings.TrimPrefix(line, "data: ")
		}
	}
}

// next returns the next frame that is not a ping comment.
func (s *sseStream) next(t *testing.T) frame {
	t.Helper()
	for {
		select {
		case f, ok := <-s.frames:
			if !ok {
				t.Fatal("stream ended")
			}
			if f.Comment {
				continue
			}
			return f
		case <-time.After(5 * time.Second):
			t.Fatal("no frame")
		}
	}
}

// ended waits until the stream is closed by the server.
func (s *sseStream) ended(t *testing.T) {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case _, ok := <-s.frames:
			if !ok {
				return
			}
		case <-timeout:
			t.Fatal("stream still open")
		}
	}
}

func wire(t *testing.T, f frame) live.Wire {
	t.Helper()
	var w live.Wire
	if err := json.Unmarshal([]byte(f.Data), &w); err != nil {
		t.Fatalf("decode %q: %v", f.Data, err)
	}
	return w
}

func TestEventStreamFiltersPerUser(t *testing.T) {
	e := newLiveEnv(t, live.Options{})
	p := e.createProject(t, "alice", "Docs")
	sa, resp := e.open(t, "alice", "")
	for k, v := range map[string]string{"Content-Type": "text/event-stream", "Cache-Control": "no-store", "X-Accel-Buffering": "no"} {
		if got := resp.Header.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	hello := sa.next(t)
	var h HelloEvent
	if err := json.Unmarshal([]byte(hello.Data), &h); err != nil || hello.Event != "hello" || h.Epoch != e.bus.Epoch() || h.HeartbeatMS != 25000 {
		t.Fatalf("hello %+v %+v %v", hello, h, err)
	}
	if hello.ID != e.hub.EventID(h.Seq) {
		t.Fatalf("hello id %q, seq %d", hello.ID, h.Seq)
	}
	sb, _ := e.open(t, "bob", "")
	sb.next(t) // hello

	doc := e.createDocument(t, "alice", p.ID, "Intro", "secret content")
	f := sa.next(t)
	w := wire(t, f)
	if f.Event != "document.created" || w.DocumentID != doc.ID || w.ProjectID != p.ID || w.Meta["title"] != "Intro" {
		t.Fatalf("alice got %+v", f)
	}
	if strings.Contains(f.Data, "secret content") || strings.Contains(f.Data, "user_ids") {
		t.Fatalf("frame leaks: %s", f.Data)
	}
	if f.ID != e.hub.EventID(w.Seq) {
		t.Fatalf("id %q for seq %d", f.ID, w.Seq)
	}
	// Bob can't see Docs: his next frame is his own project.
	e.createProject(t, "bob", "Bob's")
	if f := sb.next(t); f.Event != "project.created" {
		t.Fatalf("bob got %+v", f)
	}
	// Shared with bob afterwards: the access change and later events reach him.
	e.grant(t, "bob", p.ID, false)
	e.bus.Publish(events.Event{Type: events.AccessChanged, ProjectID: p.ID})
	if f := sb.next(t); f.Event != "access.changed" {
		t.Fatalf("bob got %+v", f)
	}
	wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("/api/v1/documents/%d/lock", doc.ID), `{"token":"alice-tab-aaaaaaaaaa"}`), http.StatusOK, "")
	if f := sb.next(t); f.Event != "lock.acquired" {
		t.Fatalf("bob got %+v", f)
	}
}

func TestEventStreamReplayAndResync(t *testing.T) {
	e := newLiveEnv(t, live.Options{})
	p := e.createProject(t, "alice", "Docs")
	s, _ := e.open(t, "alice", "")
	s.next(t)
	e.createDocument(t, "alice", p.ID, "One", "1")
	first := s.next(t)
	e.createDocument(t, "alice", p.ID, "Two", "2")
	e.createDocument(t, "alice", p.ID, "Three", "3")
	s.next(t)
	s.next(t)
	s.close()

	// Reconnect after the first: the two missed notes are replayed.
	r, _ := e.open(t, "alice", first.ID)
	if h := r.next(t); h.Event != "hello" || h.ID != first.ID {
		t.Fatalf("hello %+v, want id %s", h, first.ID)
	}
	for _, title := range []string{"Two", "Three"} {
		if f := r.next(t); f.Event != "document.created" || wire(t, f).Meta["title"] != title {
			t.Fatalf("replay got %+v, want %s", f, title)
		}
	}
	// Another epoch: resync.
	x, _ := e.open(t, "alice", "1-1")
	if h := x.next(t); h.Event != "hello" || h.ID != "" {
		t.Fatalf("hello %+v", h)
	}
	if f := x.next(t); f.Event != "resync" {
		t.Fatalf("got %+v, want resync", f)
	}
	// ?last_event_id= works like the header.
	req, _ := http.NewRequest(http.MethodGet, e.srv.URL+"/api/v1/events?last_event_id=garbage", nil)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: e.cookies["alice"]})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	q := &sseStream{resp: resp, frames: make(chan frame, 16), cancel: func() {}}
	defer q.close()
	go q.read(resp.Body)
	q.next(t)
	if f := q.next(t); f.Event != "resync" {
		t.Fatalf("query param: got %+v", f)
	}
}

func TestEventStreamPingChecksSession(t *testing.T) {
	e := newLiveEnv(t, live.Options{Heartbeat: 50 * time.Millisecond})
	s, _ := e.open(t, "alice", "")
	s.next(t)
	// A ping arrives.
	select {
	case f := <-s.frames:
		if !f.Comment {
			t.Fatalf("got %+v, want a ping", f)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no ping")
	}
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/auth/logout", ""), http.StatusNoContent, "")
	s.ended(t)
}

func TestEventStreamLimitsAndShutdown(t *testing.T) {
	e := newLiveEnv(t, live.Options{MaxPerUser: 2})
	a, _ := e.open(t, "alice", "")
	e.open(t, "alice", "")
	if s, resp := e.open(t, "alice", ""); s != nil || resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("third stream: %d", resp.StatusCode)
	} else if body := readAll(t, resp); !strings.Contains(body, CodeTooManyStreams) {
		t.Fatalf("body %s", body)
	}
	a.next(t)
	// HTTP shutdown: the hub closes and the streams end.
	e.hub.Close()
	a.ended(t)
	if _, resp := e.open(t, "bob", ""); resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("after close: %d", resp.StatusCode)
	}
	// Anonymous: 401.
	resp, err := http.Get(e.srv.URL + "/api/v1/events")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", resp.StatusCode)
	}
}

func readAll(t *testing.T, resp *http.Response) string {
	t.Helper()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

func TestEventsPresenceChanged(t *testing.T) {
	e := newLiveEnv(t, live.Options{})
	p := e.createProject(t, "alice", "Docs")
	doc := e.createDocument(t, "alice", p.ID, "Intro", "hello")
	e.grant(t, "bob", p.ID, false)
	e.settle(t)
	path := fmt.Sprintf("/api/v1/documents/%d/presence", doc.ID)
	wantStatus(t, e.as("bob", http.MethodPut, path, `{"token":"bob-view-bbbbbbbbbbbb"}`), http.StatusOK, "")
	ev := only(t, e.settle(t), events.PresenceChanged)
	if ev.DocumentID != doc.ID || ev.ProjectID != p.ID || ev.ActorID != e.ids["bob"] {
		t.Fatalf("presence.changed = %+v", ev)
	}
	// Heartbeat and a second tab of the same user: no change.
	wantStatus(t, e.as("bob", http.MethodPut, path, `{"token":"bob-view-bbbbbbbbbbbb"}`), http.StatusOK, "")
	wantStatus(t, e.as("bob", http.MethodPut, path, `{"token":"bob-view-cccccccccccc"}`), http.StatusOK, "")
	none(t, e.settle(t))
	// Closing one tab: still online. Closing the last: changed.
	wantStatus(t, e.as("bob", http.MethodDelete, path, "", withHeader(PresenceTokenHeader, "bob-view-cccccccccccc")), http.StatusNoContent, "")
	none(t, e.settle(t))
	wantStatus(t, e.as("bob", http.MethodDelete, path, "", withHeader(PresenceTokenHeader, "bob-view-bbbbbbbbbbbb")), http.StatusNoContent, "")
	only(t, e.settle(t), events.PresenceChanged)
}

func TestPresentationAPI(t *testing.T) {
	e := newLiveEnv(t, live.Options{})
	p := e.createProject(t, "alice", "Docs")
	doc := e.createDocument(t, "alice", p.ID, "Deck", "# One\n\n# Two\n\n# Three")
	e.grant(t, "bob", p.ID, false) // read
	other := e.createProject(t, "admin", "Hidden")
	hiddenDoc := e.createDocument(t, "admin", other.ID, "Secret", "x")
	viewOnly := e.createProject(t, "admin", "Titles")
	viewDoc := e.createDocument(t, "admin", viewOnly.ID, "Title only", "x")
	e.grantView(t, "bob", viewOnly.ID)
	e.settle(t)
	path := fmt.Sprintf("/api/v1/documents/%d/presentation", doc.ID)
	tokA, tokA2, tokB := "alice-deck-aaaaaaaaaa", "alice-deck-bbbbbbbbbb", "bob-follow-cccccccccc"

	// Nothing yet.
	if got := decodeBody[PresentationResponse](t, e.as("bob", http.MethodGet, path, "")); got.Presentation != nil {
		t.Fatalf("presentation %+v", got.Presentation)
	}
	// Hidden: 404; view-only: 403; bad slide: 400.
	wantStatus(t, e.as("bob", http.MethodGet, fmt.Sprintf("/api/v1/documents/%d/presentation", hiddenDoc.ID), ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("bob", http.MethodPut, fmt.Sprintf("/api/v1/documents/%d/presentation", viewDoc.ID),
		`{"token":"`+tokB+`","slide":0,"slides":1}`), http.StatusForbidden, CodeForbidden)
	wantStatus(t, e.as("alice", http.MethodPut, path, `{"token":"`+tokA+`","slide":3,"slides":3}`), http.StatusBadRequest, CodeBadRequest)

	// Start.
	rec := e.as("alice", http.MethodPut, path, `{"token":"`+tokA+`","slide":0,"slides":3}`)
	wantStatus(t, rec, http.StatusOK, "")
	got := decodeBody[PresentationResponse](t, rec).Presentation
	if got == nil || got.Presenter.ID != e.ids["alice"] || got.Slide != 0 || got.Slides != 3 || got.Followers != 0 {
		t.Fatalf("started %+v", got)
	}
	ev := only(t, e.settle(t), events.PresentationStarted)
	if ev.DocumentID != doc.ID || ev.ProjectID != p.ID || ev.Meta["takeover"] != false || len(ev.UserIDs) != 0 {
		t.Fatalf("presentation.started = %+v", ev)
	}
	// Bob follows; the slide moves: user-scoped event to bob only.
	vpath := path + "/viewers"
	rec = e.as("bob", http.MethodPut, vpath, `{"token":"`+tokB+`"}`)
	wantStatus(t, rec, http.StatusOK, "")
	if f := decodeBody[PresentationResponse](t, rec).Presentation; f == nil || f.Followers != 1 {
		t.Fatalf("follow %+v", f)
	}
	wantStatus(t, e.as("alice", http.MethodPut, path, `{"token":"`+tokA+`","slide":0,"slides":3}`), http.StatusOK, "")
	none(t, e.settle(t)) // heartbeat without a move
	wantStatus(t, e.as("alice", http.MethodPut, path, `{"token":"`+tokA+`","slide":1,"slides":3}`), http.StatusOK, "")
	ev = only(t, e.settle(t), events.PresentationSlide)
	if len(ev.UserIDs) != 1 || ev.UserIDs[0] != e.ids["bob"] || ev.Meta["slide"] != 1 {
		t.Fatalf("presentation.slide = %+v", ev)
	}
	// Bob can't present over it; alice's other tab can only with force.
	rec = e.as("bob", http.MethodPut, path, `{"token":"`+tokB+`","slide":0,"slides":3,"force":true}`)
	wantStatus(t, rec, http.StatusConflict, CodePresentationActive)
	if b := decodeBody[PresentationActiveBody](t, rec); b.Presentation.Presenter.ID != e.ids["alice"] || b.Presentation.Slide != 1 {
		t.Fatalf("409 body %+v", b)
	}
	wantStatus(t, e.as("alice", http.MethodPut, path, `{"token":"`+tokA2+`","slide":2,"slides":3}`), http.StatusConflict, CodePresentationActive)
	wantStatus(t, e.as("alice", http.MethodPut, path, `{"token":"`+tokA2+`","slide":2,"slides":3,"force":true}`), http.StatusOK, "")
	if ev = only(t, e.settle(t), events.PresentationStarted); ev.Meta["takeover"] != true {
		t.Fatalf("takeover event %+v", ev)
	}
	// The old tab can't end it; the new one can.
	wantStatus(t, e.as("alice", http.MethodDelete, path, "", withHeader(PresentationTokenHeader, tokA)), http.StatusNoContent, "")
	none(t, e.settle(t))
	wantStatus(t, e.as("alice", http.MethodDelete, path, "", withHeader(PresentationTokenHeader, tokA2)), http.StatusNoContent, "")
	ev = only(t, e.settle(t), events.PresentationEnded)
	if ev.ProjectID != p.ID || ev.DocumentID != doc.ID {
		t.Fatalf("presentation.ended = %+v", ev)
	}
	// The follower's heartbeat learns it ended.
	if f := decodeBody[PresentationResponse](t, e.as("bob", http.MethodPut, vpath, `{"token":"`+tokB+`"}`)); f.Presentation != nil {
		t.Fatalf("after end %+v", f.Presentation)
	}
	wantStatus(t, e.as("bob", http.MethodDelete, vpath, "", withHeader(PresentationTokenHeader, tokB)), http.StatusNoContent, "")

	// Audit: start, takeover start, end.
	var starts, takeovers, ends int
	for _, a := range e.auditEntries(t, "document") {
		if a.TargetID != fmt.Sprint(doc.ID) {
			continue
		}
		switch a.Action {
		case "present_start":
			starts++
			if a.Meta["takeover"] == true {
				takeovers++
			}
			if a.Meta["title"] != "Deck" {
				t.Errorf("present_start meta %v", a.Meta)
			}
		case "present_end":
			ends++
			if a.Meta["title"] != "Deck" {
				t.Errorf("present_end meta %v", a.Meta)
			}
		}
	}
	if starts != 2 || takeovers != 1 || ends != 1 {
		t.Fatalf("audit starts %d takeovers %d ends %d", starts, takeovers, ends)
	}
}
