package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/passkeys"
	"github.com/vukilis/bedocu/internal/rbac"
	"github.com/vukilis/bedocu/internal/ssoproviders"
	"github.com/vukilis/bedocu/internal/totp"
	"github.com/vukilis/bedocu/internal/users"
)

const totpTestKey = "a test secret key that is long enough for bedocu"

// testClock is the TOTP service clock (codes depend on it).
type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }

func (c *testClock) step() { c.mu.Lock(); c.t = c.t.Add(totp.Period); c.mu.Unlock() }

type totpEnv struct {
	*mailEnv
	clock *testClock
	audit *audit.Service
	us    *users.Service
}

// newTOTPEnv: password, email code, magic link and passkey on, TOTP with
// key (""= no BEDOCU_SECRET_KEY), audit log and the admin API.
func newTOTPEnv(t *testing.T, key string) *totpEnv {
	t.Helper()
	env := &totpEnv{clock: &testClock{t: time.Unix(1_800_000_000, 0)}}
	env.mailEnv = newMailEnvWith(t, func(c *config.Config, d *Deps) {
		c.Auth.Methods = []string{config.MethodPassword, config.MethodEmailCode, config.MethodMagicLink, config.MethodPasskey}
		logger := slog.New(slog.DiscardHandler)
		env.audit = audit.New(d.DB, audit.Options{Logger: logger, FlushInterval: time.Hour})
		t.Cleanup(func() { _ = env.audit.Close(context.Background()) })
		d.Audit = env.audit
		pk, err := passkeys.New(passkeys.Config{DB: d.DB, BaseURL: testOrigin, RPName: "bedocu test"})
		if err != nil {
			t.Fatal(err)
		}
		d.Passkeys = pk
		ts, err := totp.New(totp.Config{DB: d.DB, SecretKey: key, BaseURL: "https://docs.example.com", Now: env.clock.now})
		if err != nil {
			t.Fatal(err)
		}
		d.TOTP = ts
		store, err := notes.OpenStore(filepath.Join(t.TempDir(), "notes"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = store.Close() })
		d.Notes = notes.NewService(d.DB, store, notes.Options{Logger: logger})
		d.RBAC, d.Roles = rbac.New(d.DB), rbac.NewManager(d.DB)
		env.us = d.Users
	})
	return env
}

func (e *totpEnv) code(t *testing.T, secret string) string {
	t.Helper()
	c, err := totp.Code(secret, e.clock.now())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// login signs in with a password and returns the answer.
func (e *totpEnv) login(user string) *httptest.ResponseRecorder {
	return e.do(http.MethodPost, "/api/v1/auth/login", `{"username":"`+user+`","password":"`+testPassword+`"}`)
}

// mfaOpt is the bedocu_mfa cookie a first factor set.
func mfaOpt(t *testing.T, rec *httptest.ResponseRecorder) reqOpt {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == mfaCookie {
			if !c.HttpOnly || c.Path != "/api/v1/auth" || c.MaxAge <= 0 {
				t.Fatalf("mfa cookie = %+v", c)
			}
			return func(r *http.Request) { r.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value}) }
		}
	}
	t.Fatalf("no %s cookie: %d %s", mfaCookie, rec.Code, rec.Body)
	return nil
}

