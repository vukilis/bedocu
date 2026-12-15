// Package sso signs users in through an external OpenID Connect provider
// (Google in v5.0.0). Discovery is lazy: it runs on first use, never at
// startup, and a failure only makes the provider unavailable until a retry
// succeeds.
package sso

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// GoogleIssuer is Google's OpenID Connect issuer.
const GoogleIssuer = "https://accounts.google.com"

const (
	// discoveryTimeout bounds one discovery attempt.
	discoveryTimeout = 10 * time.Second
	// defaultRetry is the wait after a failed discovery before the next try.
	defaultRetry = time.Minute
)

// ErrUnavailable: discovery failed (see Status for the cause).
var ErrUnavailable = errors.New("provider unavailable")

// Config describes one provider.
type Config struct {
	Name         string // for logs, e.g. "google"
	Issuer       string
	ClientID     string
	ClientSecret string
	RedirectURL  string
	Scopes       []string // nil = openid, email, profile
	// HTTPClient talks to the provider; nil = a client with a 15 s timeout.
	HTTPClient *http.Client
	// RetryAfter is the wait after a failed discovery; 0 = 1 minute.
	RetryAfter time.Duration
	Logger     *slog.Logger     // nil = slog.Default()
	Now        func() time.Time // nil = time.Now
}

// Claims are the verified ID token claims bedocu uses.
type Claims struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
	// Username is the provider's login name (OAuth2Provider only; "" for
	// Google).
	Username string
}

// Provider is a lazily discovered OpenID Connect provider.
type Provider struct {
	cfg Config

	dmu sync.Mutex // serializes discovery

	mu       sync.Mutex
	oauth    *oauth2.Config
	verifier *oidc.IDTokenVerifier
	lastErr  error
	lastTry  time.Time
	trying   bool
}

// New returns a provider; nothing is fetched yet.
func New(cfg Config) *Provider {
	if cfg.Scopes == nil {
		cfg.Scopes = []string{oidc.ScopeOpenID, "email", "profile"}
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 15 * time.Second}
	}
	if cfg.RetryAfter <= 0 {
		cfg.RetryAfter = defaultRetry
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Provider{cfg: cfg}
}

// Status reports whether discovery succeeded (ready) and the last
// discovery error (nil while it never failed or after a success).
func (p *Provider) Status() (ready bool, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.oauth != nil, p.lastErr
}

// Available reports whether the login page may offer the provider: true
// once discovered or before the first try (which it starts in the
// background); false after a failure, starting a background retry when one
// is due.
func (p *Provider) Available() bool {
	p.mu.Lock()
	ready, failed := p.oauth != nil, p.lastErr != nil
	due := !failed || p.cfg.Now().Sub(p.lastTry) >= p.cfg.RetryAfter
	kick := !ready && due && !p.trying
	if kick {
		p.trying = true
	}
	p.mu.Unlock()
	if kick {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), discoveryTimeout)
			defer cancel()
			_ = p.ensure(ctx)
			p.mu.Lock()
			p.trying = false
			p.mu.Unlock()
		}()
	}
	return ready || !failed
}

func (p *Provider) ctx(ctx context.Context) context.Context {
	return oidc.ClientContext(ctx, p.cfg.HTTPClient)
}

