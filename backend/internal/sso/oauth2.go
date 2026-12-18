// Package sso signs users in through an external OAuth 2.0 provider (SSO
// providers from the GUI or .env): authorization code with PKCE and state,
// the identity read from the userinfo endpoint.
package sso

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"

	"golang.org/x/oauth2"
)

// OAuth2Provider is a plain OAuth 2.0 provider (SSO providers added in the
// GUI): authorization code with PKCE (S256) and state; the identity comes
// from the userinfo endpoint, fetched with the access token (no ID token).

// GitHubEmailsURL lists a GitHub user's addresses (template github).
const GitHubEmailsURL = "https://api.github.com/user/emails"

// maxUserinfoBytes bounds a userinfo (or emails) answer.
const maxUserinfoBytes = 1 << 20

// MaxLoginHintLen bounds a login_hint (an email address).
const MaxLoginHintLen = 320

// Claims are the user fields a provider confirmed.
type Claims struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
	// Username is the provider's login name ("" when it has none).
	Username string
	// Groups are the user's groups from Fields.Groups; GroupsPresent is
	// false when that field is off or missing from userinfo (no sync).
	Groups        []string
	GroupsPresent bool
}

// NewVerifier returns a fresh PKCE code verifier.
func NewVerifier() string { return oauth2.GenerateVerifier() }

// Fields maps userinfo JSON keys (top level) to the claims bedocu uses.
type Fields struct {
	Subject       string // required
	Username      string
	Email         string
	DisplayName   string
	EmailVerified string // "" = TrustEmail decides
	Groups        string // "" = no group sync
}

// OAuth2Config describes one OAuth 2.0 provider.
type OAuth2Config struct {
	Name         string // for logs
	ClientID     string
	ClientSecret string
	RedirectURL  string
	AuthURL      string
	TokenURL     string
	UserinfoURL  string
	Scopes       []string
	Fields       Fields
	// TrustEmail: the provider's email counts as verified when
	// Fields.EmailVerified is empty.
	TrustEmail bool
	// GitHubEmails reads the primary verified address from
	// GitHubEmailsURL (template github).
	GitHubEmails bool
	// GoogleParams adds prompt=select_account and the login hint to the
	// authorization URL (template google).
	GoogleParams bool
	// GitHubEmailsURL overrides GitHubEmailsURL (tests); "" = the default.
	GitHubEmailsURL string
	// HTTPClient talks to the provider; nil = a client with a 15 s timeout.
	HTTPClient *http.Client
}

// OAuth2Provider signs users in through one OAuth 2.0 provider.
type OAuth2Provider struct {
	cfg   OAuth2Config
	oauth *oauth2.Config
}

// NewOAuth2 returns a provider; nothing is fetched.
func NewOAuth2(cfg OAuth2Config) *OAuth2Provider {
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 15 * time.Second}
	}
	if cfg.GitHubEmailsURL == "" {
		cfg.GitHubEmailsURL = GitHubEmailsURL
	}
	return &OAuth2Provider{cfg: cfg, oauth: &oauth2.Config{
		ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret, RedirectURL: cfg.RedirectURL,
		Endpoint: oauth2.Endpoint{AuthURL: cfg.AuthURL, TokenURL: cfg.TokenURL},
		Scopes:   cfg.Scopes,
	}}
}

// AuthURL is the provider's authorization URL (PKCE S256 and state). With
// GoogleParams it also asks Google to show the account chooser and
// prefills loginHint ("" = none); other providers ignore loginHint.
func (p *OAuth2Provider) AuthURL(state, verifier, loginHint string) string {
	opts := []oauth2.AuthCodeOption{oauth2.S256ChallengeOption(verifier)}
	if p.cfg.GoogleParams {
		opts = append(opts, oauth2.SetAuthURLParam("prompt", "select_account"))
		if h := strings.TrimSpace(loginHint); h != "" && len(h) <= MaxLoginHintLen {
			opts = append(opts, oauth2.SetAuthURLParam("login_hint", h))
		}
	}
	return p.oauth.AuthCodeURL(state, opts...)
}

