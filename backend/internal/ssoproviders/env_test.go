package ssoproviders

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/dbtest"
)

const testBase = "https://docs.example.com"

func newEnvService(t *testing.T, d *db.DB, key string, env []config.SSOProvider, client *http.Client) *Service {
	t.Helper()
	s, err := New(Config{DB: d, SecretKey: key, BaseURL: testBase, Logger: slog.New(slog.DiscardHandler), Env: env, HTTPClient: client})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func ghEnv(name string) config.SSOProvider {
	return config.SSOProvider{
		Key: "gh", Template: "github", Name: name, ClientID: "gh-id", ClientSecret: "gh-secret",
		AuthURL: "https://github.com/login/oauth/authorize", TokenURL: "https://github.com/login/oauth/access_token",
		UserinfoURL: "https://api.github.com/user", Scopes: "read:user user:email",
		FieldSubject: "id", FieldUsername: "login", FieldEmail: "email", FieldDisplayName: "name",
	}
}

func byName(t *testing.T, s *Service, name string) Provider {
	t.Helper()
	list, err := s.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if p.Name == name {
			return p
		}
	}
	t.Fatalf("no provider %q in %+v", name, list)
	return Provider{}
}

func TestSyncEnvProviders(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)

	// Created, usable without BEDOCU_SECRET_KEY, read-only.
	s := newEnvService(t, d, "", []config.SSOProvider{ghEnv("GitHub")}, nil)
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	p := byName(t, s, "GitHub")
	if p.EnvKey != "gh" || !p.Managed || p.Source() != SourceEnv || !p.HasSecret || p.Status != StatusOK || !p.Enabled ||
		p.RedirectURL != testBase+"/api/v1/auth/sso/gh/callback" || p.Position != 0 {
		t.Fatalf("created = %+v", p)
	}
	if _, prov, ok := s.Usable(ctx, p.ID); !ok || !strings.Contains(prov.AuthURL("st", "verifier", ""), "client_id=gh-id") {
		t.Fatalf("not usable: %v", ok)
	}
	if id, ok := s.Resolve(ctx, "gh"); !ok || id != p.ID {
		t.Errorf("resolve gh = %d %v", id, ok)
	}
	if id, ok := s.Resolve(ctx, "nope"); ok {
		t.Errorf("resolve nope = %d", id)
	}
	var secret string
	if err := d.Reader().QueryRowContext(ctx, "SELECT client_secret FROM auth_providers WHERE id = ?", p.ID).Scan(&secret); err != nil || secret != "" {
		t.Errorf("stored secret = %q %v", secret, err)
	}
	name := "x"
	if _, _, err := s.Update(ctx, p.ID, Patch{Name: &name}); !errors.Is(err, ErrManagedByEnv) {
		t.Errorf("update managed = %v", err)
	}
	if _, _, err := s.Delete(ctx, p.ID); !errors.Is(err, ErrManagedByEnv) {
		t.Errorf("delete managed = %v", err)
	}
	// Only the switch is the admin's: off, and still off after a restart.
	on, off := true, false
	if _, _, err := s.Update(ctx, p.ID, Patch{Name: &name, Enabled: &off}); !errors.Is(err, ErrManagedByEnv) {
		t.Errorf("update managed name+enabled = %v", err)
	}
	q0, changed0, err := s.Update(ctx, p.ID, Patch{Enabled: &off})
	if err != nil || q0.Enabled || q0.Status != StatusOff || !q0.Managed || len(changed0) != 1 || changed0[0] != "enabled" {
		t.Fatalf("disable managed = %+v %v %v", q0, changed0, err)
	}
	if _, _, ok := s.Usable(ctx, p.ID); ok {
		t.Error("disabled env provider usable")
	}
	s = newEnvService(t, d, "", []config.SSOProvider{ghEnv("GitHub")}, nil)
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if r := byName(t, s, "GitHub"); r.Enabled || r.Status != StatusOff {
		t.Errorf("after restart = %+v", r)
	}
	if r, _, err := s.Update(ctx, p.ID, Patch{Enabled: &on}); err != nil || !r.Enabled || r.Status != StatusOK {
		t.Fatalf("enable managed = %+v %v", r, err)
	}

	// Second start: updated in place (same id).
	changed := ghEnv("GitHub Corp")
	changed.Scopes = "read:user"
	changed.FieldGroups, changed.AdminGroup = "groups", "admins"
	s = newEnvService(t, d, "", []config.SSOProvider{changed}, nil)
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	q := byName(t, s, "GitHub Corp")
	if q.ID != p.ID || q.Scopes != "read:user" || q.Status != StatusOK || q.FieldGroups != "groups" || q.AdminGroup != "admins" {
		t.Errorf("updated = %+v", q)
	}

	// Removed from the list: kept, disabled, deletable.
	s = newEnvService(t, d, "", nil, nil)
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	r := byName(t, s, "GitHub Corp")
	if r.Managed || r.Enabled || r.Status != StatusOff || r.Error != removedFromEnv || r.EnvKey != "gh" {
		t.Errorf("removed = %+v", r)
	}
	if _, _, ok := s.Usable(ctx, r.ID); ok {
		t.Error("removed provider usable")
	}

	// Listed again: usable again (the switch was on).
	s = newEnvService(t, d, "", []config.SSOProvider{changed}, nil)
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if r := byName(t, s, "GitHub Corp"); !r.Enabled || r.Status != StatusOK {
		t.Errorf("relisted = %+v", r)
	}

	// Removed again, then deleted from the GUI.
	s = newEnvService(t, d, "", nil, nil)
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Delete(ctx, p.ID); err != nil {
		t.Errorf("delete removed = %v", err)
	}
}

