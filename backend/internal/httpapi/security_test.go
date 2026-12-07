package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db/gen"
)

func TestSecurityHeaders(t *testing.T) {
	t.Parallel()
	spa := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("spa")) })
	e := &authEnv{h: NewRouter(Deps{SPA: spa})}
	for _, p := range []string{"/", "/docs/a/b", "/healthz", "/api/v1/nope"} {
		h := e.do(http.MethodGet, p, "").Header()
		csp := h.Get("Content-Security-Policy")
		for _, want := range []string{"script-src 'self';", "frame-ancestors 'none'", "object-src 'none'", "base-uri 'self'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: CSP %q lacks %q", p, csp, want)
			}
		}
		if strings.Contains(csp, "unsafe-eval") || strings.Contains(strings.SplitN(strings.SplitN(csp, "script-src", 2)[1], ";", 2)[0], "unsafe-inline") {
			t.Errorf("%s: scripts not locked down: %q", p, csp)
		}
		for k, v := range map[string]string{
			"X-Frame-Options": "DENY", "X-Content-Type-Options": "nosniff", "Referrer-Policy": "same-origin",
		} {
			if h.Get(k) != v {
				t.Errorf("%s: %s = %q, want %q", p, k, h.Get(k), v)
			}
		}
	}
}

func TestPprofAdminOnly(t *testing.T) {
	newEnv := func(t *testing.T, on bool) (*authEnv, string, string) {
		t.Helper()
		e := newAuthEnv(t, false)
		cfg := config.Default()
		cfg.Server.Pprof = on
		e.h = NewRouter(Deps{Logger: slog.New(slog.DiscardHandler), DB: e.db, Auth: e.svc, Config: &cfg})
		hash, err := e.svc.Hasher().Hash(testPassword)
		if err != nil {
			t.Fatal(err)
		}
		u, err := e.db.Write.CreateUser(context.Background(), gen.CreateUserParams{Username: "alice", PasswordHash: hash, Now: 1})
		if err != nil {
			t.Fatal(err)
		}
		if err := e.db.Write.AddUserRole(context.Background(), gen.AddUserRoleParams{UserID: u.ID, RoleID: 2}); err != nil {
			t.Fatal(err)
		}
		login := func(name string) string {
			rec := e.do(http.MethodPost, "/api/v1/auth/login", `{"username":"`+name+`","password":"`+testPassword+`"}`)
			c := sessionCookie(t, rec)
			if c == nil {
				t.Fatalf("login %s: %d", name, rec.Code)
			}
			return c.Value
		}
		return e, login("admin"), login("alice")
	}

	e, admin, alice := newEnv(t, true)
	for _, tt := range []struct {
		path, cookie string
		want         int
	}{
		{"/api/v1/admin/debug/pprof/", admin, 200},
		{"/api/v1/admin/debug/pprof/cmdline", admin, 200},
		{"/api/v1/admin/debug/pprof/heap?debug=1", admin, 200},
		{"/api/v1/admin/debug/pprof/", alice, 403},
		{"/api/v1/admin/debug/pprof/heap", "", 401},
	} {
		var opts []reqOpt
		if tt.cookie != "" {
			opts = append(opts, withCookie(tt.cookie))
		}
		if rec := e.do(http.MethodGet, tt.path, "", opts...); rec.Code != tt.want {
			t.Errorf("on: %s = %d, want %d", tt.path, rec.Code, tt.want)
		}
	}

	e, admin, _ = newEnv(t, false)
	if rec := e.do(http.MethodGet, "/api/v1/admin/debug/pprof/", "", withCookie(admin)); rec.Code != http.StatusNotFound {
		t.Errorf("off: %d, want 404", rec.Code)
	}
}
