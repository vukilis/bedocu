package ssoproviders

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// OpenID Connect discovery for the oidc template (decided 2026-12-14): the
// admin enters an issuer and the form gets the endpoints from its
// .well-known/openid-configuration. The issuer itself is not stored; the
// sign-in flow stays the userinfo one.

const (
	discoveryTimeout = 10 * time.Second
	maxDiscoveryBody = 1 << 20
)

// ErrDiscovery wraps a failed fetch or an unusable discovery document.
var ErrDiscovery = errors.New("openid discovery failed")

// Endpoints are the OAuth 2.0 endpoints an issuer publishes.
type Endpoints struct {
	AuthURL     string
	TokenURL    string
	UserinfoURL string
}

// Discover fetches <issuer>/.well-known/openid-configuration. Errors:
// *InvalidError (issuer not an allowed URL, no userinfo endpoint) or
// ErrDiscovery (fetch, status, JSON, issuer mismatch, bad endpoint URLs).
func (s *Service) Discover(ctx context.Context, issuer string) (Endpoints, error) {
	issuer = strings.TrimSpace(issuer)
	if err := checkURL(issuer); err != nil {
		return Endpoints{}, invalid("issuer", "issuer %s", err)
	}
	issuer = strings.TrimRight(issuer, "/")

	ctx, cancel := context.WithTimeout(ctx, discoveryTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, issuer+"/.well-known/openid-configuration", nil)
	if err != nil {
		return Endpoints{}, fmt.Errorf("%w: %w", ErrDiscovery, err)
	}
	req.Header.Set("Accept", "application/json")
	res, err := s.cfg.HTTPClient.Do(req)
	if err != nil {
		return Endpoints{}, fmt.Errorf("%w: %w", ErrDiscovery, err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return Endpoints{}, fmt.Errorf("%w: the issuer answered %s", ErrDiscovery, res.Status)
	}
	var doc struct {
		Issuer   string `json:"issuer"`
		Auth     string `json:"authorization_endpoint"`
		Token    string `json:"token_endpoint"`
		Userinfo string `json:"userinfo_endpoint"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxDiscoveryBody)).Decode(&doc); err != nil {
		return Endpoints{}, fmt.Errorf("%w: invalid discovery document: %w", ErrDiscovery, err)
	}
	if strings.TrimRight(doc.Issuer, "/") != issuer {
		return Endpoints{}, fmt.Errorf("%w: the document names issuer %q, not %q", ErrDiscovery, doc.Issuer, issuer)
	}
	if doc.Userinfo == "" {
		return Endpoints{}, invalid("issuer", "the issuer publishes no userinfo endpoint, which sign-in needs")
	}
	for _, e := range []struct{ name, url string }{
		{"authorization_endpoint", doc.Auth}, {"token_endpoint", doc.Token}, {"userinfo_endpoint", doc.Userinfo},
	} {
		if err := checkURL(e.url); err != nil {
			return Endpoints{}, fmt.Errorf("%w: %s %w", ErrDiscovery, e.name, err)
		}
	}
	return Endpoints{AuthURL: doc.Auth, TokenURL: doc.Token, UserinfoURL: doc.Userinfo}, nil
}
