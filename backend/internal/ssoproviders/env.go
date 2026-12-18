package ssoproviders

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

// SSO providers from env (decided 2026-12-15, v5.0.0): BEDOCU_SSO_PROVIDERS
// declares providers that Sync writes into auth_providers by env_key at
// startup. Their client secret stays in memory (the row stores ''), so they
// need no BEDOCU_SECRET_KEY; they are read-only in the GUI while listed,
// except the enabled switch, which Sync never overwrites. A key that left the
// list keeps its row (shown off, unusable), so its identities stay.

// DiscoveryRetryInterval is how often RunDiscovery retries a failed OpenID
// discovery of an env provider.
const DiscoveryRetryInterval = time.Minute

const removedFromEnv = "removed from BEDOCU_SSO_PROVIDERS"

// managed reports whether row is an env provider still listed in env.
func (s *Service) managed(r gen.AuthProvider) bool {
	if r.EnvKey == nil {
		return false
	}
	_, ok := s.env[*r.EnvKey]
	return ok
}

// envProvider fills the env fields of p (row r has an env_key) and returns
// the in-memory secret; ok=false when the provider is not usable (p.Status
// and p.Error say why).
func (s *Service) envProvider(r gen.AuthProvider, p *Provider) (string, bool) {
	key := *r.EnvKey
	p.EnvKey, p.RedirectURL = key, s.EnvRedirectURL(key)
	e, ok := s.env[key]
	if !ok {
		p.Enabled, p.HasSecret = false, false
		p.Status, p.Error = StatusOff, removedFromEnv
		return "", false
	}
	p.Managed, p.HasSecret = true, e.ClientSecret != ""
	switch {
	case !r.Enabled:
		p.Status = StatusOff
		return "", false
	case p.AuthURL == "" || p.TokenURL == "" || p.UserinfoURL == "":
		msg := s.discoveryError(key)
		if msg == "" {
			msg = "the endpoints have not been discovered yet"
		}
		p.Status = StatusError
		p.Error = fmt.Sprintf("OpenID discovery of %s failed: %s (retrying every minute)", e.Issuer, msg)
		return "", false
	case e.ClientSecret == "":
		p.Status, p.Error = StatusError, "no client secret"
		return "", false
	}
	return e.ClientSecret, true
}

func (s *Service) discoveryError(key string) string {
	s.dmu.Lock()
	defer s.dmu.Unlock()
	return s.discErr[key]
}

func (s *Service) setDiscoveryError(key, msg string) {
	s.dmu.Lock()
	defer s.dmu.Unlock()
	if msg == "" {
		delete(s.discErr, key)
	} else {
		s.discErr[key] = msg
	}
}

// discoveryMessage is a discovery error without the "openid discovery
// failed: " prefix (the status message says it already).
func discoveryMessage(err error) string {
	return strings.TrimPrefix(err.Error(), ErrDiscovery.Error()+": ")
}

// pendingDiscovery lists the env keys whose discovery failed.
func (s *Service) pendingDiscovery() []string {
	s.dmu.Lock()
	defer s.dmu.Unlock()
	out := make([]string, 0, len(s.discErr))
	for _, e := range s.cfg.Env { // list order
		if _, ok := s.discErr[e.Key]; ok {
			out = append(out, e.Key)
		}
	}
	return out
}

// settingsOf reads a row's settings.
func settingsOf(r gen.AuthProvider) Settings {
	return Settings{
		Name: r.Name, Template: r.Template, ClientID: r.ClientID,
		AuthURL: r.AuthUrl, TokenURL: r.TokenUrl, UserinfoURL: r.UserinfoUrl, Scopes: r.Scopes,
		FieldSubject: r.FieldSubject, FieldUsername: r.FieldUsername, FieldEmail: r.FieldEmail,
		FieldDisplayName: r.FieldDisplayName, FieldEmailVerified: r.FieldEmailVerified,
		FieldGroups: r.FieldGroups, AdminGroup: r.AdminGroup,
		TrustEmail: r.TrustEmail, Enabled: r.Enabled, Position: r.Position,
	}
}

// envSettings are the settings env provider e declares at position i.
func envSettings(e config.SSOProvider, i int) Settings {
	return Settings{
		Name: e.Name, Template: e.Template, ClientID: e.ClientID,
		AuthURL: e.AuthURL, TokenURL: e.TokenURL, UserinfoURL: e.UserinfoURL, Scopes: e.Scopes,
		FieldSubject: e.FieldSubject, FieldUsername: e.FieldUsername, FieldEmail: e.FieldEmail,
		FieldDisplayName: e.FieldDisplayName, FieldEmailVerified: e.FieldEmailVerified,
		FieldGroups: e.FieldGroups, AdminGroup: e.AdminGroup,
		TrustEmail: e.TrustEmail, Enabled: true, Position: int64(i),
	}
}

