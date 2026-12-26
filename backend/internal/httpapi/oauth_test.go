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
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/oauthapps"
)

func (c *testClock) advance(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

func openOAuthApps(t *testing.T, d *db.DB, clock *testClock) *oauthapps.Service {
	t.Helper()
	s, err := oauthapps.Open(context.Background(), oauthapps.Config{
		DB: d, LogoDir: filepath.Join(t.TempDir(), "oauth-logos"), Logger: slog.New(slog.DiscardHandler), Now: clock.now,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

const (
	oauthCallback = "https://app.example.com/cb"
	oauthVerifier = "dBjftJeZ4CVP-mBnY1zRkP2oL9qXw3sT5uV7yA0bCdE"
)

// oauthEnv is the API key environment with one registered app.
type oauthEnv struct {
	*keyEnv
	app OAuthAppSecretResponse
}

func newOAuthEnv(t *testing.T) *oauthEnv {
	e := &oauthEnv{keyEnv: newKeyEnv(t)}
	e.app = e.register(t, "Notes app", oauthCallback, "http://localhost:3000/cb?x=1")
	return e
}

// as sends a request with user's session cookie.
func (e *oauthEnv) as(user, method, path, body string, opts ...reqOpt) *httptest.ResponseRecorder {
	return e.do(method, path, body, append([]reqOpt{withCookie(e.cookies[user])}, opts...)...)
}

func (e *oauthEnv) register(t *testing.T, name string, uris ...string) OAuthAppSecretResponse {
	t.Helper()
	body, _ := json.Marshal(CreateOAuthAppRequest{Name: name, RedirectURIs: uris})
	rec := e.as("admin", http.MethodPost, "/api/v1/admin/oauth-apps", string(body))
	wantStatus(t, rec, http.StatusCreated, "")
	return decodeBody[OAuthAppSecretResponse](t, rec)
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// query is a good authorization request; changes are "name=value" pairs
// ("name=" sets an empty value, "-name" drops the parameter).
func (e *oauthEnv) query(changes ...string) string {
	q := url.Values{
		"response_type": {"code"}, "client_id": {e.app.ClientID}, "redirect_uri": {oauthCallback},
		"scope": {"documents:read me:read"}, "state": {"s t&a=te"},
		"code_challenge": {pkceChallenge(oauthVerifier)}, "code_challenge_method": {"S256"},
	}
	for _, c := range changes {
		if name, ok := strings.CutPrefix(c, "-"); ok {
			q.Del(name)
			continue
		}
		name, value, _ := strings.Cut(c, "=")
		q.Set(name, value)
	}
	return q.Encode()
}

func (e *oauthEnv) ask(t *testing.T, user, query string) OAuthRequestResponse {
	t.Helper()
	rec := e.as(user, http.MethodGet, "/api/v1/oauth/authorize?"+query, "")
	wantStatus(t, rec, http.StatusOK, "")
	return decodeBody[OAuthRequestResponse](t, rec)
}

func (e *oauthEnv) decide(user, query, decision string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(OAuthDecisionRequest{Query: query, Decision: decision})
	return e.as(user, http.MethodPost, "/api/v1/oauth/authorize", string(body))
}

// allow approves the request and returns the parameters the app gets back.
func (e *oauthEnv) allow(t *testing.T, user, query string) url.Values {
	t.Helper()
	rec := e.decide(user, query, "allow")
	wantStatus(t, rec, http.StatusOK, "")
	return redirectParams(t, decodeBody[OAuthRedirectResponse](t, rec).RedirectTo)
}

func redirectParams(t *testing.T, location string) url.Values {
	t.Helper()
	u, err := url.Parse(location)
	if err != nil || !strings.HasPrefix(location, oauthCallback+"?") {
		t.Fatalf("redirect to %q, want %s", location, oauthCallback)
	}
	return u.Query()
}

// post sends a form like an app's server: no cookie, no CSRF header.
func (e *oauthEnv) post(path string, form url.Values, opts ...reqOpt) *httptest.ResponseRecorder {
	all := append([]reqOpt{noCSRFHeader(), func(r *http.Request) {
		r.Header.Del("Origin")
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}}, opts...)
	return e.do(http.MethodPost, path, form.Encode(), all...)
}

func (e *oauthEnv) token(form url.Values, opts ...reqOpt) *httptest.ResponseRecorder {
	form.Set("client_id", e.app.ClientID)
	form.Set("client_secret", e.app.ClientSecret)
	return e.post("/api/v1/oauth/token", form, opts...)
}

func (e *oauthEnv) exchange(code string) *httptest.ResponseRecorder {
	return e.token(codeForm(code))
}

func codeForm(code string) url.Values {
	return url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {oauthCallback}, "code_verifier": {oauthVerifier},
	}
}

func (e *oauthEnv) refresh(token string, scope ...string) *httptest.ResponseRecorder {
	return e.token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {token}, "scope": {strings.Join(scope, " ")}})
}

// connect runs the whole flow for user.
func (e *oauthEnv) connect(t *testing.T, user, query string) OAuthTokenResponse {
	t.Helper()
	return tokens(t, e.exchange(e.allow(t, user, query).Get("code")))
}

func tokens(t *testing.T, rec *httptest.ResponseRecorder) OAuthTokenResponse {
	t.Helper()
	wantStatus(t, rec, http.StatusOK, "")
	return decodeBody[OAuthTokenResponse](t, rec)
}

func wantOAuthError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	var body OAuthError
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != status || body.Error != code || body.Description == "" {
		t.Fatalf("got %d %s, want %d %s", rec.Code, rec.Body.String(), status, code)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control %q", cc)
	}
}

// entries returns the logged entries of an action, newest first.
func (e *oauthEnv) entries(t *testing.T, action string) []LogEntryResponse {
	t.Helper()
	if err := e.audit.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	rec := e.as("admin", http.MethodGet, "/api/v1/admin/logs?limit=100&action="+action, "")
	wantStatus(t, rec, http.StatusOK, "")
	return decodeBody[struct{ Items []LogEntryResponse }](t, rec).Items
}

func metaText(l LogEntryResponse) string {
	raw, _ := json.Marshal(l.Meta)
	return string(raw)
}

func TestOAuthFlow(t *testing.T) {
	e := newOAuthEnv(t)
	if !strings.HasPrefix(e.app.ClientID, "bdc_") || !strings.HasPrefix(e.app.ClientSecret, "bds_") {
		t.Fatalf("app %+v", e.app)
	}
	q := e.query()
	req := e.ask(t, "alice", q)
	if req.Consented || req.App.Name != "Notes app" || req.RedirectURI != oauthCallback || req.RedirectTo != "" ||
		!slices.Equal(req.Scopes, []string{"documents:read", "me:read"}) || len(req.Granted) != 0 {
		t.Fatalf("request %+v", req)
	}
	// Nothing is remembered yet, so the page may not go on by itself.
	wantStatus(t, e.decide("alice", q, "continue"), http.StatusConflict, CodeConsentRequired)

	back := e.allow(t, "alice", q)
	if back.Get("state") != "s t&a=te" || back.Get("iss") != testOrigin || back.Get("code") == "" {
		t.Fatalf("back %v", back)
	}
	rec := e.exchange(back.Get("code"))
	tok := tokens(t, rec)
	if !strings.HasPrefix(tok.AccessToken, "bdo_") || !strings.HasPrefix(tok.RefreshToken, "bdr_") || tok.TokenType != "Bearer" ||
		tok.ExpiresIn != 3600 || tok.Scope != "documents:read me:read" {
		t.Fatalf("tokens %+v", tok)
	}
	if h := rec.Header(); h.Get("Cache-Control") != "no-store" || h.Get("Pragma") != "no-cache" {
		t.Errorf("token answer headers %v", h)
	}

	// The token acts for alice within its scopes.
	rec = e.bearer(tok.AccessToken, http.MethodGet, "/api/v1/me", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"username":"alice"`) {
		t.Fatalf("me: %d %s", rec.Code, rec.Body.String())
	}
	wantStatus(t, e.bearer(tok.AccessToken, http.MethodGet, "/api/v1/projects", ""), http.StatusForbidden, CodeInsufficientScope)
	wantStatus(t, e.bearer(tok.AccessToken, http.MethodPost, "/api/v1/documents", `{}`), http.StatusForbidden, CodeInsufficientScope)

	// Only hashes are stored.
	for _, table := range []string{"oauth_apps", "oauth_grants", "oauth_codes", "oauth_tokens"} {
		dump := storedText(t, e.db, table)
		for _, secret := range []string{e.app.ClientSecret, back.Get("code"), tok.AccessToken, tok.RefreshToken} {
			if strings.Contains(dump, secret) || strings.Contains(dump, secret[4:]) {
				t.Errorf("%s holds a secret", table)
			}
		}
	}
	if logged := e.entries(t, "oauth_grant"); len(logged) != 1 || logged[0].User == nil || logged[0].User.Username != "alice" {
		t.Errorf("logged %+v", logged)
	}
}

// storedText renders every row of a table; bytes as text, so a stored
// secret would show.
func storedText(t *testing.T, d *db.DB, table string) string {
	t.Helper()
	rows, err := d.Reader().QueryContext(context.Background(), "SELECT * FROM "+table)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for rows.Next() {
		vals := make([]any, len(cols))
		for i := range vals {
			vals[i] = new(any)
		}
		if err := rows.Scan(vals...); err != nil {
			t.Fatal(err)
		}
		for _, v := range vals {
			if raw, ok := (*v.(*any)).([]byte); ok {
				b.Write(raw)
			} else {
				fmt.Fprint(&b, *v.(*any))
			}
			b.WriteByte('\n')
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if b.Len() == 0 {
		t.Errorf("%s is empty", table)
	}
	return b.String()
}

// TestOAuthUntrustedRequest: with a bad client or redirect URI the answer
// never names a place to go.
func TestOAuthUntrustedRequest(t *testing.T) {
	e := newOAuthEnv(t)
	good := e.query()
	tests := map[string]string{
		"no client":            e.query("-client_id"),
		"unknown client":       e.query("client_id=bdc_nope"),
		"empty client":         e.query("client_id="),
		"two clients":          good + "&client_id=bdc_other",
		"no redirect":          e.query("-redirect_uri"),
		"other site":           e.query("redirect_uri=https://evil.example.com/cb"),
		"trailing slash":       e.query("redirect_uri=" + oauthCallback + "/"),
		"longer path":          e.query("redirect_uri=" + oauthCallback + "2"),
		"extra query":          e.query("redirect_uri=" + oauthCallback + "?next=https://evil.example.com"),
		"other case":           e.query("redirect_uri=https://APP.example.com/cb"),
		"other scheme":         e.query("redirect_uri=http://app.example.com/cb"),
		"user info":            e.query("redirect_uri=https://app.example.com@evil.example.com/cb"),
		"dot segments":         e.query("redirect_uri=https://app.example.com/x/../cb"),
		"other loopback port":  e.query("redirect_uri=http://localhost:3001/cb?x=1"),
		"two redirects":        good + "&redirect_uri=" + url.QueryEscape("https://evil.example.com/cb"),
		"javascript":           e.query("redirect_uri=javascript:alert(1)"),
		"both URIs in one":     e.query("redirect_uri=" + oauthCallback + "\nhttp://localhost:3000/cb?x=1"),
		"malformed":            "client_id=%zz",
		"bad redirect and all": "client_id=" + e.app.ClientID + "&redirect_uri=https://evil.example.com&response_type=token",
	}
	for name, q := range tests {
		t.Run(name, func(t *testing.T) {
			rec := e.as("alice", http.MethodGet, "/api/v1/oauth/authorize?"+q, "")
			wantStatus(t, rec, http.StatusBadRequest, CodeInvalidOAuthRequest)
			if strings.Contains(rec.Body.String(), "redirect_to") || strings.Contains(rec.Body.String(), "evil") {
				t.Errorf("answer %s", rec.Body.String())
			}
			for _, decision := range []string{"allow", "deny", "continue"} {
				wantStatus(t, e.decide("alice", q, decision), http.StatusBadRequest, CodeInvalidOAuthRequest)
			}
		})
	}
	// A disabled app is refused on the page too.
	e.patchApp(t, `{"enabled":false}`)
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/oauth/authorize?"+good, ""), http.StatusBadRequest, CodeInvalidOAuthRequest)
	if n := countRows(t, e.db, "oauth_grants"); n != 0 {
		t.Errorf("%d grants", n)
	}
}

func countRows(t *testing.T, d *db.DB, table string) int {
	t.Helper()
	var n int
	if err := d.Reader().QueryRowContext(context.Background(), "SELECT COUNT(*) FROM "+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (e *oauthEnv) patchApp(t *testing.T, body string) OAuthAppResponse {
	t.Helper()
	rec := e.as("admin", http.MethodPatch, fmt.Sprintf("/api/v1/admin/oauth-apps/%d", e.app.ID), body)
	wantStatus(t, rec, http.StatusOK, "")
	return decodeBody[OAuthAppResponse](t, rec)
}

// TestOAuthRequestErrors: other mistakes go back to the app (RFC 6749,
// section 4.1.2.1) with its state and the issuer.
func TestOAuthRequestErrors(t *testing.T) {
	e := newOAuthEnv(t)
	tests := []struct {
		name, query, code string
	}{
		{"no response type", e.query("-response_type"), "invalid_request"},
		{"implicit flow", e.query("response_type=token"), "unsupported_response_type"},
		{"hybrid flow", e.query("response_type=code token"), "unsupported_response_type"},
		{"no PKCE", e.query("-code_challenge", "-code_challenge_method"), "invalid_request"},
		{"plain PKCE", e.query("code_challenge_method=plain"), "invalid_request"},
		{"no PKCE method", e.query("-code_challenge_method"), "invalid_request"},
		{"short challenge", e.query("code_challenge=abc"), "invalid_request"},
		{"padded challenge", e.query("code_challenge=" + pkceChallenge(oauthVerifier) + "="), "invalid_request"},
		{"no scope", e.query("-scope"), "invalid_scope"},
		{"unknown scope", e.query("scope=documents:read nope:read"), "invalid_scope"},
		{"admin scope", e.query("scope=admin:read"), "invalid_scope"},
		{"auth scope", e.query("scope=auth:write"), "invalid_scope"},
		{"two scopes", e.query() + "&scope=me:write", "invalid_request"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := e.ask(t, "alice", tt.query)
			back := redirectParams(t, res.RedirectTo)
			if back.Get("error") != tt.code || back.Get("error_description") == "" || back.Get("state") != "s t&a=te" ||
				back.Get("iss") != testOrigin || back.Has("code") {
				t.Fatalf("back %v", back)
			}
			// Allowing it anyway gives no code either.
			if back := e.allow(t, "alice", tt.query); back.Has("code") || back.Get("error") != tt.code {
				t.Fatalf("allowed: %v", back)
			}
		})
	}
	// Without a state there is none in the answer.
	if back := redirectParams(t, e.ask(t, "alice", e.query("-state", "-scope")).RedirectTo); back.Has("state") {
		t.Errorf("back %v", back)
	}
	// The registered URI keeps its own query.
	res := e.ask(t, "alice", e.query("redirect_uri=http://localhost:3000/cb?x=1", "scope=nope"))
	if !strings.HasPrefix(res.RedirectTo, "http://localhost:3000/cb?x=1&") {
		t.Errorf("redirect to %s", res.RedirectTo)
	}
}

func TestOAuthDeny(t *testing.T) {
	e := newOAuthEnv(t)
	rec := e.decide("alice", e.query(), "deny")
	wantStatus(t, rec, http.StatusOK, "")
	back := redirectParams(t, decodeBody[OAuthRedirectResponse](t, rec).RedirectTo)
	if back.Get("error") != "access_denied" || back.Get("state") != "s t&a=te" || back.Get("iss") != testOrigin || back.Has("code") {
		t.Fatalf("back %v", back)
	}
	if n := countRows(t, e.db, "oauth_grants"); n != 0 {
		t.Errorf("%d grants after a refusal", n)
	}
	wantStatus(t, e.decide("alice", e.query(), "yes"), http.StatusBadRequest, CodeBadRequest)
	if len(e.entries(t, "oauth_deny")) != 1 {
		t.Error("the refusal is not logged")
	}
}

// TestOAuthAuthorizeNeedsSession: the consent endpoints are for a signed-in
// browser only, with the CSRF header.
func TestOAuthAuthorizeNeedsSession(t *testing.T) {
	e := newOAuthEnv(t)
	path := "/api/v1/oauth/authorize"
	wantStatus(t, e.do(http.MethodGet, path+"?"+e.query(), ""), http.StatusUnauthorized, CodeUnauthorized)
	body, _ := json.Marshal(OAuthDecisionRequest{Query: e.query(), Decision: "allow"})
	wantStatus(t, e.do(http.MethodPost, path, string(body)), http.StatusUnauthorized, CodeUnauthorized)
	if rec := e.as("alice", http.MethodPost, path, string(body), noCSRFHeader()); rec.Code != http.StatusForbidden {
		t.Errorf("without the CSRF header: %d", rec.Code)
	}
	// Neither an API key nor an access token can allow an app.
	key := e.create(t, "alice", `{"name":"CI","scopes":["me:write","documents:write"]}`).Key
	access := e.connect(t, "alice", e.query("scope=me:write documents:write")).AccessToken
	for _, token := range []string{key, access} {
		wantStatus(t, e.bearer(token, http.MethodGet, path+"?"+e.query(), ""), http.StatusForbidden, CodeSessionRequired)
		wantStatus(t, e.bearer(token, http.MethodPost, path, string(body)), http.StatusForbidden, CodeSessionRequired)
	}
	// Someone who has to set a new password does that first.
	wantStatus(t, e.as("admin", http.MethodPatch, fmt.Sprintf("/api/v1/admin/users/%d", e.userID(t, "bob")), `{"must_change_password":true}`), http.StatusOK, "")
	wantStatus(t, e.decide("bob", e.query(), "allow"), http.StatusForbidden, CodePasswordChangeRequired)
}

func TestOAuthTokenRefusals(t *testing.T) {
	e := newOAuthEnv(t)
	other := e.register(t, "Other app", oauthCallback)
	set := func(form url.Values, name, value string) url.Values { form.Set(name, value); return form }
	tests := []struct {
		name   string
		send   func(code string) *httptest.ResponseRecorder
		status int
		code   string
	}{
		{"wrong verifier", func(c string) *httptest.ResponseRecorder {
			return e.token(set(codeForm(c), "code_verifier", strings.Repeat("a", 43)))
		}, 400, "invalid_grant"},
		{"no verifier", func(c string) *httptest.ResponseRecorder {
			return e.token(set(codeForm(c), "code_verifier", ""))
		}, 400, "invalid_request"},
		{"the challenge as verifier", func(c string) *httptest.ResponseRecorder {
			return e.token(set(codeForm(c), "code_verifier", pkceChallenge(oauthVerifier)))
		}, 400, "invalid_grant"},
		{"short verifier", func(c string) *httptest.ResponseRecorder {
			return e.token(set(codeForm(c), "code_verifier", "abc"))
		}, 400, "invalid_request"},
		{"another registered redirect URI", func(c string) *httptest.ResponseRecorder {
			return e.token(set(codeForm(c), "redirect_uri", "http://localhost:3000/cb?x=1"))
		}, 400, "invalid_grant"},
		{"no redirect URI", func(c string) *httptest.ResponseRecorder {
			return e.token(set(codeForm(c), "redirect_uri", ""))
		}, 400, "invalid_request"},
		{"unknown code", func(string) *httptest.ResponseRecorder { return e.exchange("nope") }, 400, "invalid_grant"},
		{"another app's code", func(c string) *httptest.ResponseRecorder {
			form := codeForm(c)
			form.Set("client_id", other.ClientID)
			form.Set("client_secret", other.ClientSecret)
			return e.post("/api/v1/oauth/token", form)
		}, 400, "invalid_grant"},
		{"wrong secret", func(c string) *httptest.ResponseRecorder {
			form := codeForm(c)
			form.Set("client_id", e.app.ClientID)
			form.Set("client_secret", other.ClientSecret)
			return e.post("/api/v1/oauth/token", form)
		}, 401, "invalid_client"},
		{"no secret", func(c string) *httptest.ResponseRecorder {
			return e.post("/api/v1/oauth/token", set(codeForm(c), "client_id", e.app.ClientID))
		}, 401, "invalid_client"},
		{"unknown client", func(c string) *httptest.ResponseRecorder {
			return e.post("/api/v1/oauth/token", set(set(codeForm(c), "client_id", "bdc_nope"), "client_secret", e.app.ClientSecret))
		}, 401, "invalid_client"},
		{"password grant", func(string) *httptest.ResponseRecorder {
			return e.token(url.Values{"grant_type": {"password"}, "username": {"alice"}, "password": {testPassword}})
		}, 400, "unsupported_grant_type"},
		{"client credentials grant", func(string) *httptest.ResponseRecorder {
			return e.token(url.Values{"grant_type": {"client_credentials"}})
		}, 400, "unsupported_grant_type"},
		{"no grant type", func(c string) *httptest.ResponseRecorder {
			return e.token(set(codeForm(c), "grant_type", ""))
		}, 400, "invalid_request"},
		{"parameter twice", func(c string) *httptest.ResponseRecorder {
			form := codeForm(c)
			form.Add("code", "other")
			return e.token(form)
		}, 400, "invalid_request"},
		{"JSON", func(c string) *httptest.ResponseRecorder {
			return e.token(codeForm(c), withHeader("Content-Type", "application/json"))
		}, 400, "invalid_request"},
		{"secret twice", func(c string) *httptest.ResponseRecorder {
			return e.token(codeForm(c), func(r *http.Request) { r.SetBasicAuth(e.app.ClientID, e.app.ClientSecret) })
		}, 400, "invalid_request"},
		{"Basic for another client", func(c string) *httptest.ResponseRecorder {
			return e.post("/api/v1/oauth/token", set(codeForm(c), "client_id", other.ClientID),
				func(r *http.Request) { r.SetBasicAuth(e.app.ClientID, e.app.ClientSecret) })
		}, 400, "invalid_request"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code := e.allow(t, "alice", e.query()).Get("code")
			rec := tt.send(code)
			wantOAuthError(t, rec, tt.status, tt.code)
			for _, secret := range []string{code, e.app.ClientSecret, other.ClientSecret} {
				if strings.Contains(rec.Body.String(), secret) {
					t.Error("the answer repeats a secret")
				}
			}
			// The refused attempt didn't use up the code.
			tokens(t, e.exchange(code))
		})
	}

	// Parameters in the URL are not read (they would end up in logs).
	form := codeForm(e.allow(t, "alice", e.query()).Get("code"))
	form.Set("client_id", e.app.ClientID)
	form.Set("client_secret", e.app.ClientSecret)
	wantOAuthError(t, e.post("/api/v1/oauth/token?"+form.Encode(), url.Values{}), http.StatusUnauthorized, "invalid_client")
}

func TestOAuthBasicAuth(t *testing.T) {
	e := newOAuthEnv(t)
	basic := func(id, secret string) func(*http.Request) {
		return func(r *http.Request) { r.SetBasicAuth(url.QueryEscape(id), url.QueryEscape(secret)) }
	}
	code := e.allow(t, "alice", e.query()).Get("code")
	rec := e.post("/api/v1/oauth/token", codeForm(code), basic(e.app.ClientID, "wrong"))
	wantOAuthError(t, rec, http.StatusUnauthorized, "invalid_client")
	if !strings.HasPrefix(rec.Header().Get("WWW-Authenticate"), "Basic") {
		t.Errorf("WWW-Authenticate %q", rec.Header().Get("WWW-Authenticate"))
	}
	tokens(t, e.post("/api/v1/oauth/token", codeForm(code), basic(e.app.ClientID, e.app.ClientSecret)))
}

func TestOAuthCodeExpiry(t *testing.T) {
	e := newOAuthEnv(t)
	code := e.allow(t, "alice", e.query()).Get("code")
	e.clock.advance(oauthapps.CodeTTL - time.Second)
	tokens(t, e.exchange(code))
	code = e.allow(t, "alice", e.query()).Get("code")
	e.clock.advance(oauthapps.CodeTTL)
	wantOAuthError(t, e.exchange(code), http.StatusBadRequest, "invalid_grant")
}

// TestOAuthCodeReuse: a code works once; a second use takes back what the
// first one gave, and only that.
func TestOAuthCodeReuse(t *testing.T) {
	e := newOAuthEnv(t)
	keep := e.connect(t, "alice", e.query())
	code := e.allow(t, "alice", e.query()).Get("code")
	tok := tokens(t, e.exchange(code))
	wantStatus(t, e.bearer(tok.AccessToken, http.MethodGet, "/api/v1/me", ""), http.StatusOK, "")

	wantOAuthError(t, e.exchange(code), http.StatusBadRequest, "invalid_grant")
	wantStatus(t, e.bearer(tok.AccessToken, http.MethodGet, "/api/v1/me", ""), http.StatusUnauthorized, CodeInvalidToken)
	wantOAuthError(t, e.refresh(tok.RefreshToken), http.StatusBadRequest, "invalid_grant")
	wantStatus(t, e.bearer(keep.AccessToken, http.MethodGet, "/api/v1/me", ""), http.StatusOK, "")

	logged := e.entries(t, "oauth_failed")
	if !slices.ContainsFunc(logged, func(l LogEntryResponse) bool {
		return l.User != nil && l.User.Username == "alice" && strings.Contains(metaText(l), "code_reused")
	}) {
		t.Errorf("logged %+v", logged)
	}
}

func TestOAuthRefresh(t *testing.T) {
	e := newOAuthEnv(t)
	first := e.connect(t, "alice", e.query("scope=documents:write me:read"))

	// The access token lives an hour, the refresh token gets a new pair.
	e.clock.advance(oauthapps.AccessTokenTTL)
	wantStatus(t, e.bearer(first.AccessToken, http.MethodGet, "/api/v1/me", ""), http.StatusUnauthorized, CodeInvalidToken)
	second := tokens(t, e.refresh(first.RefreshToken))
	if second.RefreshToken == first.RefreshToken || second.Scope != "documents:write me:read" {
		t.Fatalf("second %+v", second)
	}
	wantStatus(t, e.bearer(second.AccessToken, http.MethodGet, "/api/v1/me", ""), http.StatusOK, "")

	// Narrower for one access token (write covers read); the refresh token
	// keeps everything.
	narrow := tokens(t, e.refresh(second.RefreshToken, "documents:read"))
	if narrow.Scope != "documents:read" {
		t.Fatalf("scope %q", narrow.Scope)
	}
	wantStatus(t, e.bearer(narrow.AccessToken, http.MethodGet, "/api/v1/me", ""), http.StatusForbidden, CodeInsufficientScope)
	for _, scope := range []string{"projects:read", "me:write", "documents:read projects:read", "nope"} {
		wantOAuthError(t, e.refresh(narrow.RefreshToken, scope), http.StatusBadRequest, "invalid_scope")
	}
	if all := tokens(t, e.refresh(narrow.RefreshToken)); all.Scope != "documents:write me:read" {
		t.Fatalf("scope %q", all.Scope)
	}

	// Neither token stands in for the other one, nor for another app's.
	wantOAuthError(t, e.refresh(second.AccessToken), http.StatusBadRequest, "invalid_grant")
	last := e.connect(t, "alice", e.query())
	other := e.register(t, "Other app", oauthCallback)
	wantOAuthError(t, e.post("/api/v1/oauth/token", url.Values{
		"grant_type": {"refresh_token"}, "refresh_token": {last.RefreshToken}, "client_id": {other.ClientID}, "client_secret": {other.ClientSecret},
	}), http.StatusBadRequest, "invalid_grant")

	e.clock.advance(oauthapps.RefreshTokenTTL)
	wantOAuthError(t, e.refresh(last.RefreshToken), http.StatusBadRequest, "invalid_grant")
}

// TestOAuthRefreshReuse: a retry right after the first use works, a later
// one ends the whole authorization.
func TestOAuthRefreshReuse(t *testing.T) {
	e := newOAuthEnv(t)
	old := e.connect(t, "alice", e.query())
	bystander := e.connect(t, "bob", e.query())
	next := tokens(t, e.refresh(old.RefreshToken))
	e.clock.advance(oauthapps.RefreshReuseWindow)
	retry := tokens(t, e.refresh(old.RefreshToken))
	for _, tok := range []OAuthTokenResponse{next, retry} {
		wantStatus(t, e.bearer(tok.AccessToken, http.MethodGet, "/api/v1/me", ""), http.StatusOK, "")
	}

	e.clock.advance(time.Second)
	wantOAuthError(t, e.refresh(old.RefreshToken), http.StatusBadRequest, "invalid_grant")
	for _, tok := range []OAuthTokenResponse{old, next, retry} {
		wantStatus(t, e.bearer(tok.AccessToken, http.MethodGet, "/api/v1/me", ""), http.StatusUnauthorized, CodeInvalidToken)
		wantOAuthError(t, e.refresh(tok.RefreshToken), http.StatusBadRequest, "invalid_grant")
	}
	// The consent is gone with it; bob's is not.
	if e.ask(t, "alice", e.query()).Consented {
		t.Error("consent still remembered")
	}
	wantStatus(t, e.bearer(bystander.AccessToken, http.MethodGet, "/api/v1/me", ""), http.StatusOK, "")
}

// TestOAuthTokenLimits: what an access token can't be used for.
func TestOAuthTokenLimits(t *testing.T) {
	e := newOAuthEnv(t)
	tok := e.connect(t, "admin", e.query("scope=me:write documents:write users:read"))
	for path, method := range map[string]string{
		"/api/v1/admin/users": http.MethodGet, "/api/v1/admin/oauth-apps": http.MethodGet, "/api/v1/me/sessions": http.MethodGet,
		"/api/v1/me/api-keys": http.MethodGet, "/api/v1/me/oauth-grants": http.MethodGet, "/api/v1/me/password": http.MethodPut,
	} {
		wantStatus(t, e.bearer(tok.AccessToken, method, path, "{}"), http.StatusForbidden, CodeSessionRequired)
	}
	// A refresh token is no access token, whatever its first letters say.
	wantStatus(t, e.bearer(tok.RefreshToken, http.MethodGet, "/api/v1/me", ""), http.StatusUnauthorized, CodeInvalidToken)
	disguised := oauthapps.AccessTokenPrefix + strings.TrimPrefix(tok.RefreshToken, oauthapps.RefreshTokenPrefix)
	wantStatus(t, e.bearer(disguised, http.MethodGet, "/api/v1/me", ""), http.StatusUnauthorized, CodeInvalidToken)
	wantStatus(t, e.bearer("bdo_nope", http.MethodGet, "/api/v1/me", ""), http.StatusUnauthorized, CodeInvalidToken)
	// Client credentials don't open the API.
	rec := e.do(http.MethodGet, "/api/v1/me", "", func(r *http.Request) { r.SetBasicAuth(e.app.ClientID, e.app.ClientSecret) })
	wantStatus(t, rec, http.StatusUnauthorized, CodeUnauthorized)

	// A foreign header next to the cookie leaves the session alone; an API
	// key still works next to OAuth.
	rec = e.as("alice", http.MethodGet, "/api/v1/me", "", func(r *http.Request) { r.Header.Set("Authorization", "Bearer eyJhbGciOi.x.y") })
	wantStatus(t, rec, http.StatusOK, "")
	key := e.create(t, "alice", `{"name":"CI","scopes":["me:read"]}`).Key
	wantStatus(t, e.bearer(key, http.MethodGet, "/api/v1/me", ""), http.StatusOK, "")
}

func TestOAuthRevocation(t *testing.T) {
	e := newOAuthEnv(t)
	me := func(tok OAuthTokenResponse) int {
		return e.bearer(tok.AccessToken, http.MethodGet, "/api/v1/me", "").Code
	}

	t.Run("by the app", func(t *testing.T) {
		tok, other := e.connect(t, "alice", e.query()), e.connect(t, "alice", e.query())
		revoke := func(token string) {
			t.Helper()
			rec := e.post("/api/v1/oauth/revoke", url.Values{
				"token": {token}, "token_type_hint": {"whatever"}, "client_id": {e.app.ClientID}, "client_secret": {e.app.ClientSecret},
			})
			if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
				t.Fatalf("revoke: %d %s", rec.Code, rec.Body.String())
			}
		}
		revoke("bdo_unknown")
		revoke(tok.AccessToken)
		if me(tok) != http.StatusUnauthorized || me(other) != http.StatusOK {
			t.Error("revoking an access token")
		}
		tok = tokens(t, e.refresh(tok.RefreshToken))
		revoke(tok.RefreshToken)
		if me(tok) != http.StatusUnauthorized || me(other) != http.StatusOK {
			t.Error("revoking a refresh token")
		}
		wantOAuthError(t, e.refresh(tok.RefreshToken), http.StatusBadRequest, "invalid_grant")

		// Another app can't end it, and says so to nobody.
		app := e.register(t, "Other app", oauthCallback)
		rec := e.post("/api/v1/oauth/revoke", url.Values{"token": {other.AccessToken}, "client_id": {app.ClientID}, "client_secret": {app.ClientSecret}})
		if rec.Code != http.StatusOK || me(other) != http.StatusOK {
			t.Errorf("foreign revoke: %d, token %d", rec.Code, me(other))
		}
		wantOAuthError(t, e.post("/api/v1/oauth/revoke", url.Values{"token": {other.AccessToken}}), http.StatusUnauthorized, "invalid_client")
		wantOAuthError(t, e.post("/api/v1/oauth/revoke", url.Values{"client_id": {app.ClientID}, "client_secret": {app.ClientSecret}}), http.StatusBadRequest, "invalid_request")
	})

	t.Run("by the user", func(t *testing.T) {
		tok := e.connect(t, "alice", e.query())
		code := e.allow(t, "alice", e.query()).Get("code")
		list := decodeBody[struct{ Items []OAuthGrantResponse }](t, e.as("alice", http.MethodGet, "/api/v1/me/oauth-grants", "")).Items
		if len(list) != 1 || list[0].App.Name != "Notes app" || !slices.Equal(list[0].Scopes, []string{"documents:read", "me:read"}) || list[0].LastUsedAt == nil {
			t.Fatalf("grants %+v", list)
		}
		path := fmt.Sprintf("/api/v1/me/oauth-grants/%d", list[0].ID)
		wantStatus(t, e.as("bob", http.MethodDelete, path, ""), http.StatusNotFound, CodeNotFound)
		if me(tok) != http.StatusOK {
			t.Fatal("bob revoked alice's app")
		}
		wantStatus(t, e.as("alice", http.MethodDelete, path, ""), http.StatusNoContent, "")
		if me(tok) != http.StatusUnauthorized {
			t.Error("still works")
		}
		wantOAuthError(t, e.refresh(tok.RefreshToken), http.StatusBadRequest, "invalid_grant")
		wantOAuthError(t, e.exchange(code), http.StatusBadRequest, "invalid_grant")
		if e.ask(t, "alice", e.query()).Consented {
			t.Error("consent still remembered")
		}
		if got := e.entries(t, "oauth_grant_revoke"); len(got) != 1 || got[0].Category != "settings" ||
			!strings.Contains(metaText(got[0]), `"app":"Notes app"`) {
			t.Errorf("log %+v", got)
		}
	})

	t.Run("by an admin", func(t *testing.T) {
		tok := e.connect(t, "alice", e.query())
		path := fmt.Sprintf("/api/v1/admin/oauth-apps/%d/grants", e.app.ID)
		wantStatus(t, e.as("alice", http.MethodGet, path, ""), http.StatusForbidden, CodeForbidden)
		list := decodeBody[struct{ Items []OAuthAppUserResponse }](t, e.as("admin", http.MethodGet, path, "")).Items
		if len(list) != 1 || list[0].User.Username != "alice" {
			t.Fatalf("users %+v", list)
		}
		byUser := e.as("admin", http.MethodGet, fmt.Sprintf("/api/v1/admin/users/%d/oauth-grants", e.userID(t, "alice")), "")
		if got := decodeBody[struct{ Items []OAuthGrantResponse }](t, byUser).Items; len(got) != 1 || got[0].ID != list[0].ID {
			t.Fatalf("user's grants %+v", got)
		}
		wantStatus(t, e.as("admin", http.MethodDelete, fmt.Sprintf("%s/%d", path, list[0].ID), ""), http.StatusNoContent, "")
		if me(tok) != http.StatusUnauthorized {
			t.Error("still works")
		}
		if got := e.entries(t, "oauth_grant_revoke"); len(got) != 2 || got[0].Category != "admin" ||
			!strings.Contains(metaText(got[0]), `"app":"Notes app"`) || !strings.Contains(metaText(got[0]), `"username":"alice"`) {
			t.Errorf("log %+v", got)
		}
	})

	t.Run("app off and on", func(t *testing.T) {
		tok := e.connect(t, "alice", e.query())
		code := e.allow(t, "alice", e.query()).Get("code")
		e.patchApp(t, `{"enabled":false}`)
		if me(tok) != http.StatusUnauthorized {
			t.Error("works with the app off")
		}
		wantOAuthError(t, e.refresh(tok.RefreshToken), http.StatusUnauthorized, "invalid_client")
		wantOAuthError(t, e.exchange(code), http.StatusUnauthorized, "invalid_client")
		e.patchApp(t, `{"enabled":true}`)
		if me(tok) != http.StatusOK {
			t.Error("doesn't work with the app on again")
		}
	})

	t.Run("user disabled", func(t *testing.T) {
		tok := e.connect(t, "bob", e.query())
		code := e.allow(t, "bob", e.query()).Get("code")
		path := fmt.Sprintf("/api/v1/admin/users/%d/", e.userID(t, "bob"))
		wantStatus(t, e.as("admin", http.MethodPost, path+"disable", ""), http.StatusOK, "")
		if me(tok) != http.StatusUnauthorized {
			t.Error("works for a disabled user")
		}
		wantOAuthError(t, e.refresh(tok.RefreshToken), http.StatusBadRequest, "invalid_grant")
		wantOAuthError(t, e.exchange(code), http.StatusBadRequest, "invalid_grant")
		// Enabling the account doesn't bring it back.
		wantStatus(t, e.as("admin", http.MethodPost, path+"enable", ""), http.StatusOK, "")
		if me(tok) != http.StatusUnauthorized {
			t.Error("back after enabling")
		}
	})

	t.Run("password change required", func(t *testing.T) {
		tok := e.connect(t, "alice", e.query())
		path := fmt.Sprintf("/api/v1/admin/users/%d", e.userID(t, "alice"))
		wantStatus(t, e.as("admin", http.MethodPatch, path, `{"must_change_password":true}`), http.StatusOK, "")
		wantStatus(t, e.bearer(tok.AccessToken, http.MethodGet, "/api/v1/me", ""), http.StatusForbidden, CodePasswordChangeRequired)
		wantStatus(t, e.as("admin", http.MethodPatch, path, `{"must_change_password":false}`), http.StatusOK, "")
	})

	t.Run("app deleted", func(t *testing.T) {
		tok := e.connect(t, "alice", e.query())
		wantStatus(t, e.as("admin", http.MethodDelete, fmt.Sprintf("/api/v1/admin/oauth-apps/%d", e.app.ID), ""), http.StatusNoContent, "")
		if me(tok) != http.StatusUnauthorized {
			t.Error("still works")
		}
		wantOAuthError(t, e.refresh(tok.RefreshToken), http.StatusUnauthorized, "invalid_client")
		if n := countRows(t, e.db, "oauth_tokens") + countRows(t, e.db, "oauth_codes"); n != 0 {
			t.Errorf("%d codes and tokens left", n)
		}
	})
}

// TestOAuthConsentMemory: the same or fewer scopes don't ask again, more do.
func TestOAuthConsentMemory(t *testing.T) {
	e := newOAuthEnv(t)
	e.connect(t, "alice", e.query("scope=documents:write me:read"))
	for scope, want := range map[string]bool{
		"documents:write me:read": true, "me:read": true, "documents:read": true,
		"me:write": false, "documents:read projects:read": false,
	} {
		q := e.query("scope=" + scope)
		if got := e.ask(t, "alice", q).Consented; got != want {
			t.Errorf("%s: consented %v", scope, got)
		}
		rec := e.decide("alice", q, "continue")
		if want {
			wantStatus(t, rec, http.StatusOK, "")
			tok := tokens(t, e.exchange(redirectParams(t, decodeBody[OAuthRedirectResponse](t, rec).RedirectTo).Get("code")))
			// The new tokens get what was asked for, not everything allowed.
			if tok.Scope != scope {
				t.Errorf("asked for %s, got %s", scope, tok.Scope)
			}
		} else {
			wantStatus(t, rec, http.StatusConflict, CodeConsentRequired)
		}
	}
	// prompt=consent asks although it is remembered.
	q := e.query("scope=me:read", "prompt=consent")
	if e.ask(t, "alice", q).Consented {
		t.Error("prompt=consent is ignored")
	}
	wantStatus(t, e.decide("alice", q, "continue"), http.StatusConflict, CodeConsentRequired)
	// Consent is per user and per app.
	if e.ask(t, "bob", e.query("scope=me:read")).Consented {
		t.Error("alice's consent counts for bob")
	}
	first := e.app
	e.app = e.register(t, "Notes app", oauthCallback)
	if e.ask(t, "alice", e.query("scope=me:read")).Consented {
		t.Error("consent counts for another app")
	}
	e.app = first
	// Allowing more adds to what was allowed before.
	e.connect(t, "alice", e.query("scope=projects:read"))
	if !e.ask(t, "alice", e.query("scope=projects:read documents:write me:read")).Consented {
		t.Error("the earlier scopes are forgotten")
	}
	// Remembered consent is not logged each time: two were clicked.
	if n := len(e.entries(t, "oauth_grant")); n != 2 {
		t.Errorf("%d grants logged", n)
	}
}

func TestOAuthLimits(t *testing.T) {
	e := newOAuthEnv(t)
	a, b := e.connect(t, "alice", e.query()), e.connect(t, "bob", e.query())
	for i := range bearerRate {
		if rec := e.bearer(a.AccessToken, http.MethodGet, "/api/v1/me", ""); rec.Code != http.StatusOK {
			t.Fatalf("request %d: %d", i, rec.Code)
		}
	}
	// Per grant: a fresh token doesn't help, another user is not affected.
	a = tokens(t, e.refresh(a.RefreshToken))
	wantStatus(t, e.bearer(a.AccessToken, http.MethodGet, "/api/v1/me", ""), http.StatusTooManyRequests, CodeTooManyRequests)
	wantStatus(t, e.bearer(b.AccessToken, http.MethodGet, "/api/v1/me", ""), http.StatusOK, "")

	// The token endpoint, per IP.
	bad := func(ip string) *httptest.ResponseRecorder {
		return e.post("/api/v1/oauth/token", url.Values{"grant_type": {"refresh_token"}, "client_id": {"bdc_x"}, "client_secret": {"x"}}, withRemote(ip+":999"))
	}
	for range oauthPerIP {
		wantOAuthError(t, bad("198.51.100.7"), http.StatusUnauthorized, "invalid_client")
	}
	rec := bad("198.51.100.7")
	wantOAuthError(t, rec, http.StatusTooManyRequests, "temporarily_unavailable")
	if rec.Header().Get("Retry-After") == "" {
		t.Error("no Retry-After")
	}
	wantOAuthError(t, bad("198.51.100.8"), http.StatusUnauthorized, "invalid_client")
	// The failures are logged, but not every one.
	if n := len(e.entries(t, "oauth_failed")); n != oauthFailLogs+1 {
		t.Errorf("%d failures logged", n)
	}
}

func TestOAuthMetadata(t *testing.T) {
	e := newOAuthEnv(t)
	rec := e.do(http.MethodGet, "/.well-known/oauth-authorization-server", "", noCSRFHeader())
	wantStatus(t, rec, http.StatusOK, "")
	m := decodeBody[OAuthMetadata](t, rec)
	if m.Issuer != testOrigin || m.AuthorizationEndpoint != testOrigin+"/oauth/authorize" || m.TokenEndpoint != testOrigin+"/api/v1/oauth/token" ||
		m.RevocationEndpoint != testOrigin+"/api/v1/oauth/revoke" || !slices.Equal(m.CodeChallengeMethods, []string{"S256"}) || !m.IssParameter ||
		!slices.Contains(m.ScopesSupported, "documents:write") || slices.Contains(m.ScopesSupported, "search:write") {
		t.Errorf("metadata %+v", m)
	}
	for _, s := range m.ScopesSupported {
		if !validScope(s) {
			t.Errorf("scope %s", s)
		}
	}
}

func TestOAuthAppAdmin(t *testing.T) {
	e := newOAuthEnv(t)
	const list = "/api/v1/admin/oauth-apps"
	path := fmt.Sprintf("%s/%d", list, e.app.ID)
	for _, req := range [][2]string{
		{http.MethodGet, list}, {http.MethodPost, list}, {http.MethodPatch, path}, {http.MethodDelete, path},
		{http.MethodPost, path + "/rotate-secret"}, {http.MethodPost, path + "/logo"},
	} {
		wantStatus(t, e.as("alice", req[0], req[1], "{}"), http.StatusForbidden, CodeForbidden)
	}
	for _, body := range []string{
		`{"name":"","redirect_uris":["https://a.example.com"]}`, `{"name":"x","redirect_uris":[]}`,
		`{"name":"x","redirect_uris":["http://a.example.com/cb"]}`, `{"name":"x","redirect_uris":["https://a.example.com/#f"]}`,
	} {
		wantStatus(t, e.as("admin", http.MethodPost, list, body), http.StatusBadRequest, CodeBadRequest)
	}
	wantStatus(t, e.as("admin", http.MethodPatch, list+"/999", `{"name":"x"}`), http.StatusNotFound, CodeNotFound)

	e.connect(t, "alice", e.query())
	rec := e.as("admin", http.MethodGet, list, "")
	if strings.Contains(rec.Body.String(), "secret") {
		t.Error("the list mentions a secret")
	}
	items := decodeBody[struct{ Items []OAuthAppListItem }](t, rec).Items
	if len(items) != 1 || items[0].Users != 1 || items[0].LastUsedAt == nil || items[0].CreatedBy == nil || items[0].CreatedBy.Username != "admin" || !items[0].Enabled {
		t.Fatalf("list %+v", items)
	}

	a := e.patchApp(t, `{"name":"Better notes","redirect_uris":["`+oauthCallback+`","https://new.example.com/cb"]}`)
	if a.Name != "Better notes" || len(a.RedirectURIs) != 2 || a.ClientID != e.app.ClientID || !a.Enabled {
		t.Fatalf("patched %+v", a)
	}

	// A new secret replaces the old one at once; tokens stay.
	tok := e.connect(t, "alice", e.query())
	rec = e.as("admin", http.MethodPost, path+"/rotate-secret", "")
	wantStatus(t, rec, http.StatusOK, "")
	rotated := decodeBody[OAuthAppSecretResponse](t, rec)
	wantOAuthError(t, e.refresh(tok.RefreshToken), http.StatusUnauthorized, "invalid_client")
	if rotated.ClientSecret == e.app.ClientSecret || rotated.ClientID != e.app.ClientID {
		t.Fatalf("rotated %+v", rotated)
	}
	e.app = rotated
	wantStatus(t, e.bearer(tok.AccessToken, http.MethodGet, "/api/v1/me", ""), http.StatusOK, "")
	tokens(t, e.refresh(tok.RefreshToken))

	wantStatus(t, e.as("admin", http.MethodDelete, path, ""), http.StatusNoContent, "")
	for action, want := range map[string]int{
		"oauth_app_create": 1, "oauth_app_update": 1, "oauth_app_secret_rotate": 1, "oauth_app_delete": 1,
	} {
		logged := e.entries(t, action)
		if len(logged) != want {
			t.Errorf("%s logged %d times", action, len(logged))
		}
		for _, l := range logged {
			if strings.Contains(metaText(l), "bds_") {
				t.Errorf("%s logs a secret", action)
			}
		}
	}
}

func TestOAuthAppLogo(t *testing.T) {
	e := newOAuthEnv(t)
	path := fmt.Sprintf("/api/v1/admin/oauth-apps/%d/logo", e.app.ID)
	body, ct := multipartBody(t, "file", "logo.png", testPNG(t, 8))
	rec := e.as("admin", http.MethodPost, path, body, withHeader("Content-Type", ct))
	wantStatus(t, rec, http.StatusOK, "")
	logo := decodeBody[OAuthAppResponse](t, rec).LogoURL
	if logo == nil {
		t.Fatal("no logo")
	}
	rec = e.as("alice", http.MethodGet, *logo, "")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("logo: %d %v", rec.Code, rec.Header())
	}
	wantStatus(t, e.do(http.MethodGet, *logo, ""), http.StatusUnauthorized, CodeUnauthorized)
	if req := e.ask(t, "alice", e.query()); req.App.LogoURL == nil || *req.App.LogoURL != *logo {
		t.Errorf("request %+v", req)
	}
	svg, ct := multipartBody(t, "file", "logo.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script/></svg>`))
	wantStatus(t, e.as("admin", http.MethodPost, path, svg, withHeader("Content-Type", ct)), http.StatusUnsupportedMediaType, CodeUnsupportedType)
	for range 2 {
		wantStatus(t, e.as("admin", http.MethodDelete, path, ""), http.StatusNoContent, "")
	}
	wantStatus(t, e.as("alice", http.MethodGet, *logo, ""), http.StatusNotFound, CodeNotFound)
}

// TestOAuthAuditVia: what an app does is logged with its name.
func TestOAuthAuditVia(t *testing.T) {
	e := newOAuthEnv(t)
	tok := e.connect(t, "alice", e.query("scope=projects:write"))
	wantStatus(t, e.bearer(tok.AccessToken, http.MethodPost, "/api/v1/projects", `{"name":"From the app"}`), http.StatusCreated, "")
	logged := e.entries(t, "create")
	if !slices.ContainsFunc(logged, func(l LogEntryResponse) bool {
		m := metaText(l)
		return strings.Contains(m, `"via":"oauth"`) && strings.Contains(m, `"via_key":"Notes app"`)
	}) {
		t.Errorf("logged %+v", logged)
	}
}