// ensure runs discovery unless it succeeded already; after a failure it
// retries only once RetryAfter has passed (else ErrUnavailable).
func (p *Provider) ensure(ctx context.Context) error {
	p.dmu.Lock()
	defer p.dmu.Unlock()
	p.mu.Lock()
	switch {
	case p.oauth != nil:
		p.mu.Unlock()
		return nil
	case p.lastErr != nil && p.cfg.Now().Sub(p.lastTry) < p.cfg.RetryAfter:
		p.mu.Unlock()
		return ErrUnavailable
	}
	p.lastTry = p.cfg.Now()
	p.mu.Unlock()

	dctx, cancel := context.WithTimeout(ctx, discoveryTimeout)
	defer cancel()
	prov, err := oidc.NewProvider(p.ctx(dctx), p.cfg.Issuer)
	p.mu.Lock()
	defer p.mu.Unlock()
	if err != nil {
		p.lastErr = fmt.Errorf("discovery of %s: %w", p.cfg.Issuer, err)
		p.cfg.Logger.ErrorContext(ctx, "sign-in provider unavailable", "provider", p.cfg.Name, "err", p.lastErr)
		return ErrUnavailable
	}
	p.lastErr = nil
	p.oauth = &oauth2.Config{
		ClientID: p.cfg.ClientID, ClientSecret: p.cfg.ClientSecret, RedirectURL: p.cfg.RedirectURL,
		Endpoint: prov.Endpoint(), Scopes: p.cfg.Scopes,
	}
	p.verifier = prov.Verifier(&oidc.Config{ClientID: p.cfg.ClientID})
	p.cfg.Logger.InfoContext(ctx, "sign-in provider discovered", "provider", p.cfg.Name)
	return nil
}

// AuthRequest is one authorization redirect.
type AuthRequest struct {
	State     string
	Nonce     string
	Verifier  string // PKCE verifier (oauth2.GenerateVerifier)
	LoginHint string // "" = none
}

// AuthURL is the provider's authorization URL (PKCE S256, nonce,
// prompt=select_account). Errors: ErrUnavailable.
func (p *Provider) AuthURL(ctx context.Context, req AuthRequest) (string, error) {
	if err := p.ensure(ctx); err != nil {
		return "", err
	}
	opts := []oauth2.AuthCodeOption{
		oauth2.S256ChallengeOption(req.Verifier), oidc.Nonce(req.Nonce),
		oauth2.SetAuthURLParam("prompt", "select_account"),
	}
	if req.LoginHint != "" {
		opts = append(opts, oauth2.SetAuthURLParam("login_hint", req.LoginHint))
	}
	p.mu.Lock()
	cfg := p.oauth
	p.mu.Unlock()
	return cfg.AuthCodeURL(req.State, opts...), nil
}

// Exchange trades an authorization code for a verified ID token (issuer,
// audience, expiry, signature, nonce) and returns its claims.
func (p *Provider) Exchange(ctx context.Context, code, verifier, nonce string) (Claims, error) {
	if err := p.ensure(ctx); err != nil {
		return Claims{}, err
	}
	p.mu.Lock()
	cfg, v := p.oauth, p.verifier
	p.mu.Unlock()
	tok, err := cfg.Exchange(p.ctx(ctx), code, oauth2.VerifierOption(verifier))
	if err != nil {
		return Claims{}, fmt.Errorf("exchange code: %w", err)
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok || raw == "" {
		return Claims{}, errors.New("no id_token in the token response")
	}
	idt, err := v.Verify(p.ctx(ctx), raw)
	if err != nil {
		return Claims{}, fmt.Errorf("verify id token: %w", err)
	}
	if idt.Nonce == "" || idt.Nonce != nonce {
		return Claims{}, errors.New("id token nonce mismatch")
	}
	var c struct {
		Email         string          `json:"email"`
		EmailVerified json.RawMessage `json:"email_verified"`
		Name          string          `json:"name"`
	}
	if err := idt.Claims(&c); err != nil {
		return Claims{}, fmt.Errorf("id token claims: %w", err)
	}
	if idt.Subject == "" {
		return Claims{}, errors.New("id token without subject")
	}
	// email_verified is a boolean, though some providers send "true".
	verified := string(c.EmailVerified) == "true" || string(c.EmailVerified) == `"true"`
	return Claims{Subject: idt.Subject, Email: c.Email, EmailVerified: verified, Name: c.Name}, nil
}

// NewVerifier returns a fresh PKCE code verifier.
func NewVerifier() string { return oauth2.GenerateVerifier() }
