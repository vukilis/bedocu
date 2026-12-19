package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/ssoproviders"
)

// testProvider runs POST .../providers/{id}/test and maps check name → ok.
func (s *ssoEnv) testProvider(t *testing.T, id int64) (ProviderTestResponse, map[string]ssoproviders.Check) {
	t.Helper()
	rec := s.do(http.MethodPost, fmt.Sprintf("/api/v1/admin/auth/providers/%d/test", id), "", s.admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("test = %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), ssoTestSecret) {
		t.Fatalf("the secret leaked: %s", rec.Body)
	}
	var res ProviderTestResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	m := map[string]ssoproviders.Check{}
	for _, c := range res.Checks {
		m[c.Name] = c
	}
	return res, m
}

func TestAdminProviderTest(t *testing.T) {
	// A provider whose token endpoint rejects the client (and echoes the
	// secret, which must not reach the answer) and whose userinfo is down.
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_ = r.ParseForm()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = fmt.Fprintf(w, `{"error":"invalid_client","error_description":"bad secret %s"}`, r.PostForm.Get("client_secret"))
		case "/userinfo":
			w.WriteHeader(http.StatusBadGateway)
		default:
			http.Redirect(w, r, "/login", http.StatusFound)
		}
	}))
	t.Cleanup(bad.Close)

	op := newFakeOAuth2(t)
	disc := httptest.NewServer(nil)
	disc.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer": disc.URL, "authorization_endpoint": op.srv.URL + "/authorize",
			"token_endpoint": op.srv.URL + "/token", "userinfo_endpoint": op.srv.URL + "/userinfo",
		})
	})
	t.Cleanup(disc.Close)
	env := []config.SSOProvider{{
		Key: "corp", Template: "oidc", Name: "Corp", ClientID: "sso-client", ClientSecret: ssoTestSecret,
		Issuer: disc.URL, Scopes: "openid", FieldSubject: "sub", FieldUsername: "preferred_username",
		FieldEmail: "email", FieldDisplayName: "name",
	}}
	s := newSSOEnvWithOP(t, op, ssoTestKey, func(c *config.Config) { c.Auth.SSO = env })
	good := s.create(t, s.providerBody("GitHub", "github", map[string]any{"enabled": false}))
	rejected := s.create(t, s.providerBody("Bad", "custom", map[string]any{
		"auth_url": bad.URL + "/authorize", "token_url": bad.URL + "/token", "userinfo_url": bad.URL + "/userinfo",
	}))
	list := decodeBody[AdminAuthProvidersResponse](t, s.do(http.MethodGet, "/api/v1/admin/auth/providers", "", s.admin))
	var envID int64
	for _, p := range list.Items {
		if p.EnvKey == "corp" {
			envID = p.ID
		}
	}
	if envID == 0 {
		t.Fatalf("env provider missing: %+v", list.Items)
	}

	for _, tc := range []struct {
		name string
		id   int64
		ok   bool
		want map[string]bool
	}{
		{"accepted (disabled)", good.ID, true, map[string]bool{
			"authorization_endpoint": true, "userinfo_endpoint": true, "client_credentials": true}},
		{"rejected", rejected.ID, false, map[string]bool{
			"authorization_endpoint": true, "userinfo_endpoint": false, "client_credentials": false}},
		{"env with issuer", envID, true, map[string]bool{
			"discovery": true, "authorization_endpoint": true, "userinfo_endpoint": true, "client_credentials": true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, checks := s.testProvider(t, tc.id)
			if res.OK != tc.ok || len(checks) != len(tc.want) {
				t.Fatalf("result = %+v", res)
			}
			for name, ok := range tc.want {
				if checks[name].OK != ok {
					t.Errorf("%s = %+v, want ok=%v", name, checks[name], ok)
				}
			}
		})
	}
	_, checks := s.testProvider(t, rejected.ID)
	if d := checks["client_credentials"].Detail; !strings.Contains(d, "rejected") || !strings.Contains(d, "••••") {
		t.Errorf("rejected detail = %q", d)
	}
	wantStatus(t, s.do(http.MethodPost, "/api/v1/admin/auth/providers/999/test", "", s.admin), http.StatusNotFound, CodeNotFound)
	if n := len(s.auditMeta(t, "auth_provider_test")); n != 4 {
		t.Errorf("auth_provider_test entries = %d", n)
	}

	// Identity counts on the provider rows.
	admin, err := s.db.Read.GetUserByUsername(context.Background(), "admin")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.db.Write.CreateUserIdentity(context.Background(), gen.CreateUserIdentityParams{
		UserID: admin.ID, Provider: ssoproviders.Key(good.ID), Subject: "1", Email: "a@example.com", Now: 1234,
	}); err != nil {
		t.Fatal(err)
	}
	list = decodeBody[AdminAuthProvidersResponse](t, s.do(http.MethodGet, "/api/v1/admin/auth/providers", "", s.admin))
	for _, p := range list.Items {
		switch p.ID {
		case good.ID:
			if p.IdentitiesCount != 1 || p.LastUsedAt == nil || *p.LastUsedAt != 1234 {
				t.Errorf("good = %d %v", p.IdentitiesCount, p.LastUsedAt)
			}
		default:
			if p.IdentitiesCount != 0 || p.LastUsedAt != nil {
				t.Errorf("%s = %d %v", p.Name, p.IdentitiesCount, p.LastUsedAt)
			}
		}
	}
}

