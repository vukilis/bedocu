package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"

	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/sso"
	"github.com/vukilis/bedocu/internal/users"
)

const testClientID = "bedocu-test-client"

// googleUser is what the fake provider puts into the next ID token.
type googleUser struct {
	Sub           string
	Email         string
	EmailVerified bool
	Name          string
}

type pendingCode struct {
	user      googleUser
	nonce     string
	challenge string
}

// fakeOIDC is an OpenID Connect provider: discovery, JWKS and a token
// endpoint that checks PKCE and signs ID tokens with a test RSA key.
type fakeOIDC struct {
	srv *httptest.Server
	key *rsa.PrivateKey

	mu    sync.Mutex
	codes map[string]pendingCode
	n     int
}

func newFakeOIDC(t *testing.T) *fakeOIDC {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeOIDC{key: key, codes: map[string]pendingCode{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		u := f.srv.URL
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": u, "authorization_endpoint": u + "/auth", "token_endpoint": u + "/token",
			"jwks_uri": u + "/jwks", "id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		p, ok := f.codes[r.PostForm.Get("code")]
		delete(f.codes, r.PostForm.Get("code"))
		f.mu.Unlock()
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != p.challenge {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		idt, err := f.sign(p)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "Bearer", "expires_in": 3600, "id_token": idt})
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeOIDC) sign(p pendingCode) (string, error) {
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: f.key},
		(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "k1"))
	if err != nil {
		return "", err
	}
	now := time.Now()
	payload, err := json.Marshal(map[string]any{
		"iss": f.srv.URL, "sub": p.user.Sub, "aud": testClientID, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
		"nonce": p.nonce, "email": p.user.Email, "email_verified": p.user.EmailVerified, "name": p.user.Name,
	})
	if err != nil {
		return "", err
	}
	jws, err := signer.Sign(payload)
	if err != nil {
		return "", err
	}
	return jws.CompactSerialize()
}

func (f *fakeOIDC) provider(t *testing.T) *sso.Provider {
	t.Helper()
	return sso.New(sso.Config{
		Name: "google", Issuer: f.srv.URL, ClientID: testClientID, ClientSecret: "secret",
		RedirectURL: "https://docs.example.com/api/v1/auth/google/callback", HTTPClient: f.srv.Client(),
		Logger: slog.New(slog.DiscardHandler),
	})
}

// issue registers the code the provider hands back for an authorization URL.
func (f *fakeOIDC) issue(t *testing.T, authURL string, u googleUser) (state, code string) {
	t.Helper()
	loc, err := url.Parse(authURL)
	if err != nil || !strings.HasPrefix(authURL, f.srv.URL+"/auth") {
		t.Fatalf("redirect to %q", authURL)
	}
	q := loc.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("nonce") == "" ||
		q.Get("prompt") != "select_account" || q.Get("client_id") != testClientID {
		t.Fatalf("auth URL params: %v", q)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n++
	code = fmt.Sprintf("code-%d", f.n)
	f.codes[code] = pendingCode{user: u, nonce: q.Get("nonce"), challenge: q.Get("code_challenge")}
	return q.Get("state"), code
}

type googleEnv struct {
	*mailEnv
	op *fakeOIDC
	us *users.Service
}

func newGoogleEnv(t *testing.T, edit func(*config.Config)) *googleEnv {
	t.Helper()
	op := newFakeOIDC(t)
	var us *users.Service
	e := newMailEnvWith(t, func(c *config.Config, d *Deps) {
		c.Auth.Methods = []string{config.MethodPassword, config.MethodGoogle}
		c.Auth.Google = config.OAuthApp{ClientID: testClientID, ClientSecret: "secret"}
		if edit != nil {
			edit(c)
		}
		d.Google = op.provider(t)
		us = d.Users
	})
	return &googleEnv{mailEnv: e, op: op, us: us}
}

// googleResult is where a Google flow ended.
type googleResult struct {
	status, err, popup, redirect string
	session                      string
}

// flow runs /start (with query and opts, e.g. a session cookie), the
// provider and /callback.
func (g *googleEnv) flow(t *testing.T, query string, u googleUser, opts ...reqOpt) googleResult {
	t.Helper()
	rec := g.do(http.MethodGet, "/api/v1/auth/google/start?"+query, "", opts...)
	if rec.Code != http.StatusFound {
		return doneResult(t, rec)
	}
	var flowCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == googleStateCookie {
			flowCookie = c
		}
	}
	if flowCookie == nil || !flowCookie.HttpOnly || flowCookie.Path != googleCookiePath || flowCookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("state cookie = %+v", flowCookie)
	}
	state, code := g.op.issue(t, rec.Header().Get("Location"), u)
	cb := g.do(http.MethodGet, "/api/v1/auth/google/callback?state="+url.QueryEscape(state)+"&code="+code, "",
		append(opts, func(r *http.Request) { r.AddCookie(&http.Cookie{Name: flowCookie.Name, Value: flowCookie.Value}) })...)
	return doneResult(t, cb)
}