func wantTOTPRequired(t *testing.T, rec *httptest.ResponseRecorder) reqOpt {
	t.Helper()
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"totp_required":true`) || newSession(rec) != "" {
		t.Fatalf("first factor = %d %s (session %q)", rec.Code, rec.Body, newSession(rec))
	}
	return mfaOpt(t, rec)
}

// enable sets TOTP up for the session's user; returns the secret and the
// recovery codes. The clock moves one step on (the enable code is used).
func (e *totpEnv) enable(t *testing.T, session string) (string, []string) {
	t.Helper()
	rec := e.do(http.MethodPost, "/api/v1/me/totp/setup", "", withCookie(session))
	var setup TOTPSetupResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &setup); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("setup = %d %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Cache-Control") != "no-store" || !strings.HasPrefix(setup.QRSVG, "<svg") ||
		!strings.Contains(setup.URI, "secret="+setup.Secret) || !strings.HasPrefix(setup.URI, "otpauth://totp/bedocu:") ||
		!strings.Contains(setup.URI, "@docs.example.com?") {
		t.Fatalf("setup = %+v", setup)
	}
	rec = e.do(http.MethodPost, "/api/v1/me/totp/enable", `{"code":"`+e.code(t, setup.Secret)+`"}`, withCookie(session))
	var codes RecoveryCodesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &codes); err != nil || rec.Code != http.StatusOK || len(codes.RecoveryCodes) != totp.RecoveryCodes {
		t.Fatalf("enable = %d %s", rec.Code, rec.Body)
	}
	e.clock.step()
	return setup.Secret, codes.RecoveryCodes
}

func (e *totpEnv) status(t *testing.T, session string) TOTPStatusResponse {
	t.Helper()
	var st TOTPStatusResponse
	rec := e.do(http.MethodGet, "/api/v1/me/totp", "", withCookie(session))
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("status = %d %s", rec.Code, rec.Body)
	}
	return st
}

func (e *totpEnv) auditMeta(t *testing.T, action string) []string {
	t.Helper()
	s := &ssoEnv{mailEnv: e.mailEnv, audit: e.audit}
	return s.auditMeta(t, action)
}

func lastSessionMethod(t *testing.T, e *totpEnv) string {
	t.Helper()
	var m string
	if err := e.db.Reader().QueryRowContext(context.Background(), "SELECT method FROM sessions ORDER BY id DESC LIMIT 1").Scan(&m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestTOTPPasswordSignIn(t *testing.T) {
	e := newTOTPEnv(t, totpTestKey)
	admin := newSession(e.login("admin"))

	if st := e.status(t, admin); st.Enabled || !st.Available || st.RecoveryCodesLeft != 0 {
		t.Fatalf("status before = %+v", st)
	}
	// Enable needs a setup and a good code.
	if rec := e.do(http.MethodPost, "/api/v1/me/totp/enable", `{"code":"123456"}`, withCookie(admin), withRemote("10.0.0.1:1")); rec.Code != http.StatusConflict || errorCode(t, rec) != CodeTOTPNotSetUp {
		t.Errorf("enable without setup = %d %s", rec.Code, rec.Body)
	}
	if rec := e.do(http.MethodPost, "/api/v1/me/totp/setup", "", withCookie(admin)); rec.Code != http.StatusOK {
		t.Fatalf("setup = %d", rec.Code)
	}
	if rec := e.do(http.MethodPost, "/api/v1/me/totp/enable", `{"code":"000000"}`, withCookie(admin), withRemote("10.0.0.2:1")); rec.Code != http.StatusBadRequest || errorCode(t, rec) != CodeInvalidCode {
		t.Errorf("enable wrong code = %d %s", rec.Code, rec.Body)
	}
	// A new setup replaces the unconfirmed one.
	secret, codes := e.enable(t, admin)
	if st := e.status(t, admin); !st.Enabled || st.EnabledAt == nil || st.RecoveryCodesLeft != 10 {
		t.Fatalf("status after = %+v", st)
	}
	if rec := e.do(http.MethodPost, "/api/v1/me/totp/setup", "", withCookie(admin)); rec.Code != http.StatusConflict || errorCode(t, rec) != CodeTOTPEnabled {
		t.Errorf("setup while on = %d %s", rec.Code, rec.Body)
	}

	// The password alone gives no session.
	mfa := wantTOTPRequired(t, e.login("admin"))
	if rec := e.do(http.MethodPost, "/api/v1/auth/totp", `{"code":"`+e.code(t, secret)+`"}`); rec.Code != http.StatusUnauthorized || errorCode(t, rec) != CodeMFAExpired {
		t.Errorf("no challenge = %d %s", rec.Code, rec.Body)
	}
	if rec := e.do(http.MethodPost, "/api/v1/auth/totp", `{"code":"000000"}`, mfa); rec.Code != http.StatusUnauthorized || errorCode(t, rec) != CodeInvalidCode {
		t.Errorf("wrong code = %d %s", rec.Code, rec.Body)
	}
	code := e.code(t, secret)
	rec := e.do(http.MethodPost, "/api/v1/auth/totp", `{"code":"`+code+`"}`, mfa)
	var u UserResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &u); err != nil || rec.Code != http.StatusOK || newSession(rec) == "" || u.Username != "admin" {
		t.Fatalf("second step = %d %s", rec.Code, rec.Body)
	}
	if m := lastSessionMethod(t, e); m != "password" {
		t.Errorf("session method = %q", m)
	}
	// The challenge is single use.
	if rec := e.do(http.MethodPost, "/api/v1/auth/totp", `{"code":"`+code+`"}`, mfa); rec.Code != http.StatusUnauthorized || errorCode(t, rec) != CodeMFAExpired {
		t.Errorf("challenge reused = %d %s", rec.Code, rec.Body)
	}

	// Replay: the same code in a new sign-in is refused; the next step works.
	mfa = wantTOTPRequired(t, e.login("admin"))
	if rec := e.do(http.MethodPost, "/api/v1/auth/totp", `{"code":"`+code+`"}`, mfa); rec.Code != http.StatusUnauthorized || errorCode(t, rec) != CodeInvalidCode {
		t.Errorf("replayed code = %d %s", rec.Code, rec.Body)
	}
	e.clock.step()
	if rec := e.do(http.MethodPost, "/api/v1/auth/totp", `{"code":"`+e.code(t, secret)+`"}`, mfa); rec.Code != http.StatusOK || newSession(rec) == "" {
		t.Errorf("next step = %d %s", rec.Code, rec.Body)
	}

	// A recovery code works once, typed any way.
	mfa = wantTOTPRequired(t, e.login("admin"))
	typed := " " + strings.ToUpper(strings.ReplaceAll(codes[0], "-", " ")) + " "
	if rec := e.do(http.MethodPost, "/api/v1/auth/totp", `{"recovery_code":"`+typed+`"}`, mfa); rec.Code != http.StatusOK || newSession(rec) == "" {
		t.Errorf("recovery code = %d %s", rec.Code, rec.Body)
	}
	mfa = wantTOTPRequired(t, e.login("admin"))
	if rec := e.do(http.MethodPost, "/api/v1/auth/totp", `{"recovery_code":"`+codes[0]+`"}`, mfa); rec.Code != http.StatusUnauthorized {
		t.Errorf("used recovery code = %d %s", rec.Code, rec.Body)
	}
	if st := e.status(t, admin); st.RecoveryCodesLeft != 9 {
		t.Errorf("codes left = %d", st.RecoveryCodesLeft)
	}

	logins := e.auditMeta(t, "login")
	var mfaKinds []string
	for _, m := range logins {
		switch {
		case strings.Contains(m, `"mfa":"totp"`):
			mfaKinds = append(mfaKinds, "totp")
		case strings.Contains(m, `"mfa":"recovery_code"`):
			mfaKinds = append(mfaKinds, "recovery_code")
		}
	}
	if strings.Join(mfaKinds, ",") != "totp,totp,recovery_code" {
		t.Errorf("login mfa = %v (%v)", mfaKinds, logins)
	}
	failed := strings.Join(e.auditMeta(t, "login_failed"), "\n")
	if strings.Count(failed, `"reason":"invalid_totp"`) != 3 || !strings.Contains(failed, `"username":"admin"`) {
		t.Errorf("failed logins = %s", failed)
	}
	if len(e.auditMeta(t, "totp_enable")) != 1 {
		t.Error("no totp_enable audit")
	}
}

func TestTOTPSecondStepRateLimited(t *testing.T) {
	e := newTOTPEnv(t, totpTestKey)
	admin := newSession(e.login("admin"))
	secret, _ := e.enable(t, admin)
	// The test limiter allows 3 attempts per key: then 429, also for a
	// right code.
	mfa := wantTOTPRequired(t, e.login("admin"))
	for i := range 3 {
		if rec := e.do(http.MethodPost, "/api/v1/auth/totp", `{"code":"000000"}`, mfa); rec.Code != http.StatusUnauthorized {
			t.Fatalf("wrong code %d = %d", i, rec.Code)
		}
	}
	if rec := e.do(http.MethodPost, "/api/v1/auth/totp", `{"code":"`+e.code(t, secret)+`"}`, mfa); rec.Code != http.StatusTooManyRequests {
		t.Errorf("rate limited = %d %s", rec.Code, rec.Body)
	}
}

func TestTOTPDisableAndRegenerate(t *testing.T) {
	e := newTOTPEnv(t, totpTestKey)
	admin := newSession(e.login("admin"))
	secret, codes := e.enable(t, admin)

	if rec := e.do(http.MethodPost, "/api/v1/me/totp/recovery-codes", `{"code":"000000"}`, withCookie(admin)); rec.Code != http.StatusBadRequest || errorCode(t, rec) != CodeInvalidCode {
		t.Errorf("regenerate wrong code = %d %s", rec.Code, rec.Body)
	}
	rec := e.do(http.MethodPost, "/api/v1/me/totp/recovery-codes", `{"code":"`+e.code(t, secret)+`"}`, withCookie(admin))
	var fresh RecoveryCodesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &fresh); err != nil || rec.Code != http.StatusOK || len(fresh.RecoveryCodes) != 10 ||
		rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("regenerate = %d %s", rec.Code, rec.Body)
	}
	// Old codes are gone.
	mfa := wantTOTPRequired(t, e.login("admin"))
	if rec := e.do(http.MethodPost, "/api/v1/auth/totp", `{"recovery_code":"`+codes[1]+`"}`, mfa); rec.Code != http.StatusUnauthorized {
		t.Errorf("old recovery code = %d", rec.Code)
	}

	// Disable with a recovery code typed into the code field.
	if rec := e.do(http.MethodPost, "/api/v1/me/totp/disable", `{"code":"`+fresh.RecoveryCodes[0]+`"}`, withCookie(admin)); rec.Code != http.StatusNoContent {
		t.Fatalf("disable = %d %s", rec.Code, rec.Body)
	}
	if st := e.status(t, admin); st.Enabled || st.RecoveryCodesLeft != 0 {
		t.Errorf("status = %+v", st)
	}
	if rec := e.login("admin"); rec.Code != http.StatusOK || newSession(rec) == "" {
		t.Errorf("login after disable = %d %s", rec.Code, rec.Body)
	}
	if rec := e.do(http.MethodPost, "/api/v1/me/totp/disable", `{"code":"123456"}`, withCookie(admin)); rec.Code != http.StatusConflict || errorCode(t, rec) != CodeTOTPNotSetUp {
		t.Errorf("disable again = %d %s", rec.Code, rec.Body)
	}
	if len(e.auditMeta(t, "totp_disable")) != 1 || len(e.auditMeta(t, "totp_recovery_regenerate")) != 1 {
		t.Error("missing audit")
	}
}

func TestTOTPAdminReset(t *testing.T) {
	e := newTOTPEnv(t, totpTestKey)
	admin := newSession(e.login("admin"))
	bob, err := e.us.Create(context.Background(), users.CreateInput{Username: "bob", Password: testPassword})
	if err != nil {
		t.Fatal(err)
	}
	e.enable(t, newSession(e.login("bob")))

	list := e.do(http.MethodGet, "/api/v1/admin/users", "", withCookie(admin))
	if !strings.Contains(list.Body.String(), `"username":"bob"`) || !strings.Contains(list.Body.String(), `"totp_enabled":true`) {
		t.Fatalf("admin list = %d %s", list.Code, list.Body)
	}
	one := e.do(http.MethodGet, fmt.Sprintf("/api/v1/admin/users/%d", bob.ID), "", withCookie(admin))
	if !strings.Contains(one.Body.String(), `"totp_enabled":true`) {
		t.Errorf("admin user = %s", one.Body)
	}
	wantTOTPRequired(t, e.login("bob"))

	if rec := e.do(http.MethodDelete, fmt.Sprintf("/api/v1/admin/users/%d/totp", bob.ID), "", withCookie(admin)); rec.Code != http.StatusNoContent {
		t.Fatalf("reset = %d %s", rec.Code, rec.Body)
	}
	if rec := e.login("bob"); rec.Code != http.StatusOK || newSession(rec) == "" {
		t.Errorf("bob after reset = %d %s", rec.Code, rec.Body)
	}
	if rec := e.do(http.MethodDelete, "/api/v1/admin/users/9999/totp", "", withCookie(admin)); rec.Code != http.StatusNotFound {
		t.Errorf("unknown user = %d", rec.Code)
	}
	// Admins only.
	bobS := newSession(e.login("bob"))
	if rec := e.do(http.MethodDelete, fmt.Sprintf("/api/v1/admin/users/%d/totp", bob.ID), "", withCookie(bobS)); rec.Code != http.StatusForbidden {
		t.Errorf("non-admin reset = %d", rec.Code)
	}
	if m := e.auditMeta(t, "user_totp_reset"); len(m) != 1 || !strings.Contains(m[0], `"username":"bob"`) {
		t.Errorf("audit = %v", m)
	}
}

func TestTOTPEmailMethodsGated(t *testing.T) {
	e := newTOTPEnv(t, totpTestKey)
	secret, _ := e.enable(t, newSession(e.login("admin")))

	// Email code.
	if rec := e.do(http.MethodPost, "/api/v1/auth/email-code", `{"email":"admin@example.com"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("request code = %d", rec.Code)
	}
	code := e.waitMail(t, 1, codeRe)
	mfa := wantTOTPRequired(t, e.do(http.MethodPost, "/api/v1/auth/email-code/verify", `{"email":"admin@example.com","code":"`+code+`"}`))
	rec := e.do(http.MethodPost, "/api/v1/auth/totp", `{"code":"`+e.code(t, secret)+`"}`, mfa)
	if rec.Code != http.StatusOK || newSession(rec) == "" || !strings.Contains(rec.Body.String(), `"username":"admin"`) {
		t.Fatalf("email code + totp = %d %s", rec.Code, rec.Body)
	}
	if m := lastSessionMethod(t, e); m != "email_code" {
		t.Errorf("session method = %q", m)
	}
	e.clock.step()

	// Magic link: its own answer shape, before and after the code.
	rec = e.do(http.MethodPost, "/api/v1/auth/magic-link", `{"email":"admin@example.com"}`)
	var binding *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == magicLinkCookie {
			binding = c
		}
	}
	token := e.waitMail(t, 2, linkRe)
	rec = e.do(http.MethodPost, "/api/v1/auth/magic-link/verify", `{"token":"`+token+`"}`,
		func(r *http.Request) { r.AddCookie(&http.Cookie{Name: magicLinkCookie, Value: binding.Value}) })
	var ml MagicLinkVerifyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &ml); err != nil || !ml.TOTPRequired || ml.User != nil || ml.ConfirmRequired {
		t.Fatalf("magic link = %d %s", rec.Code, rec.Body)
	}
	mfa = wantTOTPRequired(t, rec)
	rec = e.do(http.MethodPost, "/api/v1/auth/totp", `{"code":"`+e.code(t, secret)+`"}`, mfa)
	ml = MagicLinkVerifyResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &ml); err != nil || rec.Code != http.StatusOK || ml.User == nil || ml.User.Username != "admin" || ml.TOTPRequired {
		t.Fatalf("magic link + totp = %d %s", rec.Code, rec.Body)
	}
	if m := lastSessionMethod(t, e); m != "magic_link" {
		t.Errorf("session method = %q", m)
	}
}

