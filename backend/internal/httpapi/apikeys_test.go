package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/apikeys"
	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db/dbtest"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/rbac"
	"github.com/vukilis/bedocu/internal/users"
)

type keyEnv struct {
	*adminEnv
	clock *testClock
	audit *audit.Service
}

// newKeyEnv: the admin environment with API keys on and an adjustable
// clock for them; alice and bob exist and are logged in.
func newKeyEnv(t *testing.T) *keyEnv {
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
	store, err := notes.OpenStore(filepath.Join(t.TempDir(), "notes"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	ns := notes.NewService(d, store, notes.Options{Logger: logger})
	log := audit.New(d, audit.Options{Logger: logger})
	t.Cleanup(func() { _ = log.Close(context.Background()) })
	clock := &testClock{t: time.Now()}
	h := NewRouter(Deps{
		Logger: logger, DB: d, Auth: svc, Notes: ns, RBAC: rbac.New(d), Audit: log,
		Users:   users.NewService(users.Config{DB: d, Hasher: hasher, Notes: ns, PasswordMinLength: 12}),
		Roles:   rbac.NewManager(d),
		APIKeys: apikeys.New(d, logger, clock.now),
		// OAuth applications (oauth_test.go) share the Bearer path.
		OAuthApps: openOAuthApps(t, d, clock),
	})
	e := &keyEnv{adminEnv: &adminEnv{authEnv: &authEnv{h: h, db: d, svc: svc}, cookies: map[string]string{}}, clock: clock, audit: log}
	e.login(t, "admin", testPassword)
	for _, name := range []string{"alice", "bob"} {
		wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/users", `{"username":"`+name+`","password":"`+testPassword+`"}`), http.StatusCreated, "")
		e.login(t, name, testPassword)
	}
	return e
}

func (e *keyEnv) create(t *testing.T, user, body string) CreatedAPIKeyResponse {
	t.Helper()
	rec := e.as(user, http.MethodPost, "/api/v1/me/api-keys", body)
	var k CreatedAPIKeyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &k); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("create key: %d %s", rec.Code, rec.Body.String())
	}
	return k
}

// bearer sends a request with only the key: no cookie, no CSRF headers.
func (e *keyEnv) bearer(key, method, path, body string) *httptest.ResponseRecorder {
	return e.do(method, path, body, func(r *http.Request) {
		r.Header.Del(auth.CSRFHeader)
		r.Header.Del("Origin")
		r.Header.Set("Authorization", "Bearer "+key)
	})
}

func TestAPIKeyLifecycle(t *testing.T) {
	e := newKeyEnv(t)
	k := e.create(t, "alice", `{"name":" CI ","scopes":["projects:write","projects:read","me:read"]}`)
	if !strings.HasPrefix(k.Key, "bdk_"+k.Prefix+"_") || k.Name != "CI" ||
		!slices.Equal(k.Scopes, []string{"me:read", "projects:write"}) || k.ExpiresAt != nil {
		t.Fatalf("created %+v", k)
	}

	// Works without cookie and CSRF headers; write includes read.
	wantStatus(t, e.bearer(k.Key, http.MethodPost, "/api/v1/projects", `{"name":"Ideas"}`), http.StatusCreated, "")
	rec := e.bearer(k.Key, http.MethodGet, "/api/v1/projects", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Ideas") {
		t.Fatalf("list projects: %d %s", rec.Code, rec.Body.String())
	}
	// A cookie next to the key changes nothing: the key decides.
	rec = e.do(http.MethodGet, "/api/v1/me", "", withCookie(e.cookies["admin"]), func(r *http.Request) {
		r.Header.Set("Authorization", "bearer "+k.Key)
	})
	if !strings.Contains(rec.Body.String(), `"username":"alice"`) {
		t.Fatalf("me with both: %s", rec.Body.String())
	}

	// The list shows the use, never the key.
	rec = e.as("alice", http.MethodGet, "/api/v1/me/api-keys", "")
	var list APIKeysResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Items) != 1 || list.Items[0].LastUsedAt == nil {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), k.Key) || rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("list leaks the key or is cacheable")
	}

	id := fmt.Sprintf("/api/v1/me/api-keys/%d", k.ID)
	// Other users can't touch it.
	wantStatus(t, e.as("bob", http.MethodPatch, id, `{"name":"x"}`), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("bob", http.MethodDelete, id, ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("alice", http.MethodPatch, id, `{"name":"Deploy"}`), http.StatusOK, "")
	wantStatus(t, e.as("alice", http.MethodDelete, id, ""), http.StatusNoContent, "")
	wantStatus(t, e.as("alice", http.MethodDelete, id, ""), http.StatusNotFound, CodeNotFound)
	rec = e.bearer(k.Key, http.MethodGet, "/api/v1/projects", "")
	wantStatus(t, rec, http.StatusUnauthorized, CodeInvalidToken)
	if !strings.HasPrefix(rec.Header().Get("WWW-Authenticate"), "Bearer") {
		t.Error("401 without WWW-Authenticate: Bearer")
	}

	// Audit: key actions, what the key did, and the attempt after the revoke.
	if err := e.audit.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	rec = e.as("alice", http.MethodGet, "/api/v1/me/logs", "")
	for _, want := range []string{"api_key_create", "api_key_rename", "api_key_revoke", "api_key_failed", `"via":"api_key"`, `"via_key":"` + k.Prefix + `"`, `"reason":"revoked"`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("log misses %s", want)
		}
	}
	if secret := strings.TrimPrefix(k.Key, "bdk_"+k.Prefix+"_"); strings.Contains(rec.Body.String(), secret) {
		t.Error("log holds the secret")
	}
}

