package httpapi

import (
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/oauthapps"
)

// Managing OAuth applications (v9.0.0): admins register them (Admin →
// Applications), users see and revoke what they allowed (Settings →
// Authorized apps). The OAuth flow itself is in oauth.go.

// OAuthAppResponse is a registered application, without its secret.
// Keep in sync with OAuthApp in frontend/src/lib/api/types.ts.
type OAuthAppResponse struct {
	ID           int64    `json:"id"`
	Name         string   `json:"name"`
	ClientID     string   `json:"client_id"`
	RedirectURIs []string `json:"redirect_uris"`
	LogoURL      *string  `json:"logo_url"`
	Enabled      bool     `json:"enabled"`
	CreatedAt    int64    `json:"created_at"`
	UpdatedAt    int64    `json:"updated_at"`
}

// OAuthAppListItem is a row of GET /api/v1/admin/oauth-apps.
type OAuthAppListItem struct {
	OAuthAppResponse
	CreatedBy  *UserRef `json:"created_by"`   // null = deleted user
	Users      int64    `json:"users"`        // who authorized it
	LastUsedAt *int64   `json:"last_used_at"` // null = never used
}

// OAuthAppSecretResponse answers a registration and a secret rotation: the
// only times the client secret is shown.
type OAuthAppSecretResponse struct {
	OAuthAppResponse
	ClientSecret string `json:"client_secret"`
}

// CreateOAuthAppRequest is the body of POST /api/v1/admin/oauth-apps.
type CreateOAuthAppRequest struct {
	Name         string   `json:"name"`
	RedirectURIs []string `json:"redirect_uris"`
}

// UpdateOAuthAppRequest is the body of PATCH /api/v1/admin/oauth-apps/{id};
// absent fields stay as they are.
type UpdateOAuthAppRequest struct {
	Name         *string   `json:"name"`
	RedirectURIs *[]string `json:"redirect_uris"`
	Enabled      *bool     `json:"enabled"`
}

// OAuthGrantResponse is an app a user allowed (Settings → Authorized apps).
// Keep in sync with OAuthGrant in frontend/src/lib/api/types.ts.
type OAuthGrantResponse struct {
	ID         int64       `json:"id"`
	App        OAuthAppRef `json:"app"`
	AppEnabled bool        `json:"app_enabled"`
	Scopes     []string    `json:"scopes"`
	CreatedAt  int64       `json:"created_at"`
	LastUsedAt *int64      `json:"last_used_at"` // null = never used
}

// OAuthAppUserResponse is a user who allowed an app.
type OAuthAppUserResponse struct {
	ID          int64    `json:"id"` // of the grant
	User        UserRef  `json:"user"`
	DisplayName string   `json:"display_name"`
	Scopes      []string `json:"scopes"`
	CreatedAt   int64    `json:"created_at"`
	LastUsedAt  *int64   `json:"last_used_at"`
}

func registerOAuthAppRoutes(api *routeTable, d Deps) {
	api.handleFunc("GET /api/v1/me/oauth-grants", ResMe, Self, handleListOAuthGrants(d), sessionOnly())
	api.handleFunc("DELETE /api/v1/me/oauth-grants/{id}", ResMe, Self, handleRevokeOAuthGrant(d), sessionOnly())

	api.handle("GET /api/v1/admin/oauth-apps", ResAdmin, Admin, handleListOAuthApps(d))
	api.handle("POST /api/v1/admin/oauth-apps", ResAdmin, Admin, handleCreateOAuthApp(d))
	api.handle("PATCH /api/v1/admin/oauth-apps/{id}", ResAdmin, Admin, handleUpdateOAuthApp(d))
	api.handle("DELETE /api/v1/admin/oauth-apps/{id}", ResAdmin, Admin, handleDeleteOAuthApp(d))
	api.handle("POST /api/v1/admin/oauth-apps/{id}/rotate-secret", ResAdmin, Admin, handleRotateOAuthAppSecret(d))
	api.handle("POST /api/v1/admin/oauth-apps/{id}/logo", ResAdmin, Admin, handleSetOAuthAppLogo(d))
	api.handle("DELETE /api/v1/admin/oauth-apps/{id}/logo", ResAdmin, Admin, handleDeleteOAuthAppLogo(d))
	api.handle("GET /api/v1/admin/oauth-apps/{id}/grants", ResAdmin, Admin, handleListOAuthAppUsers(d))
	api.handle("DELETE /api/v1/admin/oauth-apps/{id}/grants/{grant_id}", ResAdmin, Admin, handleRevokeOAuthAppUser(d))
	if d.Users != nil {
		api.handle("GET /api/v1/admin/users/{id}/oauth-grants", ResAdmin, Admin, handleListUserOAuthGrants(d))
	}
}

func oauthAppResponse(a oauthapps.App) OAuthAppResponse {
	return OAuthAppResponse{
		ID: a.ID, Name: a.Name, ClientID: a.ClientID, RedirectURIs: a.RedirectURIs,
		LogoURL: oauthLogoURL(a.ID, a.Logo), Enabled: !a.Disabled, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
	}
}

