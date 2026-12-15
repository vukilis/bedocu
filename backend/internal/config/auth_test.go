package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestLoadAuth(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("s3cret\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	keyFile := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(keyFile, []byte(strings.Repeat("k", 40)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	c, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c.Auth.Methods, []string{MethodPassword}) {
		t.Errorf("default methods = %v, want [password]", c.Auth.Methods)
	}
	if c.Mail.Enabled() {
		t.Error("mail enabled without SMTP host or dev mode")
	}

	c, err = Load(env(map[string]string{
		"BEDOCU_AUTH_METHODS":              "Google, password,magic_link,google",
		"BEDOCU_AUTH_CODE_TTL":             "5m",
		"BEDOCU_AUTH_ALLOWED_DOMAINS":      "Example.COM, corp.example.org",
		"BEDOCU_SMTP_HOST":                 "smtp.example.com",
		"BEDOCU_SMTP_USER":                 "docs",
		"BEDOCU_SMTP_PASSWORD":             " pass ",
		"BEDOCU_SMTP_FROM":                 "bedocu <docs@example.com>",
		"BEDOCU_GOOGLE_CLIENT_ID":          "g",
		"BEDOCU_GOOGLE_CLIENT_SECRET_FILE": secret,
		"BEDOCU_SECRET_KEY_FILE":           keyFile,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{MethodPassword, MethodMagicLink, MethodGoogle}; !reflect.DeepEqual(c.Auth.Methods, want) {
		t.Errorf("methods = %v, want %v (login page order, no duplicates)", c.Auth.Methods, want)
	}
	if c.Auth.CodeTTL != 5*time.Minute || c.Auth.MagicLinkTTL != 15*time.Minute {
		t.Errorf("TTLs = %s, %s", c.Auth.CodeTTL, c.Auth.MagicLinkTTL)
	}
	if !reflect.DeepEqual(c.Auth.AllowedDomains, []string{"example.com", "corp.example.org"}) {
		t.Errorf("allowed domains = %v", c.Auth.AllowedDomains)
	}
	if c.Mail.Password != " pass " {
		t.Errorf("SMTP password trimmed: %q", c.Mail.Password)
	}
	if c.Auth.Google.ClientID != "g" || c.Auth.Google.ClientSecret != "s3cret" {
		t.Errorf("google = %+v", c.Auth.Google)
	}
	if c.Auth.SecretKey != strings.Repeat("k", 40) {
		t.Errorf("secret key = %q", c.Auth.SecretKey)
	}
	if !c.Auth.MethodEnabled(MethodGoogle) || c.Auth.MethodEnabled(MethodPasskey) {
		t.Error("MethodEnabled is wrong")
	}

	c, err = Load(env(map[string]string{"BEDOCU_AUTH_METHODS": "None"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Auth.Methods) != 0 {
		t.Errorf("none → %v, want no methods", c.Auth.Methods)
	}

	// Dev mode stands in for SMTP.
	if _, err := Load(env(map[string]string{
		"BEDOCU_AUTH_METHODS": "email_code", "BEDOCU_MAIL_DEV": "true", "BEDOCU_SMTP_FROM": "docs@example.com",
	})); err != nil {
		t.Errorf("email_code with dev mail: %v", err)
	}
	// Passkeys on http://localhost are fine.
	if _, err := Load(env(map[string]string{"BEDOCU_AUTH_METHODS": "passkey"})); err != nil {
		t.Errorf("passkey on localhost: %v", err)
	}
}

func TestLoadAuthErrors(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"unknown method", map[string]string{"BEDOCU_AUTH_METHODS": "password,ldap"}, "unknown method ldap"},
		{"none with others", map[string]string{"BEDOCU_AUTH_METHODS": "none,password"}, "unknown method none"},
		{"email without mail", map[string]string{"BEDOCU_AUTH_METHODS": "email_code"}, "email_code needs mail"},
		{"magic link without mail", map[string]string{"BEDOCU_AUTH_METHODS": "magic_link"}, "magic_link needs mail"},
		{"mail without from", map[string]string{"BEDOCU_SMTP_HOST": "smtp.example.com"}, "BEDOCU_SMTP_FROM must be set"},
		{"bad from", map[string]string{"BEDOCU_MAIL_DEV": "true", "BEDOCU_SMTP_FROM": "nope"}, "BEDOCU_SMTP_FROM: invalid address"},
		{"bad tls", map[string]string{"BEDOCU_SMTP_TLS": "ssl"}, "BEDOCU_SMTP_TLS must be one of"},
		{"password without user", map[string]string{"BEDOCU_SMTP_PASSWORD": "x"}, "BEDOCU_SMTP_USER must be set"},
		{"code ttl too long", map[string]string{"BEDOCU_AUTH_CODE_TTL": "2h"}, "BEDOCU_AUTH_CODE_TTL must be between 1m and 1h"},
		{"bad domain", map[string]string{"BEDOCU_AUTH_ALLOWED_DOMAINS": "user@example.com"}, "invalid domain"},
		{"passkey on http", map[string]string{"BEDOCU_AUTH_METHODS": "passkey", "BEDOCU_BASE_URL": "http://docs.example.com"}, "passkey needs BEDOCU_BASE_URL on https"},
		{"google without secret", map[string]string{"BEDOCU_AUTH_METHODS": "google", "BEDOCU_GOOGLE_CLIENT_ID": "x"}, "google needs"},
		{"signup without a method", map[string]string{"BEDOCU_AUTH_SIGNUP": "true", "BEDOCU_AUTH_METHODS": "none"}, "BEDOCU_AUTH_SIGNUP needs"},
		{"signup with magic link only", map[string]string{
			"BEDOCU_AUTH_SIGNUP": "true", "BEDOCU_AUTH_METHODS": "magic_link", "BEDOCU_MAIL_DEV": "true", "BEDOCU_SMTP_FROM": "a@example.com",
		}, "BEDOCU_AUTH_SIGNUP needs password, email_code or google"},
		// Never released env methods (decided 2026-12-14): GUI SSO providers instead.
		{"oidc method", map[string]string{"BEDOCU_AUTH_METHODS": "password,oidc"}, "unknown method oidc"},
		{"github method", map[string]string{"BEDOCU_AUTH_METHODS": "github"}, "unknown method github"},
		{"missing secret file", map[string]string{"BEDOCU_GOOGLE_CLIENT_SECRET_FILE": "/nonexistent/s"}, "BEDOCU_GOOGLE_CLIENT_SECRET_FILE: read secret file"},
		{"short secret key", map[string]string{"BEDOCU_SECRET_KEY": "too-short"}, "BEDOCU_SECRET_KEY must be at least 32 characters"},
	}
	for _, ok := range []map[string]string{
		{"BEDOCU_AUTH_SIGNUP": "true", "BEDOCU_AUTH_METHODS": "email_code", "BEDOCU_MAIL_DEV": "true", "BEDOCU_SMTP_FROM": "a@example.com"},
		{"BEDOCU_AUTH_SIGNUP": "true", "BEDOCU_AUTH_METHODS": "google", "BEDOCU_GOOGLE_CLIENT_ID": "x", "BEDOCU_GOOGLE_CLIENT_SECRET": "y"},
	} {
		if _, err := Load(env(ok)); err != nil {
			t.Errorf("signup with %s: %v", ok["BEDOCU_AUTH_METHODS"], err)
		}
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(env(tt.env))
			if err == nil {
				t.Fatal("Load succeeded, want error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q does not contain %q", err, tt.want)
			}
		})
	}
}
