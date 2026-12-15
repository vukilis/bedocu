package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"testing"

	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/users"
)

func TestSignup(t *testing.T) {
	newEnv := func(t *testing.T, signup bool, methods ...string) *authEnv {
		t.Helper()
		e := newAuthEnv(t, false)
		cfg := config.Default()
		cfg.Auth.Signup = signup
		if methods != nil {
			cfg.Auth.Methods = methods
		}
		us := users.NewService(users.Config{DB: e.db, Hasher: e.svc.Hasher(), PasswordMinLength: 12})
		e.h = NewRouter(Deps{Logger: slog.New(slog.DiscardHandler), DB: e.db, Auth: e.svc, Config: &cfg, Users: us})
		return e
	}
	methods := func(t *testing.T, e *authEnv) AuthMethodsResponse {
		t.Helper()
		var res AuthMethodsResponse
		rec := e.do(http.MethodGet, "/api/v1/auth/methods", "")
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		return res
	}
	const body = `{"username":"newbie","password":"a-long-password-1","display_name":"New Bie"}`

	t.Run("off", func(t *testing.T) {
		e := newEnv(t, false)
		if methods(t, e).Signup {
			t.Error("signup offered while off")
		}
		if rec := e.do(http.MethodPost, "/api/v1/auth/signup", body); rec.Code != http.StatusForbidden {
			t.Errorf("signup = %d, want 403", rec.Code)
		}
	})

	t.Run("password off", func(t *testing.T) {
		e := newEnv(t, true, config.MethodEmailCode)
		if methods(t, e).Signup {
			t.Error("signup offered without the password method")
		}
		if rec := e.do(http.MethodPost, "/api/v1/auth/signup", body); rec.Code != http.StatusForbidden {
			t.Errorf("signup = %d, want 403", rec.Code)
		}
	})

	t.Run("on", func(t *testing.T) {
		e := newEnv(t, true)
		if !methods(t, e).Signup {
			t.Error("signup not offered")
		}
		rec := e.do(http.MethodPost, "/api/v1/auth/signup", body)
		if rec.Code != http.StatusOK || newSession(rec) == "" {
			t.Fatalf("signup = %d %s", rec.Code, rec.Body)
		}
		var u UserResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &u); err != nil {
			t.Fatal(err)
		}
		if u.Username != "newbie" || u.DisplayName != "New Bie" || u.IsAdmin || len(u.Roles) != 1 || u.Roles[0] != "user" {
			t.Errorf("user = %+v", u)
		}
		// The new account can sign in with its password.
		if rec := e.do(http.MethodPost, "/api/v1/auth/login", `{"username":"newbie","password":"a-long-password-1"}`); rec.Code != http.StatusOK {
			t.Errorf("login = %d %s", rec.Code, rec.Body)
		}

		for _, tc := range []struct {
			name, body string
			want       int
		}{
			{"taken", body, http.StatusConflict},
			{"taken other case", `{"username":"NEWBIE","password":"a-long-password-1"}`, http.StatusConflict},
			{"short password", `{"username":"other","password":"short"}`, http.StatusBadRequest},
			{"bad username", `{"username":"a b","password":"a-long-password-1"}`, http.StatusBadRequest},
			// Roles in the body are not a field: ignored, never admin.
			{"no roles", `{"username":"sneaky","password":"a-long-password-1","role_ids":[1]}`, http.StatusOK},
		} {
			rec := e.do(http.MethodPost, "/api/v1/auth/signup", tc.body)
			if rec.Code != tc.want {
				t.Errorf("%s: signup = %d, want %d: %s", tc.name, rec.Code, tc.want, rec.Body)
			}
			if tc.name == "no roles" {
				var u UserResponse
				_ = json.Unmarshal(rec.Body.Bytes(), &u)
				if u.IsAdmin {
					t.Error("sign-up made an admin")
				}
			}
		}
	})
}