func oauthGrantResponses(grants []oauthapps.Grant) []OAuthGrantResponse {
	out := make([]OAuthGrantResponse, len(grants))
	for i, g := range grants {
		out[i] = OAuthGrantResponse{
			ID: g.ID, App: OAuthAppRef{ID: g.AppID, Name: g.AppName, LogoURL: oauthLogoURL(g.AppID, g.AppLogo)},
			AppEnabled: !g.AppDisabled, Scopes: g.Scopes, CreatedAt: g.CreatedAt, LastUsedAt: g.LastUsedAt,
		}
	}
	return out
}

func writeOAuthAppError(w http.ResponseWriter, r *http.Request, d Deps, what string, err error) {
	var inv *oauthapps.InvalidError
	var mbe *http.MaxBytesError
	switch {
	case errors.Is(err, oauthapps.ErrNotFound):
		WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
	case errors.As(err, &inv):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, inv.Msg)
	case errors.Is(err, oauthapps.ErrTooLarge), errors.As(err, &mbe):
		WriteError(w, http.StatusRequestEntityTooLarge, CodeTooLarge,
			"the image is larger than "+strconv.FormatInt(d.OAuthApps.MaxLogoBytes()>>10, 10)+" KB")
	case errors.Is(err, oauthapps.ErrType):
		WriteError(w, http.StatusUnsupportedMediaType, CodeUnsupportedType, "use a PNG, JPEG, GIF or WebP image")
	case errors.Is(err, oauthapps.ErrInvalidImage):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "the image can't be read or is too large in pixels")
	default:
		internalError(w, r, d, what, err)
	}
}

func logOAuthApp(d Deps, r *http.Request, action string, a oauthapps.App, meta map[string]any) {
	if meta == nil {
		meta = map[string]any{}
	}
	meta["name"], meta["client_id"] = a.Name, a.ClientID
	logAdmin(d, r, action, "oauth_app", a.ID, meta)
}

// GET /api/v1/admin/oauth-apps
func handleListOAuthApps(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		apps, err := d.OAuthApps.List(r.Context())
		if err != nil {
			internalError(w, r, d, "list oauth apps", err)
			return
		}
		items := make([]OAuthAppListItem, len(apps))
		for i, a := range apps {
			items[i] = OAuthAppListItem{OAuthAppResponse: oauthAppResponse(a), CreatedBy: userRef(a.CreatedBy, a.Creator), Users: a.Users}
			if a.LastUsedAt != 0 {
				items[i].LastUsedAt = &a.LastUsedAt
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, map[string]any{"items": items})
	}
}

// POST /api/v1/admin/oauth-apps
func handleCreateOAuthApp(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req CreateOAuthAppRequest
		if !decodeJSON(w, r, 32<<10, &req) {
			return
		}
		a, secret, err := d.OAuthApps.Create(r.Context(), auth.UserFromContext(r.Context()).ID, req.Name, req.RedirectURIs)
		if err != nil {
			writeOAuthAppError(w, r, d, "create oauth app", err)
			return
		}
		logOAuthApp(d, r, "oauth_app_create", a, map[string]any{"redirect_uris": a.RedirectURIs})
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusCreated, OAuthAppSecretResponse{OAuthAppResponse: oauthAppResponse(a), ClientSecret: secret})
	}
}

// PATCH /api/v1/admin/oauth-apps/{id}
func handleUpdateOAuthApp(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		var req UpdateOAuthAppRequest
		if !decodeJSON(w, r, 32<<10, &req) {
			return
		}
		u := oauthapps.Update{Name: req.Name, RedirectURIs: req.RedirectURIs}
		if req.Enabled != nil {
			disabled := !*req.Enabled
			u.Disabled = &disabled
		}
		old, a, err := d.OAuthApps.Update(r.Context(), id, u)
		if err != nil {
			writeOAuthAppError(w, r, d, "update oauth app", err)
			return
		}
		meta := map[string]any{}
		if a.Name != old.Name {
			meta["old_name"] = old.Name
		}
		if !slices.Equal(a.RedirectURIs, old.RedirectURIs) {
			meta["changed"] = []string{"redirect_uris"}
			meta["redirect_uris"], meta["old_redirect_uris"] = a.RedirectURIs, old.RedirectURIs
		}
		if a.Disabled != old.Disabled {
			meta["enabled"] = !a.Disabled
		}
		if len(meta) > 0 {
			logOAuthApp(d, r, "oauth_app_update", a, meta)
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, oauthAppResponse(a))
	}
}

// DELETE /api/v1/admin/oauth-apps/{id}: the app loses access everywhere.
func handleDeleteOAuthApp(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		a, err := d.OAuthApps.Delete(r.Context(), id)
		if err != nil {
			writeOAuthAppError(w, r, d, "delete oauth app", err)
			return
		}
		logOAuthApp(d, r, "oauth_app_delete", a, nil)
		w.WriteHeader(http.StatusNoContent)
	}
}