func TestAPIKeyCreateValidation(t *testing.T) {
	e := newKeyEnv(t)
	day := int64(24 * time.Hour / time.Millisecond)
	now := time.Now().UnixMilli()
	for _, tt := range []struct{ name, body, code string }{
		{"no name", `{"name":" ","scopes":["me:read"]}`, CodeBadRequest},
		{"long name", `{"name":"` + strings.Repeat("š", 65) + `","scopes":["me:read"]}`, CodeBadRequest},
		{"no scopes", `{"name":"x","scopes":[]}`, CodeBadRequest},
		{"unknown scope", `{"name":"x","scopes":["admin:read"]}`, CodeInvalidScope},
		{"no write scope", `{"name":"x","scopes":["search:write"]}`, CodeInvalidScope},
		{"past", fmt.Sprintf(`{"name":"x","scopes":["me:read"],"expires_at":%d}`, now-1000), CodeBadRequest},
		{"too long", fmt.Sprintf(`{"name":"x","scopes":["me:read"],"expires_at":%d}`, now+367*day), CodeBadRequest},
	} {
		t.Run(tt.name, func(t *testing.T) {
			wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/me/api-keys", tt.body), http.StatusBadRequest, tt.code)
		})
	}
	for range apikeys.MaxPerUser {
		e.create(t, "alice", fmt.Sprintf(`{"name":"k","scopes":["me:read"],"expires_at":%d}`, now+365*day))
	}
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/me/api-keys", `{"name":"k","scopes":["me:read"]}`), http.StatusConflict, CodeAPIKeyLimit)
}

func TestAPIKeyRejected(t *testing.T) {
	e := newKeyEnv(t)
	soon := e.clock.now().Add(time.Hour).UnixMilli()
	k := e.create(t, "alice", fmt.Sprintf(`{"name":"k","scopes":["me:read"],"expires_at":%d}`, soon))
	wantStatus(t, e.bearer(k.Key, http.MethodGet, "/api/v1/me", ""), http.StatusOK, "")

	last := k.Key[len(k.Key)-5:]
	tampered := strings.TrimSuffix(k.Key, last) + "AAAAA"
	for name, key := range map[string]string{
		"tampered": tampered, "malformed": "bdk_x", "foreign": "eyJhbGciOi.x.y", "empty": "",
	} {
		t.Run(name, func(t *testing.T) {
			wantStatus(t, e.bearer(key, http.MethodGet, "/api/v1/me", ""), http.StatusUnauthorized, CodeInvalidToken)
		})
	}
	// A foreign Authorization header (from a proxy) doesn't break a session.
	for _, h := range []string{"Basic YTpi", "Bearer eyJhbGciOi.x.y"} {
		rec := e.do(http.MethodGet, "/api/v1/me", "", withCookie(e.cookies["bob"]), func(r *http.Request) { r.Header.Set("Authorization", h) })
		wantStatus(t, rec, http.StatusOK, "")
	}
	// ... and does not switch the CSRF guard off.
	rec := e.do(http.MethodPost, "/api/v1/projects", `{"name":"x"}`, withCookie(e.cookies["bob"]), noCSRFHeader(),
		func(r *http.Request) { r.Header.Set("Authorization", "Bearer eyJhbGciOi.x.y") })
	wantStatus(t, rec, http.StatusForbidden, CodeForbidden)

	e.clock.mu.Lock()
	e.clock.t = e.clock.t.Add(2 * time.Hour)
	e.clock.mu.Unlock()
	wantStatus(t, e.bearer(k.Key, http.MethodGet, "/api/v1/me", ""), http.StatusUnauthorized, CodeInvalidToken)
}

