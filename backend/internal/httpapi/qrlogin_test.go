package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/qrlogin"
	"github.com/vukilis/bedocu/internal/users"
)

// qrEnv is an auth env with the qr method on and a controllable clock.
type qrEnv struct {
	*mailEnv
	us    *users.Service
	audit *audit.Service
	mu    sync.Mutex
	now   time.Time
}

func (q *qrEnv) clock() time.Time {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.now
}

func (q *qrEnv) advance(d time.Duration) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.now = q.now.Add(d)
}

func newQREnv(t *testing.T, methods ...string) *qrEnv {
	t.Helper()
	q := &qrEnv{now: time.Now()}
	q.mailEnv = newMailEnvWith(t, func(c *config.Config, d *Deps) {
		c.Auth.Methods = methods
		q.audit = audit.New(d.DB, audit.Options{Logger: slog.New(slog.DiscardHandler), FlushInterval: time.Hour})
		t.Cleanup(func() { _ = q.audit.Close(context.Background()) })
		d.Audit = q.audit
		d.QRLogin = qrlogin.New(q.clock)
		q.us = d.Users
	})
	return q
}

// qrStarted is a started request: its id and the browser's cookie.
type qrStarted struct {
	res    QRStartResponse
	id     string
	cookie reqOpt
}

func (q *qrEnv) start(t *testing.T, opts ...reqOpt) qrStarted {
	t.Helper()
	rec := q.do(http.MethodPost, "/api/v1/auth/qr/start", "", opts...)
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("start = %d %s", rec.Code, rec.Body)
	}
	var s qrStarted
	if err := json.Unmarshal(rec.Body.Bytes(), &s.res); err != nil {
		t.Fatal(err)
	}
	prefix := "https://docs.example.com/qr/"
	if !strings.HasPrefix(s.res.URL, prefix) || !strings.HasPrefix(s.res.QRSVG, "<svg") {
		t.Fatalf("start = %+v", s.res)
	}
	s.id = strings.TrimPrefix(s.res.URL, prefix)
	if len(s.id) != 43 {
		t.Fatalf("id = %q", s.id)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == qrCookie {
			if !c.HttpOnly || c.Path != qrCookiePath || c.SameSite != http.SameSiteLaxMode || c.MaxAge != 120 {
				t.Fatalf("cookie = %+v", c)
			}
			s.cookie = func(r *http.Request) { r.AddCookie(&http.Cookie{Name: qrCookie, Value: c.Value}) }
		}
	}
	if s.cookie == nil {
		t.Fatal("no qr cookie")
	}
	return s
}

func (q *qrEnv) poll(t *testing.T, opts ...reqOpt) (QRPollResponse, *httptest.ResponseRecorder) {
	t.Helper()
	rec := q.do(http.MethodPost, "/api/v1/auth/qr/poll", "", opts...)
	var res QRPollResponse
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
	}
	return res, rec
}

func (q *qrEnv) user(t *testing.T, name string) string {
	t.Helper()
	if _, err := q.us.Create(context.Background(), users.CreateInput{Username: name, Password: testPassword}); err != nil {
		t.Fatal(err)
	}
	s := newSession(q.do(http.MethodPost, "/api/v1/auth/login", `{"username":"`+name+`","password":"`+testPassword+`"}`))
	if s == "" {
		t.Fatal("login failed")
	}
	return s
}

