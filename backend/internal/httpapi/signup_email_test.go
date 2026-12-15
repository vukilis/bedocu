package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/users"
)

// signupMailEnv has sign-up on and the email methods available.
func signupMailEnv(t *testing.T, signup bool, domains ...string) *mailEnv {
	t.Helper()
	return newMailEnvWith(t, func(c *config.Config, _ *Deps) {
		c.Auth.Signup = signup
		c.Auth.AllowedDomains = domains
	})
}

// noMailFor requests a code for addr, then one for the admin, and checks
// that only the admin's arrived (mail n).
func noMailFor(t *testing.T, e *mailEnv, addr string, n int) {
	t.Helper()
	if rec := e.do(http.MethodPost, "/api/v1/auth/email-code", `{"email":"`+addr+`"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("request %s = %d %s", addr, rec.Code, rec.Body)
	}
	if rec := e.do(http.MethodPost, "/api/v1/auth/email-code", `{"email":"admin@example.com"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("request admin = %d", rec.Code)
	}
	e.waitMail(t, n, codeRe)
	if strings.Contains(e.log.String(), addr) {
		t.Errorf("mail sent to %s", addr)
	}
}

func TestEmailSignup(t *testing.T) {
	t.Run("creates an account", func(t *testing.T) {
		e := signupMailEnv(t, true)
		if rec := e.do(http.MethodPost, "/api/v1/auth/email-code", `{"email":"New.Comer+docs@Example.com"}`); rec.Code != http.StatusNoContent {
			t.Fatalf("request = %d %s", rec.Code, rec.Body)
		}
		code := e.waitMail(t, 1, codeRe)
		if rec := e.do(http.MethodPost, "/api/v1/auth/email-code/verify", `{"email":"new.comer+docs@example.com","code":"999999x"}`); rec.Code != http.StatusUnauthorized {
			t.Errorf("wrong code = %d", rec.Code)
		}
		rec := e.do(http.MethodPost, "/api/v1/auth/email-code/verify", `{"email":"new.comer+docs@example.com","code":"`+code+`"}`)
		if rec.Code != http.StatusOK || newSession(rec) == "" {
			t.Fatalf("verify = %d %s", rec.Code, rec.Body)
		}
		var u UserResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &u); err != nil {
			t.Fatal(err)
		}
		if u.Username != "new.comer" || !u.EmailVerified || u.HasPassword || u.IsAdmin || len(u.Roles) != 1 || u.Roles[0] != "user" {
			t.Errorf("user = %+v", u)
		}
		var method string
		if err := e.db.Reader().QueryRowContext(context.Background(), "SELECT method FROM sessions ORDER BY id DESC LIMIT 1").Scan(&method); err != nil || method != "email_code" {
			t.Errorf("session method = %q, %v", method, err)
		}
		// No password: password sign-in fails like a wrong password.
		if rec := e.do(http.MethodPost, "/api/v1/auth/login", `{"username":"new.comer","password":"anything-at-all"}`); rec.Code != http.StatusUnauthorized {
			t.Errorf("password login = %d %s", rec.Code, rec.Body)
		}
		// The next code for the address signs in (no second account).
		if rec := e.do(http.MethodPost, "/api/v1/auth/email-code", `{"email":"new.comer+docs@example.com"}`); rec.Code != http.StatusNoContent {
			t.Fatal(rec.Code)
		}
		code = e.waitMail(t, 2, codeRe)
		rec = e.do(http.MethodPost, "/api/v1/auth/email-code/verify", `{"email":"new.comer+docs@example.com","code":"`+code+`"}`)
		var again UserResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &again); err != nil || rec.Code != http.StatusOK || again.ID != u.ID {
			t.Errorf("second sign-in = %d %s", rec.Code, rec.Body)
		}
		// A second account from the same local part gets a suffix.
		if rec := e.do(http.MethodPost, "/api/v1/auth/email-code", `{"email":"new.comer@example.org"}`); rec.Code != http.StatusNoContent {
			t.Fatal(rec.Code)
		}
		code = e.waitMail(t, 3, codeRe)
		rec = e.do(http.MethodPost, "/api/v1/auth/email-code/verify", `{"email":"new.comer@example.org","code":"`+code+`"}`)
		var other UserResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &other); err != nil || other.Username != "new.comer-2" {
			t.Errorf("second account = %d %s", rec.Code, rec.Body)
		}
	})

	t.Run("unverified address gets nothing", func(t *testing.T) {
		e := signupMailEnv(t, true)
		ctx := context.Background()
		us := users.NewService(users.Config{DB: e.db, Hasher: e.svc.Hasher(), PasswordMinLength: 12})
		u, err := us.Create(ctx, users.CreateInput{Username: "ann", Email: "ann@example.com", Password: "a-long-password-1"})
		if err != nil {
			t.Fatal(err)
		}
		if err := e.db.Write.SetUserEmail(ctx, gen.SetUserEmailParams{Email: u.Email, Now: 2, ID: u.ID}); err != nil {
			t.Fatal(err)
		}
		noMailFor(t, e, "ann@example.com", 1)
		var n int
		if err := e.db.Reader().QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&n); err != nil || n != 2 {
			t.Errorf("users = %d, %v", n, err)
		}
	})

	t.Run("sign-up off", func(t *testing.T) {
		e := signupMailEnv(t, false)
		noMailFor(t, e, "stranger@example.com", 1)
	})

	t.Run("allowed domains", func(t *testing.T) {
		e := signupMailEnv(t, true, "example.org")
		noMailFor(t, e, "outsider@example.com", 1)
		if rec := e.do(http.MethodPost, "/api/v1/auth/email-code", `{"email":"insider@example.org"}`); rec.Code != http.StatusNoContent {
			t.Fatal(rec.Code)
		}
		e.waitMail(t, 2, codeRe)
		if !strings.Contains(e.log.String(), "insider@example.org") {
			t.Error("no mail to an allowed domain")
		}
	})
}

