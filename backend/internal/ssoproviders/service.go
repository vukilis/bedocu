// Package ssoproviders holds the OAuth 2.0 sign-in providers admins add in
// Admin → Authentication (decided 2026-12-13, v5.0.0, Memos-style). Rows
// live in auth_providers with the client secret sealed by BEDOCU_SECRET_KEY
// (internal/secretbox); the service keeps the decoded providers in memory
// (one process) and rebuilds them after every change.
package ssoproviders

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/secretbox"
	"github.com/vukilis/bedocu/internal/sso"
	"github.com/vukilis/bedocu/internal/ssotemplates"
)

// Templates are the accepted template ids (internal/ssotemplates).
var Templates = ssotemplates.IDs()

// TemplateGitHub also reads GitHub's emails endpoint.
const TemplateGitHub = ssotemplates.GitHub

// TemplateGoogle gets Google's account chooser and login hint.
const TemplateGoogle = ssotemplates.Google

// Provider sources.
const (
	SourceGUI = "gui"
	SourceEnv = "env"
)

// Provider status.
const (
	StatusOK    = "ok"
	StatusOff   = "off"
	StatusError = "error"
)

// KeyPrefix starts the identity provider key of a GUI provider
// (user_identities.provider = "sso:<id>").
const KeyPrefix = "sso:"

// Limits (MariaDB column sizes).
const (
	MaxNameLen     = 64
	maxClientIDLen = 512
	maxScopesLen   = 512
	maxFieldLen    = 128
	// maxAdminGroupLen fits the MariaDB column (VARCHAR(255)).
	maxAdminGroupLen = 255
	maxURLLen        = 2048
	maxSecretLen     = 4096
)

var (
	ErrNotFound = errors.New("provider not found")
	// ErrNameTaken: another provider has the name (case-insensitive).
	ErrNameTaken = errors.New("provider name taken")
	// ErrSecretKeyMissing: a secret is to be stored but BEDOCU_SECRET_KEY is
	// not set.
	ErrSecretKeyMissing = errors.New("secret key missing")
	// ErrManagedByEnv: the provider is declared in BEDOCU_SSO_PROVIDERS and
	// can only be changed there.
	ErrManagedByEnv = errors.New("provider managed by env")
)

// InvalidError is a validation failure; Field is the JSON field name.
type InvalidError struct {
	Field string
	Msg   string
}

func (e *InvalidError) Error() string { return e.Msg }

func invalid(field, format string, args ...any) error {
	return &InvalidError{Field: field, Msg: fmt.Sprintf(format, args...)}
}

// Key is the identity provider key of provider id.
func Key(id int64) string { return KeyPrefix + strconv.FormatInt(id, 10) }