func TestTOTPPasskeyNotGated(t *testing.T) {
	e := newTOTPEnv(t, totpTestKey)
	admin := newSession(e.login("admin"))
	e.enable(t, admin)
	p := &passkeyEnv{mailEnv: e.mailEnv, us: e.us, audit: e.audit}
	k := newSoftKey(t)
	if rec := p.register(t, admin, k, "Laptop"); rec.Code != http.StatusCreated {
		t.Fatalf("register = %d %s", rec.Code, rec.Body)
	}
	rec := p.login(t, k)
	if rec.Code != http.StatusOK || newSession(rec) == "" || strings.Contains(rec.Body.String(), "totp_required") {
		t.Errorf("passkey sign-in = %d %s", rec.Code, rec.Body)
	}
}

func TestTOTPSSONotGated(t *testing.T) {
	// Like newSSOEnv, plus TOTP wired into the router.
	op := newFakeOAuth2(t)
	s := &ssoEnv{op: op}
	var ts *totp.Service
	s.mailEnv = newMailEnvWith(t, func(c *config.Config, d *Deps) {
		c.Auth.Methods = []string{config.MethodPassword}
		svc, err := ssoproviders.New(ssoproviders.Config{
			DB: d.DB, SecretKey: ssoTestKey, BaseURL: "https://docs.example.com", Logger: slog.New(slog.DiscardHandler),
			HTTPClient: op.srv.Client(),
		})
		if err != nil {
			t.Fatal(err)
		}
		d.SSO = svc
		if ts, err = totp.New(totp.Config{DB: d.DB, SecretKey: ssoTestKey, BaseURL: testOrigin}); err != nil {
			t.Fatal(err)
		}
		d.TOTP = ts
		s.sso, s.us = svc, d.Users
	})
	s.admin = withCookie(newSession(s.do(http.MethodPost, "/api/v1/auth/login", goodLogin)))

	// Turn the admin's TOTP on: the password now needs a code.
	uid, _ := s.svc.UserIDByName(context.Background(), "admin")
	secret, _, err := ts.Setup(context.Background(), uid, "admin")
	if err != nil {
		t.Fatal(err)
	}
	code, _ := totp.Code(secret, time.Now())
	if _, err := ts.Enable(context.Background(), uid, code); err != nil {
		t.Fatal(err)
	}
	wantTOTPRequired(t, s.do(http.MethodPost, "/api/v1/auth/login", goodLogin))

	p := s.create(t, s.providerBody("Corp", "custom", map[string]any{"trust_email": true}))
	res := s.flow(t, p.ID, "", oauthUser{info: map[string]any{"id": "abc", "email": "admin@example.com"}})
	if res.status != "ok" || res.session == "" {
		t.Errorf("sso sign-in with totp on = %+v", res)
	}
}