func TestAdminMailTest(t *testing.T) {
	e := newMailEnv(t)
	admin := withCookie(newSession(e.do(http.MethodPost, "/api/v1/auth/login", `{"username":"admin","password":"`+testPassword+`"}`)))
	rec := e.do(http.MethodPost, "/api/v1/admin/auth/mail/test", "", admin)
	wantStatus(t, rec, http.StatusOK, "")
	if res := decodeBody[MailTestResponse](t, rec); res.To != "admin@example.com" || !res.Dev {
		t.Errorf("answer = %+v", res)
	}
	if !strings.Contains(e.log.String(), "Test email from bedocu") {
		t.Errorf("no test mail logged: %s", e.log.String())
	}

	u, err := e.db.Read.GetUserByUsername(context.Background(), "admin")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.db.Write.SetUserEmail(context.Background(), gen.SetUserEmailParams{Email: "", Now: 2, ID: u.ID}); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, e.do(http.MethodPost, "/api/v1/admin/auth/mail/test", "", admin), http.StatusBadRequest, CodeNoEmail)

	off := newMailEnvWith(t, func(c *config.Config, d *Deps) {
		c.Mail, d.Mail = config.Mail{}, nil
		c.Auth.Methods = []string{config.MethodPassword}
	})
	offAdmin := withCookie(newSession(off.do(http.MethodPost, "/api/v1/auth/login", `{"username":"admin","password":"`+testPassword+`"}`)))
	wantStatus(t, off.do(http.MethodPost, "/api/v1/admin/auth/mail/test", "", offAdmin), http.StatusConflict, CodeMailUnavailable)
}

func TestAdminAuthOverview(t *testing.T) {
	e := newMailEnv(t) // password, email code and magic link
	admin := withCookie(newSession(e.do(http.MethodPost, "/api/v1/auth/login", `{"username":"admin","password":"`+testPassword+`"}`)))
	ctx := context.Background()
	// nopass: no password, unverified email → no way in; mailer: no
	// password but a verified email; gone: disabled (not counted).
	for _, q := range []string{
		"INSERT INTO users (username, email, display_name, password_hash, created_at, updated_at, password_changed_at) VALUES ('nopass', 'np@example.com', '', '', 1, 1, 1)",
		"INSERT INTO users (username, email, email_verified_at, display_name, password_hash, created_at, updated_at, password_changed_at) VALUES ('mailer', 'm@example.com', 1, '', '', 1, 1, 1)",
		"INSERT INTO users (username, email, display_name, password_hash, created_at, updated_at, password_changed_at, disabled_at) VALUES ('gone', '', '', '', 1, 1, 1, 5)",
	} {
		if _, err := e.db.Writer().ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	rec := e.do(http.MethodGet, "/api/v1/admin/auth", "", admin)
	wantStatus(t, rec, http.StatusOK, "")
	ov := decodeBody[AdminAuthResponse](t, rec).Overview
	if ov.Users != 3 || ov.Admins != 1 || ov.UsersWithTOTP != 0 || ov.AdminsWithTOTP != 0 ||
		ov.UsersWithoutMethod != 1 || len(ov.WithoutMethod) != 1 || ov.WithoutMethod[0].Username != "nopass" {
		t.Errorf("overview = %+v", ov)
	}

	// Without the email methods "mailer" has no way in either.
	pw := newMailEnvWith(t, func(c *config.Config, _ *Deps) { c.Auth.Methods = []string{config.MethodPassword} })
	if _, err := pw.db.Writer().ExecContext(ctx,
		"INSERT INTO users (username, email, email_verified_at, display_name, password_hash, created_at, updated_at, password_changed_at) VALUES ('mailer', 'm@example.com', 1, '', '', 1, 1, 1)"); err != nil {
		t.Fatal(err)
	}
	pwAdmin := withCookie(newSession(pw.do(http.MethodPost, "/api/v1/auth/login", `{"username":"admin","password":"`+testPassword+`"}`)))
	ov = decodeBody[AdminAuthResponse](t, pw.do(http.MethodGet, "/api/v1/admin/auth", "", pwAdmin)).Overview
	if ov.UsersWithoutMethod != 1 || ov.WithoutMethod[0].Username != "mailer" {
		t.Errorf("password only overview = %+v", ov)
	}
}