func TestSetFirstPassword(t *testing.T) {
	e := signupMailEnv(t, true)
	if rec := e.do(http.MethodPost, "/api/v1/auth/email-code", `{"email":"pat@example.com"}`); rec.Code != http.StatusNoContent {
		t.Fatal(rec.Code)
	}
	code := e.waitMail(t, 1, codeRe)
	rec := e.do(http.MethodPost, "/api/v1/auth/email-code/verify", `{"email":"pat@example.com","code":"`+code+`"}`)
	cookie := withCookie(newSession(rec))
	if !strings.Contains(e.do(http.MethodGet, "/api/v1/me", "", cookie).Body.String(), `"has_password":false`) {
		t.Fatal("new account has a password")
	}
	if rec := e.do(http.MethodPut, "/api/v1/me/password", `{"new_password":"a-long-password-1"}`, cookie); rec.Code != http.StatusNoContent {
		t.Fatalf("set first password = %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(e.do(http.MethodGet, "/api/v1/me", "", cookie).Body.String(), `"has_password":true`) {
		t.Error("has_password still false")
	}
	if rec := e.do(http.MethodPost, "/api/v1/auth/login", `{"username":"pat","password":"a-long-password-1"}`); rec.Code != http.StatusOK {
		t.Errorf("login = %d %s", rec.Code, rec.Body)
	}
	// From now on the current password is required.
	if rec := e.do(http.MethodPut, "/api/v1/me/password", `{"new_password":"another-password-2"}`, cookie); rec.Code != http.StatusBadRequest {
		t.Errorf("change without current = %d, want 400", rec.Code)
	}
}

// fakeMX answers MX lookups from a map and counts them.
type fakeMX struct {
	mu    sync.Mutex
	hosts map[string][]string
	calls map[string]int
}

func (f *fakeMX) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[name]++
	hosts, ok := f.hosts[name]
	if !ok {
		return nil, errors.New("no such host")
	}
	out := make([]*net.MX, len(hosts))
	for i, h := range hosts {
		out[i] = &net.MX{Host: h, Pref: uint16(i)}
	}
	return out, nil
}

func TestIsGoogleMX(t *testing.T) {
	for host, want := range map[string]bool{
		"aspmx.l.google.com.":        true,
		"ALT1.ASPMX.L.GOOGLE.COM.":   true,
		"gmail-smtp-in.l.google.com": true,
		"mx.googlemail.com.":         true,
		"google.com.evil.example.":   false,
		"notgoogle.com.":             false,
		"mx.example.com.":            false,
	} {
		if got := isGoogleMX(host); got != want {
			t.Errorf("isGoogleMX(%q) = %v, want %v", host, got, want)
		}
	}
}

func TestEmailStart(t *testing.T) {
	op := newFakeOIDC(t)
	mx := &fakeMX{calls: map[string]int{}, hosts: map[string][]string{
		"corp.example":  {"aspmx.l.google.com.", "alt1.aspmx.l.google.com."},
		"other.example": {"mx.other.example."},
	}}
	newEnv := func(t *testing.T, methods ...string) *mailEnv {
		return newMailEnvWith(t, func(c *config.Config, d *Deps) {
			c.Auth.Methods = methods
			d.Google = op.provider(t)
			d.MX = mx
		})
	}
	start := func(t *testing.T, e *mailEnv, email string) (int, string) {
		t.Helper()
		rec := e.do(http.MethodPost, "/api/v1/auth/email/start", `{"email":"`+email+`"}`)
		var res EmailStartResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &res)
		return rec.Code, res.Next
	}

	all := newEnv(t, config.MethodPassword, config.MethodEmailCode, config.MethodGoogle)
	for _, tc := range []struct {
		email, want string
		code        int
	}{
		{"someone@gmail.com", "google", http.StatusOK},
		{"someone@GoogleMail.com", "google", http.StatusOK},
		{"boss@corp.example", "google", http.StatusOK},
		{"x@other.example", "code", http.StatusOK},
		{"x@failing.example", "code", http.StatusOK},
		{"no-at-sign", "", http.StatusBadRequest},
	} {
		code, next := start(t, all, tc.email)
		if code != tc.code || next != tc.want {
			t.Errorf("%s: = %d %q, want %d %q", tc.email, code, next, tc.code, tc.want)
		}
	}
	// Cached per domain.
	start(t, all, "other@corp.example")
	if n := mx.calls["corp.example"]; n != 1 {
		t.Errorf("corp.example looked up %d times, want 1", n)
	}

	if _, next := start(t, newEnv(t, config.MethodPassword, config.MethodEmailCode), "a@gmail.com"); next != "code" {
		t.Errorf("without google: %q, want code", next)
	}
	if _, next := start(t, newEnv(t, config.MethodPassword), "a@gmail.com"); next != "none" {
		t.Errorf("password only: %q, want none", next)
	}
}