// ParseKey reads a Key; ok=false when s is not one.
func ParseKey(s string) (int64, bool) {
	rest, ok := strings.CutPrefix(s, KeyPrefix)
	if !ok {
		return 0, false
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	return id, err == nil && id > 0
}

// Settings are a provider's editable fields (everything but the secret).
type Settings struct {
	Name               string
	Template           string
	ClientID           string
	AuthURL            string
	TokenURL           string
	UserinfoURL        string
	Scopes             string // space-separated
	FieldSubject       string
	FieldUsername      string
	FieldEmail         string
	FieldDisplayName   string
	FieldEmailVerified string
	// FieldGroups is the userinfo key with the user's groups ("" = no
	// group sync); AdminGroup the claimed group whose members get the admin
	// role ("" = off).
	FieldGroups string
	AdminGroup  string
	TrustEmail  bool
	Enabled     bool
	Position    int64
}

// Patch changes a provider; nil = keep (create: the default). A nil or
// empty ClientSecret keeps the stored one.
type Patch struct {
	Name               *string
	Template           *string
	ClientID           *string
	ClientSecret       *string
	AuthURL            *string
	TokenURL           *string
	UserinfoURL        *string
	Scopes             *string
	FieldSubject       *string
	FieldUsername      *string
	FieldEmail         *string
	FieldDisplayName   *string
	FieldEmailVerified *string
	FieldGroups        *string
	AdminGroup         *string
	TrustEmail         *bool
	Enabled            *bool
	Position           *int64
}

// onlyEnabled reports whether p changes nothing but Enabled (the one change
// allowed on an env provider).
func (p Patch) onlyEnabled() bool {
	return p.Enabled != nil && p == Patch{Enabled: p.Enabled}
}

// Provider is a provider as the admin sees it (no secret).
type Provider struct {
	ID int64
	Settings
	// EnvKey is the BEDOCU_SSO_PROVIDERS key of an env provider ("" = GUI).
	EnvKey string
	// Managed: an env provider still listed in BEDOCU_SSO_PROVIDERS
	// (read-only in the GUI except for Enabled).
	Managed     bool
	HasSecret   bool
	RedirectURL string
	Status      string // ok | off | error
	Error       string // why Status is error
	CreatedAt   int64
	UpdatedAt   int64
}

// Key is the provider's identity provider key.
func (p Provider) Key() string { return Key(p.ID) }

// Source is SourceEnv for a provider declared in env, else SourceGUI.
func (p Provider) Source() string {
	if p.EnvKey != "" {
		return SourceEnv
	}
	return SourceGUI
}

// Config wires the service.
type Config struct {
	DB *db.DB
	// SecretKey is BEDOCU_SECRET_KEY; "" = providers off, secrets refused.
	SecretKey string
	// BaseURL is BEDOCU_BASE_URL (for the redirect URLs).
	BaseURL string
	Logger  *slog.Logger
	Now     func() time.Time
	// HTTPClient talks to the providers; nil = a client with a 15 s timeout.
	HTTPClient *http.Client
	// GitHubEmailsURL overrides sso.GitHubEmailsURL (tests).
	GitHubEmailsURL string
	// Env are the providers declared in env (BEDOCU_SSO_PROVIDERS); their
	// secrets stay in memory. Sync writes them into auth_providers.
	Env []config.SSOProvider
}

type entry struct {
	p     Provider
	oauth *sso.OAuth2Provider // nil unless Status is ok
}

// Service manages the providers.
type Service struct {
	cfg Config
	box *secretbox.Box

	mu   sync.Mutex
	snap []entry // nil = not loaded

	env map[string]config.SSOProvider // by key

	dmu sync.Mutex
	// discErr holds the last discovery error of env oidc providers whose
	// issuer could not be read (key → message); retried in the background.
	discErr map[string]string
}

// New returns the service. An invalid key is an error (config validation
// catches it first).
func New(cfg Config) (*Service, error) {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 15 * time.Second}
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	s := &Service{cfg: cfg, env: make(map[string]config.SSOProvider, len(cfg.Env)), discErr: map[string]string{}}
	for _, e := range cfg.Env {
		s.env[e.Key] = e
	}
	if cfg.SecretKey != "" {
		b, err := secretbox.New(cfg.SecretKey)
		if err != nil {
			return nil, err
		}
		s.box = b
	}
	return s, nil
}

// KeyConfigured reports whether BEDOCU_SECRET_KEY is set.
func (s *Service) KeyConfigured() bool { return s.box != nil }

// RedirectURL is the callback URL to register at provider id.
func (s *Service) RedirectURL(id int64) string {
	return s.cfg.BaseURL + "/api/v1/auth/sso/" + strconv.FormatInt(id, 10) + "/callback"
}

// EnvRedirectURL is the callback URL of env provider key (predictable
// before the first start).
func (s *Service) EnvRedirectURL(key string) string {
	return s.cfg.BaseURL + "/api/v1/auth/sso/" + key + "/callback"
}

// invalidate drops the cache; the next read reloads.
func (s *Service) invalidate() {
	s.mu.Lock()
	s.snap = nil
	s.mu.Unlock()
}

// entries returns the cached providers, loading them when needed.
func (s *Service) entries(ctx context.Context) ([]entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.snap != nil {
		return s.snap, nil
	}
	rows, err := s.cfg.DB.Read.ListAuthProviders(ctx)
	if err != nil {
		return nil, fmt.Errorf("list auth providers: %w", err)
	}
	snap := make([]entry, 0, len(rows))
	for _, r := range rows {
		snap = append(snap, s.build(ctx, r))
	}
	s.snap = snap
	return snap, nil
}

