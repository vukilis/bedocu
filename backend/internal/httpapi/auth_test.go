package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/dbtest"
)

const (
	testHost     = "bedocu.test"
	testOrigin   = "http://bedocu.test"
	testPassword = "correct horse battery"
)

type authEnv struct {
	h   http.Handler
	db  *db.DB
	svc *auth.Service
}

func newAuthEnv(t *testing.T, secure bool) *authEnv {
	t.Helper()
	ctx := context.Background()
	d := dbtest.Open(t)

	logger := slog.New(slog.DiscardHandler)
	opts := auth.DefaultOptions()
	opts.LoginMaxAttempts = 3
	opts.CookieSecure = secure
	opts.BaseURL = "https://docs.example.com"
	hasher := auth.NewHasher(auth.Argon2Params{Memory: 64, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32})
	svc := auth.NewService(auth.ServiceConfig{DB: d, Options: opts, Hasher: hasher, Logger: logger})

	if _, err := auth.Bootstrap(ctx, d, hasher, auth.AdminCredentials{Username: "admin", Password: testPassword, Email: "admin@example.com"}, 12, logger); err != nil {
		t.Fatal(err)
	}
	return &authEnv{h: NewRouter(Deps{Logger: logger, DB: d, Auth: svc}), db: d, svc: svc}
}

type reqOpt func(*http.Request)

func withCookie(v string) reqOpt {
	return func(r *http.Request) { r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: v}) }
}

func withOrigin(o string) reqOpt { return func(r *http.Request) { r.Header.Set("Origin", o) } }

func noCSRFHeader() reqOpt { return func(r *http.Request) { r.Header.Del(auth.CSRFHeader) } }

func withRemote(addr string) reqOpt { return func(r *http.Request) { r.RemoteAddr = addr } }

func (e *authEnv) do(method, path, body string, opts ...reqOpt) *httptest.ResponseRecorder {
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	r := httptest.NewRequest(method, path, rd)
	r.Host = testHost
	if method != http.MethodGet {
		r.Header.Set(auth.CSRFHeader, auth.CSRFHeaderValue)
		r.Header.Set("Origin", testOrigin)
		r.Header.Set("Content-Type", "application/json")
	}
	for _, o := range opts {
		o(r)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	contract.check(r, body, rec) // openapi_contract_test.go
	return rec
}

func sessionCookie(t testing.TB, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.CookieName {
			return c
		}
	}
	return nil
}

func errorCode(t testing.TB, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body ErrorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("not an error body: %q", rec.Body.String())
	}
	return body.Error.Code
}

const goodLogin = `{"username":"admin","password":"` + testPassword + `"}`

func TestLoginEndpoint(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		opts     []reqOpt
		want     int
		wantCode string
	}{
		{"ok", goodLogin, nil, 200, ""},
		{"ok case-insensitive username", `{"username":"ADMIN","password":"` + testPassword + `"}`, nil, 200, ""},
		{"wrong password", `{"username":"admin","password":"wrong wrong wrong"}`, nil, 401, CodeInvalidCredentials},
		{"unknown user", `{"username":"ghost","password":"wrong wrong wrong"}`, nil, 401, CodeInvalidCredentials},
		{"missing fields", `{"username":"admin"}`, nil, 400, CodeBadRequest},
		{"bad json", `{`, nil, 400, CodeBadRequest},
		{"no CSRF header", goodLogin, []reqOpt{noCSRFHeader()}, 403, CodeForbidden},
		{"foreign origin", goodLogin, []reqOpt{withOrigin("http://evil.example")}, 403, CodeForbidden},
		{"base url origin", goodLogin, []reqOpt{withOrigin("https://docs.example.com")}, 200, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newAuthEnv(t, false)
			rec := e.do(http.MethodPost, "/api/v1/auth/login", tt.body, tt.opts...)
			if rec.Code != tt.want {
				t.Fatalf("status %d, want %d: %s", rec.Code, tt.want, rec.Body.String())
			}
			if tt.wantCode != "" {
				if got := errorCode(t, rec); got != tt.wantCode {
					t.Fatalf("code %q, want %q", got, tt.wantCode)
				}
				if sessionCookie(t, rec) != nil {
					t.Fatal("cookie set on failed login")
				}
				return
			}
			var u UserResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &u); err != nil {
				t.Fatal(err)
			}
			if u.Username != "admin" || !u.IsAdmin || u.Email != "admin@example.com" || len(u.Roles) != 1 {
				t.Fatalf("bad user %+v", u)
			}
			if rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("login response must not be cached")
			}
		})
	}
}

func TestLoginCookieFlags(t *testing.T) {
	for _, secure := range []bool{false, true} {
		e := newAuthEnv(t, secure)
		rec := e.do(http.MethodPost, "/api/v1/auth/login", goodLogin)
		c := sessionCookie(t, rec)
		if c == nil {
			t.Fatal("no session cookie")
		}
		if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Secure != secure ||
			c.MaxAge != int(auth.DefaultOptions().SessionTTL.Seconds()) || len(c.Value) != 43 {
			t.Fatalf("bad cookie (secure=%v): %+v", secure, c)
		}
	}
}

