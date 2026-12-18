package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/rbac"
	"github.com/vukilis/bedocu/internal/ssoproviders"
	"github.com/vukilis/bedocu/internal/users"
)

const (
	ssoTestKey    = "test-secret-key-0123456789abcdef-xyz"
	ssoTestSecret = "very-secret-client-value"
)

// oauthUser is what the fake OAuth2 provider's userinfo answers.
type oauthUser struct {
	info   map[string]any
	emails []map[string]any // GitHub emails endpoint; nil = 404
}

// fakeOAuth2 is a plain OAuth 2.0 provider: a token endpoint checking PKCE,
// a userinfo endpoint and a GitHub-style emails endpoint.
type fakeOAuth2 struct {
	srv *httptest.Server

	mu     sync.Mutex
	codes  map[string]oauthCode
	tokens map[string]oauthUser
	n      int
}

type oauthCode struct {
	user      oauthUser
	challenge string
}

func newFakeOAuth2(t *testing.T) *fakeOAuth2 {
	t.Helper()
	f := &fakeOAuth2{codes: map[string]oauthCode{}, tokens: map[string]oauthUser{}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		p, ok := f.codes[r.PostForm.Get("code")]
		delete(f.codes, r.PostForm.Get("code"))
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		w.Header().Set("Content-Type", "application/json")
		if !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != p.challenge {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		f.n++
		tok := fmt.Sprintf("at-%d", f.n)
		f.tokens[tok] = p.user
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": tok, "token_type": "Bearer", "expires_in": 3600})
	})
	user := func(r *http.Request) (oauthUser, bool) {
		f.mu.Lock()
		defer f.mu.Unlock()
		u, ok := f.tokens[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
		return u, ok
	}
	mux.HandleFunc("GET /userinfo", func(w http.ResponseWriter, r *http.Request) {
		u, ok := user(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(u.info)
	})
	mux.HandleFunc("GET /emails", func(w http.ResponseWriter, r *http.Request) {
		u, ok := user(r)
		if !ok || u.emails == nil {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(u.emails)
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

// issue registers the code the provider hands back for an authorization URL.
func (f *fakeOAuth2) issue(t *testing.T, authURL string, u oauthUser) (state, code string) {
	t.Helper()
	loc, err := url.Parse(authURL)
	if err != nil || !strings.HasPrefix(authURL, f.srv.URL+"/authorize") {
		t.Fatalf("redirect to %q", authURL)
	}
	q := loc.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("state") == "" ||
		q.Get("client_id") != "sso-client" || !strings.HasSuffix(q.Get("redirect_uri"), "/callback") {
		t.Fatalf("auth URL params: %v", q)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n++
	code = fmt.Sprintf("code-%d", f.n)
	f.codes[code] = oauthCode{user: u, challenge: q.Get("code_challenge")}
	return q.Get("state"), code
}

type ssoEnv struct {
	*mailEnv
	op    *fakeOAuth2
	us    *users.Service
	sso   *ssoproviders.Service
	audit *audit.Service
	admin reqOpt
}

// newSSOEnv: password + GUI providers; key "" = no BEDOCU_SECRET_KEY.
func newSSOEnv(t *testing.T, key string, edit func(*config.Config)) *ssoEnv {
	t.Helper()
	return newSSOEnvWithOP(t, newFakeOAuth2(t), key, edit)
}

// newSSOEnvWithOP is newSSOEnv with a given fake provider (env providers
// pointing at it are configured in edit).
func newSSOEnvWithOP(t *testing.T, op *fakeOAuth2, key string, edit func(*config.Config)) *ssoEnv {
	t.Helper()
	env := &ssoEnv{op: op}
	e := newMailEnvWith(t, func(c *config.Config, d *Deps) {
		c.Auth.Methods = []string{config.MethodPassword}
		if edit != nil {
			edit(c)
		}
		svc, err := ssoproviders.New(ssoproviders.Config{
			DB: d.DB, SecretKey: key, BaseURL: "https://docs.example.com", Logger: slog.New(slog.DiscardHandler),
			HTTPClient: op.srv.Client(), GitHubEmailsURL: op.srv.URL + "/emails", Env: c.Auth.SSO,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.Sync(context.Background()); err != nil {
			t.Fatal(err)
		}
		d.SSO = svc
		d.Roles = rbac.NewManager(d.DB)
		d.Audit = audit.New(d.DB, audit.Options{Logger: slog.New(slog.DiscardHandler), FlushInterval: time.Hour})
		t.Cleanup(func() { _ = d.Audit.Close(context.Background()) })
		env.sso, env.us, env.audit = svc, d.Users, d.Audit
	})
	env.mailEnv = e
	login := e.do(http.MethodPost, "/api/v1/auth/login", `{"username":"admin","password":"`+testPassword+`"}`)
	env.admin = withCookie(newSession(login))
	return env
}

// providerBody is a valid create body pointing at the fake provider.
func (s *ssoEnv) providerBody(name, template string, extra map[string]any) string {
	b := map[string]any{
		"name": name, "template": template, "client_id": "sso-client", "client_secret": ssoTestSecret,
		"auth_url": s.op.srv.URL + "/authorize", "token_url": s.op.srv.URL + "/token",
		"userinfo_url": s.op.srv.URL + "/userinfo", "scopes": "read:user, user:email",
		"field_subject": "id", "field_username": "login", "field_email": "email", "field_display_name": "name",
	}
	for k, v := range extra {
		b[k] = v
	}
	raw, _ := json.Marshal(b)
	return string(raw)
}

func (s *ssoEnv) create(t *testing.T, body string) AdminAuthProvider {
	t.Helper()
	rec := s.do(http.MethodPost, "/api/v1/admin/auth/providers", body, s.admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	var p AdminAuthProvider
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// flow runs /start, the provider and /callback of provider id.
func (s *ssoEnv) flow(t *testing.T, id int64, query string, u oauthUser, opts ...reqOpt) flowResult {
	t.Helper()
	return s.flowRef(t, strconv.FormatInt(id, 10), query, u, opts...)
}

// flowRef is flow with the provider named in the path as given (a numeric
// id or an env key).
func (s *ssoEnv) flowRef(t *testing.T, ref, query string, u oauthUser, opts ...reqOpt) flowResult {
	t.Helper()
	rec := s.do(http.MethodGet, fmt.Sprintf("/api/v1/auth/sso/%s/start?%s", ref, query), "", opts...)
	if rec.Code != http.StatusFound {
		return doneResult(t, rec)
	}
	var fc *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == ssoStateCookie {
			fc = c
		}
	}
	if fc == nil || !fc.HttpOnly || fc.Path != ssoCookiePath {
		t.Fatalf("state cookie = %+v", fc)
	}
	state, code := s.op.issue(t, rec.Header().Get("Location"), u)
	cb := s.do(http.MethodGet, fmt.Sprintf("/api/v1/auth/sso/%s/callback?state=%s&code=%s", ref, url.QueryEscape(state), code), "",
		append(opts, func(r *http.Request) { r.AddCookie(&http.Cookie{Name: fc.Name, Value: fc.Value}) })...)
	return doneResult(t, cb)
}

// flowResult is where an external sign-in flow ended.
type flowResult struct {
	status, err, popup, redirect string
	session                      string
}

// doneResult reads the /login/done redirect of an answer.
func doneResult(t *testing.T, rec *httptest.ResponseRecorder) flowResult {
	t.Helper()
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("answer = %d %s", rec.Code, rec.Body)
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil || loc.Path != "/login/done" {
		t.Fatalf("redirect to %q", rec.Header().Get("Location"))
	}
	q := loc.Query()
	return flowResult{status: q.Get("status"), err: q.Get("error"), popup: q.Get("popup"), redirect: q.Get("redirect"), session: newSession(rec)}
}

func (s *ssoEnv) identityUser(t *testing.T, id int64, sub string) (int64, bool) {
	t.Helper()
	i, ok, err := s.svc.IdentityBySubject(context.Background(), ssoproviders.Key(id), sub)
	if err != nil {
		t.Fatal(err)
	}
	return i.UserID, ok
}

func (s *ssoEnv) me(t *testing.T, session string) UserResponse {
	t.Helper()
	rec := s.do(http.MethodGet, "/api/v1/me", "", withCookie(session))
	var u UserResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &u); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("me = %d %s", rec.Code, rec.Body)
	}
	return u
}

// auditMeta flushes the log and returns the meta JSON of the entries with
// action, oldest first.
func (s *ssoEnv) auditMeta(t *testing.T, action string) []string {
	t.Helper()
	if err := s.audit.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows, err := s.db.Reader().QueryContext(context.Background(), "SELECT meta_json FROM audit_logs WHERE action = ? ORDER BY id", action)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSSOProvidersAdmin(t *testing.T) {
	s := newSSOEnv(t, ssoTestKey, nil)
	const base = "/api/v1/admin/auth/providers"

	p := s.create(t, s.providerBody("GitHub", "github", nil))
	if p.ID == 0 || !p.HasSecret || p.Status != "ok" || p.Error != "" || !p.Enabled || p.Scopes != "read:user user:email" ||
		p.RedirectURL != fmt.Sprintf("https://docs.example.com/api/v1/auth/sso/%d/callback", p.ID) || p.Position != 0 {
		t.Errorf("created = %+v", p)
	}
	q := s.create(t, s.providerBody("GitLab", "gitlab", nil))
	if q.Position != 1 {
		t.Errorf("second position = %d", q.Position)
	}

	// Validation and conflicts.
	for _, tc := range []struct {
		name   string
		body   string
		status int
		code   string
		field  string
	}{
		{"name taken (case-insensitive)", s.providerBody("github", "custom", nil), http.StatusConflict, CodeProviderNameTaken, ""},
		{"empty name", s.providerBody(" ", "custom", nil), http.StatusBadRequest, CodeInvalidProvider, "name"},
		{"long name", s.providerBody(strings.Repeat("ž", 65), "custom", nil), http.StatusBadRequest, CodeInvalidProvider, "name"},
		{"bad template", s.providerBody("X", "okta", nil), http.StatusBadRequest, CodeInvalidProvider, "template"},
		{"no client id", s.providerBody("X", "custom", map[string]any{"client_id": ""}), http.StatusBadRequest, CodeInvalidProvider, "client_id"},
		{"no secret", s.providerBody("X", "custom", map[string]any{"client_secret": ""}), http.StatusBadRequest, CodeInvalidProvider, "client_secret"},
		{"http url", s.providerBody("X", "custom", map[string]any{"token_url": "http://id.example.com/token"}), http.StatusBadRequest, CodeInvalidProvider, "token_url"},
		{"relative url", s.providerBody("X", "custom", map[string]any{"auth_url": "/authorize"}), http.StatusBadRequest, CodeInvalidProvider, "auth_url"},
		{"no subject field", s.providerBody("X", "custom", map[string]any{"field_subject": ""}), http.StatusBadRequest, CodeInvalidProvider, "field_subject"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := s.do(http.MethodPost, base, tc.body, s.admin)
			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.code) || !strings.Contains(rec.Body.String(), tc.field) {
				t.Errorf("answer = %d %s", rec.Code, rec.Body)
			}
		})
	}
	// https and localhost http are fine.
	s.create(t, s.providerBody("Okta", "custom", map[string]any{
		"auth_url": "https://id.example.com/a", "token_url": "http://localhost:9000/t",
	}))

	// Partial PATCH; client_secret "" keeps the secret.
	rec := s.do(http.MethodPatch, fmt.Sprintf("%s/%d", base, p.ID), `{"enabled":false,"client_secret":""}`, s.admin)
	var up AdminAuthProvider
	if err := json.Unmarshal(rec.Body.Bytes(), &up); err != nil || rec.Code != http.StatusOK ||
		up.Enabled || up.Status != "off" || !up.HasSecret || up.Name != "GitHub" || up.ClientID != "sso-client" {
		t.Fatalf("patch = %d %s", rec.Code, rec.Body)
	}
	rec = s.do(http.MethodPatch, fmt.Sprintf("%s/%d", base, p.ID), `{"enabled":true,"clientSecret":"new-secret"}`, s.admin)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("re-enable = %d %s", rec.Code, rec.Body)
	}
	if rec := s.do(http.MethodPatch, fmt.Sprintf("%s/%d", base, p.ID), `{"name":"GitLab"}`, s.admin); rec.Code != http.StatusConflict {
		t.Errorf("rename onto taken = %d", rec.Code)
	}
	if rec := s.do(http.MethodPatch, base+"/9999", `{"enabled":false}`, s.admin); rec.Code != http.StatusNotFound {
		t.Errorf("patch missing = %d", rec.Code)
	}

	// List; the secret never leaves the server.
	rec = s.do(http.MethodGet, base, "", s.admin)
	var list AdminAuthProvidersResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Items) != 3 || !list.SecretKeyConfigured {
		t.Fatalf("list = %d %s", rec.Code, rec.Body)
	}
	if body := rec.Body.String(); strings.Contains(body, ssoTestSecret) || strings.Contains(body, "new-secret") ||
		strings.Contains(body, "v1:") || strings.Contains(body, "client_secret") {
		t.Errorf("secret leaked: %s", body)
	}
	var stored string
	if err := s.db.Reader().QueryRowContext(context.Background(), "SELECT client_secret FROM auth_providers WHERE id = ?", p.ID).Scan(&stored); err != nil ||
		!strings.HasPrefix(stored, "v1:") || strings.Contains(stored, "new-secret") {
		t.Errorf("stored secret = %q, %v", stored, err)
	}

	// Not for non-admins; CSRF as usual.
	if _, err := s.us.Create(context.Background(), users.CreateInput{Username: "bob", Password: "a-long-password-1"}); err != nil {
		t.Fatal(err)
	}
	bob := withCookie(newSession(s.do(http.MethodPost, "/api/v1/auth/login", `{"username":"bob","password":"a-long-password-1"}`)))
	if rec := s.do(http.MethodGet, base, "", bob); rec.Code != http.StatusForbidden {
		t.Errorf("non-admin list = %d", rec.Code)
	}
	if rec := s.do(http.MethodPost, base, s.providerBody("Y", "custom", nil), s.admin, noCSRFHeader()); rec.Code != http.StatusForbidden {
		t.Errorf("no CSRF header = %d", rec.Code)
	}

	// Delete.
	if rec := s.do(http.MethodDelete, fmt.Sprintf("%s/%d", base, q.ID), "", s.admin); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body)
	}
	if rec := s.do(http.MethodDelete, fmt.Sprintf("%s/%d", base, q.ID), "", s.admin); rec.Code != http.StatusNotFound {
		t.Errorf("delete again = %d", rec.Code)
	}

	// Audit: names and templates, changed fields, never the secret.
	if got := s.auditMeta(t, "auth_provider_create"); len(got) != 3 || !strings.Contains(got[0], `"name":"GitHub"`) || !strings.Contains(got[0], `"template":"github"`) {
		t.Errorf("create audit = %v", got)
	}
	upd := s.auditMeta(t, "auth_provider_update")
	if len(upd) != 2 || !strings.Contains(upd[0], `"changed":["enabled"]`) || !strings.Contains(upd[1], `"client_secret"`) {
		t.Errorf("update audit = %v", upd)
	}
	if got := s.auditMeta(t, "auth_provider_delete"); len(got) != 1 || !strings.Contains(got[0], `"name":"GitLab"`) {
		t.Errorf("delete audit = %v", got)
	}
	rows, err := s.db.Reader().QueryContext(context.Background(), "SELECT meta_json FROM audit_logs")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(m, ssoTestSecret) || strings.Contains(m, "new-secret") {
			t.Errorf("secret in the audit log: %s", m)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestSSOProvidersWithoutKey(t *testing.T) {
	s := newSSOEnv(t, "", nil)
	rec := s.do(http.MethodPost, "/api/v1/admin/auth/providers", s.providerBody("GitHub", "github", nil), s.admin)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), CodeSecretKeyMissing) {
		t.Fatalf("create without key = %d %s", rec.Code, rec.Body)
	}
	rec = s.do(http.MethodGet, "/api/v1/admin/auth/providers", "", s.admin)
	if !strings.Contains(rec.Body.String(), `"secret_key_configured":false`) {
		t.Errorf("list = %s", rec.Body)
	}

	// A provider stored under another key shows error until re-entered.
	other := newSSOEnv(t, ssoTestKey, nil)
	p := other.create(t, other.providerBody("GitHub", "github", nil))
	changed, err := ssoproviders.New(ssoproviders.Config{DB: other.db, SecretKey: ssoTestKey + "-changed", Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	got, err := changed.Get(context.Background(), p.ID)
	if err != nil || got.Status != "error" || !strings.Contains(got.Error, "decrypt") {
		t.Errorf("after key change = %+v, %v", got, err)
	}
	if len(changed.Available(context.Background())) != 0 {
		t.Error("broken provider offered")
	}
}

func githubUser(id int, login, email string) oauthUser {
	return oauthUser{info: map[string]any{"id": id, "login": login, "name": "", "email": email}}
}

func TestSSOSignIn(t *testing.T) {
	t.Run("sign-up when open, then the identity signs in", func(t *testing.T) {
		s := newSSOEnv(t, ssoTestKey, func(c *config.Config) { c.Auth.Signup = true })
		p := s.create(t, s.providerBody("Corp ID", "custom", map[string]any{"field_email_verified": "email_verified"}))
		u := oauthUser{info: map[string]any{"id": 4711, "login": "jdoe", "name": "Jane Doe", "email": "jane@corp.example", "email_verified": "true"}}
		res := s.flow(t, p.ID, "popup=1&redirect=%2Fdocs%2Fx", u)
		if res.status != "ok" || res.session == "" || res.popup != "1" || res.redirect != "/docs/x" {
			t.Fatalf("result = %+v", res)
		}
		me := s.me(t, res.session)
		if me.Username != "jane" || me.DisplayName != "Jane Doe" || !me.EmailVerified || me.HasPassword {
			t.Errorf("new user = %+v", me)
		}
		if uid, ok := s.identityUser(t, p.ID, "4711"); !ok || uid != me.ID {
			t.Errorf("identity = %d %v", uid, ok)
		}
		var method string
		if err := s.db.Reader().QueryRowContext(context.Background(), "SELECT method FROM sessions ORDER BY id DESC LIMIT 1").Scan(&method); err != nil || method != "sso" {
			t.Errorf("session method = %q, %v", method, err)
		}
		u.info["email_verified"] = false
		if res := s.flow(t, p.ID, "", u); res.status != "ok" || s.me(t, res.session).ID != me.ID {
			t.Errorf("second sign-in = %+v", res)
		}
		logins := s.auditMeta(t, "login")
		if len(logins) == 0 || !strings.Contains(logins[len(logins)-1], `"method":"sso"`) ||
			!strings.Contains(logins[len(logins)-1], fmt.Sprintf(`"provider_id":%d`, p.ID)) || !strings.Contains(logins[len(logins)-1], `"provider_name":"Corp ID"`) {
			t.Errorf("login audit = %v", logins)
		}
		// Identities list the provider's name and template.
		var ids IdentitiesResponse
		_ = json.Unmarshal(s.do(http.MethodGet, "/api/v1/me/identities", "", withCookie(res.session)).Body.Bytes(), &ids)
		if len(ids.Items) != 1 || ids.Items[0].Provider != ssoproviders.Key(p.ID) || ids.Items[0].Label != "Corp ID" || ids.Items[0].Template != "custom" {
			t.Errorf("identities = %+v", ids)
		}
	})

	t.Run("links by verified email (trusted provider)", func(t *testing.T) {
		s := newSSOEnv(t, ssoTestKey, nil)
		p := s.create(t, s.providerBody("Corp", "custom", map[string]any{"trust_email": true}))
		res := s.flow(t, p.ID, "", oauthUser{info: map[string]any{"id": "abc", "email": "Admin@Example.com"}})
		if res.status != "ok" || s.me(t, res.session).Username != "admin" {
			t.Fatalf("result = %+v", res)
		}
		if _, ok := s.identityUser(t, p.ID, "abc"); !ok {
			t.Error("not linked")
		}
	})

	t.Run("github emails endpoint", func(t *testing.T) {
		s := newSSOEnv(t, ssoTestKey, nil)
		p := s.create(t, s.providerBody("GitHub", "github", nil))
		u := githubUser(1, "octo", "public@example.org")
		// Without a verified primary address the email doesn't count.
		u.emails = []map[string]any{{"email": "admin@example.com", "primary": false, "verified": true}}
		if res := s.flow(t, p.ID, "", u); res.err != ssoEmailUnverified {
			t.Errorf("no primary = %+v", res)
		}
		u.emails = []map[string]any{
			{"email": "other@example.org", "primary": false, "verified": true},
			{"email": "admin@example.com", "primary": true, "verified": true},
		}
		res := s.flow(t, p.ID, "", u)
		if res.status != "ok" || s.me(t, res.session).Username != "admin" {
			t.Errorf("primary verified = %+v", res)
		}
	})

	for _, tc := range []struct {
		name string
		edit func(*config.Config)
		user oauthUser
		want string
	}{
		{"sign-up off", nil, oauthUser{info: map[string]any{"id": 9, "email": "nobody@example.org"}}, ssoNoAccount},
		{"unverified email", func(c *config.Config) { c.Auth.Signup = true }, oauthUser{info: map[string]any{"id": 9, "email": "x@example.org", "email_verified": false}}, ssoEmailUnverified},
		{"domain not allowed", func(c *config.Config) {
			c.Auth.Signup = true
			c.Auth.AllowedDomains = []string{"corp.example"}
		}, oauthUser{info: map[string]any{"id": 9, "email": "x@example.org"}}, ssoDomainNotAllowed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newSSOEnv(t, ssoTestKey, tc.edit)
			extra := map[string]any{"trust_email": true}
			if tc.want == ssoEmailUnverified {
				extra = map[string]any{"field_email_verified": "email_verified"}
			}
			p := s.create(t, s.providerBody("Corp", "custom", extra))
			if res := s.flow(t, p.ID, "", tc.user); res.status != "error" || res.err != tc.want || res.session != "" {
				t.Errorf("result = %+v, want %s", res, tc.want)
			}
		})
	}

	t.Run("state mismatch, other provider's cookie, cancel", func(t *testing.T) {
		s := newSSOEnv(t, ssoTestKey, nil)
		p := s.create(t, s.providerBody("Corp", "custom", map[string]any{"trust_email": true}))
		q := s.create(t, s.providerBody("Other", "custom", nil))
		rec := s.do(http.MethodGet, fmt.Sprintf("/api/v1/auth/sso/%d/start?popup=1", p.ID), "")
		cookie := rec.Result().Cookies()[0]
		state, code := s.op.issue(t, rec.Header().Get("Location"), oauthUser{info: map[string]any{"id": 1, "email": "admin@example.com"}})
		withFlow := func(r *http.Request) { r.AddCookie(&http.Cookie{Name: cookie.Name, Value: cookie.Value}) }
		res := doneResult(t, s.do(http.MethodGet, fmt.Sprintf("/api/v1/auth/sso/%d/callback?state=forged&code=%s", p.ID, code), "", withFlow))
		if res.err != ssoStateMismatch || res.popup != "1" {
			t.Errorf("forged state = %+v", res)
		}
		res = doneResult(t, s.do(http.MethodGet, fmt.Sprintf("/api/v1/auth/sso/%d/callback?state=%s&code=%s", q.ID, state, code), "", withFlow))
		if res.err != ssoStateMismatch {
			t.Errorf("callback of another provider = %+v", res)
		}
		res = doneResult(t, s.do(http.MethodGet, fmt.Sprintf("/api/v1/auth/sso/%d/callback?state=%s&error=access_denied", p.ID, state), "", withFlow))
		if res.err != ssoCancelled {
			t.Errorf("cancel = %+v", res)
		}
	})

	t.Run("disabled or unknown provider", func(t *testing.T) {
		s := newSSOEnv(t, ssoTestKey, nil)
		p := s.create(t, s.providerBody("Corp", "custom", map[string]any{"enabled": false}))
		if res := s.flow(t, p.ID, "popup=1", oauthUser{}); res.err != ssoUnavailable || res.popup != "1" {
			t.Errorf("disabled = %+v", res)
		}
		if res := s.flow(t, 9999, "", oauthUser{}); res.err != ssoUnavailable {
			t.Errorf("unknown = %+v", res)
		}
		// Disabled between start and callback.
		q := s.create(t, s.providerBody("Q", "custom", map[string]any{"trust_email": true}))
		rec := s.do(http.MethodGet, fmt.Sprintf("/api/v1/auth/sso/%d/start", q.ID), "")
		cookie := rec.Result().Cookies()[0]
		state, code := s.op.issue(t, rec.Header().Get("Location"), oauthUser{info: map[string]any{"id": 1, "email": "admin@example.com"}})
		s.do(http.MethodPatch, fmt.Sprintf("/api/v1/admin/auth/providers/%d", q.ID), `{"enabled":false}`, s.admin)
		res := doneResult(t, s.do(http.MethodGet, fmt.Sprintf("/api/v1/auth/sso/%d/callback?state=%s&code=%s", q.ID, state, code), "",
			func(r *http.Request) { r.AddCookie(&http.Cookie{Name: cookie.Name, Value: cookie.Value}) }))
		if res.err != ssoUnavailable {
			t.Errorf("disabled meanwhile = %+v", res)
		}
	})

	t.Run("link mode", func(t *testing.T) {
		s := newSSOEnv(t, ssoTestKey, nil)
		p := s.create(t, s.providerBody("GitHub", "github", nil))
		if _, err := s.us.Create(context.Background(), users.CreateInput{Username: "carol", Password: "a-long-password-1"}); err != nil {
			t.Fatal(err)
		}
		carol := withCookie(newSession(s.do(http.MethodPost, "/api/v1/auth/login", `{"username":"carol","password":"a-long-password-1"}`)))
		u := githubUser(77, "octo", "") // no verified email: linking doesn't need one
		if res := s.flow(t, p.ID, "link=1", u); res.err != ssoNotSignedIn {
			t.Errorf("link without session = %+v", res)
		}
		if res := s.flow(t, p.ID, "link=1", u, s.admin); res.status != "ok" {
			t.Fatalf("link = %+v", res)
		}
		if res := s.flow(t, p.ID, "link=1", u, carol); res.err != ssoIdentityTaken {
			t.Errorf("link to another user = %+v", res)
		}
		// The linked identity now signs the admin in.
		res := s.flow(t, p.ID, "", u)
		if res.status != "ok" || s.me(t, res.session).Username != "admin" {
			t.Errorf("sign-in through the link = %+v", res)
		}
		if got := s.auditMeta(t, "identity_link"); len(got) != 1 || !strings.Contains(got[0], ssoproviders.Key(p.ID)) {
			t.Errorf("link audit = %v", got)
		}
	})
}

func TestSSOGroupSync(t *testing.T) {
	ctx := context.Background()
	s := newSSOEnv(t, ssoTestKey, func(c *config.Config) { c.Auth.Signup = true })
	roles := rbac.NewManager(s.db)
	var manual rbac.Group
	for _, name := range []string{"Dev", "Ops", "Manual"} {
		g, err := roles.CreateGroup(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		manual = g
	}
	p := s.create(t, s.providerBody("Corp", "custom", map[string]any{
		"trust_email": true, "field_groups": "groups", "admin_group": "bedocu-admins",
	}))
	if p.FieldGroups != "groups" || p.AdminGroup != "bedocu-admins" {
		t.Fatalf("created = %+v", p)
	}
	memberships := func(uid int64) map[string]string {
		t.Helper()
		rows, err := s.db.Read.ListUserGroupMemberships(ctx, uid)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, r := range rows {
			out[r.GroupName] = r.Source
		}
		return out
	}
	isAdmin := func(session string) bool {
		for _, r := range s.me(t, session).Roles {
			if r == "admin" {
				return true
			}
		}
		return false
	}
	src := ssoproviders.Key(p.ID)

	// First sign-in (sign-up): groups and admin from the claim.
	u := oauthUser{info: map[string]any{"id": 5, "email": "jane@corp.example", "groups": []any{"dev", "ops", "bedocu-admins", "unknown"}}}
	res := s.flow(t, p.ID, "", u)
	if res.status != "ok" || !isAdmin(res.session) {
		t.Fatalf("first sign-in = %+v", res)
	}
	uid := s.me(t, res.session).ID
	if got := memberships(uid); len(got) != 2 || got["Dev"] != src || got["Ops"] != src {
		t.Fatalf("memberships = %v", got)
	}
	// An admin adds a manual membership; the claim never removes it.
	if _, _, _, err := roles.AddGroupMember(ctx, manual.ID, uid); err != nil {
		t.Fatal(err)
	}

	// Claim as a string; ops and the admin group left.
	u.info["groups"] = "dev"
	res = s.flow(t, p.ID, "", u)
	if res.status != "ok" || isAdmin(res.session) {
		t.Fatalf("second sign-in = %+v", res)
	}
	if got := memberships(uid); len(got) != 2 || got["Dev"] != src || got["Manual"] != "" {
		t.Fatalf("memberships after = %v", got)
	}

	// Claim missing: nothing changes.
	delete(u.info, "groups")
	if res := s.flow(t, p.ID, "", u); res.status != "ok" {
		t.Fatalf("third sign-in = %+v", res)
	}
	if got := memberships(uid); len(got) != 2 {
		t.Fatalf("memberships without claim = %v", got)
	}

	logs := s.auditMeta(t, audit.ActionSSOGroupSync)
	if len(logs) != 2 || !strings.Contains(logs[0], `"admin":"granted"`) || !strings.Contains(logs[0], `"added":["Dev","Ops"]`) ||
		!strings.Contains(logs[1], `"admin":"revoked"`) || !strings.Contains(logs[1], `"removed":["Ops"]`) || !strings.Contains(logs[1], `"provider":"Corp"`) {
		t.Errorf("sync audit = %v", logs)
	}
}

func TestSSOMethodsAndUnlink(t *testing.T) {
	var cfg *config.Config
	s := newSSOEnv(t, ssoTestKey, func(c *config.Config) {
		c.Auth.Signup = true
		cfg = c
	})
	// No env method after the admin signed in: the GUI provider is the
	// only usable method.
	cfg.Auth.Methods = []string{}
	methods := func() AuthMethodsResponse {
		var res AuthMethodsResponse
		_ = json.Unmarshal(s.do(http.MethodGet, "/api/v1/auth/methods", "").Body.Bytes(), &res)
		return res
	}
	p := s.create(t, s.providerBody("GitHub", "github", nil))
	s.create(t, s.providerBody("Off", "custom", map[string]any{"enabled": false}))
	m := methods()
	if len(m.Methods) != 1 || m.Methods[0].ID != ssoproviders.Key(p.ID) || m.Methods[0].Label != "GitHub" || m.Methods[0].Template != "github" {
		t.Fatalf("methods = %+v", m)
	}
	if !m.AdminLockedOut {
		t.Error("admin not locked out without a GitHub identity")
	}
	u := githubUser(5, "octo", "")
	u.emails = []map[string]any{{"email": "admin@example.com", "primary": true, "verified": true}}
	if res := s.flow(t, p.ID, "", u); res.status != "ok" {
		t.Fatalf("admin sign-in = %+v", res)
	}
	if methods().AdminLockedOut {
		t.Error("admin with a GitHub identity counted as locked out")
	}

	// A passwordless account whose only way in is the GUI provider.
	nu := githubUser(6, "newbie", "")
	nu.emails = []map[string]any{{"email": "newbie@example.org", "primary": true, "verified": true}}
	res := s.flow(t, p.ID, "", nu)
	if res.status != "ok" {
		t.Fatalf("sign-up = %+v", res)
	}
	sess := withCookie(res.session)
	var ids IdentitiesResponse
	_ = json.Unmarshal(s.do(http.MethodGet, "/api/v1/me/identities", "", sess).Body.Bytes(), &ids)
	if len(ids.Items) != 1 {
		t.Fatalf("identities = %+v", ids)
	}
	del := fmt.Sprintf("/api/v1/me/identities/%d", ids.Items[0].ID)
	if rec := s.do(http.MethodDelete, del, "", sess); rec.Code != http.StatusConflict {
		t.Errorf("unlink only method = %d %s", rec.Code, rec.Body)
	}

	// Deleting the provider deletes its identities.
	if rec := s.do(http.MethodDelete, fmt.Sprintf("/api/v1/admin/auth/providers/%d", p.ID), "", s.admin); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d", rec.Code)
	}
	var n int
	if err := s.db.Reader().QueryRowContext(context.Background(), "SELECT COUNT(*) FROM user_identities WHERE provider = ?", ssoproviders.Key(p.ID)).Scan(&n); err != nil || n != 0 {
		t.Errorf("identities left = %d, %v", n, err)
	}
	if m := methods(); len(m.Methods) != 0 {
		t.Errorf("methods after delete = %+v", m)
	}
}

func TestSSOStartGoogleParams(t *testing.T) {
	s := newSSOEnv(t, ssoTestKey, nil)
	g := s.create(t, s.providerBody("Google", "google", nil))
	gh := s.create(t, s.providerBody("GitHub", "github", nil))
	authURL := func(t *testing.T, id int64, query string) url.Values {
		t.Helper()
		rec := s.do(http.MethodGet, fmt.Sprintf("/api/v1/auth/sso/%d/start?%s", id, query), "")
		if rec.Code != http.StatusFound {
			t.Fatalf("start = %d %s", rec.Code, rec.Body)
		}
		loc, err := url.Parse(rec.Header().Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		return loc.Query()
	}
	q := authURL(t, g.ID, "popup=1&login_hint=%20jane.doe%40gmail.com%20")
	if q.Get("login_hint") != "jane.doe@gmail.com" || q.Get("prompt") != "select_account" {
		t.Errorf("google auth URL = %v", q)
	}
	q = authURL(t, g.ID, "")
	if q.Has("login_hint") || q.Get("prompt") != "select_account" {
		t.Errorf("google without hint = %v", q)
	}
	q = authURL(t, g.ID, "login_hint="+strings.Repeat("a", 330)+"%40gmail.com")
	if q.Has("login_hint") {
		t.Errorf("over-long hint kept: %v", q)
	}
	q = authURL(t, gh.ID, "login_hint=jane%40example.com")
	if q.Has("login_hint") || q.Has("prompt") {
		t.Errorf("github auth URL = %v", q)
	}
}

func TestSSOUnsafeRedirect(t *testing.T) {
	s := newSSOEnv(t, ssoTestKey, nil)
	p := s.create(t, s.providerBody("GitHub", "github", nil))
	// Unknown provider: answered at once, with the unsafe redirect dropped.
	res := doneResult(t, s.do(http.MethodGet, "/api/v1/auth/sso/999/start?redirect=%2F%2Fevil.example%2F&popup=1", ""))
	if res.err != ssoUnavailable || res.redirect != "" || res.popup != "1" {
		t.Errorf("unknown provider = %+v", res)
	}
	// A forged callback without the flow cookie.
	res = doneResult(t, s.do(http.MethodGet, fmt.Sprintf("/api/v1/auth/sso/%d/callback?state=x&code=y", p.ID), ""))
	if res.err != ssoStateMismatch {
		t.Errorf("callback without cookie = %+v", res)
	}
}

// Identities of the removed built-in google method (decided 2026-12-15) are
// listed and can be unlinked, but are no way in.
func TestLegacyGoogleIdentity(t *testing.T) {
	var cfg *config.Config
	s := newSSOEnv(t, ssoTestKey, func(c *config.Config) {
		c.Auth.Signup = true
		cfg = c
	})
	p := s.create(t, s.providerBody("GitHub", "github", nil))
	u := githubUser(7, "solo", "")
	u.emails = []map[string]any{{"email": "solo@example.org", "primary": true, "verified": true}}
	res := s.flow(t, p.ID, "", u)
	if res.status != "ok" {
		t.Fatalf("sign-up = %+v", res)
	}
	sess := withCookie(res.session)
	me := s.me(t, res.session)
	if err := s.svc.LinkIdentity(context.Background(), me.ID, "google", "g-solo", "solo@gmail.com"); err != nil {
		t.Fatal(err)
	}
	cfg.Auth.Methods = []string{} // no password: the GUI provider is the only way in
	var ids IdentitiesResponse
	if rec := s.do(http.MethodGet, "/api/v1/me/identities", "", sess); json.Unmarshal(rec.Body.Bytes(), &ids) != nil || len(ids.Items) != 2 {
		t.Fatalf("identities = %d %s", rec.Code, rec.Body)
	}
	var ssoID, googleID int64
	for _, it := range ids.Items {
		switch it.Provider {
		case "google":
			googleID = it.ID
		case ssoproviders.Key(p.ID):
			ssoID = it.ID
		}
	}
	if ssoID == 0 || googleID == 0 {
		t.Fatalf("identities = %+v", ids)
	}
	// The google identity doesn't count, so the SSO one is the only way in.
	if rec := s.do(http.MethodDelete, fmt.Sprintf("/api/v1/me/identities/%d", ssoID), "", sess); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), CodeLastSignInMethod) {
		t.Errorf("unlink the only working identity = %d %s", rec.Code, rec.Body)
	}
	del := fmt.Sprintf("/api/v1/me/identities/%d", googleID)
	if rec := s.do(http.MethodDelete, del, "", sess); rec.Code != http.StatusNoContent {
		t.Errorf("unlink google = %d %s", rec.Code, rec.Body)
	}
	if rec := s.do(http.MethodDelete, del, "", sess); rec.Code != http.StatusNotFound {
		t.Errorf("unlink again = %d", rec.Code)
	}
	// Another user's identity is not found.
	if rec := s.do(http.MethodDelete, fmt.Sprintf("/api/v1/me/identities/%d", ssoID), "", s.admin); rec.Code != http.StatusNotFound {
		t.Errorf("unlink another user's = %d", rec.Code)
	}
}