// Exchange trades an authorization code for an access token and reads the
// user from the userinfo endpoint (and, for GitHub, the emails endpoint).
func (p *OAuth2Provider) Exchange(ctx context.Context, code, verifier string) (Claims, error) {
	tok, err := p.oauth.Exchange(context.WithValue(ctx, oauth2.HTTPClient, p.cfg.HTTPClient), code, oauth2.VerifierOption(verifier))
	if err != nil {
		return Claims{}, fmt.Errorf("exchange code: %w", err)
	}
	if tok.AccessToken == "" {
		return Claims{}, errors.New("no access token in the token response")
	}
	var info map[string]any
	if err := p.getJSON(ctx, p.cfg.UserinfoURL, tok.AccessToken, &info); err != nil {
		return Claims{}, fmt.Errorf("userinfo: %w", err)
	}
	f := p.cfg.Fields
	c := Claims{
		Subject:  scalar(info[f.Subject]),
		Username: scalar(info[f.Username]),
		Email:    strings.TrimSpace(scalar(info[f.Email])),
		Name:     strings.TrimSpace(scalar(info[f.DisplayName])),
	}
	if c.Subject == "" {
		return Claims{}, fmt.Errorf("userinfo has no %q", f.Subject)
	}
	if f.EmailVerified != "" {
		c.EmailVerified = truthy(info[f.EmailVerified])
	} else {
		c.EmailVerified = p.cfg.TrustEmail
	}
	if p.cfg.GitHubEmails {
		c.Email, c.EmailVerified = p.githubEmail(ctx, tok.AccessToken, c.Email)
	}
	if c.Email == "" {
		c.EmailVerified = false
	}
	if c.Name == "" {
		c.Name = c.Username
	}
	if f.Groups != "" {
		if v, ok := info[f.Groups]; ok && v != nil {
			c.Groups, c.GroupsPresent = ParseGroups(v)
		}
	}
	return c, nil
}

// MaxGroups bounds how many groups a claim may carry (longer lists are cut).
const MaxGroups = 1000

// ParseGroups reads a groups claim: a JSON array of strings (other items
// skipped) or a string separated by commas or whitespace. Names are trimmed;
// empty ones and repeats (case-insensitive) dropped. ok is false for any
// other JSON type (the claim counts as missing).
func ParseGroups(v any) (groups []string, ok bool) {
	var raw []string
	switch t := v.(type) {
	case []any:
		for _, it := range t {
			if s, isStr := it.(string); isStr {
				raw = append(raw, s)
			}
		}
	case string:
		raw = strings.FieldsFunc(t, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
	default:
		return nil, false
	}
	seen := make(map[string]bool, len(raw))
	groups = make([]string, 0, len(raw))
	for _, g := range raw {
		g = strings.TrimSpace(g)
		k := strings.ToLower(g)
		if g == "" || seen[k] {
			continue
		}
		seen[k] = true
		groups = append(groups, g)
		if len(groups) == MaxGroups {
			break
		}
	}
	return groups, true
}

// githubEmail is the primary verified address from GitHub's emails
// endpoint; when there is none (or the call fails, e.g. without the
// user:email scope) the userinfo address, unverified.
func (p *OAuth2Provider) githubEmail(ctx context.Context, token, fallback string) (string, bool) {
	var list []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	if err := p.getJSON(ctx, p.cfg.GitHubEmailsURL, token, &list); err == nil {
		for _, e := range list {
			if e.Primary && e.Verified && e.Email != "" {
				return e.Email, true
			}
		}
	}
	return fallback, false
}

// getJSON GETs url with the bearer token and decodes the JSON answer
// (numbers kept as json.Number).
func (p *OAuth2Provider) getJSON(ctx context.Context, url, token string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	res, err := p.cfg.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, maxUserinfoBytes))
		return fmt.Errorf("status %d", res.StatusCode)
	}
	dec := json.NewDecoder(io.LimitReader(res.Body, maxUserinfoBytes))
	dec.UseNumber()
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("decode: %w", err)
	}
	return nil
}

// scalar turns a JSON string or number into a string ("" otherwise).
func scalar(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	}
	return ""
}

// truthy reads an email_verified value: true or "true".
func truthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return strings.EqualFold(x, "true")
	}
	return false
}