func TestLoginRateLimitedEndpoint(t *testing.T) {
	e := newAuthEnv(t, false)
	bad := `{"username":"admin","password":"wrong wrong wrong"}`
	for range 3 {
		if rec := e.do(http.MethodPost, "/api/v1/auth/login", bad); rec.Code != 401 {
			t.Fatalf("status %d", rec.Code)
		}
	}
	rec := e.do(http.MethodPost, "/api/v1/auth/login", goodLogin)
	if rec.Code != http.StatusTooManyRequests || errorCode(t, rec) != CodeTooManyRequests {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if ra := rec.Header().Get("Retry-After"); ra != "900" {
		t.Fatalf("Retry-After = %q, want 900", ra)
	}
	// Username is limited across IPs too.
	if rec := e.do(http.MethodPost, "/api/v1/auth/login", goodLogin, withRemote("198.51.100.1:1")); rec.Code != 429 {
		t.Fatalf("other IP, same user: status %d", rec.Code)
	}
}

func TestLoginDisabledEndpoint(t *testing.T) {
	e := newAuthEnv(t, false)
	if _, err := e.db.Writer().ExecContext(context.Background(), `UPDATE users SET disabled_at = 1`); err != nil {
		t.Fatal(err)
	}
	rec := e.do(http.MethodPost, "/api/v1/auth/login", goodLogin)
	if rec.Code != http.StatusForbidden || errorCode(t, rec) != CodeAccountDisabled {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
}

func TestMeAndLogout(t *testing.T) {
	e := newAuthEnv(t, false)
	login := e.do(http.MethodPost, "/api/v1/auth/login", goodLogin)
	tok := sessionCookie(t, login).Value

	// /me without a session.
	if rec := e.do(http.MethodGet, "/api/v1/me", ""); rec.Code != 401 || errorCode(t, rec) != CodeUnauthorized {
		t.Fatalf("anonymous /me: %d %s", rec.Code, rec.Body.String())
	}
	// /me with a bogus cookie: 401 and the cookie is cleared.
	rec := e.do(http.MethodGet, "/api/v1/me", "", withCookie("bogus"))
	if c := sessionCookie(t, rec); rec.Code != 401 || c == nil || c.MaxAge >= 0 {
		t.Fatalf("bogus cookie /me: %d %+v", rec.Code, c)
	}
	// /me with the session.
	rec = e.do(http.MethodGet, "/api/v1/me", "", withCookie(tok))
	if rec.Code != 200 {
		t.Fatalf("/me: %d %s", rec.Code, rec.Body.String())
	}
	var me map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &me)
	for _, k := range []string{"id", "username", "email", "display_name", "roles", "is_admin"} {
		if _, ok := me[k]; !ok {
			t.Errorf("/me missing %q: %s", k, rec.Body.String())
		}
	}
	// Unknown API route: 401 anonymous, 404 logged in.
	if rec := e.do(http.MethodGet, "/api/v1/nope", ""); rec.Code != 401 {
		t.Fatalf("anonymous unknown route: %d", rec.Code)
	}
	if rec := e.do(http.MethodGet, "/api/v1/nope", "", withCookie(tok)); rec.Code != 404 {
		t.Fatalf("unknown route: %d", rec.Code)
	}
	// Mutating protected request without CSRF header is rejected even with a session.
	if rec := e.do(http.MethodPost, "/api/v1/nope", "{}", withCookie(tok), noCSRFHeader()); rec.Code != 403 {
		t.Fatalf("CSRF on protected API: %d", rec.Code)
	}
	// Logout needs CSRF too.
	if rec := e.do(http.MethodPost, "/api/v1/auth/logout", "", withCookie(tok), noCSRFHeader()); rec.Code != 403 {
		t.Fatalf("logout without CSRF: %d", rec.Code)
	}
	rec = e.do(http.MethodPost, "/api/v1/auth/logout", "", withCookie(tok))
	if c := sessionCookie(t, rec); rec.Code != 204 || c == nil || c.MaxAge >= 0 {
		t.Fatalf("logout: %d %+v", rec.Code, c)
	}
	if rec := e.do(http.MethodGet, "/api/v1/me", "", withCookie(tok)); rec.Code != 401 {
		t.Fatalf("/me after logout: %d", rec.Code)
	}
	// Logout without a session still succeeds.
	if rec := e.do(http.MethodPost, "/api/v1/auth/logout", ""); rec.Code != 204 {
		t.Fatalf("anonymous logout: %d", rec.Code)
	}
}

func TestLoginReplacesExistingSession(t *testing.T) {
	e := newAuthEnv(t, false)
	first := sessionCookie(t, e.do(http.MethodPost, "/api/v1/auth/login", goodLogin)).Value
	second := sessionCookie(t, e.do(http.MethodPost, "/api/v1/auth/login", goodLogin, withCookie(first))).Value
	if rec := e.do(http.MethodGet, "/api/v1/me", "", withCookie(first)); rec.Code != 401 {
		t.Fatalf("old session still valid: %d", rec.Code)
	}
	if rec := e.do(http.MethodGet, "/api/v1/me", "", withCookie(second)); rec.Code != 200 {
		t.Fatalf("new session: %d", rec.Code)
	}
}

func TestSessionProbe(t *testing.T) {
	e := newAuthEnv(t, false)
	for _, tt := range []struct {
		name string
		opts []reqOpt
	}{{"no cookie", nil}, {"dead cookie", []reqOpt{withCookie("bogus")}}} {
		rec := e.do(http.MethodGet, "/api/v1/auth/session", "", tt.opts...)
		if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"user":null}` {
			t.Fatalf("%s: %d %s", tt.name, rec.Code, rec.Body.String())
		}
	}
	tok := sessionCookie(t, e.do(http.MethodPost, "/api/v1/auth/login", goodLogin)).Value
	rec := e.do(http.MethodGet, "/api/v1/auth/session", "", withCookie(tok))
	var body AuthSessionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != http.StatusOK || body.User == nil || body.User.Username != "admin" {
		t.Fatalf("logged in: %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("session probe must not be cached")
	}
}
