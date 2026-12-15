package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/mail"
	"github.com/vukilis/bedocu/internal/users"
)

// lockedBuffer collects the dev-mode mail log.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// mailEnv is an auth env with the email methods on and mail in dev mode.
type mailEnv struct {
	*authEnv
	log *lockedBuffer
}

func newMailEnv(t *testing.T) *mailEnv { return newMailEnvWith(t, nil) }

// newMailEnvWith is newMailEnv with the config (and deps) adjusted by edit.
func newMailEnvWith(t *testing.T, edit func(*config.Config, *Deps)) *mailEnv {
	t.Helper()
	e := newAuthEnv(t, false)
	cfg := config.Default()
	cfg.Auth.Methods = []string{config.MethodPassword, config.MethodEmailCode, config.MethodMagicLink}
	cfg.Mail = config.Mail{Dev: true, From: "docs@example.com", Port: 587, TLS: "starttls"}
	buf := &lockedBuffer{}
	sender := mail.New(cfg.Mail, slog.New(slog.NewTextHandler(buf, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	go sender.Run(ctx)
	t.Cleanup(func() { cancel(); _ = sender.Close(context.Background()) })
	us := users.NewService(users.Config{DB: e.db, Hasher: e.svc.Hasher(), PasswordMinLength: 12})
	d := Deps{Logger: slog.New(slog.DiscardHandler), DB: e.db, Auth: e.svc, Config: &cfg, Mail: sender, Users: us}
	if edit != nil {
		edit(&cfg, &d)
	}
	e.h = NewRouter(d)
	return &mailEnv{authEnv: e, log: buf}
}

// waitMail waits until the n-th dev mail is logged and returns the match of
// re in it.
func (m *mailEnv) waitMail(t *testing.T, n int, re *regexp.Regexp) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		logs := strings.Split(m.log.String(), "mail (dev mode")
		if len(logs) > n {
			got := re.FindStringSubmatch(logs[n])
			if got == nil {
				t.Fatalf("mail %d has no match for %s: %s", n, re, logs[n])
			}
			return got[1]
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("mail %d not sent; log: %s", n, m.log.String())
	return ""
}

var (
	codeRe = regexp.MustCompile(`\b(\d{6})\b`)
	linkRe = regexp.MustCompile(`/login/magic#([A-Za-z0-9_-]+)`)
)

// newSession is the session cookie value a response set ("" = none).
func newSession(rec interface{ Result() *http.Response }) string {
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.CookieName {
			return c.Value
		}
	}
	return ""
}

func TestEmailCodeSignIn(t *testing.T) {
	e := newMailEnv(t)

	// Unknown address: same answer, no mail.
	if rec := e.do(http.MethodPost, "/api/v1/auth/email-code", `{"email":"nobody@example.com"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("unknown email = %d %s", rec.Code, rec.Body)
	}
	if rec := e.do(http.MethodPost, "/api/v1/auth/email-code", `{"email":"Admin@Example.com"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("request code = %d %s", rec.Code, rec.Body)
	}
	code := e.waitMail(t, 1, codeRe)
	if strings.Contains(e.log.String(), "nobody@example.com") {
		t.Error("mail sent to an unknown address")
	}

	if rec := e.do(http.MethodPost, "/api/v1/auth/email-code/verify", `{"email":"admin@example.com","code":"000000x"}`); rec.Code != http.StatusUnauthorized {
		t.Errorf("wrong code = %d", rec.Code)
	}
	rec := e.do(http.MethodPost, "/api/v1/auth/email-code/verify", `{"email":"admin@example.com","code":"`+code+`"}`)
	if rec.Code != http.StatusOK || newSession(rec) == "" {
		t.Fatalf("verify = %d %s", rec.Code, rec.Body)
	}
	var method string
	if err := e.db.Reader().QueryRowContext(context.Background(), "SELECT method FROM sessions ORDER BY id DESC LIMIT 1").Scan(&method); err != nil || method != "email_code" {
		t.Errorf("session method = %q, %v", method, err)
	}
	// Single use.
	if rec := e.do(http.MethodPost, "/api/v1/auth/email-code/verify", `{"email":"admin@example.com","code":"`+code+`"}`); rec.Code != http.StatusUnauthorized {
		t.Errorf("reused code = %d", rec.Code)
	}
}

func TestMagicLinkSignIn(t *testing.T) {
	e := newMailEnv(t)

	rec := e.do(http.MethodPost, "/api/v1/auth/magic-link", `{"email":"admin@example.com"}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("request link = %d %s", rec.Code, rec.Body)
	}
	var binding *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == magicLinkCookie {
			binding = c
		}
	}
	if binding == nil || !binding.HttpOnly {
		t.Fatalf("no HttpOnly binding cookie: %v", rec.Result().Cookies())
	}
	token := e.waitMail(t, 1, linkRe)

	// Another browser: asked to confirm, link stays valid.
	rec = e.do(http.MethodPost, "/api/v1/auth/magic-link/verify", `{"token":"`+token+`"}`)
	var res MagicLinkVerifyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK || !res.ConfirmRequired || res.User != nil {
		t.Fatalf("other browser = %d %s", rec.Code, rec.Body)
	}
	// The asking browser signs in.
	withBinding := func(r *http.Request) { r.AddCookie(&http.Cookie{Name: magicLinkCookie, Value: binding.Value}) }
	rec = e.do(http.MethodPost, "/api/v1/auth/magic-link/verify", `{"token":"`+token+`"}`, withBinding)
	res = MagicLinkVerifyResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK || newSession(rec) == "" ||
		res.ConfirmRequired || res.User == nil || res.User.Username != "admin" {
		t.Fatalf("same browser = %d %s", rec.Code, rec.Body)
	}
	if rec := e.do(http.MethodPost, "/api/v1/auth/magic-link/verify", `{"token":"`+token+`","confirm":true}`); rec.Code != http.StatusUnauthorized {
		t.Errorf("reused link = %d", rec.Code)
	}
}

func TestEmailMethodsOff(t *testing.T) {
	e := newAuthEnv(t, false) // no config: password only, no mail
	for _, p := range []string{"/api/v1/auth/email-code", "/api/v1/auth/magic-link"} {
		if rec := e.do(http.MethodPost, p, `{"email":"admin@example.com"}`); rec.Code != http.StatusForbidden {
			t.Errorf("%s = %d, want 403", p, rec.Code)
		}
	}
}

func TestEmailVerification(t *testing.T) {
	e := newMailEnv(t)
	login := e.do(http.MethodPost, "/api/v1/auth/login", `{"username":"admin","password":"`+testPassword+`"}`)
	cookie := withCookie(newSession(login))

	// The bootstrap email is verified; changing it clears that.
	rec := e.do(http.MethodPost, "/api/v1/me/email/verify", "", cookie)
	if rec.Code != http.StatusConflict {
		t.Fatalf("already verified = %d %s", rec.Code, rec.Body)
	}
	if rec := e.do(http.MethodPatch, "/api/v1/me", `{"email":"new@example.com"}`, cookie); rec.Code != http.StatusOK {
		t.Fatalf("change email = %d %s", rec.Code, rec.Body)
	}
	rec = e.do(http.MethodGet, "/api/v1/me", "", cookie)
	if !strings.Contains(rec.Body.String(), `"email_verified":false`) {
		t.Fatalf("changed email still verified: %s", rec.Body)
	}
	if rec := e.do(http.MethodPost, "/api/v1/me/email/verify", "", cookie); rec.Code != http.StatusNoContent {
		t.Fatalf("send = %d %s", rec.Code, rec.Body)
	}
	code := e.waitMail(t, 1, codeRe)
	if rec := e.do(http.MethodPost, "/api/v1/me/email/verify/confirm", `{"code":"`+code+`"}`, cookie); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"email_verified":true`) {
		t.Fatalf("confirm = %d %s", rec.Code, rec.Body)
	}
	// The newly verified address now signs in by code.
	if rec := e.do(http.MethodPost, "/api/v1/auth/email-code", `{"email":"new@example.com"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("request = %d", rec.Code)
	}
	e.waitMail(t, 2, codeRe)
}

func TestAdminAuthStatus(t *testing.T) {
	e := newMailEnv(t)
	login := e.do(http.MethodPost, "/api/v1/auth/login", `{"username":"admin","password":"`+testPassword+`"}`)
	rec := e.do(http.MethodGet, "/api/v1/admin/auth", "", withCookie(newSession(login)))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET admin/auth = %d %s", rec.Code, rec.Body)
	}
	var res AdminAuthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	status := map[string]string{}
	for _, m := range res.Methods {
		status[m.ID] = m.Status
	}
	want := map[string]string{"password": "ok", "email_code": "ok", "magic_link": "ok", "passkey": "off", "google": "off"}
	for id, s := range want {
		if status[id] != s {
			t.Errorf("%s status = %q, want %q", id, status[id], s)
		}
	}
	if res.Mail.Mode != "dev" || res.Mail.Status != "ok" {
		t.Errorf("mail = %+v", res.Mail)
	}
	for _, gone := range []string{"oidc", "github"} { // never-released env methods (decided 2026-12-14)
		if _, ok := status[gone]; ok {
			t.Errorf("method %s still listed", gone)
		}
	}
}

func TestAdminLockedOut(t *testing.T) {
	e := newMailEnv(t)
	cfg := config.Default()
	cfg.Auth.Methods = []string{config.MethodEmailCode}
	cfg.Mail = config.Mail{Dev: true, From: "docs@example.com", Port: 587, TLS: "starttls"}
	sender := mail.New(cfg.Mail, slog.New(slog.DiscardHandler))
	e.h = NewRouter(Deps{Logger: slog.New(slog.DiscardHandler), DB: e.db, Auth: e.svc, Config: &cfg, Mail: sender})
	locked := func() bool {
		t.Helper()
		rec := e.do(http.MethodGet, "/api/v1/auth/methods", "")
		var res AuthMethodsResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("GET methods = %d %s", rec.Code, rec.Body)
		}
		return res.AdminLockedOut
	}
	if locked() {
		t.Error("admin with a verified email reported locked out")
	}
	admin, err := e.db.Read.GetUserByUsername(context.Background(), "admin")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.db.Write.SetUserEmail(context.Background(), gen.SetUserEmailParams{Email: admin.Email, Now: 2, ID: admin.ID}); err != nil {
		t.Fatal(err)
	}
	if !locked() {
		t.Error("no admin with a verified email, not reported locked out")
	}
}