func TestQRSignInFlow(t *testing.T) {
	q := newQREnv(t, config.MethodPassword, config.MethodQR)
	bob := q.user(t, "bob")
	s := q.start(t, func(r *http.Request) {
		r.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64; rv:120.0) Gecko/20100101 Firefox/120.0")
	})

	if res, _ := q.poll(t, s.cookie); res.Status != "pending" {
		t.Fatalf("poll = %+v", res)
	}
	rec := q.do(http.MethodGet, "/api/v1/auth/qr/"+s.id, "", withCookie(bob))
	var info QRRequestResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("scan = %d %s", rec.Code, rec.Body)
	}
	if !strings.HasPrefix(info.Browser, "Firefox") || info.OS != "Linux" || info.IP == "" ||
		info.Location != "" || info.ExpiresAt != s.res.ExpiresAt || info.CreatedAt >= info.ExpiresAt {
		t.Errorf("scan = %+v", info)
	}
	if res, _ := q.poll(t, s.cookie); res.Status != "scanned" || res.User != nil {
		t.Fatalf("poll = %+v", res)
	}
	if rec := q.do(http.MethodPost, "/api/v1/auth/qr/"+s.id+"/approve", "", withCookie(bob)); rec.Code != http.StatusNoContent {
		t.Fatalf("approve = %d %s", rec.Code, rec.Body)
	}
	// Decided: no second approval or scan.
	if rec := q.do(http.MethodPost, "/api/v1/auth/qr/"+s.id+"/deny", "", withCookie(bob)); rec.Code != http.StatusNotFound {
		t.Errorf("deny after approve = %d", rec.Code)
	}
	res, rec := q.poll(t, s.cookie)
	if res.Status != "approved" || res.User == nil || res.User.Username != "bob" {
		t.Fatalf("poll approved = %d %s", rec.Code, rec.Body)
	}
	session := newSession(rec)
	if session == "" {
		t.Fatal("no session cookie")
	}
	cleared := false
	for _, c := range rec.Result().Cookies() {
		if c.Name == qrCookie && c.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Error("qr cookie not cleared")
	}
	if rec := q.do(http.MethodGet, "/api/v1/me", "", withCookie(session)); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"username":"bob"`) {
		t.Errorf("me = %d %s", rec.Code, rec.Body)
	}
	// Signed in once.
	if res, rec := q.poll(t, s.cookie); res.Status != "expired" || newSession(rec) != "" {
		t.Errorf("second poll = %+v", res)
	}

	// Audit: approve by bob, login with method qr.
	if err := q.audit.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := q.db.Reader().QueryRowContext(context.Background(),
		"SELECT COUNT(*) FROM audit_logs WHERE category = 'auth' AND action = 'qr_approve'").Scan(&n); err != nil || n != 1 {
		t.Errorf("qr_approve entries = %d %v", n, err)
	}
	var meta string
	if err := q.db.Reader().QueryRowContext(context.Background(),
		"SELECT meta_json FROM audit_logs WHERE action = 'login' ORDER BY id DESC LIMIT 1").Scan(&meta); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(meta, `"method":"qr"`) || !strings.Contains(meta, `"approved_by_session"`) {
		t.Errorf("login meta = %s", meta)
	}
}

func TestQRDeny(t *testing.T) {
	q := newQREnv(t, config.MethodPassword, config.MethodQR)
	bob := q.user(t, "bob")
	s := q.start(t)
	if rec := q.do(http.MethodPost, "/api/v1/auth/qr/"+s.id+"/deny", "", withCookie(bob)); rec.Code != http.StatusNoContent {
		t.Fatalf("deny = %d %s", rec.Code, rec.Body)
	}
	if rec := q.do(http.MethodPost, "/api/v1/auth/qr/"+s.id+"/approve", "", withCookie(bob)); rec.Code != http.StatusNotFound {
		t.Errorf("approve after deny = %d", rec.Code)
	}
	if res, rec := q.poll(t, s.cookie); res.Status != "denied" || newSession(rec) != "" {
		t.Errorf("poll = %+v", res)
	}
	if res, _ := q.poll(t, s.cookie); res.Status != "expired" {
		t.Errorf("second poll = %+v", res)
	}
	if rec := q.do(http.MethodGet, "/api/v1/auth/qr/"+s.id, "", withCookie(bob)); rec.Code != http.StatusNotFound {
		t.Errorf("scan after deny = %d", rec.Code)
	}
}

func TestQRExpiry(t *testing.T) {
	q := newQREnv(t, config.MethodPassword, config.MethodQR)
	bob := q.user(t, "bob")
	s := q.start(t)
	q.advance(qrlogin.TTL)
	if rec := q.do(http.MethodGet, "/api/v1/auth/qr/"+s.id, "", withCookie(bob)); rec.Code != http.StatusNotFound || errorCode(t, rec) != CodeNotFound {
		t.Errorf("scan expired = %d %s", rec.Code, rec.Body)
	}
	if rec := q.do(http.MethodPost, "/api/v1/auth/qr/"+s.id+"/approve", "", withCookie(bob)); rec.Code != http.StatusNotFound {
		t.Errorf("approve expired = %d", rec.Code)
	}
	if res, _ := q.poll(t, s.cookie); res.Status != "expired" {
		t.Errorf("poll = %+v", res)
	}
	// Approved, but polled too late.
	s = q.start(t)
	if rec := q.do(http.MethodPost, "/api/v1/auth/qr/"+s.id+"/approve", "", withCookie(bob)); rec.Code != http.StatusNoContent {
		t.Fatalf("approve = %d", rec.Code)
	}
	q.advance(qrlogin.TTL)
	if res, rec := q.poll(t, s.cookie); res.Status != "expired" || newSession(rec) != "" {
		t.Errorf("late poll = %+v", res)
	}
}

func TestQRCookies(t *testing.T) {
	q := newQREnv(t, config.MethodPassword, config.MethodQR)
	bob := q.user(t, "bob")
	s := q.start(t)
	wrong := func(v string) reqOpt {
		return func(r *http.Request) { r.AddCookie(&http.Cookie{Name: qrCookie, Value: v}) }
	}
	for name, opt := range map[string]reqOpt{
		"none": func(*http.Request) {}, "id only": wrong(s.id), "wrong secret": wrong(s.id + ".nope"), "garbage": wrong("x"),
	} {
		if res, rec := q.poll(t, opt); rec.Code != http.StatusOK || res.Status != "expired" {
			t.Errorf("%s: poll = %d %s", name, rec.Code, rec.Body)
		}
	}
	// The real browser is still waiting; approving it doesn't sign in a
	// browser with a wrong cookie.
	if rec := q.do(http.MethodPost, "/api/v1/auth/qr/"+s.id+"/approve", "", withCookie(bob)); rec.Code != http.StatusNoContent {
		t.Fatalf("approve = %d", rec.Code)
	}
	if res, rec := q.poll(t, wrong(s.id+".nope")); res.Status != "expired" || newSession(rec) != "" {
		t.Errorf("wrong secret after approve = %+v", res)
	}
	// A new start from the same browser drops its earlier request.
	s2 := q.start(t)
	s3 := q.start(t, s2.cookie)
	if rec := q.do(http.MethodGet, "/api/v1/auth/qr/"+s2.id, "", withCookie(bob)); rec.Code != http.StatusNotFound {
		t.Errorf("replaced request scan = %d", rec.Code)
	}
	if res, _ := q.poll(t, s3.cookie); res.Status != "pending" {
		t.Errorf("new request poll = %+v", res)
	}
	// Unknown ids.
	if rec := q.do(http.MethodGet, "/api/v1/auth/qr/nope", "", withCookie(bob)); rec.Code != http.StatusNotFound {
		t.Errorf("unknown = %d", rec.Code)
	}
}

func TestQRDisabledUser(t *testing.T) {
	q := newQREnv(t, config.MethodPassword, config.MethodQR)
	ctx := context.Background()
	bob := q.user(t, "bob")
	s := q.start(t)
	if rec := q.do(http.MethodPost, "/api/v1/auth/qr/"+s.id+"/approve", "", withCookie(bob)); rec.Code != http.StatusNoContent {
		t.Fatalf("approve = %d", rec.Code)
	}
	row, _ := q.db.Read.GetUserByUsername(ctx, "bob")
	if _, err := q.db.Writer().ExecContext(ctx, "UPDATE users SET disabled_at = ? WHERE id = ?", int64(1), row.ID); err != nil {
		t.Fatal(err)
	}
	if _, rec := q.poll(t, s.cookie); rec.Code != http.StatusForbidden || errorCode(t, rec) != CodeAccountDisabled || newSession(rec) != "" {
		t.Errorf("disabled = %d %s", rec.Code, rec.Body)
	}
}

func TestQRAccessRules(t *testing.T) {
	q := newQREnv(t, config.MethodPassword, config.MethodQR)
	s := q.start(t)
	// The approving routes need a session.
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/auth/qr/" + s.id},
		{http.MethodPost, "/api/v1/auth/qr/" + s.id + "/approve"},
		{http.MethodPost, "/api/v1/auth/qr/" + s.id + "/deny"},
	} {
		if rec := q.do(tc.method, tc.path, ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s anonymous = %d", tc.method, tc.path, rec.Code)
		}
	}
	// CSRF on start and poll.
	for _, p := range []string{"/api/v1/auth/qr/start", "/api/v1/auth/qr/poll"} {
		if rec := q.do(http.MethodPost, p, "", s.cookie, noCSRFHeader()); rec.Code != http.StatusForbidden {
			t.Errorf("%s without CSRF header = %d", p, rec.Code)
		}
		if rec := q.do(http.MethodPost, p, "", s.cookie, withOrigin("https://evil.example")); rec.Code != http.StatusForbidden {
			t.Errorf("%s cross-origin = %d", p, rec.Code)
		}
	}
	// Still pending: none of the above touched it.
	if res, _ := q.poll(t, s.cookie); res.Status != "pending" {
		t.Errorf("poll = %+v", res)
	}
}

func TestQRMethodDisabled(t *testing.T) {
	q := newQREnv(t, config.MethodPassword)
	admin := newSession(q.do(http.MethodPost, "/api/v1/auth/login", goodLogin))
	for _, tc := range []struct {
		method, path string
		opts         []reqOpt
	}{
		{http.MethodPost, "/api/v1/auth/qr/start", nil},
		{http.MethodPost, "/api/v1/auth/qr/poll", nil},
		{http.MethodGet, "/api/v1/auth/qr/abc", []reqOpt{withCookie(admin)}},
		{http.MethodPost, "/api/v1/auth/qr/abc/approve", []reqOpt{withCookie(admin)}},
		{http.MethodPost, "/api/v1/auth/qr/abc/deny", []reqOpt{withCookie(admin)}},
	} {
		if rec := q.do(tc.method, tc.path, "", tc.opts...); rec.Code != http.StatusForbidden || errorCode(t, rec) != CodeMethodDisabled {
			t.Errorf("%s %s = %d %s", tc.method, tc.path, rec.Code, rec.Body)
		}
	}
	var m AuthMethodsResponse
	_ = json.Unmarshal(q.do(http.MethodGet, "/api/v1/auth/methods", "").Body.Bytes(), &m)
	for _, x := range m.Methods {
		if x.ID == config.MethodQR {
			t.Error("qr offered while off")
		}
	}
}

func TestQRNeverAWayIn(t *testing.T) {
	q := newQREnv(t, config.MethodQR)
	var m AuthMethodsResponse
	_ = json.Unmarshal(q.do(http.MethodGet, "/api/v1/auth/methods", "").Body.Bytes(), &m)
	if len(m.Methods) != 1 || m.Methods[0].ID != config.MethodQR || m.Methods[0].Label != "QR code" || !m.AdminLockedOut {
		t.Errorf("qr only = %+v", m)
	}
	q2 := newQREnv(t, config.MethodPassword, config.MethodQR)
	_ = json.Unmarshal(q2.do(http.MethodGet, "/api/v1/auth/methods", "").Body.Bytes(), &m)
	if len(m.Methods) != 2 || m.AdminLockedOut {
		t.Errorf("password + qr = %+v", m)
	}
}