// build decodes a row: status, and the OAuth client when usable.
func (s *Service) build(ctx context.Context, r gen.AuthProvider) entry {
	p := Provider{
		ID: r.ID, HasSecret: r.ClientSecret != "", RedirectURL: s.RedirectURL(r.ID),
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		Settings: Settings{
			Name: r.Name, Template: r.Template, ClientID: r.ClientID,
			AuthURL: r.AuthUrl, TokenURL: r.TokenUrl, UserinfoURL: r.UserinfoUrl, Scopes: r.Scopes,
			FieldSubject: r.FieldSubject, FieldUsername: r.FieldUsername, FieldEmail: r.FieldEmail,
			FieldDisplayName: r.FieldDisplayName, FieldEmailVerified: r.FieldEmailVerified,
			FieldGroups: r.FieldGroups, AdminGroup: r.AdminGroup,
			TrustEmail: r.TrustEmail, Enabled: r.Enabled, Position: r.Position,
		},
	}
	var secret string
	if r.EnvKey != nil {
		var ok bool
		if secret, ok = s.envProvider(r, &p); !ok {
			return entry{p: p}
		}
	}
	switch {
	case r.EnvKey != nil:
		// Checked by envProvider.
	case !r.Enabled:
		p.Status = StatusOff
		return entry{p: p}
	case s.box == nil:
		p.Status, p.Error = StatusError, "BEDOCU_SECRET_KEY is not set"
		return entry{p: p}
	case r.ClientSecret == "":
		p.Status, p.Error = StatusError, "no client secret"
		return entry{p: p}
	default:
		var err error
		if secret, err = s.box.Decrypt(r.ClientSecret); err != nil {
			p.Status, p.Error = StatusError, "the client secret can't be decrypted (BEDOCU_SECRET_KEY changed?): enter it again"
			s.cfg.Logger.WarnContext(ctx, "sso provider secret", "provider_id", r.ID, "err", err)
			return entry{p: p}
		}
	}
	p.Status = StatusOK
	return entry{p: p, oauth: sso.NewOAuth2(sso.OAuth2Config{
		Name: p.Name, ClientID: p.ClientID, ClientSecret: secret, RedirectURL: p.RedirectURL,
		AuthURL: p.AuthURL, TokenURL: p.TokenURL, UserinfoURL: p.UserinfoURL, Scopes: strings.Fields(p.Scopes),
		Fields: sso.Fields{
			Subject: p.FieldSubject, Username: p.FieldUsername, Email: p.FieldEmail,
			DisplayName: p.FieldDisplayName, EmailVerified: p.FieldEmailVerified,
			Groups: p.FieldGroups,
		},
		TrustEmail: p.TrustEmail, GitHubEmails: p.Template == TemplateGitHub,
		GoogleParams:    p.Template == TemplateGoogle,
		GitHubEmailsURL: s.cfg.GitHubEmailsURL, HTTPClient: s.cfg.HTTPClient,
	})}
}

// List returns every provider by position.
func (s *Service) List(ctx context.Context) ([]Provider, error) {
	es, err := s.entries(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Provider, len(es))
	for i, e := range es {
		out[i] = e.p
	}
	return out, nil
}

// Get returns one provider (any status). Errors: ErrNotFound.
func (s *Service) Get(ctx context.Context, id int64) (Provider, error) {
	es, err := s.entries(ctx)
	if err != nil {
		return Provider{}, err
	}
	for _, e := range es {
		if e.p.ID == id {
			return e.p, nil
		}
	}
	return Provider{}, ErrNotFound
}

// Available lists the providers the login page offers (status ok), by
// position; a load error is logged and lists none.
func (s *Service) Available(ctx context.Context) []Provider {
	es, err := s.entries(ctx)
	if err != nil {
		s.cfg.Logger.ErrorContext(ctx, "sso providers", "err", err)
		return nil
	}
	var out []Provider
	for _, e := range es {
		if e.oauth != nil {
			out = append(out, e.p)
		}
	}
	return out
}

// Usable returns provider id and its OAuth client when it is available.
func (s *Service) Usable(ctx context.Context, id int64) (Provider, *sso.OAuth2Provider, bool) {
	es, err := s.entries(ctx)
	if err != nil {
		s.cfg.Logger.ErrorContext(ctx, "sso providers", "err", err)
		return Provider{}, nil, false
	}
	for _, e := range es {
		if e.p.ID == id && e.oauth != nil {
			return e.p, e.oauth, true
		}
	}
	return Provider{}, nil, false
}

// Resolve maps a path reference of /api/v1/auth/sso/{id}/... to a provider
// id: the numeric id, or the key of an env provider. ok=false when it names
// none.
func (s *Service) Resolve(ctx context.Context, ref string) (int64, bool) {
	if id, err := strconv.ParseInt(ref, 10, 64); err == nil {
		return id, id > 0
	}
	es, err := s.entries(ctx)
	if err != nil {
		s.cfg.Logger.ErrorContext(ctx, "sso providers", "err", err)
		return 0, false
	}
	for _, e := range es {
		if e.p.EnvKey != "" && e.p.EnvKey == ref {
			return e.p.ID, true
		}
	}
	return 0, false
}

