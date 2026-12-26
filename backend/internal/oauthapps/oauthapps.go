// Package oauthapps makes bedocu an OAuth 2.0 provider (v9.0.0): admins
// register external applications, users allow them to act on their behalf
// within limited scopes, and the applications get tokens through the
// authorization code flow with PKCE (RFC 6749, 7636, 7009, 9207). It has
// nothing to do with internal/sso, where bedocu is the client.
//
// Client secrets, authorization codes and tokens are random and stored only
// as SHA-256 hashes; a client secret is shown once.
package oauthapps

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

// Limits and lifetimes (decided 2026-12-25).
const (
	MaxNameLen         = 64
	MaxRedirectURIs    = 10
	MaxRedirectURILen  = 512
	CodeTTL            = 10 * time.Minute
	AccessTokenTTL     = time.Hour
	RefreshTokenTTL    = 30 * 24 * time.Hour
	RefreshReuseWindow = time.Minute
)

// Every secret starts with a prefix that says what it is, so a leaked one is
// recognized (also by secret scanners).
const (
	ClientIDPrefix     = "bdc_"
	ClientSecretPrefix = "bds_"
	AccessTokenPrefix  = "bdo_"
	RefreshTokenPrefix = "bdr_"
)

const (
	secretBytes   = 32
	touchInterval = time.Minute
	// SweepInterval is how often expired codes and tokens are deleted;
	// sweepKeep is how long they stay after their expiry, so a late second
	// use is still told apart from a made-up one.
	SweepInterval = time.Hour
	sweepKeep     = 24 * time.Hour
)

var (
	// ErrNotFound: no such app or grant.
	ErrNotFound = errors.New("oauth app not found")
	// ErrConsentRequired: the user has to allow the app first.
	ErrConsentRequired = errors.New("consent required")
)

// InvalidError is a validation failure; Msg is safe to show to the user.
type InvalidError struct{ Msg string }

func (e *InvalidError) Error() string { return e.Msg }

// App is a registered application.
type App struct {
	ID           int64
	Name         string
	ClientID     string
	RedirectURIs []string
	Logo         string // file name, "" = none
	CreatedBy    *int64
	Creator      string // username, "" = deleted user
	CreatedAt    int64
	UpdatedAt    int64
	Disabled     bool
	// Users is how many users authorized it and LastUsedAt when one of
	// their grants was last used (0 = never). Set by List only.
	Users      int64
	LastUsedAt int64
}

// Grant is what one user allowed one app.
type Grant struct {
	ID          int64
	AppID       int64
	UserID      int64
	Scopes      auth.Scopes
	CreatedAt   int64
	LastUsedAt  *int64
	AppName     string
	AppLogo     string
	AppDisabled bool
	Username    string
	DisplayName string
}

// Config configures a Service.
type Config struct {
	DB           *db.DB
	LogoDir      string // <paths.data>/oauth-logos, created if needed
	MaxLogoBytes int64  // uploads.max_logo_kb in bytes; 0 = 1 MB
	Logger       *slog.Logger
	Now          func() time.Time
}

// Service stores the apps, grants, codes and tokens.
type Service struct {
	db           *db.DB
	logos        *os.Root
	maxLogoBytes int64
	logger       *slog.Logger
	now          func() time.Time

	logoMu sync.Mutex // serializes logo changes (DB row + file)
}

// Open builds a Service and removes logo files no app names.
func Open(ctx context.Context, c Config) (*Service, error) {
	s := &Service{db: c.DB, maxLogoBytes: c.MaxLogoBytes, logger: c.Logger, now: c.Now}
	if s.maxLogoBytes <= 0 {
		s.maxLogoBytes = 1 << 20
	}
	if s.logger == nil {
		s.logger = slog.Default()
	}
	if s.now == nil {
		s.now = time.Now
	}
	if err := s.openLogos(ctx, c.LogoDir); err != nil {
		return nil, err
	}
	return s, nil
}

// Close releases the logo directory.
func (s *Service) Close() error { return s.logos.Close() }

