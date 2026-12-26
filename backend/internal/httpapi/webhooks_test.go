package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/apikeys"
	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db/dbtest"
	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/notify"
	"github.com/vukilis/bedocu/internal/rbac"
	"github.com/vukilis/bedocu/internal/users"
	"github.com/vukilis/bedocu/internal/webhooks"
)

type hookEnv struct {
	*notesEnv
	bus   *events.Bus
	hooks *webhooks.Service
}

// newHookEnv: notes, permissions and webhooks on one bus; admin, alice and
// bob are logged in. Webhooks may reach httptest servers unless strict.
func newHookEnv(t *testing.T, key string, strict bool) *hookEnv {
	t.Helper()
	ctx := context.Background()
	d := dbtest.Open(t)
	logger := slog.New(slog.DiscardHandler)
	opts := auth.DefaultOptions()
	opts.BaseURL = testOrigin
	hasher := auth.NewHasher(auth.Argon2Params{Memory: 64, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32})
	svc := auth.NewService(auth.ServiceConfig{DB: d, Options: opts, Hasher: hasher, Logger: logger})
	if _, err := auth.Bootstrap(ctx, d, hasher, auth.AdminCredentials{Username: "admin", Password: testPassword}, 12, logger); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "notes")
	store, err := notes.OpenStore(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	bus := events.New(events.Options{Logger: logger})
	ns := notes.NewService(d, store, notes.Options{Logger: logger, Events: bus})
	log := audit.New(d, audit.Options{Logger: logger})
	t.Cleanup(func() { _ = log.Close(context.Background()) })
	checker := rbac.New(d)
	hooks, err := webhooks.New(webhooks.Options{
		DB: d, Bus: bus, Visible: LiveVisible(checker), SecretKey: key, AllowPrivate: !strict, Version: "test", Logger: logger,
	})
	if err != nil {
		t.Fatal(err)
	}
	hooks.Start()
	t.Cleanup(func() {
		bus.Close()
		if err := hooks.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	cfg := config.Default()
	h := NewRouter(Deps{
		Logger: logger, DB: d, Auth: svc, Notes: ns, RBAC: checker, Audit: log, Config: &cfg,
		Users: users.NewService(users.Config{DB: d, Hasher: hasher, Notes: ns, PasswordMinLength: 12}),
		Roles: rbac.NewManager(d), Notify: notify.NewService(d, logger),
		APIKeys: apikeys.New(d, logger, nil), Events: bus, Webhooks: hooks,
	})
	e := &hookEnv{
		notesEnv: &notesEnv{
			authEnv: &authEnv{h: h, db: d, svc: svc}, root: root, cookies: map[string]string{}, ids: map[string]int64{}, audit: log,
		},
		bus: bus, hooks: hooks,
	}
	e.login(t, "admin")
	for _, name := range []string{"alice", "bob"} {
		wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/users", `{"username":"`+name+`","password":"`+testPassword+`"}`), http.StatusCreated, "")
		e.login(t, name)
	}
	return e
}

func (e *hookEnv) login(t *testing.T, name string) {
	t.Helper()
	rec := e.do(http.MethodPost, "/api/v1/auth/login", `{"username":"`+name+`","password":"`+testPassword+`"}`)
	wantStatus(t, rec, http.StatusOK, "")
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.CookieName {
			e.cookies[name] = c.Value
		}
	}
	me := decodeBody[struct {
		ID int64 `json:"id"`
	}](t, e.as(name, http.MethodGet, "/api/v1/me", ""))
	e.ids[name] = me.ID
}

func (e *hookEnv) create(t *testing.T, user, base, body string) WebhookSecretResponse {
	t.Helper()
	rec := e.as(user, http.MethodPost, base, body)
	wantStatus(t, rec, http.StatusCreated, "")
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("the answer with the secret is cacheable")
	}
	return decodeBody[WebhookSecretResponse](t, rec)
}

// sink records the requests a webhook sends.
type sink struct {
	*httptest.Server
	mu     sync.Mutex
	bodies []string
	heads  []http.Header
	status int
}

func newSink(t *testing.T) *sink {
	s := &sink{status: http.StatusNoContent}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.bodies, s.heads = append(s.bodies, string(b)), append(s.heads, r.Header.Clone())
		w.WriteHeader(s.status)
	}))
	t.Cleanup(s.Close)
	return s
}