// UsableKey reports whether an identity provider key ("sso:<id>") names an
// available provider.
func (s *Service) UsableKey(ctx context.Context, key string) bool {
	id, ok := ParseKey(key)
	if !ok {
		return false
	}
	_, _, ok = s.Usable(ctx, id)
	return ok
}

// apply merges a patch into settings.
func apply(st *Settings, p Patch) {
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = *v
		}
	}
	set(&st.Name, p.Name)
	set(&st.Template, p.Template)
	set(&st.ClientID, p.ClientID)
	set(&st.AuthURL, p.AuthURL)
	set(&st.TokenURL, p.TokenURL)
	set(&st.UserinfoURL, p.UserinfoURL)
	set(&st.Scopes, p.Scopes)
	set(&st.FieldSubject, p.FieldSubject)
	set(&st.FieldUsername, p.FieldUsername)
	set(&st.FieldEmail, p.FieldEmail)
	set(&st.FieldDisplayName, p.FieldDisplayName)
	set(&st.FieldEmailVerified, p.FieldEmailVerified)
	set(&st.FieldGroups, p.FieldGroups)
	set(&st.AdminGroup, p.AdminGroup)
	if p.TrustEmail != nil {
		st.TrustEmail = *p.TrustEmail
	}
	if p.Enabled != nil {
		st.Enabled = *p.Enabled
	}
	if p.Position != nil {
		st.Position = *p.Position
	}
}

// normalize trims the settings and checks them.
func normalize(st *Settings) error { return normalizeURLs(st, true) }

// normalizeURLs is normalize; urlsRequired=false accepts empty endpoint
// URLs (an env oidc provider whose discovery has not succeeded yet).
func normalizeURLs(st *Settings, urlsRequired bool) error {
	st.Name = strings.TrimSpace(st.Name)
	if n := utf8.RuneCountInString(st.Name); n < 1 || n > MaxNameLen || strings.IndexFunc(st.Name, unicode.IsControl) >= 0 {
		return invalid("name", "name must be 1 to %d characters", MaxNameLen)
	}
	st.Template = strings.ToLower(strings.TrimSpace(st.Template))
	if !slices.Contains(Templates, st.Template) {
		return invalid("template", "template must be one of %s", strings.Join(Templates, ", "))
	}
	st.ClientID = strings.TrimSpace(st.ClientID)
	if st.ClientID == "" || len(st.ClientID) > maxClientIDLen || strings.IndexFunc(st.ClientID, unicode.IsControl) >= 0 {
		return invalid("client_id", "client_id is required (at most %d characters)", maxClientIDLen)
	}
	for _, u := range []struct {
		field string
		v     *string
	}{{"auth_url", &st.AuthURL}, {"token_url", &st.TokenURL}, {"userinfo_url", &st.UserinfoURL}} {
		*u.v = strings.TrimSpace(*u.v)
		if *u.v == "" && !urlsRequired {
			continue
		}
		if err := checkURL(*u.v); err != nil {
			return invalid(u.field, "%s %s", u.field, err.Error())
		}
	}
	st.Scopes = strings.Join(strings.Fields(strings.ReplaceAll(st.Scopes, ",", " ")), " ")
	if len(st.Scopes) > maxScopesLen || strings.IndexFunc(st.Scopes, unicode.IsControl) >= 0 {
		return invalid("scopes", "scopes must be at most %d characters", maxScopesLen)
	}
	for _, f := range []struct {
		field string
		v     *string
	}{
		{"field_subject", &st.FieldSubject}, {"field_username", &st.FieldUsername}, {"field_email", &st.FieldEmail},
		{"field_display_name", &st.FieldDisplayName}, {"field_email_verified", &st.FieldEmailVerified},
		{"field_groups", &st.FieldGroups},
	} {
		*f.v = strings.TrimSpace(*f.v)
		if len(*f.v) > maxFieldLen || strings.IndexFunc(*f.v, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
			return invalid(f.field, "%s must be a userinfo key without spaces (at most %d characters)", f.field, maxFieldLen)
		}
	}
	if st.FieldSubject == "" {
		return invalid("field_subject", "field_subject is required")
	}
	st.AdminGroup = strings.TrimSpace(st.AdminGroup)
	if len(st.AdminGroup) > maxAdminGroupLen || !utf8.ValidString(st.AdminGroup) || strings.IndexFunc(st.AdminGroup, unicode.IsControl) >= 0 {
		return invalid("admin_group", "admin_group must be a group name of at most %d bytes", maxAdminGroupLen)
	}
	if st.AdminGroup != "" && st.FieldGroups == "" {
		return invalid("admin_group", "admin_group needs field_groups")
	}
	if st.Position < 0 {
		return invalid("position", "position must not be negative")
	}
	return nil
}

