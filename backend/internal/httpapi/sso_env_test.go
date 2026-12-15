package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/config"
)

// SSO providers from env (decided 2026-12-15): listed with source env,
// read-only while in BEDOCU_SSO_PROVIDERS, reachable by their key.
func TestSSOEnvProviders(t *testing.T) {
	op := newFakeOAuth2(t)
	env := []config.SSOProvider{{
		Key: "corp", Template: "custom", Name: "Corp", ClientID: "sso-client", ClientSecret: ssoTestSecret,
		AuthURL: op.srv.URL + "/authorize", TokenURL: op.srv.URL + "/token", UserinfoURL: op.srv.URL + "/userinfo",
		Scopes: "openid", FieldSubject: "id", FieldUsername: "login", FieldEmail: "email", FieldDisplayName: "name",
	}}
	s := newSSOEnvWithOP(t, op, "", func(c *config.Config) { c.Auth.SSO = env })
	const base = "/api/v1/admin/auth/providers"

	// A GUI provider is refused (no secret key), the env one works anyway.
	rec := s.do(http.MethodGet, base, "", s.admin)
	var res AdminAuthProvidersResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("list = %d %s", rec.Code, rec.Body)
	}
	if res.SecretKeyConfigured || len(res.Items) != 1 {
		t.Fatalf("list = %+v", res)
	}
	p := res.Items[0]
	if p.Source != "env" || p.EnvKey != "corp" || !p.Managed || !p.HasSecret || p.Status != "ok" || !p.Enabled ||
		p.RedirectURL != "https://docs.example.com/api/v1/auth/sso/corp/callback" {
		t.Errorf("env provider = %+v", p)
	}
	if !strings.Contains(rec.Body.String(), `"source":"env"`) || !strings.Contains(rec.Body.String(), `"managed":true`) ||
		strings.Contains(rec.Body.String(), ssoTestSecret) {
		t.Errorf("list body = %s", rec.Body)
	}
	ids := make([]string, len(res.Templates))
	for i, tpl := range res.Templates {
		ids[i] = tpl.ID
	}
	if strings.Join(ids, ",") != "github,gitlab,google,oidc,custom" || res.Templates[0].Label != "GitHub" ||
		res.Templates[0].Values.AuthURL != "https://github.com/login/oauth/authorize" || res.Templates[0].Values.FieldSubject != "id" {
		t.Errorf("templates = %+v", res.Templates)
	}
	if !strings.Contains(rec.Body.String(), `"templates":[{"id":"github","label":"GitHub","hint":`) ||
		!strings.Contains(rec.Body.String(), `"field_email_verified":"email_verified","trust_email":false`) {
		t.Errorf("templates JSON = %s", rec.Body)
	}

	// Read-only while listed.
	for _, tc := range []struct{ method, body string }{
		{http.MethodPatch, `{"name":"Other"}`},
		{http.MethodDelete, ""},
	} {
		rec := s.do(tc.method, fmt.Sprintf("%s/%d", base, p.ID), tc.body, s.admin)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), CodeProviderManagedByEnv) {
			t.Errorf("%s managed = %d %s", tc.method, rec.Code, rec.Body)
		}
	}
	// ...except the enabled switch.
	for _, on := range []bool{false, true} {
		rec := s.do(http.MethodPatch, fmt.Sprintf("%s/%d", base, p.ID), fmt.Sprintf(`{"enabled":%t}`, on), s.admin)
		var got AdminAuthProvider
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.Enabled != on || !got.Managed {
			t.Fatalf("toggle managed %t = %d %s", on, rec.Code, rec.Body)
		}
	}

	// /start by env key redirects to the provider; the whole flow links.
	rec = s.do(http.MethodGet, "/api/v1/auth/sso/corp/start", "")
	if rec.Code != http.StatusFound || !strings.HasPrefix(rec.Header().Get("Location"), op.srv.URL+"/authorize?") ||
		!strings.Contains(rec.Header().Get("Location"), "redirect_uri="+"https%3A%2F%2Fdocs.example.com%2Fapi%2Fv1%2Fauth%2Fsso%2Fcorp%2Fcallback") {
		t.Fatalf("start = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	u := oauthUser{info: map[string]any{"id": 7, "login": "admin7", "email": "a@example.com"}}
	if res := s.flowRef(t, "corp", "link=1", u, s.admin); res.status != "ok" {
		t.Fatalf("link by key = %+v", res)
	}
	if uid, ok := s.identityUser(t, p.ID, "7"); !ok || uid == 0 {
		t.Errorf("identity = %d %v", uid, ok)
	}
	if res := s.flowRef(t, "corp", "", u); res.status != "ok" || s.me(t, res.session).Username != "admin" {
		t.Errorf("sign-in by key = %+v", res)
	}
	if res := s.flowRef(t, "nope", "", u); res.err != ssoUnavailable {
		t.Errorf("unknown key = %+v", res)
	}
	if res := s.flowRef(t, fmt.Sprint(p.ID), "", u); res.status != "ok" {
		t.Errorf("sign-in by id = %+v", res)
	}
}
