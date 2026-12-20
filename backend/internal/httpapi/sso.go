package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/sso"
	"github.com/vukilis/bedocu/internal/ssoproviders"
	"github.com/vukilis/bedocu/internal/ssotemplates"
)

// SSO providers added in the GUI (decided 2026-12-13, v5.0.0, Memos-style):
// OAuth 2.0 authorization code with PKCE and state; the identity comes from
// the userinfo endpoint. Admins manage the providers in
// Admin → Authentication (/api/v1/admin/auth/providers).

const (
	ssoStateCookie = "bedocu_sso"
	ssoCookiePath  = "/api/v1/auth/sso"
	ssoUnavailable = "sso_unavailable"
	// maxProviderBody bounds an admin provider request.
	maxProviderBody = 64 << 10
)

func registerSSORoutes(root *routeTable, d Deps) {
	if d.SSO == nil {
		return
	}
	lim := newIPLimiter(extStartsPerIP, time.Minute)
	root.handle("GET /api/v1/auth/sso/{id}/start", ResAuth, Public, rateLimited(d, lim, d.Auth.LoadSession(handleSSOStart(d))), sessionOnly())
	root.handle("GET /api/v1/auth/sso/{id}/callback", ResAuth, Public, rateLimited(d, lim, d.Auth.LoadSession(handleSSOCallback(d))), sessionOnly())
}

// ssoExt is the extProvider of a GUI provider.
func ssoExt(p ssoproviders.Provider) extProvider {
	return extProvider{
		key: p.Key(), method: auth.MethodSSO, unavailable: ssoUnavailable,
		meta:      map[string]any{"provider_id": p.ID, "provider_name": p.Name},
		groupSync: p.FieldGroups != "", adminGroup: p.AdminGroup, name: p.Name,
	}
}

// ssoPathID is the provider of /api/v1/auth/sso/{id}/...: a numeric id or
// the key of an env provider (0 = none).
func ssoPathID(r *http.Request, d Deps) int64 {
	id, ok := d.SSO.Resolve(r.Context(), r.PathValue("id"))
	if !ok {
		return 0
	}
	return id
}

// GET /api/v1/auth/sso/{id}/start?redirect=&popup=1[&link=1][&login_hint=]
// (login_hint and prompt=select_account only for template google)
func handleSSOStart(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		popup, redirect := q.Get("popup") == "1", safeRedirect(q.Get("redirect"))
		id := ssoPathID(r, d)
		_, prov, ok := d.SSO.Usable(r.Context(), id)
		if !ok {
			loginDone(w, r, ssoUnavailable, popup, redirect)
			return
		}
		flow := extFlow{
			Popup: popup, Redirect: redirect, Verifier: sso.NewVerifier(), Provider: id,
			Expires: d.Auth.Now().Add(extStateTTL).UnixMilli(),
		}
		if q.Get("link") == "1" {
			u := auth.UserFromContext(r.Context())
			if u == nil {
				loginDone(w, r, ssoNotSignedIn, popup, redirect)
				return
			}
			flow.LinkUser = u.ID
		}
		var err error
		if flow.State, _, err = auth.NewToken(); err != nil {
			internalError(w, r, d, "sso state", err)
			return
		}
		startRedirect(w, r, d, ssoStateCookie, ssoCookiePath, flow, prov.AuthURL(flow.State, flow.Verifier, q.Get("login_hint")))
	}
}

// GET /api/v1/auth/sso/{id}/callback?state=&code=
func handleSSOCallback(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := ssoPathID(r, d)
		flow, ok := readFlow(r, d, ssoStateCookie)
		setFlowCookie(w, d, ssoStateCookie, ssoCookiePath, "", -1) // single use
		p, prov, usable := d.SSO.Usable(r.Context(), id)
		x := extProvider{key: ssoproviders.Key(id), method: auth.MethodSSO, unavailable: ssoUnavailable,
			meta: map[string]any{"provider_id": id}}
		if usable {
			x = ssoExt(p)
		}
		if !checkCallback(w, r, d, x, flow, ok && flow.Provider == id) {
			return
		}
		fail := func(code string) { loginDone(w, r, code, flow.Popup, flow.Redirect) }
		if !usable {
			fail(ssoUnavailable)
			return
		}
		claims, err := prov.Exchange(r.Context(), r.URL.Query().Get("code"), flow.Verifier)
		if err != nil {
			d.Logger.WarnContext(r.Context(), "sso sign-in", "provider_id", id, "err", err)
			failedExt(r, d, x, 0, "", ssoUnavailable)
			fail(ssoUnavailable)
			return
		}
		extFinish(w, r, d, x, flow, claims)
	}
}