func doneResult(t *testing.T, rec *httptest.ResponseRecorder) googleResult {
	t.Helper()
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("answer = %d %s", rec.Code, rec.Body)
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil || loc.Path != "/login/done" {
		t.Fatalf("redirect to %q", rec.Header().Get("Location"))
	}
	q := loc.Query()
	return googleResult{status: q.Get("status"), err: q.Get("error"), popup: q.Get("popup"), redirect: q.Get("redirect"), session: newSession(rec)}
}

func (g *googleEnv) userIDByIdentity(t *testing.T, sub string) int64 {
	t.Helper()
	i, ok, err := g.svc.IdentityBySubject(context.Background(), "google", sub)
	if err != nil || !ok {
		t.Fatalf("identity %s: %v %v", sub, ok, err)
	}
	return i.UserID
}

func (g *googleEnv) me(t *testing.T, session string) UserResponse {
	t.Helper()
	rec := g.do(http.MethodGet, "/api/v1/me", "", withCookie(session))
	var u UserResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &u); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("me = %d %s", rec.Code, rec.Body)
	}
	return u
}

func TestGoogleSignIn(t *testing.T) {
	t.Run("new account, then the identity signs in", func(t *testing.T) {
		g := newGoogleEnv(t, func(c *config.Config) { c.Auth.Signup = true })
		u := googleUser{Sub: "g-1", Email: "jane.doe@gmail.com", EmailVerified: true, Name: "Jane Doe"}
		res := g.flow(t, "popup=1&redirect=%2Fdocs%2Fx&login_hint=jane.doe%40gmail.com", u)
		if res.status != "ok" || res.session == "" || res.popup != "1" || res.redirect != "/docs/x" {
			t.Fatalf("result = %+v", res)
		}
		me := g.me(t, res.session)
		if me.Username != "jane.doe" || me.DisplayName != "Jane Doe" || me.Email != "jane.doe@gmail.com" || !me.EmailVerified || me.HasPassword || me.IsAdmin {
			t.Errorf("new user = %+v", me)
		}
		if id := g.userIDByIdentity(t, "g-1"); id != me.ID {
			t.Errorf("identity user = %d, want %d", id, me.ID)
		}
		var method string
		if err := g.db.Reader().QueryRowContext(context.Background(), "SELECT method FROM sessions ORDER BY id DESC LIMIT 1").Scan(&method); err != nil || method != "google" {
			t.Errorf("session method = %q, %v", method, err)
		}
		// The same Google account signs in again, even after Google stops
		// calling the address verified.
		u.EmailVerified = false
		res = g.flow(t, "", u)
		if res.status != "ok" || g.me(t, res.session).ID != me.ID {
			t.Errorf("second sign-in = %+v", res)
		}
	})

	t.Run("links by verified email", func(t *testing.T) {
		g := newGoogleEnv(t, nil) // sign-up off
		res := g.flow(t, "", googleUser{Sub: "g-admin", Email: "Admin@Example.com", EmailVerified: true})
		if res.status != "ok" || g.me(t, res.session).Username != "admin" {
			t.Fatalf("result = %+v", res)
		}
		if g.userIDByIdentity(t, "g-admin") != g.me(t, res.session).ID {
			t.Error("identity not linked to admin")
		}
	})

	for _, tc := range []struct {
		name string
		edit func(*config.Config)
		user googleUser
		want string
	}{
		{"unverified google email", func(c *config.Config) { c.Auth.Signup = true }, googleUser{Sub: "g-u", Email: "x@gmail.com"}, ssoEmailUnverified},
		{"sign-up off", nil, googleUser{Sub: "g-n", Email: "nobody@gmail.com", EmailVerified: true}, ssoNoAccount},
		{"domain not allowed", func(c *config.Config) {
			c.Auth.AutoCreate = true
			c.Auth.AllowedDomains = []string{"example.org"}
		}, googleUser{Sub: "g-d", Email: "out@gmail.com", EmailVerified: true}, ssoDomainNotAllowed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newGoogleEnv(t, tc.edit)
			res := g.flow(t, "", tc.user)
			if res.status != "error" || res.err != tc.want || res.session != "" {
				t.Errorf("result = %+v, want error %s", res, tc.want)
			}
		})
	}

	t.Run("unverified account email blocks sign-up", func(t *testing.T) {
		g := newGoogleEnv(t, func(c *config.Config) { c.Auth.Signup = true })
		login := g.do(http.MethodPost, "/api/v1/auth/login", `{"username":"admin","password":"`+testPassword+`"}`)
		if rec := g.do(http.MethodPatch, "/api/v1/me", `{"email":"admin2@gmail.com"}`, withCookie(newSession(login))); rec.Code != http.StatusOK {
			t.Fatal(rec.Code)
		}
		res := g.flow(t, "", googleUser{Sub: "g-x", Email: "admin2@gmail.com", EmailVerified: true})
		if res.err != ssoNoAccount {
			t.Errorf("result = %+v", res)
		}
	})

	t.Run("disabled account", func(t *testing.T) {
		g := newGoogleEnv(t, nil)
		ctx := context.Background()
		u, err := g.us.Create(ctx, users.CreateInput{Username: "bob", Email: "bob@gmail.com", Password: "a-long-password-1"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := g.db.Writer().ExecContext(ctx, "UPDATE users SET disabled_at = 1 WHERE id = ?", u.ID); err != nil {
			t.Fatal(err)
		}
		if res := g.flow(t, "", googleUser{Sub: "g-b", Email: "bob@gmail.com", EmailVerified: true}); res.err != ssoAccountDisabled {
			t.Errorf("result = %+v", res)
		}
	})

	t.Run("state mismatch and unsafe redirect", func(t *testing.T) {
		g := newGoogleEnv(t, nil)
		rec := g.do(http.MethodGet, "/api/v1/auth/google/start?redirect=%2F%2Fevil.example%2F&popup=1", "")
		if rec.Code != http.StatusFound {
			t.Fatal(rec.Code)
		}
		cookie := rec.Result().Cookies()[0]
		_, code := g.op.issue(t, rec.Header().Get("Location"), googleUser{Sub: "g-s", Email: "admin@example.com", EmailVerified: true})
		res := doneResult(t, g.do(http.MethodGet, "/api/v1/auth/google/callback?state=forged&code="+code, "",
			func(r *http.Request) { r.AddCookie(&http.Cookie{Name: cookie.Name, Value: cookie.Value}) }))
		if res.err != ssoStateMismatch || res.redirect != "" || res.popup != "1" {
			t.Errorf("result = %+v", res)
		}
		// No cookie at all.
		if res := doneResult(t, g.do(http.MethodGet, "/api/v1/auth/google/callback?state=x&code=y", "")); res.err != ssoStateMismatch {
			t.Errorf("no cookie = %+v", res)
		}
	})

	t.Run("link mode", func(t *testing.T) {
		g := newGoogleEnv(t, nil)
		if _, err := g.us.Create(context.Background(), users.CreateInput{Username: "carol", Password: "a-long-password-1"}); err != nil {
			t.Fatal(err)
		}
		adminSess := newSession(g.do(http.MethodPost, "/api/v1/auth/login", `{"username":"admin","password":"`+testPassword+`"}`))
		admin := withCookie(adminSess)
		carol := withCookie(newSession(g.do(http.MethodPost, "/api/v1/auth/login", `{"username":"carol","password":"a-long-password-1"}`)))
		// Link needs a session.
		if res := g.flow(t, "link=1", googleUser{Sub: "g-l"}); res.err != ssoNotSignedIn {
			t.Errorf("link without session = %+v", res)
		}
		// Any Google account links (its email need not match or be verified).
		gu := googleUser{Sub: "g-l", Email: "someone.else@gmail.com"}
		if res := g.flow(t, "link=1", gu, admin); res.status != "ok" {
			t.Fatalf("link = %+v", res)
		}
		adminID := g.me(t, adminSess).ID
		if g.userIDByIdentity(t, "g-l") != adminID {
			t.Error("not linked to admin")
		}
		if res := g.flow(t, "link=1", gu, admin); res.status != "ok" {
			t.Errorf("relink by the owner = %+v", res)
		}
		if res := g.flow(t, "link=1", gu, carol); res.err != ssoIdentityTaken {
			t.Errorf("link to another user = %+v", res)
		}
		rec := g.do(http.MethodGet, "/api/v1/me/identities", "", admin)
		var ids IdentitiesResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &ids); err != nil || len(ids.Items) != 1 || ids.Items[0].Provider != "google" || ids.Items[0].Email != gu.Email {
			t.Errorf("identities = %d %s", rec.Code, rec.Body)
		}
	})
}

