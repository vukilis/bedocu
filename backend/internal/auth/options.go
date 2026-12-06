// Package auth implements password hashing, server-side sessions, the session
// and CSRF middleware, login rate limiting, and session metadata (client IP,
// user agent, GeoIP). It does not depend on internal/config: the caller maps
// the application config to Options.
package auth

import (
	"fmt"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// CookieName is the name of the session cookie.
const CookieName = "bedocu_session"

// Options configures the auth package.
type Options struct {
	SessionTTL         time.Duration  // absolute session lifetime
	IdleTimeout        time.Duration  // session expires after this long without activity
	MaxSessionsPerUser int            // oldest sessions are evicted beyond this; <= 0 means unlimited
	CookieSecure       bool           // set the Secure flag on the session cookie
	PasswordMinLength  int            // minimum password length in characters
	LoginMaxAttempts   int            // failed login attempts per LoginWindow, per IP and per username
	LoginWindow        time.Duration  // rate-limit window; 0 means 15 minutes
	TrustedProxies     []netip.Prefix // proxies whose X-Forwarded-For / X-Real-IP headers are honored
	BaseURL            string         // public base URL; its origin is accepted by the CSRF guard
}

// DefaultOptions returns the defaults from the config reference.
func DefaultOptions() Options {
	return Options{
		SessionTTL:         720 * time.Hour,
		IdleTimeout:        168 * time.Hour,
		MaxSessionsPerUser: 10,
		PasswordMinLength:  12,
		LoginMaxAttempts:   5,
		LoginWindow:        LoginWindow,
		BaseURL:            "http://localhost:8080",
	}
}

// ParseTrustedProxies parses a list of CIDRs or bare IPs (a bare IP becomes a
// single-host prefix). Empty entries are ignored.
func ParseTrustedProxies(list []string) ([]netip.Prefix, error) {
	out := make([]netip.Prefix, 0, len(list))
	for _, s := range list {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if strings.Contains(s, "/") {
			p, err := netip.ParsePrefix(s)
			if err != nil {
				return nil, fmt.Errorf("trusted proxy %q: %w", s, err)
			}
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(s)
		if err != nil {
			return nil, fmt.Errorf("trusted proxy %q: %w", s, err)
		}
		a = a.Unmap()
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	return out, nil
}

// baseOrigin returns "scheme://host" of the base URL in lower case, or "" if
// it cannot be parsed.
func baseOrigin(baseURL string) string {
	if baseURL == "" {
		return ""
	}
	u, err := url.Parse(baseURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Scheme + "://" + u.Host)
}