// wait returns the first body that contains part.
func (s *sink) wait(t *testing.T, part string) (string, http.Header) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		s.mu.Lock()
		i := slices.IndexFunc(s.bodies, func(b string) bool { return strings.Contains(b, part) })
		if i >= 0 {
			defer s.mu.Unlock()
			return s.bodies[i], s.heads[i]
		}
		s.mu.Unlock()
	}
	t.Fatalf("no request with %s", part)
	return "", nil
}

func (s *sink) all() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.bodies, "\n")
}

const mine, instance = "/api/v1/me/webhooks", "/api/v1/admin/webhooks"

const hookKey = "0123456789abcdef0123456789abcdef"

func TestWebhooksEndToEnd(t *testing.T) {
	e := newHookEnv(t, hookKey, false)
	s := newSink(t)
	p := e.createProject(t, "alice", "Top secret project")
	h := e.create(t, "alice", mine, fmt.Sprintf(`{"name":"CI","url":"%s/hook?token=t0ken","event_types":["document.updated","document.created"],"project_id":%d}`, s.URL, p.ID))
	if !h.Enabled || h.ProjectID == nil || h.ProjectName != "Top secret project" || h.CreatedBy != "alice" || !strings.HasPrefix(h.Secret, "whsec_") {
		t.Fatalf("created %+v", h)
	}

	d := e.createDocument(t, "alice", p.ID, "Launch plan", "nobody may read this")
	body, head := s.wait(t, "document.created")
	if want := webhooks.Sign(h.Secret, head.Get("X-Bedocu-Timestamp"), body); head.Get("X-Bedocu-Signature") != want {
		t.Errorf("signature %s, want %s", head.Get("X-Bedocu-Signature"), want)
	}
	var ev webhooks.Payload
	if err := json.Unmarshal([]byte(body), &ev); err != nil || ev.DocumentID != d.ID || ev.ProjectID != p.ID || ev.ActorID != e.ids["alice"] {
		t.Errorf("payload %s", body)
	}
	wantStatus(t, e.do(http.MethodPut, fmt.Sprintf("/api/v1/documents/%d", d.ID), `{"title":"Launch plan 2","content":"nobody may read this either"}`,
		withCookie(e.cookies["alice"]), func(r *http.Request) { r.Header.Set("If-Match", fmt.Sprintf("%d", d.Version)) }), http.StatusOK, "")
	body, _ = s.wait(t, "document.updated")
	if !strings.Contains(body, `"fields":`) {
		t.Errorf("payload without the changed fields: %s", body)
	}
	for _, leak := range []string{"Launch", "nobody", "secret project", "launch"} {
		if strings.Contains(s.all(), leak) {
			t.Errorf("payloads hold %q:\n%s", leak, s.all())
		}
	}

	// The list and the log show no secret.
	rec := e.as("alice", http.MethodGet, mine, "")
	list := decodeBody[WebhooksResponse](t, rec)
	if len(list.Items) != 1 || !list.SecretKeyConfigured || !list.AllowPrivate || list.Max != webhooks.MaxPerOwner ||
		!slices.Contains(list.EventTypes, "notification.created") || slices.Contains(list.EventTypes, "lock.acquired") ||
		strings.Contains(rec.Body.String(), "whsec_") {
		t.Errorf("list: %s", rec.Body.String())
	}
	path := fmt.Sprintf("%s/%d", mine, h.ID)
	var log WebhookDeliveriesResponse
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		log = decodeBody[WebhookDeliveriesResponse](t, e.as("alice", http.MethodGet, path+"/deliveries?limit=1", ""))
		if len(log.Items) == 1 && log.Items[0].Status == "ok" && log.NextCursor != nil {
			break
		}
	}
	if len(log.Items) != 1 || log.Items[0].EventType != "document.updated" || log.Items[0].Status != "ok" ||
		log.Items[0].StatusCode == nil || *log.Items[0].StatusCode != 204 || log.MaxAttempts != 8 || log.NextCursor == nil {
		t.Fatalf("log: %+v", log)
	}
	next := decodeBody[WebhookDeliveriesResponse](t, e.as("alice", http.MethodGet, path+"/deliveries?limit=1&cursor="+*log.NextCursor, ""))
	if len(next.Items) != 1 || next.Items[0].EventType != "document.created" || next.NextCursor != nil {
		t.Fatalf("second page: %+v", next)
	}
	wantStatus(t, e.as("alice", http.MethodGet, path+"/deliveries?cursor=x", ""), http.StatusBadRequest, CodeBadRequest)

	// Test, rotate, send again, switch off, delete.
	rec = e.as("alice", http.MethodPost, path+"/test", "")
	wantStatus(t, rec, http.StatusOK, "")
	if x := decodeBody[WebhookDeliveryResponse](t, rec); x.Status != "ok" || x.EventType != "ping" || !strings.Contains(string(x.Payload), `"webhook_id"`) {
		t.Errorf("test: %+v", x)
	}
	rec = e.as("alice", http.MethodPost, path+"/rotate-secret", "")
	wantStatus(t, rec, http.StatusOK, "")
	if x := decodeBody[WebhookSecretResponse](t, rec); x.Secret == h.Secret || !strings.HasPrefix(x.Secret, "whsec_") || rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("rotate")
	}
	redeliver := fmt.Sprintf("%s/deliveries/%d/redeliver", path, log.Items[0].ID)
	wantStatus(t, e.as("alice", http.MethodPost, redeliver, ""), http.StatusOK, "")
	wantStatus(t, e.as("alice", http.MethodPost, path+"/deliveries/999999/redeliver", ""), http.StatusNotFound, CodeNotFound)
	rec = e.as("alice", http.MethodPatch, path, `{"enabled":false,"name":"CI 2","project_id":null}`)
	wantStatus(t, rec, http.StatusOK, "")
	if x := decodeBody[WebhookResponse](t, rec); x.Enabled || x.Name != "CI 2" || x.ProjectLimited || x.ProjectID != nil || len(x.EventTypes) != 2 || x.URL != h.URL {
		t.Errorf("patched: %+v", x)
	}
	wantStatus(t, e.as("alice", http.MethodPost, redeliver, ""), http.StatusConflict, CodeWebhookDisabled)
	wantStatus(t, e.as("alice", http.MethodDelete, path, ""), http.StatusNoContent, "")
	wantStatus(t, e.as("alice", http.MethodDelete, path, ""), http.StatusNotFound, CodeNotFound)

	// The activity log names the host, never the URL or the secret.
	entries := e.auditEntries(t, "webhook")
	var got []string
	for _, a := range entries {
		got = append(got, a.Category+"/"+a.Action)
	}
	if !slices.Equal(got, []string{
		"settings/webhook_create", "settings/webhook_test", "settings/webhook_secret_rotate",
		"settings/webhook_redeliver", "settings/webhook_update", "settings/webhook_delete",
	}) {
		t.Errorf("logged %v", got)
	}
	raw, _ := json.Marshal(entries)
	if strings.Contains(string(raw), "t0ken") || strings.Contains(string(raw), "whsec_") || !strings.Contains(string(raw), strings.TrimPrefix(s.URL, "http://")) {
		t.Errorf("log: %s", raw)
	}
}