func TestUnlinkIdentity(t *testing.T) {
	g := newGoogleEnv(t, func(c *config.Config) { c.Auth.Signup = true })
	res := g.flow(t, "", googleUser{Sub: "g-1", Email: "solo@gmail.com", EmailVerified: true})
	if res.status != "ok" {
		t.Fatalf("sign-up = %+v", res)
	}
	s := withCookie(res.session)
	var ids IdentitiesResponse
	if err := json.Unmarshal(g.do(http.MethodGet, "/api/v1/me/identities", "", s).Body.Bytes(), &ids); err != nil || len(ids.Items) != 1 {
		t.Fatalf("identities = %+v %v", ids, err)
	}
	del := fmt.Sprintf("/api/v1/me/identities/%d", ids.Items[0].ID)
	// No password, no email method: Google is the only way in.
	if rec := g.do(http.MethodDelete, del, "", s); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), CodeLastSignInMethod) {
		t.Fatalf("unlink only method = %d %s", rec.Code, rec.Body)
	}
	if rec := g.do(http.MethodPut, "/api/v1/me/password", `{"new_password":"a-long-password-1"}`, s); rec.Code != http.StatusNoContent {
		t.Fatalf("set password = %d %s", rec.Code, rec.Body)
	}
	if rec := g.do(http.MethodDelete, del, "", s); rec.Code != http.StatusNoContent {
		t.Fatalf("unlink = %d %s", rec.Code, rec.Body)
	}
	if rec := g.do(http.MethodDelete, del, "", s); rec.Code != http.StatusNotFound {
		t.Errorf("unlink again = %d", rec.Code)
	}
	// Another user's identity is not found.
	other := g.flow(t, "", googleUser{Sub: "g-2", Email: "other@gmail.com", EmailVerified: true})
	var oids IdentitiesResponse
	_ = json.Unmarshal(g.do(http.MethodGet, "/api/v1/me/identities", "", withCookie(other.session)).Body.Bytes(), &oids)
	if rec := g.do(http.MethodDelete, fmt.Sprintf("/api/v1/me/identities/%d", oids.Items[0].ID), "", s); rec.Code != http.StatusNotFound {
		t.Errorf("unlink another user's = %d", rec.Code)
	}
}