// newSecret returns prefix + 32 random bytes in base64url.
func newSecret(prefix string) (string, error) {
	raw := make([]byte, secretBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("read random: %w", err)
	}
	return prefix + base64.RawURLEncoding.EncodeToString(raw), nil
}

func hash(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", &InvalidError{Msg: "name is required"}
	case utf8.RuneCountInString(name) > MaxNameLen:
		return "", &InvalidError{Msg: fmt.Sprintf("name must be at most %d characters", MaxNameLen)}
	case !utf8.ValidString(name) || strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }):
		// Not printable: control characters, but also the direction marks
		// that could make one name look like another.
		return "", &InvalidError{Msg: "name contains invalid characters"}
	}
	return name, nil
}

// checkRedirectURI reports what is wrong with a redirect URI ("" = fine).
// Requests must send exactly the same string, so nothing is normalized.
func checkRedirectURI(s string) string {
	if len(s) > MaxRedirectURILen {
		return fmt.Sprintf("must be at most %d characters", MaxRedirectURILen)
	}
	if strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r > '~' || strings.ContainsRune(`"<>\^{|}`+"`", r) }) {
		return "contains characters a URL can't have"
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || u.Hostname() == "" || u.Opaque != "" {
		return "is not a full URL"
	}
	switch u.Scheme {
	case "https":
	case "http":
		if h := u.Hostname(); h != "localhost" && h != "127.0.0.1" && h != "::1" {
			return "must start with https:// (http:// only for localhost, 127.0.0.1 and [::1])"
		}
	default:
		return "must start with https://"
	}
	switch {
	case u.User != nil:
		return "can't contain a username or password"
	case strings.Contains(s, "#"):
		return "can't have a #fragment"
	case strings.Contains(u.Host, "*"):
		return "can't use wildcards"
	}
	return ""
}

// cleanRedirectURIs checks the list and drops empty and repeated entries.
func cleanRedirectURIs(uris []string) ([]string, error) {
	out := make([]string, 0, len(uris))
	for _, s := range uris {
		s = strings.TrimSpace(s)
		if s == "" || slices.Contains(out, s) {
			continue
		}
		if problem := checkRedirectURI(s); problem != "" {
			return nil, &InvalidError{Msg: fmt.Sprintf("redirect URI %q %s", s, problem)}
		}
		out = append(out, s)
	}
	switch {
	case len(out) == 0:
		return nil, &InvalidError{Msg: "add at least one redirect URI"}
	case len(out) > MaxRedirectURIs:
		return nil, &InvalidError{Msg: fmt.Sprintf("an app can have at most %d redirect URIs", MaxRedirectURIs)}
	}
	return out, nil
}

func appFromRow(r gen.OauthApp) App {
	a := App{
		ID: r.ID, Name: r.Name, ClientID: r.ClientID, RedirectURIs: strings.Split(r.RedirectUris, "\n"),
		CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, Disabled: r.DisabledAt != nil,
	}
	if r.Logo != nil {
		a.Logo = *r.Logo
	}
	return a
}

// List returns every app, oldest first, with its usage.
func (s *Service) List(ctx context.Context) ([]App, error) {
	rows, err := s.db.Read.ListOAuthApps(ctx)
	if err != nil {
		return nil, fmt.Errorf("list oauth apps: %w", err)
	}
	stats, err := s.db.Read.ListOAuthAppStats(ctx)
	if err != nil {
		return nil, fmt.Errorf("oauth app stats: %w", err)
	}
	out := make([]App, len(rows))
	for i, r := range rows {
		out[i] = appFromRow(gen.OauthApp{
			ID: r.ID, Name: r.Name, ClientID: r.ClientID, RedirectUris: r.RedirectUris, Logo: r.Logo,
			CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, DisabledAt: r.DisabledAt,
		})
		out[i].Creator = r.Creator
		for _, st := range stats {
			if st.AppID == r.ID {
				out[i].Users, out[i].LastUsedAt = st.Users, st.LastUsedAt
			}
		}
	}
	return out, nil
}

// Get returns one app (without its usage). Errors: ErrNotFound.
func (s *Service) Get(ctx context.Context, id int64) (App, error) { return getApp(ctx, s.db.Read, id) }

