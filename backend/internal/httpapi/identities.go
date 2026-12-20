package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/ssoproviders"
)

// Linked identities (v5.0.0): the external accounts (SSO providers) that sign the
// user in, listed and unlinked in Settings → Security.

// IdentityResponse is one linked identity.
// Keep in sync with Identity in frontend/src/lib/api/types.ts.
type IdentityResponse struct {
	ID         int64  `json:"id"`
	Provider   string `json:"provider"` // sso:<id> (older rows may hold another provider name)
	Label      string `json:"label"`    // the SSO provider's name, "Deleted provider", or the raw provider
	Template   string `json:"template"` // the SSO provider's template ("" when deleted)
	Email      string `json:"email"`    // as the provider reported it at the last sign-in
	CreatedAt  int64  `json:"created_at"`
	LastUsedAt int64  `json:"last_used_at"`
}

// IdentitiesResponse is GET /api/v1/me/identities.
type IdentitiesResponse struct {
	Items []IdentityResponse `json:"items"`
}

func registerIdentityRoutes(api *routeTable, d Deps) {
	api.handleFunc("GET /api/v1/me/identities", ResMe, Self, handleListIdentities(d), sessionOnly())
	api.handleFunc("DELETE /api/v1/me/identities/{id}", ResMe, Self, handleUnlinkIdentity(d), sessionOnly())
}

// GET /api/v1/me/identities
func handleListIdentities(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		items, err := d.Auth.Identities(r.Context(), u.ID)
		if err != nil {
			internalError(w, r, d, "list identities", err)
			return
		}
		res := IdentitiesResponse{Items: make([]IdentityResponse, len(items))}
		for i, it := range items {
			label, template := identityLabel(r.Context(), d, it.Provider)
			res.Items[i] = IdentityResponse{
				ID: it.ID, Provider: it.Provider, Label: label, Template: template,
				Email: it.Email, CreatedAt: it.CreatedAt, LastUsedAt: it.LastUsedAt,
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, res)
	}
}

// identityLabel names an identity's provider for Settings → Security.
func identityLabel(ctx context.Context, d Deps, provider string) (label, template string) {
	if id, ok := ssoproviders.ParseKey(provider); ok {
		if d.SSO != nil {
			if p, err := d.SSO.Get(ctx, id); err == nil {
				return p.Name, p.Template
			}
		}
		return "Deleted provider", ""
	}
	if l, ok := methodLabels[provider]; ok {
		return l, provider
	}
	return provider, provider
}

// canStillSignIn reports whether an account has a way in besides the
// identity or passkey being removed: a password (password method
// available), a verified email for an available email method, another
// identity of an available provider, or a passkey (passkey method
// available; passkeys = how many remain).
func canStillSignIn(d Deps, u gen.User, rest []gen.UserIdentity, passkeys int64) bool {
	if u.PasswordHash != "" && methodAvailable(d, config.MethodPassword) {
		return true
	}
	if u.Email != "" && u.EmailVerifiedAt != nil &&
		(methodAvailable(d, config.MethodEmailCode) || methodAvailable(d, config.MethodMagicLink)) {
		return true
	}
	if passkeys > 0 && methodAvailable(d, config.MethodPasskey) {
		return true
	}
	return slices.ContainsFunc(rest, func(i gen.UserIdentity) bool { return methodAvailable(d, i.Provider) })
}

// DELETE /api/v1/me/identities/{id}: 409 last_sign_in_method when it is the
// account's only way in.
func handleUnlinkIdentity(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		removed, err := d.Auth.UnlinkIdentity(r.Context(), u.ID, id, func(acc gen.User, rest []gen.UserIdentity, passkeys int64) bool {
			return canStillSignIn(d, acc, rest, passkeys)
		})
		switch {
		case errors.Is(err, auth.ErrIdentityNotFound):
			WriteError(w, http.StatusNotFound, CodeNotFound, "identity not found")
			return
		case errors.Is(err, auth.ErrLastSignInMethod):
			WriteError(w, http.StatusConflict, CodeLastSignInMethod, "this is the account's only way to sign in")
			return
		case err != nil:
			internalError(w, r, d, "unlink identity", err)
			return
		}
		record(d, r, audit.Entry{
			Category: audit.CatSettings, Action: "identity_unlink", TargetType: "user", TargetID: audit.ID(u.ID),
			Meta: map[string]any{"provider": removed.Provider, "email": removed.Email},
		})
		w.WriteHeader(http.StatusNoContent)
	}
}