// fillEndpoints sets the endpoint URLs st leaves empty.
func fillEndpoints(st *Settings, auth, token, userinfo string) {
	if st.AuthURL == "" {
		st.AuthURL = auth
	}
	if st.TokenURL == "" {
		st.TokenURL = token
	}
	if st.UserinfoURL == "" {
		st.UserinfoURL = userinfo
	}
}

// Sync writes the env providers into auth_providers at startup: each is
// created (enabled) or updated by env_key (position = its index, no stored
// secret; an existing row keeps its enabled switch, the admin's). Rows whose
// key left BEDOCU_SSO_PROVIDERS are left alone: envProvider shows them off. An
// oidc provider with an issuer discovers its endpoints first; a failure
// keeps the stored URLs (or leaves a new provider unavailable) and is
// retried by RunDiscovery. A name another provider uses is an error naming
// BEDOCU_SSO_<K>_NAME (startup stops).
func (s *Service) Sync(ctx context.Context) error {
	rows, err := s.cfg.DB.Read.ListAuthProviders(ctx)
	if err != nil {
		return fmt.Errorf("list auth providers: %w", err)
	}
	byKey := make(map[string]gen.AuthProvider)
	for _, r := range rows {
		if r.EnvKey != nil {
			byKey[*r.EnvKey] = r
		}
	}

	want := make([]Settings, len(s.cfg.Env))
	for i, e := range s.cfg.Env {
		pre := config.SSOEnvPrefix(e.Key)
		st := envSettings(e, i)
		if e.Issuer != "" {
			ep, err := s.Discover(ctx, e.Issuer)
			if err != nil {
				s.setDiscoveryError(e.Key, discoveryMessage(err))
				if r, ok := byKey[e.Key]; ok {
					fillEndpoints(&st, r.AuthUrl, r.TokenUrl, r.UserinfoUrl)
				}
				s.cfg.Logger.WarnContext(ctx, "sso provider discovery failed, retrying every minute",
					"key", e.Key, "issuer", e.Issuer, "err", err)
			} else {
				s.setDiscoveryError(e.Key, "")
				fillEndpoints(&st, ep.AuthURL, ep.TokenURL, ep.UserinfoURL)
			}
		}
		if err := normalizeURLs(&st, false); err != nil {
			return fmt.Errorf("sso provider %s (%s*): %w", e.Key, pre, err)
		}
		for j := range i {
			if strings.EqualFold(want[j].Name, st.Name) {
				return fmt.Errorf("%sNAME: name %q is already used by provider %s of %s", pre, st.Name, s.cfg.Env[j].Key, config.EnvSSOProviders)
			}
		}
		for _, r := range rows {
			if !strings.EqualFold(r.Name, st.Name) || (r.EnvKey != nil && *r.EnvKey == e.Key) {
				continue
			}
			switch {
			case r.EnvKey == nil:
				return fmt.Errorf("%sNAME: name %q is already used by an SSO provider added in Admin → Authentication; set another name", pre, st.Name)
			case !s.managed(r):
				return fmt.Errorf("%sNAME: name %q is already used by provider %s, which was removed from %s; delete it in Admin → Authentication or set another name",
					pre, st.Name, *r.EnvKey, config.EnvSSOProviders)
			}
			// Another listed env provider: its row gets its new name below.
		}
		want[i] = st
	}

	var created, updated []string
	err = s.cfg.DB.WithTx(ctx, func(q gen.Querier) error {
		created, updated = nil, nil
		now := s.cfg.Now().UnixMilli()
		for i, e := range s.cfg.Env {
			st := want[i]
			r, ok := byKey[e.Key]
			if !ok {
				key := e.Key
				if _, err := q.CreateAuthProvider(ctx, gen.CreateAuthProviderParams{
					Name: st.Name, Template: st.Template, ClientID: st.ClientID, ClientSecret: "",
					AuthUrl: st.AuthURL, TokenUrl: st.TokenURL, UserinfoUrl: st.UserinfoURL, Scopes: st.Scopes,
					FieldSubject: st.FieldSubject, FieldUsername: st.FieldUsername, FieldEmail: st.FieldEmail,
					FieldDisplayName: st.FieldDisplayName, FieldEmailVerified: st.FieldEmailVerified,
					FieldGroups: st.FieldGroups, AdminGroup: st.AdminGroup,
					TrustEmail: st.TrustEmail, Enabled: st.Enabled, Position: st.Position, EnvKey: &key, Now: now,
				}); err != nil {
					return s.syncError(e, err)
				}
				created = append(created, e.Key)
				continue
			}
			st.Enabled = r.Enabled
			if len(diff(settingsOf(r), st)) == 0 && r.ClientSecret == "" {
				continue
			}
			if err := updateRow(ctx, q, r.ID, st, now); err != nil {
				return s.syncError(e, err)
			}
			updated = append(updated, e.Key)
		}
		return nil
	})
	s.invalidate()
	if err != nil {
		return err
	}
	keys := make([]string, len(s.cfg.Env))
	for i, e := range s.cfg.Env {
		keys[i] = e.Key
	}
	var removed []string
	for key := range byKey {
		if _, listed := s.env[key]; !listed {
			removed = append(removed, key)
		}
	}
	slices.Sort(removed)
	if len(keys) > 0 || len(removed) > 0 {
		s.cfg.Logger.InfoContext(ctx, "sso providers from env",
			"providers", keys, "created", created, "updated", updated, "removed", removed)
	}
	return nil
}