func getApp(ctx context.Context, q gen.Querier, id int64) (App, error) {
	row, err := q.GetOAuthApp(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return App{}, ErrNotFound
	}
	if err != nil {
		return App{}, fmt.Errorf("get oauth app: %w", err)
	}
	return appFromRow(row), nil
}

// Create registers an app and returns it with its client secret, which
// can't be read again. Errors: *InvalidError.
func (s *Service) Create(ctx context.Context, userID int64, name string, redirectURIs []string) (App, string, error) {
	name, err := cleanName(name)
	if err != nil {
		return App{}, "", err
	}
	uris, err := cleanRedirectURIs(redirectURIs)
	if err != nil {
		return App{}, "", err
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return App{}, "", fmt.Errorf("read random: %w", err)
	}
	secret, err := newSecret(ClientSecretPrefix)
	if err != nil {
		return App{}, "", err
	}
	now := s.now().UnixMilli()
	a := App{
		Name: name, ClientID: ClientIDPrefix + hex.EncodeToString(id[:]), RedirectURIs: uris,
		CreatedBy: &userID, CreatedAt: now, UpdatedAt: now,
	}
	a.ID, err = s.db.Write.CreateOAuthApp(ctx, gen.CreateOAuthAppParams{
		Name: name, ClientID: a.ClientID, ClientSecretHash: hash(secret),
		RedirectUris: strings.Join(uris, "\n"), CreatedBy: &userID, Now: now,
	})
	if err != nil {
		return App{}, "", fmt.Errorf("create oauth app: %w", err)
	}
	return a, secret, nil
}

// Update is a change of an app; nil fields stay as they are.
type Update struct {
	Name         *string
	RedirectURIs *[]string
	Disabled     *bool
}