func TestWebhookAccess(t *testing.T) {
	e := newHookEnv(t, hookKey, false)
	s := newSink(t)
	p := e.createProject(t, "alice", "Hidden plans")
	body := fmt.Sprintf(`{"name":"x","url":"%s","event_types":["document.created"]}`, s.URL)
	h := e.create(t, "alice", mine, body)
	all := e.create(t, "admin", instance, body)

	// Another user's webhook (or an instance-wide one) looks like none.
	for _, c := range []struct {
		user, base string
		id         int64
	}{{"bob", mine, h.ID}, {"admin", mine, h.ID}, {"admin", instance, h.ID}, {"admin", mine, all.ID}} {
		path := fmt.Sprintf("%s/%d", c.base, c.id)
		wantStatus(t, e.as(c.user, http.MethodPatch, path, `{"name":"y"}`), http.StatusNotFound, CodeNotFound)
		wantStatus(t, e.as(c.user, http.MethodPost, path+"/test", ""), http.StatusNotFound, CodeNotFound)
		wantStatus(t, e.as(c.user, http.MethodPost, path+"/rotate-secret", ""), http.StatusNotFound, CodeNotFound)
		wantStatus(t, e.as(c.user, http.MethodGet, path+"/deliveries", ""), http.StatusNotFound, CodeNotFound)
		wantStatus(t, e.as(c.user, http.MethodPost, path+"/deliveries/1/redeliver", ""), http.StatusNotFound, CodeNotFound)
		wantStatus(t, e.as(c.user, http.MethodDelete, path, ""), http.StatusNotFound, CodeNotFound)
	}
	if list := decodeBody[WebhooksResponse](t, e.as("bob", http.MethodGet, mine, "")); len(list.Items) != 0 {
		t.Errorf("bob sees %+v", list.Items)
	}
	// Instance-wide ones are the admins'.
	wantStatus(t, e.as("alice", http.MethodGet, instance, ""), http.StatusForbidden, CodeForbidden)
	wantStatus(t, e.as("alice", http.MethodPost, instance, body), http.StatusForbidden, CodeForbidden)
	wantStatus(t, e.do(http.MethodGet, mine, ""), http.StatusUnauthorized, CodeUnauthorized)

	// Never with an API key, whatever its scopes.
	rec := e.as("alice", http.MethodPost, "/api/v1/me/api-keys", `{"name":"k","scopes":["me:write"]}`)
	wantStatus(t, rec, http.StatusCreated, "")
	key := decodeBody[CreatedAPIKeyResponse](t, rec).Key
	for _, c := range [][2]string{{http.MethodGet, mine}, {http.MethodPost, mine}, {http.MethodPost, fmt.Sprintf("%s/%d/rotate-secret", mine, h.ID)}} {
		rec = e.do(c[0], c[1], body, func(r *http.Request) {
			r.Header.Del(auth.CSRFHeader)
			r.Header.Set("Authorization", "Bearer "+key)
		})
		wantStatus(t, rec, http.StatusForbidden, CodeSessionRequired)
	}

	// A limit to a project bob can't view is refused like a missing one.
	limited := fmt.Sprintf(`{"name":"x","url":"%s","event_types":["document.created"],"project_id":%d}`, s.URL, p.ID)
	wantStatus(t, e.as("bob", http.MethodPost, mine, limited), http.StatusNotFound, CodeNotFound)
	perm := fmt.Sprintf("/api/v1/projects/%d/permissions/users/%d", p.ID, e.ids["bob"])
	wantStatus(t, e.as("alice", http.MethodPut, perm, `{"access":"view"}`), http.StatusOK, "")
	b := e.create(t, "bob", mine, limited)
	if b.ProjectName != "Hidden plans" {
		t.Errorf("bob's webhook: %+v", b)
	}
	e.createDocument(t, "alice", p.ID, "One", "x")
	s.wait(t, "document.created")

	// Without access it stays limited, sends nothing and no longer names it.
	wantStatus(t, e.as("alice", http.MethodDelete, perm, ""), http.StatusOK, "")
	list := decodeBody[WebhooksResponse](t, e.as("bob", http.MethodGet, mine, ""))
	if len(list.Items) != 1 || list.Items[0].ProjectID != nil || list.Items[0].ProjectName != "" ||
		!list.Items[0].ProjectLimited || list.Items[0].Problem != webhooks.ProblemProject {
		t.Errorf("bob's list: %+v", list.Items)
	}
	two := e.createDocument(t, "alice", p.ID, "Two", "x")
	s.wait(t, fmt.Sprintf(`"document_id":%d`, two.ID)) // alice's and the instance-wide one
	time.Sleep(300 * time.Millisecond)
	log := decodeBody[WebhookDeliveriesResponse](t, e.as("bob", http.MethodGet, fmt.Sprintf("%s/%d/deliveries", mine, b.ID), ""))
	if len(log.Items) != 1 {
		t.Errorf("bob's log after losing access: %+v", log.Items)
	}
}

