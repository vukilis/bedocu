package httpapi

import (
	"context"
	"net"
	"strings"
	"sync"
	"time"
)

// Google-hosted mail detection for "Continue with email" (v5.0.0): an
// address is Google's when its domain is gmail.com / googlemail.com or its
// MX records point to Google. Only the domain is ever looked up or logged.

// MXResolver looks up MX records (*net.Resolver; tests fake it).
type MXResolver interface {
	LookupMX(ctx context.Context, name string) ([]*net.MX, error)
}

const (
	mxTimeout    = 2 * time.Second
	mxCacheTTL   = time.Hour
	mxCacheLimit = 10_000
)

type mxEntry struct {
	google  bool
	expires time.Time
}

// googleDomains answers whether a domain's mail is hosted by Google,
// caching each answer (failures included) for mxCacheTTL.
type googleDomains struct {
	resolver MXResolver
	now      func() time.Time

	mu    sync.Mutex
	cache map[string]mxEntry
}

func newGoogleDomains(r MXResolver) *googleDomains {
	if r == nil {
		r = net.DefaultResolver
	}
	return &googleDomains{resolver: r, now: time.Now, cache: map[string]mxEntry{}}
}

// isGoogleMX reports whether an MX host belongs to Google.
func isGoogleMX(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(host), ".")
	return strings.HasSuffix(h, ".google.com") || strings.HasSuffix(h, ".googlemail.com") ||
		h == "google.com" || h == "googlemail.com"
}

// isGoogle reports whether domain's mail is Google's; a failed lookup means
// no.
func (g *googleDomains) isGoogle(ctx context.Context, domain string) bool {
	domain = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(domain)), ".")
	switch domain {
	case "":
		return false
	case "gmail.com", "googlemail.com":
		return true
	}
	now := g.now()
	g.mu.Lock()
	e, ok := g.cache[domain]
	g.mu.Unlock()
	if ok && now.Before(e.expires) {
		return e.google
	}
	ctx, cancel := context.WithTimeout(ctx, mxTimeout)
	defer cancel()
	google := false
	if mxs, err := g.resolver.LookupMX(ctx, domain); err == nil {
		for _, mx := range mxs {
			if isGoogleMX(mx.Host) {
				google = true
				break
			}
		}
	}
	g.mu.Lock()
	if len(g.cache) >= mxCacheLimit {
		for k, v := range g.cache {
			if !now.Before(v.expires) {
				delete(g.cache, k)
			}
		}
		if len(g.cache) >= mxCacheLimit {
			clear(g.cache)
		}
	}
	g.cache[domain] = mxEntry{google: google, expires: now.Add(mxCacheTTL)}
	g.mu.Unlock()
	return google
}

// emailDomain is the part after the last '@' ("" when there is none).
func emailDomain(email string) string {
	i := strings.LastIndexByte(email, '@')
	if i <= 0 || i == len(email)-1 {
		return ""
	}
	return strings.ToLower(email[i+1:])
}