// Update changes an app and returns it before and after. A disabled app
// keeps its grants and tokens, but they are refused until it is enabled
// again. Errors: *InvalidError, ErrNotFound.
func (s *Service) Update(ctx context.Context, id int64, u Update) (old, updated App, err error) {
	var name string
	if u.Name != nil {
		if name, err = cleanName(*u.Name); err != nil {
			return App{}, App{}, err
		}
	}
	var uris []string
	if u.RedirectURIs != nil {
		if uris, err = cleanRedirectURIs(*u.RedirectURIs); err != nil {
			return App{}, App{}, err
		}
	}
	now := s.now().UnixMilli()
	err = s.db.WithTx(ctx, func(q gen.Querier) error {
		row, err := q.GetOAuthApp(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		old = appFromRow(row)
		if u.Name != nil {
			row.Name = name
		}
		if u.RedirectURIs != nil {
			row.RedirectUris = strings.Join(uris, "\n")
		}
		if u.Disabled != nil && *u.Disabled != old.Disabled {
			row.DisabledAt = nil
			if *u.Disabled {
				row.DisabledAt = &now
			}
		}
		row.UpdatedAt = now
		updated = appFromRow(row)
		return q.UpdateOAuthApp(ctx, gen.UpdateOAuthAppParams{
			Name: row.Name, RedirectUris: row.RedirectUris, DisabledAt: row.DisabledAt, Now: now, ID: id,
		})
	})
	if err != nil {
		return App{}, App{}, fmt.Errorf("update oauth app: %w", err)
	}
	return old, updated, nil
}

// RotateSecret replaces an app's client secret at once and returns the new
// one. Tokens already issued keep working. Errors: ErrNotFound.
func (s *Service) RotateSecret(ctx context.Context, id int64) (App, string, error) {
	secret, err := newSecret(ClientSecretPrefix)
	if err != nil {
		return App{}, "", err
	}
	var a App
	now := s.now().UnixMilli()
	err = s.db.WithTx(ctx, func(q gen.Querier) error {
		if a, err = getApp(ctx, q, id); err != nil {
			return err
		}
		a.UpdatedAt = now
		return q.SetOAuthAppSecret(ctx, gen.SetOAuthAppSecretParams{ClientSecretHash: hash(secret), Now: now, ID: id})
	})
	if err != nil {
		return App{}, "", fmt.Errorf("rotate oauth app secret: %w", err)
	}
	return a, secret, nil
}

// Delete removes an app with every grant, code and token of it, and returns
// it. Errors: ErrNotFound.
func (s *Service) Delete(ctx context.Context, id int64) (App, error) {
	s.logoMu.Lock()
	defer s.logoMu.Unlock()
	var a App
	err := s.db.WithTx(ctx, func(q gen.Querier) (err error) {
		if a, err = getApp(ctx, q, id); err != nil {
			return err
		}
		return q.DeleteOAuthApp(ctx, id)
	})
	if err != nil {
		return App{}, fmt.Errorf("delete oauth app: %w", err)
	}
	s.removeLogo(a.Logo)
	return a, nil
}

// AuthenticateClient checks a client ID and secret (compared in constant
// time). ok is false for an unknown or disabled app and a wrong secret; app
// is then set when the client ID exists (for the log).
func (s *Service) AuthenticateClient(ctx context.Context, clientID, secret string) (app App, ok bool, err error) {
	row, err := s.db.Read.GetOAuthAppByClientID(ctx, clientID)
	if errors.Is(err, sql.ErrNoRows) {
		return App{}, false, nil
	}
	if err != nil {
		return App{}, false, fmt.Errorf("get oauth app: %w", err)
	}
	app = appFromRow(row)
	ok = subtle.ConstantTimeCompare(row.ClientSecretHash, hash(secret)) == 1 && !app.Disabled
	return app, ok, nil
}

// UserGrants returns the apps userID authorized, newest first.
func (s *Service) UserGrants(ctx context.Context, userID int64) ([]Grant, error) {
	rows, err := s.db.Read.ListUserOAuthGrants(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list oauth grants: %w", err)
	}
	out := make([]Grant, len(rows))
	for i, r := range rows {
		out[i] = Grant{
			ID: r.ID, AppID: r.AppID, UserID: r.UserID, Scopes: auth.ScopesFromString(r.Scopes),
			CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt, AppName: r.AppName, AppDisabled: r.AppDisabledAt != nil,
		}
		if r.AppLogo != nil {
			out[i].AppLogo = *r.AppLogo
		}
	}
	return out, nil
}

// AppGrants returns the users who authorized an app, by username.
func (s *Service) AppGrants(ctx context.Context, appID int64) ([]Grant, error) {
	rows, err := s.db.Read.ListAppOAuthGrants(ctx, appID)
	if err != nil {
		return nil, fmt.Errorf("list oauth grants: %w", err)
	}
	out := make([]Grant, len(rows))
	for i, r := range rows {
		out[i] = Grant{
			ID: r.ID, AppID: r.AppID, UserID: r.UserID, Scopes: auth.ScopesFromString(r.Scopes),
			CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt, Username: r.Username, DisplayName: r.DisplayName,
		}
	}
	return out, nil
}

// RevokeUserGrant deletes a grant of userID with its codes and tokens and
// returns it. Errors: ErrNotFound.
func (s *Service) RevokeUserGrant(ctx context.Context, userID, grantID int64) (Grant, error) {
	grants, err := s.UserGrants(ctx, userID)
	if err != nil {
		return Grant{}, err
	}
	return s.revokeOneOf(ctx, grants, grantID)
}

// RevokeAppGrant is RevokeUserGrant for a grant of an app (admins).
func (s *Service) RevokeAppGrant(ctx context.Context, appID, grantID int64) (Grant, error) {
	app, err := s.Get(ctx, appID)
	if err != nil {
		return Grant{}, err
	}
	grants, err := s.AppGrants(ctx, appID)
	if err != nil {
		return Grant{}, err
	}
	g, err := s.revokeOneOf(ctx, grants, grantID)
	g.AppName = app.Name
	return g, err
}

func (s *Service) revokeOneOf(ctx context.Context, grants []Grant, grantID int64) (Grant, error) {
	i := slices.IndexFunc(grants, func(g Grant) bool { return g.ID == grantID })
	if i < 0 {
		return Grant{}, ErrNotFound
	}
	if err := s.db.Write.DeleteOAuthGrant(ctx, grantID); err != nil {
		return Grant{}, fmt.Errorf("revoke oauth grant: %w", err)
	}
	return grants[i], nil
}
