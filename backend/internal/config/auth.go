package config

import (
	"fmt"
	"net/mail"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Sign-in methods (BEDOCU_AUTH_METHODS), decided 2026-12-13: chosen only
// through env, never stored in the database.
const (
	MethodPassword  = "password"
	MethodEmailCode = "email_code"
	MethodMagicLink = "magic_link"
	MethodPasskey   = "passkey"
	MethodGoogle    = "google"
)

// AuthMethods are the known sign-in methods in the order the login page
// shows them.
var AuthMethods = []string{
	MethodPassword, MethodEmailCode, MethodMagicLink, MethodPasskey, MethodGoogle,
}

// MethodsNone is the BEDOCU_AUTH_METHODS value that turns every method off
// (an empty value means "not set", i.e. the default).
const MethodsNone = "none"

// MinSecretKeyLen is the shortest BEDOCU_SECRET_KEY accepted.
const MinSecretKeyLen = 32

// MailTLSModes are the BEDOCU_SMTP_TLS values.
var MailTLSModes = []string{"starttls", "tls", "none"}

// Mail is the outgoing SMTP server (env only). Without a host and without
// Dev, no mail is sent and the email sign-in methods are unavailable.
type Mail struct {
	Host     string // BEDOCU_SMTP_HOST
	Port     int    // BEDOCU_SMTP_PORT
	User     string // BEDOCU_SMTP_USER
	Password string // BEDOCU_SMTP_PASSWORD / _PASSWORD_FILE
	From     string // BEDOCU_SMTP_FROM: "bedocu <docs@example.com>"
	TLS      string // BEDOCU_SMTP_TLS: starttls|tls|none
	// Dev logs mails instead of sending them (BEDOCU_MAIL_DEV).
	Dev bool
}

// Enabled reports whether mail can be delivered (SMTP or dev mode).
func (m Mail) Enabled() bool { return m.Host != "" || m.Dev }

// OAuthApp is the Google OAuth client (env only). GitHub and other OpenID
// Connect providers are added in the GUI (SSO providers).
type OAuthApp struct {
	ClientID     string
	ClientSecret string
}

// MethodEnabled reports whether a sign-in method is listed in
// BEDOCU_AUTH_METHODS.
func (a Auth) MethodEnabled(m string) bool { return slices.Contains(a.Methods, m) }

// parseMethods reads BEDOCU_AUTH_METHODS: a comma list, case-insensitive,
// duplicates dropped, or "none".
func parseMethods(v string) ([]string, error) {
	items := splitList(strings.ToLower(v))
	if len(items) == 1 && items[0] == MethodsNone {
		return []string{}, nil
	}
	var out, bad []string
	for _, m := range items {
		switch {
		case !slices.Contains(AuthMethods, m):
			bad = append(bad, m)
		case !slices.Contains(out, m):
			out = append(out, m)
		}
	}
	if len(bad) > 0 {
		return nil, fmt.Errorf("unknown method %s (use %s, or %s)", strings.Join(bad, ", "), strings.Join(AuthMethods, ","), MethodsNone)
	}
	// Keep the login page order regardless of how they were listed.
	slices.SortFunc(out, func(x, y string) int {
		return slices.Index(AuthMethods, x) - slices.Index(AuthMethods, y)
	})
	return out, nil
}

// lowerList is splitList with every item lowercased.
func lowerList(v string) []string { return splitList(strings.ToLower(v)) }

// validateAuth checks the sign-in methods and the settings each one needs.
func (c *Config) validateAuth() []string {
	var p []string
	add := func(format string, args ...any) { p = append(p, fmt.Sprintf(format, args...)) }
	a, m := &c.Auth, &c.Mail

	ttl := func(name string, d time.Duration) {
		if d < time.Minute || d > time.Hour {
			add("%s must be between 1m and 1h (got %s)", name, d)
		}
	}
	if a.Signup && !a.MethodEnabled(MethodPassword) && !a.MethodEnabled(MethodEmailCode) && !a.MethodEnabled(MethodGoogle) {
		add("BEDOCU_AUTH_SIGNUP needs password, email_code or google in BEDOCU_AUTH_METHODS")
	}
	if a.SecretKey != "" && utf8.RuneCountInString(a.SecretKey) < MinSecretKeyLen {
		add("BEDOCU_SECRET_KEY must be at least %d characters (generate one with: openssl rand -base64 48)", MinSecretKeyLen)
	}
	ttl("BEDOCU_AUTH_CODE_TTL", a.CodeTTL)
	ttl("BEDOCU_AUTH_MAGIC_LINK_TTL", a.MagicLinkTTL)
	for _, d := range a.AllowedDomains {
		if strings.ContainsAny(d, "@/ ") || !strings.Contains(d, ".") {
			add("BEDOCU_AUTH_ALLOWED_DOMAINS: invalid domain %q", d)
		}
	}

	// Mail.
	if !slices.Contains(MailTLSModes, m.TLS) {
		add("BEDOCU_SMTP_TLS must be one of %s (got %q)", strings.Join(MailTLSModes, "|"), m.TLS)
	}
	if m.Port < 1 || m.Port > 65535 {
		add("BEDOCU_SMTP_PORT must be between 1 and 65535 (got %d)", m.Port)
	}
	if m.Host != "" || m.Dev {
		if m.From == "" {
			add("BEDOCU_SMTP_FROM must be set when mail is on (BEDOCU_SMTP_HOST or BEDOCU_MAIL_DEV)")
		} else if _, err := mail.ParseAddress(m.From); err != nil {
			add("BEDOCU_SMTP_FROM: invalid address %q", m.From)
		}
	}
	if m.Password != "" && m.User == "" {
		add("BEDOCU_SMTP_USER must be set when BEDOCU_SMTP_PASSWORD is set")
	}

	for _, method := range a.Methods {
		switch method {
		case MethodEmailCode, MethodMagicLink:
			if !m.Enabled() {
				add("BEDOCU_AUTH_METHODS: %s needs mail: set BEDOCU_SMTP_HOST (or BEDOCU_MAIL_DEV=true)", method)
			}
		case MethodPasskey:
			if u, err := url.Parse(c.Server.BaseURL); err == nil && u.Scheme != "https" && u.Hostname() != "localhost" {
				add("BEDOCU_AUTH_METHODS: passkey needs BEDOCU_BASE_URL on https (or http://localhost), got %q", c.Server.BaseURL)
			}
		case MethodGoogle:
			if a.Google.ClientID == "" || a.Google.ClientSecret == "" {
				add("BEDOCU_AUTH_METHODS: google needs BEDOCU_GOOGLE_CLIENT_ID and BEDOCU_GOOGLE_CLIENT_SECRET")
			}
		}
	}
	return p
}