// POST /api/v1/admin/oauth-apps/{id}/rotate-secret
func handleRotateOAuthAppSecret(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		a, secret, err := d.OAuthApps.RotateSecret(r.Context(), id)
		if err != nil {
			writeOAuthAppError(w, r, d, "rotate oauth app secret", err)
			return
		}
		logOAuthApp(d, r, "oauth_app_secret_rotate", a, nil)
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, OAuthAppSecretResponse{OAuthAppResponse: oauthAppResponse(a), ClientSecret: secret})
	}
}

// POST /api/v1/admin/oauth-apps/{id}/logo: multipart/form-data with one
// "file" part, processed and limited like a personal logo.
func handleSetOAuthAppLogo(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, d.OAuthApps.MaxLogoBytes()+64<<10)
		mr, err := r.MultipartReader()
		if err != nil {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "expected multipart/form-data with a file part")
			return
		}
		for {
			part, err := mr.NextPart()
			if errors.Is(err, io.EOF) {
				WriteError(w, http.StatusBadRequest, CodeBadRequest, "missing file part")
				return
			}
			if err != nil {
				writeOAuthAppError(w, r, d, "read oauth app logo", err)
				return
			}
			if part.FormName() != "file" {
				_ = part.Close()
				continue
			}
			a, err := d.OAuthApps.SetLogo(r.Context(), id, part)
			_ = part.Close()
			if err != nil {
				writeOAuthAppError(w, r, d, "set oauth app logo", err)
				return
			}
			logOAuthApp(d, r, "oauth_app_update", a, map[string]any{"changed": []string{"logo"}})
			w.Header().Set("Cache-Control", "no-store")
			WriteJSON(w, http.StatusOK, oauthAppResponse(a))
			return
		}
	}
}

// DELETE /api/v1/admin/oauth-apps/{id}/logo (204, also when there was none)
func handleDeleteOAuthAppLogo(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		a, err := d.OAuthApps.DeleteLogo(r.Context(), id)
		switch {
		case err == nil:
			logOAuthApp(d, r, "oauth_app_update", a, map[string]any{"changed": []string{"logo"}})
		case errors.Is(err, oauthapps.ErrNoLogo):
		default:
			writeOAuthAppError(w, r, d, "delete oauth app logo", err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// GET /api/v1/admin/oauth-apps/{id}/grants: the users who allowed the app.
func handleListOAuthAppUsers(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		grants, err := d.OAuthApps.AppGrants(r.Context(), id)
		if err != nil {
			writeOAuthAppError(w, r, d, "list oauth app grants", err)
			return
		}
		items := make([]OAuthAppUserResponse, len(grants))
		for i, g := range grants {
			items[i] = OAuthAppUserResponse{
				ID: g.ID, User: UserRef{ID: g.UserID, Username: g.Username}, DisplayName: g.DisplayName,
				Scopes: g.Scopes, CreatedAt: g.CreatedAt, LastUsedAt: g.LastUsedAt,
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, map[string]any{"items": items})
	}
}

// DELETE /api/v1/admin/oauth-apps/{id}/grants/{grant_id}
func handleRevokeOAuthAppUser(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		grantID, err := strconv.ParseInt(r.PathValue("grant_id"), 10, 64)
		if err != nil || grantID <= 0 {
			WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
			return
		}
		g, err := d.OAuthApps.RevokeAppGrant(r.Context(), id, grantID)
		if err != nil {
			writeOAuthAppError(w, r, d, "revoke oauth grant", err)
			return
		}
		logAdmin(d, r, "oauth_grant_revoke", "oauth_app", id, map[string]any{
			"app": g.AppName, "username": g.Username, "scopes": g.Scopes.String(),
		})
		w.WriteHeader(http.StatusNoContent)
	}
}

// GET /api/v1/admin/users/{id}/oauth-grants
func handleListUserOAuthGrants(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		if _, err := d.Users.Get(r.Context(), id); err != nil {
			writeAdminError(w, r, d, "get user", err)
			return
		}
		writeOAuthGrants(w, r, d, id)
	}
}

func writeOAuthGrants(w http.ResponseWriter, r *http.Request, d Deps, userID int64) {
	grants, err := d.OAuthApps.UserGrants(r.Context(), userID)
	if err != nil {
		internalError(w, r, d, "list oauth grants", err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusOK, map[string]any{"items": oauthGrantResponses(grants)})
}

// GET /api/v1/me/oauth-grants
func handleListOAuthGrants(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		writeOAuthGrants(w, r, d, auth.UserFromContext(r.Context()).ID)
	}
}

// DELETE /api/v1/me/oauth-grants/{id}: the app loses access at once.
func handleRevokeOAuthGrant(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		g, err := d.OAuthApps.RevokeUserGrant(r.Context(), auth.UserFromContext(r.Context()).ID, id)
		if err != nil {
			writeOAuthAppError(w, r, d, "revoke oauth grant", err)
			return
		}
		record(d, r, audit.Entry{
			Category: audit.CatSettings, Action: "oauth_grant_revoke", TargetType: "oauth_app", TargetID: audit.ID(g.AppID),
			Meta: map[string]any{"app": g.AppName, "scopes": g.Scopes.String()},
		})
		w.WriteHeader(http.StatusNoContent)
	}
}