// checkURL accepts https URLs, and http for localhost / 127.0.0.1.
func checkURL(raw string) error {
	if raw == "" {
		return errors.New("is required")
	}
	u, err := url.Parse(raw)
	if err != nil || len(raw) > maxURLLen || u.Host == "" || u.User != nil || u.Fragment != "" {
		return errors.New("must be an absolute https:// URL")
	}
	switch {
	case u.Scheme == "https":
		return nil
	case u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1"):
		return nil
	}
	return errors.New("must use https:// (http:// only for localhost or 127.0.0.1)")
}

// seal encrypts a new secret. Errors: ErrSecretKeyMissing, *InvalidError.
func (s *Service) seal(secret string) (string, error) {
	if len(secret) > maxSecretLen || strings.IndexFunc(secret, unicode.IsControl) >= 0 {
		return "", invalid("client_secret", "client_secret must be at most %d characters", maxSecretLen)
	}
	if s.box == nil {
		return "", ErrSecretKeyMissing
	}
	return s.box.Encrypt(secret)
}

// Create adds a provider (enabled unless the patch says otherwise, last
// position unless given). Errors: *InvalidError, ErrNameTaken,
// ErrSecretKeyMissing.
func (s *Service) Create(ctx context.Context, p Patch, createdBy int64) (Provider, error) {
	st := Settings{Enabled: true}
	if p.Position == nil {
		all, err := s.List(ctx)
		if err != nil {
			return Provider{}, err
		}
		for _, x := range all {
			st.Position = max(st.Position, x.Position+1)
		}
	}
	apply(&st, p)
	if err := normalize(&st); err != nil {
		return Provider{}, err
	}
	if p.ClientSecret == nil || *p.ClientSecret == "" {
		return Provider{}, invalid("client_secret", "client_secret is required")
	}
	sealed, err := s.seal(*p.ClientSecret)
	if err != nil {
		return Provider{}, err
	}
	var by *int64
	if createdBy > 0 {
		by = &createdBy
	}
	row, err := s.cfg.DB.Write.CreateAuthProvider(ctx, gen.CreateAuthProviderParams{
		Name: st.Name, Template: st.Template, ClientID: st.ClientID, ClientSecret: sealed,
		AuthUrl: st.AuthURL, TokenUrl: st.TokenURL, UserinfoUrl: st.UserinfoURL, Scopes: st.Scopes,
		FieldSubject: st.FieldSubject, FieldUsername: st.FieldUsername, FieldEmail: st.FieldEmail,
		FieldDisplayName: st.FieldDisplayName, FieldEmailVerified: st.FieldEmailVerified,
		FieldGroups: st.FieldGroups, AdminGroup: st.AdminGroup,
		TrustEmail: st.TrustEmail, Enabled: st.Enabled, Position: st.Position, CreatedBy: by,
		Now: s.cfg.Now().UnixMilli(),
	})
	s.invalidate()
	if db.IsUniqueViolation(err) {
		return Provider{}, ErrNameTaken
	}
	if err != nil {
		return Provider{}, fmt.Errorf("create auth provider: %w", err)
	}
	return s.Get(ctx, row.ID)
}