// syncError names the env provider of a failed write.
func (s *Service) syncError(e config.SSOProvider, err error) error {
	if db.IsUniqueViolation(err) {
		return fmt.Errorf("%sNAME: name %q is already used by another SSO provider", config.SSOEnvPrefix(e.Key), e.Name)
	}
	return fmt.Errorf("sync sso provider %s: %w", e.Key, err)
}

// updateRow writes st to row id with no stored secret.
func updateRow(ctx context.Context, q gen.Querier, id int64, st Settings, now int64) error {
	n, err := q.UpdateAuthProvider(ctx, gen.UpdateAuthProviderParams{
		Name: st.Name, Template: st.Template, ClientID: st.ClientID, ClientSecret: "",
		AuthUrl: st.AuthURL, TokenUrl: st.TokenURL, UserinfoUrl: st.UserinfoURL, Scopes: st.Scopes,
		FieldSubject: st.FieldSubject, FieldUsername: st.FieldUsername, FieldEmail: st.FieldEmail,
		FieldDisplayName: st.FieldDisplayName, FieldEmailVerified: st.FieldEmailVerified,
		FieldGroups: st.FieldGroups, AdminGroup: st.AdminGroup,
		TrustEmail: st.TrustEmail, Enabled: st.Enabled, Position: st.Position, Now: now, ID: id,
	})
	if err == nil && n == 0 {
		err = ErrNotFound
	}
	return err
}

// RunDiscovery retries the failed OpenID discoveries of env providers every
// interval until all succeeded or ctx ends. A success stores the endpoints
// and makes the provider available.
func (s *Service) RunDiscovery(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		pending := s.pendingDiscovery()
		if len(pending) == 0 {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		for _, key := range pending {
			if err := s.rediscover(ctx, key); err != nil && ctx.Err() == nil {
				s.cfg.Logger.WarnContext(ctx, "sso provider discovery failed", "key", key, "err", err)
			}
		}
	}
}

// rediscover runs the discovery of env provider key once more.
func (s *Service) rediscover(ctx context.Context, key string) error {
	e := s.env[key]
	ep, err := s.Discover(ctx, e.Issuer)
	if err != nil {
		s.setDiscoveryError(key, discoveryMessage(err))
		return err
	}
	rows, err := s.cfg.DB.Read.ListAuthProviders(ctx)
	if err != nil {
		return fmt.Errorf("list auth providers: %w", err)
	}
	for _, r := range rows {
		if r.EnvKey == nil || *r.EnvKey != key {
			continue
		}
		st := settingsOf(r)
		st.AuthURL, st.TokenURL, st.UserinfoURL = e.AuthURL, e.TokenURL, e.UserinfoURL
		fillEndpoints(&st, ep.AuthURL, ep.TokenURL, ep.UserinfoURL)
		if len(diff(settingsOf(r), st)) > 0 {
			if err := s.cfg.DB.WithTx(ctx, func(q gen.Querier) error {
				return updateRow(ctx, q, r.ID, st, s.cfg.Now().UnixMilli())
			}); err != nil {
				return fmt.Errorf("store discovered endpoints: %w", err)
			}
		}
		s.setDiscoveryError(key, "")
		s.invalidate()
		s.cfg.Logger.InfoContext(ctx, "sso provider discovered", "key", key, "issuer", e.Issuer)
		return nil
	}
	return errors.New("provider row missing")
}