func TestSyncNameClash(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	gui := newEnvService(t, d, strings.Repeat("k", 40), nil, nil)
	sec, name, tpl, cid := "s", "GitHub", "github", "id"
	au, tu, uu, fs := "https://a.example.com/a", "https://a.example.com/t", "https://a.example.com/u", "id"
	if _, err := gui.Create(ctx, Patch{Name: &name, Template: &tpl, ClientID: &cid, ClientSecret: &sec,
		AuthURL: &au, TokenURL: &tu, UserinfoURL: &uu, FieldSubject: &fs}, 0); err != nil {
		t.Fatal(err)
	}
	s := newEnvService(t, d, "", []config.SSOProvider{ghEnv("github")}, nil)
	err := s.Sync(ctx)
	if err == nil || !strings.Contains(err.Error(), "BEDOCU_SSO_GH_NAME") {
		t.Fatalf("sync = %v, want an error naming BEDOCU_SSO_GH_NAME", err)
	}
	// Two env providers with one name.
	other := ghEnv("Same")
	other.Key = "gh2"
	s = newEnvService(t, d, "", []config.SSOProvider{ghEnv("same"), other}, nil)
	if err := s.Sync(ctx); err == nil || !strings.Contains(err.Error(), "BEDOCU_SSO_GH2_NAME") {
		t.Fatalf("sync = %v, want an error naming BEDOCU_SSO_GH2_NAME", err)
	}
}

func TestSyncDiscovery(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	var up atomic.Bool
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !up.Load() || r.URL.Path != "/realm/.well-known/openid-configuration" {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		iss := srv.URL + "/realm"
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer": iss, "authorization_endpoint": iss + "/auth", "token_endpoint": iss + "/token", "userinfo_endpoint": iss + "/userinfo",
		})
	}))
	t.Cleanup(srv.Close)
	kc := config.SSOProvider{
		Key: "kc", Template: "oidc", Name: "Keycloak", ClientID: "kc-id", ClientSecret: "kc-secret",
		Issuer: srv.URL + "/realm", Scopes: "openid email profile",
		FieldSubject: "sub", FieldUsername: "preferred_username", FieldEmail: "email", FieldDisplayName: "name", FieldEmailVerified: "email_verified",
	}

	// Discovery fails on a new provider: created, unavailable, retried.
	s := newEnvService(t, d, "", []config.SSOProvider{kc}, srv.Client())
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	p := byName(t, s, "Keycloak")
	if p.Status != StatusError || !strings.Contains(p.Error, "OpenID discovery") || p.AuthURL != "" {
		t.Fatalf("pending = %+v", p)
	}
	up.Store(true)
	runCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	s.RunDiscovery(runCtx, 10*time.Millisecond) // returns once nothing is pending
	p = byName(t, s, "Keycloak")
	if p.Status != StatusOK || p.AuthURL != srv.URL+"/realm/auth" || p.UserinfoURL != srv.URL+"/realm/userinfo" {
		t.Fatalf("discovered = %+v", p)
	}

	// Next start with the issuer down: the stored URLs are kept.
	up.Store(false)
	s = newEnvService(t, d, "", []config.SSOProvider{kc}, srv.Client())
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if p := byName(t, s, "Keycloak"); p.Status != StatusOK || p.AuthURL != srv.URL+"/realm/auth" {
		t.Errorf("kept = %+v", p)
	}
	// RunDiscovery stops when the context ends.
	cctx, ccancel := context.WithCancel(ctx)
	ccancel()
	s.RunDiscovery(cctx, time.Hour)
}