func TestAPIKeyDisabledAndAdminRevoke(t *testing.T) {
	e := newKeyEnv(t)
	alice, bob := e.userID(t, "alice"), e.userID(t, "bob")
	ka := e.create(t, "alice", `{"name":"a","scopes":["me:read"]}`)
	kb := e.create(t, "bob", `{"name":"b","scopes":["me:read"]}`)

	// Admin list and revoke; the key id must belong to that user.
	list := fmt.Sprintf("/api/v1/admin/users/%d/api-keys", bob)
	if rec := e.as("admin", http.MethodGet, list, ""); !strings.Contains(rec.Body.String(), kb.Prefix) {
		t.Fatalf("admin list: %s", rec.Body.String())
	}
	wantStatus(t, e.as("alice", http.MethodGet, list, ""), http.StatusForbidden, CodeForbidden)
	wantStatus(t, e.as("admin", http.MethodDelete, fmt.Sprintf("%s/%d", list, ka.ID), ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("admin", http.MethodDelete, fmt.Sprintf("%s/%d", list, kb.ID), ""), http.StatusNoContent, "")
	wantStatus(t, e.bearer(kb.Key, http.MethodGet, "/api/v1/me", ""), http.StatusUnauthorized, CodeInvalidToken)

	// Disabling revokes for good: enabling the account doesn't bring keys back.
	wantStatus(t, e.as("admin", http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%d/disable", alice), ""), http.StatusOK, "")
	wantStatus(t, e.bearer(ka.Key, http.MethodGet, "/api/v1/me", ""), http.StatusUnauthorized, CodeInvalidToken)
	wantStatus(t, e.as("admin", http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%d/enable", alice), ""), http.StatusOK, "")
	wantStatus(t, e.bearer(ka.Key, http.MethodGet, "/api/v1/me", ""), http.StatusUnauthorized, CodeInvalidToken)
}

func TestAPIKeyMustChangePassword(t *testing.T) {
	e := newKeyEnv(t)
	k := e.create(t, "alice", `{"name":"a","scopes":["me:read"]}`)
	wantStatus(t, e.as("admin", http.MethodPatch, fmt.Sprintf("/api/v1/admin/users/%d", e.userID(t, "alice")), `{"must_change_password":true}`), http.StatusOK, "")
	wantStatus(t, e.bearer(k.Key, http.MethodGet, "/api/v1/me", ""), http.StatusForbidden, CodePasswordChangeRequired)
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/me", ""), http.StatusOK, "")
}

// TestAPIKeyRBAC: scopes never widen what the user may do.
func TestAPIKeyRBAC(t *testing.T) {
	e := newKeyEnv(t)
	rec := e.as("bob", http.MethodPost, "/api/v1/projects", `{"name":"Secret"}`)
	var p struct{ ID int64 }
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	rec = e.as("bob", http.MethodPost, "/api/v1/documents", fmt.Sprintf(`{"project_id":%d,"title":"Plan","content":"hidden words"}`, p.ID))
	var doc struct{ ID int64 }
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	k := e.create(t, "alice", `{"name":"a","scopes":["documents:write","projects:write"]}`)
	docPath := fmt.Sprintf("/api/v1/documents/%d", doc.ID)
	wantStatus(t, e.bearer(k.Key, http.MethodGet, docPath, ""), http.StatusNotFound, CodeNotFound)
	// View only: the title is visible, the content is not.
	perm := fmt.Sprintf("/api/v1/projects/%d/permissions/users/%d", p.ID, e.userID(t, "alice"))
	if rec := e.as("bob", http.MethodPut, perm, `{"access":"view"}`); rec.Code >= 300 {
		t.Fatalf("grant view: %d %s", rec.Code, rec.Body.String())
	}
	rec = e.bearer(k.Key, http.MethodGet, docPath, "")
	wantStatus(t, rec, http.StatusForbidden, CodeViewOnly)
	if strings.Contains(rec.Body.String(), "hidden words") {
		t.Error("content leaked")
	}
}

func TestAPIKeyRateLimit(t *testing.T) {
	e := newKeyEnv(t)
	k := e.create(t, "alice", `{"name":"a","scopes":["me:read"]}`)
	other := e.create(t, "alice", `{"name":"b","scopes":["me:read"]}`)
	for i := range bearerRate {
		if rec := e.bearer(k.Key, http.MethodGet, "/api/v1/me", ""); rec.Code != http.StatusOK {
			t.Fatalf("request %d: %d", i, rec.Code)
		}
	}
	rec := e.bearer(k.Key, http.MethodGet, "/api/v1/me", "")
	wantStatus(t, rec, http.StatusTooManyRequests, CodeTooManyRequests)
	if rec.Header().Get("Retry-After") == "" {
		t.Error("no Retry-After")
	}
	wantStatus(t, e.bearer(other.Key, http.MethodGet, "/api/v1/me", ""), http.StatusOK, "")
}

// TestRouteScopes checks requireScope on every route of the registry with
// no, read, write and every scope.
func TestRouteScopes(t *testing.T) {
	var all []string
	for _, s := range apiKeyScopes {
		all = append(all, auth.ReadScope(s.Resource))
		if s.Write {
			all = append(all, auth.WriteScope(s.Resource))
		}
	}
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	for _, ri := range allRoutes(t) {
		call := func(scopes ...string) (int, string) {
			method := ri.Method
			if method == "*" {
				method = http.MethodGet
			}
			r := httptest.NewRequest(method, "/", nil)
			r = r.WithContext(auth.WithCredential(r.Context(), &auth.Credential{Kind: auth.CredentialAPIKey, Scopes: auth.ParseScopes(scopes)}))
			rec := httptest.NewRecorder()
			requireScope(ri, ok).ServeHTTP(rec, r)
			if rec.Code == http.StatusNoContent {
				return rec.Code, ""
			}
			return rec.Code, errorCode(t, rec)
		}
		check := func(what string, want string, scopes ...string) {
			t.Helper()
			status, code := call(scopes...)
			if code != want || (want == "") != (status == http.StatusNoContent) {
				t.Errorf("%s with %s: %d %q, want %q", ri.line(), what, status, code, want)
			}
		}
		if ri.SessionOnly || ri.Access == Admin {
			check("every scope", CodeSessionRequired, all...)
			continue
		}
		if ri.Access == Public {
			check("no scope", "")
			continue
		}
		read, write := auth.ReadScope(string(ri.Resource)), auth.WriteScope(string(ri.Resource))
		needsWrite := ri.Access == Write || (ri.Access == Self && ri.Method != http.MethodGet)
		others := slices.DeleteFunc(slices.Clone(all), func(s string) bool { return s == read || s == write })
		check("no scope", CodeInsufficientScope)
		check("every other resource", CodeInsufficientScope, others...)
		wantRead := ""
		if needsWrite {
			wantRead = CodeInsufficientScope
		}
		check("read", wantRead, append([]string{read}, others...)...)
		check("write", "", append([]string{write}, others...)...)
		for _, extra := range ri.AlsoScopes {
			check("without "+extra, CodeInsufficientScope, write)
		}
	}
}

// TestAPIKeyScopes: the offered scopes are exactly those some route needs.
func TestAPIKeyScopes(t *testing.T) {
	needed := map[string]bool{}
	for _, ri := range allRoutes(t) {
		if ri.SessionOnly || ri.Access == Admin {
			continue
		}
		for _, s := range ri.requiredScopes(ri.Method) {
			needed[s] = true
			if !validScope(s) {
				t.Errorf("%s needs %s, which apiKeyScopes doesn't offer", ri.line(), s)
			}
		}
	}
	for _, s := range apiKeyScopes {
		if !needed[auth.ReadScope(s.Resource)] && !needed[auth.WriteScope(s.Resource)] {
			t.Errorf("no route needs %s", s.Resource)
		}
		if s.Write && !needed[auth.WriteScope(s.Resource)] {
			t.Errorf("no route needs %s", auth.WriteScope(s.Resource))
		}
	}
}