// Update changes a provider and returns it with the names (JSON) of the
// fields that changed ("client_secret" when a new one was given). Errors:
// ErrNotFound, ErrManagedByEnv (an env provider still listed takes only
// Enabled), *InvalidError, ErrNameTaken, ErrSecretKeyMissing.
func (s *Service) Update(ctx context.Context, id int64, p Patch) (Provider, []string, error) {
	row, err := s.cfg.DB.Read.GetAuthProvider(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Provider{}, nil, ErrNotFound
	}
	if err != nil {
		return Provider{}, nil, fmt.Errorf("get auth provider: %w", err)
	}
	old := s.build(ctx, row).p.Settings
	st := old
	sealed := row.ClientSecret
	if s.managed(row) {
		// An env provider: only the switch is the admin's (Sync keeps it).
		if !p.onlyEnabled() {
			return Provider{}, nil, ErrManagedByEnv
		}
		st.Enabled = *p.Enabled
	} else {
		apply(&st, p)
		if err := normalize(&st); err != nil {
			return Provider{}, nil, err
		}
	}
	if !s.managed(row) && p.ClientSecret != nil && *p.ClientSecret != "" {
		if sealed, err = s.seal(*p.ClientSecret); err != nil {
			return Provider{}, nil, err
		}
	}
	changed := diff(old, st)
	if sealed != row.ClientSecret {
		changed = append(changed, "client_secret")
	}
	n, err := s.cfg.DB.Write.UpdateAuthProvider(ctx, gen.UpdateAuthProviderParams{
		Name: st.Name, Template: st.Template, ClientID: st.ClientID, ClientSecret: sealed,
		AuthUrl: st.AuthURL, TokenUrl: st.TokenURL, UserinfoUrl: st.UserinfoURL, Scopes: st.Scopes,
		FieldSubject: st.FieldSubject, FieldUsername: st.FieldUsername, FieldEmail: st.FieldEmail,
		FieldDisplayName: st.FieldDisplayName, FieldEmailVerified: st.FieldEmailVerified,
		FieldGroups: st.FieldGroups, AdminGroup: st.AdminGroup,
		TrustEmail: st.TrustEmail, Enabled: st.Enabled, Position: st.Position,
		Now: s.cfg.Now().UnixMilli(), ID: id,
	})
	s.invalidate()
	switch {
	case db.IsUniqueViolation(err):
		return Provider{}, nil, ErrNameTaken
	case err != nil:
		return Provider{}, nil, fmt.Errorf("update auth provider: %w", err)
	case n == 0:
		return Provider{}, nil, ErrNotFound
	}
	out, err := s.Get(ctx, id)
	return out, changed, err
}

// diff lists the JSON names of the settings that differ.
func diff(a, b Settings) []string {
	var out []string
	add := func(name string, changed bool) {
		if changed {
			out = append(out, name)
		}
	}
	add("name", a.Name != b.Name)
	add("template", a.Template != b.Template)
	add("client_id", a.ClientID != b.ClientID)
	add("auth_url", a.AuthURL != b.AuthURL)
	add("token_url", a.TokenURL != b.TokenURL)
	add("userinfo_url", a.UserinfoURL != b.UserinfoURL)
	add("scopes", a.Scopes != b.Scopes)
	add("field_subject", a.FieldSubject != b.FieldSubject)
	add("field_username", a.FieldUsername != b.FieldUsername)
	add("field_email", a.FieldEmail != b.FieldEmail)
	add("field_display_name", a.FieldDisplayName != b.FieldDisplayName)
	add("field_email_verified", a.FieldEmailVerified != b.FieldEmailVerified)
	add("field_groups", a.FieldGroups != b.FieldGroups)
	add("admin_group", a.AdminGroup != b.AdminGroup)
	add("trust_email", a.TrustEmail != b.TrustEmail)
	add("enabled", a.Enabled != b.Enabled)
	add("position", a.Position != b.Position)
	return out
}

// Delete removes a provider and, in the same transaction, its linked
// identities; it returns the deleted provider and how many identities went.
// An env provider can be deleted once it left BEDOCU_SSO_PROVIDERS.
// Errors: ErrNotFound, ErrManagedByEnv.
func (s *Service) Delete(ctx context.Context, id int64) (Provider, int64, error) {
	var (
		p      Provider
		idents int64
	)
	err := s.cfg.DB.WithTx(ctx, func(q gen.Querier) error {
		row, err := q.GetAuthProvider(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get auth provider: %w", err)
		}
		if s.managed(row) {
			return ErrManagedByEnv
		}
		p = s.build(ctx, row).p
		if idents, err = q.DeleteUserIdentitiesByProvider(ctx, Key(id)); err != nil {
			return fmt.Errorf("delete identities: %w", err)
		}
		if _, err := q.DeleteAuthProvider(ctx, id); err != nil {
			return fmt.Errorf("delete auth provider: %w", err)
		}
		return nil
	})
	s.invalidate()
	if err != nil {
		return Provider{}, 0, err
	}
	return p, idents, nil
}