func TestWebhookValidation(t *testing.T) {
	e := newHookEnv(t, hookKey, true)
	mk := func(url, types string) string {
		return fmt.Sprintf(`{"name":"x","url":"%s","event_types":[%s]}`, url, types)
	}
	const ok = `"document.created"`
	for _, body := range []string{
		mk("http://hooks.example.com/", ok), mk("https://localhost/", ok), mk("https://127.0.0.1:8080/", ok),
		mk("https://10.0.0.1/", ok), mk("https://169.254.169.254/", ok), mk("https://[::1]/", ok), mk("https://a:b@hooks.example.com/", ok),
		mk("", ok), mk("https://hooks.example.com/", ""), mk("https://hooks.example.com/", `"nope.nope"`),
		`{"name":"","url":"https://hooks.example.com/","event_types":["document.created"]}`,
	} {
		wantStatus(t, e.as("alice", http.MethodPost, mine, body), http.StatusBadRequest, CodeBadRequest)
	}
	wantStatus(t, e.as("admin", http.MethodPost, instance, mk("https://hooks.example.com/", `"notification.created"`)), http.StatusBadRequest, CodeBadRequest)
	var last WebhookSecretResponse
	for range webhooks.MaxPerOwner {
		last = e.create(t, "alice", mine, mk("https://hooks.example.com/", ok))
	}
	wantStatus(t, e.as("alice", http.MethodPost, mine, mk("https://hooks.example.com/", ok)), http.StatusConflict, CodeWebhookLimit)
	path := fmt.Sprintf("%s/%d", mine, last.ID)
	wantStatus(t, e.as("alice", http.MethodPatch, path, `{"url":"https://192.168.1.1/"}`), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("alice", http.MethodPatch, path, `{"event_types":[]}`), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("alice", http.MethodPatch, path, `{"project_id":999}`), http.StatusNotFound, CodeNotFound)
}