func TestGoogleUnavailable(t *testing.T) {
	g := newGoogleEnv(t, nil)
	g.op.srv.Close() // discovery fails
	res := doneResult(t, g.do(http.MethodGet, "/api/v1/auth/google/start?popup=1", ""))
	if res.err != ssoGoogleUnavailable || res.popup != "1" {
		t.Errorf("start = %+v", res)
	}
	rec := g.do(http.MethodGet, "/api/v1/auth/methods", "")
	if strings.Contains(rec.Body.String(), `"google"`) {
		t.Errorf("google offered after a failed discovery: %s", rec.Body)
	}
	login := g.do(http.MethodPost, "/api/v1/auth/login", `{"username":"admin","password":"`+testPassword+`"}`)
	rec = g.do(http.MethodGet, "/api/v1/admin/auth", "", withCookie(newSession(login)))
	var st AdminAuthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	for _, m := range st.Methods {
		if m.ID == "google" && (m.Status != "error" || !strings.Contains(m.Error, "discovery")) {
			t.Errorf("google status = %+v", m)
		}
	}
}

func TestAdminLockedOutGoogle(t *testing.T) {
	g := newGoogleEnv(t, func(c *config.Config) { c.Auth.Methods = []string{config.MethodGoogle} })
	locked := func() bool {
		var res AuthMethodsResponse
		_ = json.Unmarshal(g.do(http.MethodGet, "/api/v1/auth/methods", "").Body.Bytes(), &res)
		return res.AdminLockedOut
	}
	if !locked() {
		t.Error("no admin with a google identity, not reported locked out")
	}
	ctx := context.Background()
	admin, err := g.db.Read.GetUserByUsername(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if err := g.svc.LinkIdentity(ctx, admin.ID, "google", "g-admin", ""); err != nil {
		t.Fatal(err)
	}
	if locked() {
		t.Error("admin with a google identity reported locked out")
	}
}