func TestTOTPWithoutSecretKey(t *testing.T) {
	e := newTOTPEnv(t, "")
	admin := newSession(e.login("admin"))
	if st := e.status(t, admin); st.Available || st.Enabled {
		t.Errorf("status = %+v", st)
	}
	if rec := e.do(http.MethodPost, "/api/v1/me/totp/setup", "", withCookie(admin)); rec.Code != http.StatusConflict || errorCode(t, rec) != CodeSecretKeyMissing {
		t.Errorf("setup = %d %s", rec.Code, rec.Body)
	}
	rec := e.do(http.MethodGet, "/api/v1/admin/auth", "", withCookie(admin))
	if !strings.Contains(rec.Body.String(), `"totp_available":false`) {
		t.Errorf("admin auth = %s", rec.Body)
	}
	if rec := e.login("admin"); rec.Code != http.StatusOK || newSession(rec) == "" {
		t.Errorf("login = %d", rec.Code)
	}
}

func TestTOTPSecretKeyChanged(t *testing.T) {
	// A secret sealed with another key: only recovery codes work.
	e := newTOTPEnv(t, totpTestKey)
	admin := newSession(e.login("admin"))
	secret, codes := e.enable(t, admin)
	uid, _ := e.svc.UserIDByName(context.Background(), "admin")
	other, err := totp.New(totp.Config{DB: e.db, SecretKey: "another secret key that is long enough!!", Now: e.clock.now})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Verify(context.Background(), uid, e.code(t, secret), ""); err == nil {
		t.Error("code verified with the wrong key")
	}
	if kind, err := other.Verify(context.Background(), uid, "", codes[0]); err != nil || kind != totp.KindRecovery {
		t.Errorf("recovery code = %q %v", kind, err)
	}
}