// --- Admin API ---

// AdminAuthProvider is one SSO provider in Admin → Authentication.
// Keep in sync with AdminAuthProvider in frontend/src/lib/api/types.ts.
type AdminAuthProvider struct {
	ID                 int64  `json:"id"`
	Name               string `json:"name"`
	Template           string `json:"template"` // github | gitlab | google | oidc | custom
	ClientID           string `json:"client_id"`
	HasSecret          bool   `json:"has_secret"` // the secret itself is never answered
	AuthURL            string `json:"auth_url"`
	TokenURL           string `json:"token_url"`
	UserinfoURL        string `json:"userinfo_url"`
	Scopes             string `json:"scopes"` // space-separated
	FieldSubject       string `json:"field_subject"`
	FieldUsername      string `json:"field_username"`
	FieldEmail         string `json:"field_email"`
	FieldDisplayName   string `json:"field_display_name"`
	FieldEmailVerified string `json:"field_email_verified"`
	FieldGroups        string `json:"field_groups"` // userinfo key of the groups claim ("" = no group sync)
	AdminGroup         string `json:"admin_group"`  // claimed group that grants admin ("" = off)
	TrustEmail         bool   `json:"trust_email"`
	Enabled            bool   `json:"enabled"`
	Position           int64  `json:"position"`
	RedirectURL        string `json:"redirect_url"`
	Source             string `json:"source"`  // gui | env
	EnvKey             string `json:"env_key"` // BEDOCU_SSO_PROVIDERS key ("" for gui)
	// Managed: an env provider still listed in BEDOCU_SSO_PROVIDERS
	// (read-only except enabled: other PATCH fields and DELETE answer
	// 409 provider_managed_by_env).
	Managed   bool   `json:"managed"`
	Status    string `json:"status"` // ok | off | error
	Error     string `json:"error,omitempty"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
	// IdentitiesCount: accounts linked to the provider; LastUsedAt: the
	// last sign-in through one of them (null = never).
	IdentitiesCount int64  `json:"identities_count"`
	LastUsedAt      *int64 `json:"last_used_at"`
}

// AdminAuthProvidersResponse is GET /api/v1/admin/auth/providers.
type AdminAuthProvidersResponse struct {
	Items               []AdminAuthProvider `json:"items"`
	SecretKeyConfigured bool                `json:"secret_key_configured"`
	Templates           []SSOTemplate       `json:"templates"`
}

// SSOTemplate is a provider template (internal/ssotemplates) the GUI form
// prefills from. Keep in sync with frontend/src/lib/api/types.ts.
type SSOTemplate struct {
	ID     string            `json:"id"`
	Label  string            `json:"label"`
	Hint   string            `json:"hint"`
	Values SSOTemplateValues `json:"values"`
}

// SSOTemplateValues are a template's endpoints, scopes and field mapping.
type SSOTemplateValues struct {
	AuthURL            string `json:"auth_url"`
	TokenURL           string `json:"token_url"`
	UserinfoURL        string `json:"userinfo_url"`
	Scopes             string `json:"scopes"`
	FieldSubject       string `json:"field_subject"`
	FieldUsername      string `json:"field_username"`
	FieldEmail         string `json:"field_email"`
	FieldDisplayName   string `json:"field_display_name"`
	FieldEmailVerified string `json:"field_email_verified"`
	TrustEmail         bool   `json:"trust_email"`
}

func ssoTemplates() []SSOTemplate {
	all := ssotemplates.All()
	out := make([]SSOTemplate, len(all))
	for i, t := range all {
		v := t.Values
		out[i] = SSOTemplate{ID: t.ID, Label: t.Label, Hint: t.Hint, Values: SSOTemplateValues{
			AuthURL: v.AuthURL, TokenURL: v.TokenURL, UserinfoURL: v.UserinfoURL, Scopes: v.Scopes,
			FieldSubject: v.FieldSubject, FieldUsername: v.FieldUsername, FieldEmail: v.FieldEmail,
			FieldDisplayName: v.FieldDisplayName, FieldEmailVerified: v.FieldEmailVerified, TrustEmail: v.TrustEmail,
		}}
	}
	return out
}

// providerRequest is the POST/PATCH body; absent = keep (create: default),
// client_secret "" = keep.
type providerRequest struct {
	Name               *string `json:"name"`
	Template           *string `json:"template"`
	ClientID           *string `json:"client_id"`
	ClientSecret       *string `json:"client_secret"`
	AuthURL            *string `json:"auth_url"`
	TokenURL           *string `json:"token_url"`
	UserinfoURL        *string `json:"userinfo_url"`
	Scopes             *string `json:"scopes"`
	FieldSubject       *string `json:"field_subject"`
	FieldUsername      *string `json:"field_username"`
	FieldEmail         *string `json:"field_email"`
	FieldDisplayName   *string `json:"field_display_name"`
	FieldEmailVerified *string `json:"field_email_verified"`
	FieldGroups        *string `json:"field_groups"`
	AdminGroup         *string `json:"admin_group"`
	TrustEmail         *bool   `json:"trust_email"`
	Enabled            *bool   `json:"enabled"`
	Position           *int64  `json:"position"`
}

func (p providerRequest) patch() ssoproviders.Patch {
	return ssoproviders.Patch{
		Name: p.Name, Template: p.Template, ClientID: p.ClientID, ClientSecret: p.ClientSecret,
		AuthURL: p.AuthURL, TokenURL: p.TokenURL, UserinfoURL: p.UserinfoURL, Scopes: p.Scopes,
		FieldSubject: p.FieldSubject, FieldUsername: p.FieldUsername, FieldEmail: p.FieldEmail,
		FieldDisplayName: p.FieldDisplayName, FieldEmailVerified: p.FieldEmailVerified,
		FieldGroups: p.FieldGroups, AdminGroup: p.AdminGroup,
		TrustEmail: p.TrustEmail, Enabled: p.Enabled, Position: p.Position,
	}
}

func adminProvider(p ssoproviders.Provider) AdminAuthProvider {
	return AdminAuthProvider{
		ID: p.ID, Name: p.Name, Template: p.Template, ClientID: p.ClientID, HasSecret: p.HasSecret,
		AuthURL: p.AuthURL, TokenURL: p.TokenURL, UserinfoURL: p.UserinfoURL, Scopes: p.Scopes,
		FieldSubject: p.FieldSubject, FieldUsername: p.FieldUsername, FieldEmail: p.FieldEmail,
		FieldDisplayName: p.FieldDisplayName, FieldEmailVerified: p.FieldEmailVerified,
		FieldGroups: p.FieldGroups, AdminGroup: p.AdminGroup,
		TrustEmail: p.TrustEmail, Enabled: p.Enabled, Position: p.Position,
		RedirectURL: p.RedirectURL, Source: p.Source(), EnvKey: p.EnvKey, Managed: p.Managed,
		Status: p.Status, Error: p.Error,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

func registerAdminSSORoutes(api *routeTable, d Deps) {
	if d.SSO == nil {
		return
	}
	api.handle("GET /api/v1/admin/auth/providers", ResAdmin, Admin, handleListProviders(d))
	api.handle("POST /api/v1/admin/auth/providers", ResAdmin, Admin, handleCreateProvider(d))
	api.handle("PATCH /api/v1/admin/auth/providers/{id}", ResAdmin, Admin, handleUpdateProvider(d))
	api.handle("DELETE /api/v1/admin/auth/providers/{id}", ResAdmin, Admin, handleDeleteProvider(d))
	api.handle("POST /api/v1/admin/auth/providers/discover", ResAdmin, Admin, handleDiscoverProvider(d))
	api.handle("POST /api/v1/admin/auth/providers/{id}/test", ResAdmin, Admin, handleTestProvider(d))
}

// writeProviderError answers a provider service error.
func writeProviderError(w http.ResponseWriter, r *http.Request, d Deps, err error) {
	var inv *ssoproviders.InvalidError
	switch {
	case errors.As(err, &inv):
		WriteError(w, http.StatusBadRequest, CodeInvalidProvider, inv.Msg)
	case errors.Is(err, ssoproviders.ErrNotFound):
		WriteError(w, http.StatusNotFound, CodeNotFound, "provider not found")
	case errors.Is(err, ssoproviders.ErrNameTaken):
		WriteError(w, http.StatusConflict, CodeProviderNameTaken, "another provider has this name")
	case errors.Is(err, ssoproviders.ErrDiscovery):
		WriteError(w, http.StatusBadGateway, CodeDiscoveryFailed, err.Error())
	case errors.Is(err, ssoproviders.ErrManagedByEnv):
		WriteError(w, http.StatusConflict, CodeProviderManagedByEnv, "this provider is declared in BEDOCU_SSO_PROVIDERS; only enabled can change here, the rest in .env")
	case errors.Is(err, ssoproviders.ErrSecretKeyMissing):
		WriteError(w, http.StatusConflict, CodeSecretKeyMissing, "set BEDOCU_SECRET_KEY to store client secrets")
	default:
		internalError(w, r, d, "sso provider", err)
	}
}

// GET /api/v1/admin/auth/providers
func handleListProviders(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		list, err := d.SSO.List(r.Context())
		if err != nil {
			internalError(w, r, d, "list sso providers", err)
			return
		}
		stats, err := identityStats(r.Context(), d)
		if err != nil {
			internalError(w, r, d, "identity stats", err)
			return
		}
		res := AdminAuthProvidersResponse{Items: make([]AdminAuthProvider, len(list)), SecretKeyConfigured: d.SSO.KeyConfigured(), Templates: ssoTemplates()}
		for i, p := range list {
			res.Items[i] = withIdentityStats(adminProvider(p), stats)
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, res)
	}
}

// POST /api/v1/admin/auth/providers → 201
func handleCreateProvider(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req providerRequest
		if !decodeJSON(w, r, maxProviderBody, &req) {
			return
		}
		u := auth.UserFromContext(r.Context())
		p, err := d.SSO.Create(r.Context(), req.patch(), u.ID)
		if err != nil {
			writeProviderError(w, r, d, err)
			return
		}
		logAdmin(d, r, "auth_provider_create", "auth_provider", p.ID, map[string]any{"name": p.Name, "template": p.Template})
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusCreated, adminProvider(p))
	}
}

// PATCH /api/v1/admin/auth/providers/{id}
func handleUpdateProvider(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		var req providerRequest
		if !decodeJSON(w, r, maxProviderBody, &req) {
			return
		}
		p, changed, err := d.SSO.Update(r.Context(), id, req.patch())
		if err != nil {
			writeProviderError(w, r, d, err)
			return
		}
		if len(changed) > 0 {
			logAdmin(d, r, "auth_provider_update", "auth_provider", p.ID, map[string]any{
				"name": p.Name, "template": p.Template, "changed": changed,
			})
		}
		res := adminProvider(p)
		if stats, err := identityStats(r.Context(), d); err == nil {
			res = withIdentityStats(res, stats)
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, res)
	}
}

// DELETE /api/v1/admin/auth/providers/{id} → 204 (its identities go too)
func handleDeleteProvider(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		p, n, err := d.SSO.Delete(r.Context(), id)
		if err != nil {
			writeProviderError(w, r, d, err)
			return
		}
		logAdmin(d, r, "auth_provider_delete", "auth_provider", p.ID, map[string]any{
			"name": p.Name, "template": p.Template, "identities": n,
		})
		w.WriteHeader(http.StatusNoContent)
	}
}

// DiscoverRequest is POST /api/v1/admin/auth/providers/discover.
type DiscoverRequest struct {
	Issuer string `json:"issuer"`
}

// DiscoverResponse are the endpoints the issuer publishes.
// Keep in sync with ProviderDiscovery in frontend/src/lib/api/types.ts.
type DiscoverResponse struct {
	AuthURL     string `json:"auth_url"`
	TokenURL    string `json:"token_url"`
	UserinfoURL string `json:"userinfo_url"`
}

// POST /api/v1/admin/auth/providers/discover {issuer}: OpenID Connect
// discovery for the oidc template's form. Read-only, not audit-logged.
func handleDiscoverProvider(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req DiscoverRequest
		if !decodeJSON(w, r, maxProviderBody, &req) {
			return
		}
		e, err := d.SSO.Discover(r.Context(), req.Issuer)
		if err != nil {
			if errors.Is(err, ssoproviders.ErrDiscovery) {
				d.Logger.WarnContext(r.Context(), "openid discovery", "issuer", req.Issuer, "err", err)
			}
			writeProviderError(w, r, d, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, DiscoverResponse{AuthURL: e.AuthURL, TokenURL: e.TokenURL, UserinfoURL: e.UserinfoURL})
	}
}