func TestWebhooksWithoutSecretKey(t *testing.T) {
	e := newHookEnv(t, "", false)
	list := decodeBody[WebhooksResponse](t, e.as("alice", http.MethodGet, mine, ""))
	if list.SecretKeyConfigured {
		t.Error("secret_key_configured without a key")
	}
	wantStatus(t, e.as("alice", http.MethodPost, mine, `{"name":"x","url":"https://hooks.example.com/","event_types":["document.created"]}`), http.StatusConflict, CodeSecretKeyMissing)
}

func TestWebhookTestLimit(t *testing.T) {
	e := newHookEnv(t, hookKey, false)
	s := newSink(t)
	h := e.create(t, "alice", mine, fmt.Sprintf(`{"name":"x","url":"%s","event_types":["document.created"]}`, s.URL))
	path := fmt.Sprintf("%s/%d/test", mine, h.ID)
	for range webhookTestsPerMin {
		wantStatus(t, e.as("alice", http.MethodPost, path, ""), http.StatusOK, "")
	}
	rec := e.as("alice", http.MethodPost, path, "")
	wantStatus(t, rec, http.StatusTooManyRequests, CodeTooManyRequests)
	if rec.Header().Get("Retry-After") == "" {
		t.Error("429 without Retry-After")
	}
}

// TestWebhookDisabledNotification: a receiver that answers 410 switches the
// webhook off and the bell says so, to the owner or to the admins.
func TestWebhookDisabledNotification(t *testing.T) {
	e := newHookEnv(t, hookKey, false)
	s := newSink(t)
	s.status = http.StatusGone
	p := e.createProject(t, "alice", "Docs")
	body := fmt.Sprintf(`{"name":"Chat bot","url":"%s","event_types":["document.created"]}`, s.URL)
	h := e.create(t, "alice", mine, body)
	all := e.create(t, "admin", instance, body)
	e.createDocument(t, "alice", p.ID, "One", "x")

	for _, c := range []struct {
		user, base string
		id         int64
		instance   bool
	}{{"alice", mine, h.ID, false}, {"admin", instance, all.ID, true}} {
		var page NotificationPage
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end) && len(page.Items) == 0; time.Sleep(10 * time.Millisecond) {
			page = decodeBody[NotificationPage](t, e.as(c.user, http.MethodGet, "/api/v1/me/notifications", ""))
		}
		if len(page.Items) != 1 || page.Unread != 1 || page.Unseen != 1 {
			t.Fatalf("%s: %+v", c.user, page)
		}
		n := page.Items[0]
		if n.Kind != webhooks.NotificationKind || n.Document != nil || n.Webhook == nil || *n.Webhook != (NotificationWebhook{ID: c.id, Name: "Chat bot", Instance: c.instance}) {
			t.Errorf("%s: %+v", c.user, n)
		}
		list := decodeBody[WebhooksResponse](t, e.as(c.user, http.MethodGet, c.base, ""))
		if list.Items[0].Enabled || list.Items[0].DisabledReason != webhooks.ReasonGone {
			t.Errorf("%s: %+v", c.user, list.Items[0])
		}
		wantStatus(t, e.as(c.user, http.MethodPost, "/api/v1/me/notifications/read", fmt.Sprintf(`{"id":%d}`, n.ID)), http.StatusNoContent, "")
	}
	if page := decodeBody[NotificationPage](t, e.as("bob", http.MethodGet, "/api/v1/me/notifications", "")); len(page.Items) != 0 {
		t.Errorf("bob: %+v", page.Items)
	}
}
