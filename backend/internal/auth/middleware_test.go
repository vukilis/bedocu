package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMiddleware(t *testing.T) {
	e := newTestEnv(t, nil)
	e.createAdmin(t, "admin")
	res, err := e.login(t, "admin", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	// A non-admin user.
	if _, err := ResetAdmin(context.Background(), e.db, e.svc.Hasher(), AdminCredentials{Username: "bob", Password: testPassword}, 12); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Writer().ExecContext(context.Background(), `DELETE FROM user_roles WHERE user_id = (SELECT id FROM users WHERE username = 'bob')`); err != nil {
		t.Fatal(err)
	}
	bob, err := e.login(t, "bob", testPassword)
	if err != nil {
		t.Fatal(err)
	}

	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u := UserFromContext(r.Context()); u != nil {
			w.Header().Set("X-User", u.Username)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	tests := []struct {
		name        string
		handler     http.Handler
		cookie      string
		want        int
		wantUser    string
		wantCleared bool
	}{
		{"load: anonymous passes", e.svc.LoadSession(ok), "", 204, "", false},
		{"load: valid session", e.svc.LoadSession(ok), res.Token, 204, "admin", false},
		{"load: bad cookie cleared", e.svc.LoadSession(ok), "bogus", 204, "", true},
		{"require: anonymous 401", e.svc.LoadSession(RequireUser(ok)), "", 401, "", false},
		{"require: bad cookie 401", e.svc.LoadSession(RequireUser(ok)), "bogus", 401, "", true},
		{"require: ok", e.svc.LoadSession(RequireUser(ok)), res.Token, 204, "admin", false},
		{"admin: anonymous 401", e.svc.LoadSession(RequireAdmin(ok)), "", 401, "", false},
		{"admin: non-admin 403", e.svc.LoadSession(RequireAdmin(ok)), bob.Token, 403, "", false},
		{"admin: admin ok", e.svc.LoadSession(RequireAdmin(ok)), res.Token, 204, "admin", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/api/v1/x", nil)
			if tt.cookie != "" {
				r.AddCookie(&http.Cookie{Name: CookieName, Value: tt.cookie})
			}
			rec := httptest.NewRecorder()
			tt.handler.ServeHTTP(rec, r)
			if rec.Code != tt.want || rec.Header().Get("X-User") != tt.wantUser {
				t.Fatalf("status %d user %q, want %d %q", rec.Code, rec.Header().Get("X-User"), tt.want, tt.wantUser)
			}
			cleared := false
			for _, c := range rec.Result().Cookies() {
				if c.Name == CookieName && c.MaxAge < 0 {
					cleared = true
				}
			}
			if cleared != tt.wantCleared {
				t.Fatalf("cookie cleared = %v, want %v", cleared, tt.wantCleared)
			}
		})
	}
}

func TestRequirePasswordChanged(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	h := RequirePasswordChanged(ok)
	must := &User{ID: 1, Username: "alice", MustChangePassword: true}
	free := &User{ID: 2, Username: "bob"}
	tests := []struct {
		name         string
		user         *User
		method, path string
		want         int
	}{
		{"me", must, http.MethodGet, "/api/v1/me", http.StatusNoContent},
		{"password", must, http.MethodPut, "/api/v1/me/password", http.StatusNoContent},
		{"other route", must, http.MethodGet, "/api/v1/projects", http.StatusForbidden},
		{"patch me", must, http.MethodPatch, "/api/v1/me", http.StatusForbidden},
		{"wrong method", must, http.MethodPost, "/api/v1/me/password", http.StatusForbidden},
		{"no flag", free, http.MethodGet, "/api/v1/projects", http.StatusNoContent},
		{"anonymous", nil, http.MethodGet, "/api/v1/projects", http.StatusNoContent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(tt.method, tt.path, nil)
			if tt.user != nil {
				r = r.WithContext(WithUser(r.Context(), tt.user))
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			if rec.Code != tt.want {
				t.Fatalf("status %d, want %d: %s", rec.Code, tt.want, rec.Body.String())
			}
			if tt.want == http.StatusForbidden && !strings.Contains(rec.Body.String(), "password_change_required") {
				t.Errorf("body %s", rec.Body.String())
			}
		})
	}
}
