package httpapi

import (
	"errors"
	"net/http"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/embedproviders"
)

// Embed providers (v9.0.0, decided 2026-12-25): Admin → Integrations turns
// them on and off on top of BEDOCU_EMBEDS.

// EmbedProviderResponse is one provider. Keep in sync with
// AdminEmbedProvider in frontend/src/lib/api/types.ts.
type EmbedProviderResponse struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Enabled bool   `json:"enabled"`
	// FromEnv: BEDOCU_EMBEDS lists it.
	FromEnv bool `json:"from_env"`
	// Overridden: an admin switched it by hand, which wins over
	// BEDOCU_EMBEDS until it is reset; UpdatedAt (unix ms) and UpdatedBy say
	// when and who (null = not overridden, or a deleted account).
	Overridden bool     `json:"overridden"`
	UpdatedAt  *int64   `json:"updated_at"`
	UpdatedBy  *UserRef `json:"updated_by"`
}

// UpdateEmbedProviderRequest is the body of PATCH /api/v1/admin/embeds/{id}.
type UpdateEmbedProviderRequest struct {
	Enabled *bool `json:"enabled"` // required
}

func registerAdminEmbedRoutes(api *routeTable, d Deps) {
	api.handle("GET /api/v1/admin/embeds", ResAdmin, Admin, handleListEmbedProviders(d))
	api.handle("PATCH /api/v1/admin/embeds/{id}", ResAdmin, Admin, handleUpdateEmbedProvider(d))
	api.handle("DELETE /api/v1/admin/embeds/{id}", ResAdmin, Admin, handleResetEmbedProvider(d))
}

func embedProviderResponse(s embedproviders.Status) EmbedProviderResponse {
	r := EmbedProviderResponse{
		ID: s.ID, Label: s.Label, Enabled: s.Enabled, FromEnv: s.FromEnv, Overridden: s.Overridden,
		UpdatedBy: userRef(s.UpdatedBy, s.UpdatedByUsername),
	}
	if s.Overridden {
		r.UpdatedAt = &s.UpdatedAt
	}
	return r
}

func writeEmbedError(w http.ResponseWriter, r *http.Request, d Deps, what string, err error) {
	if errors.Is(err, embedproviders.ErrNotFound) {
		WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
		return
	}
	internalError(w, r, d, what, err)
}

// logEmbedUpdate records a change; the target is the provider's id.
func logEmbedUpdate(d Deps, r *http.Request, s embedproviders.Status, reset bool) {
	record(d, r, audit.Entry{
		Category: audit.CatAdmin, Action: audit.ActionEmbedUpdate, TargetType: audit.TargetEmbedProvider, TargetID: s.ID,
		Meta: map[string]any{"provider": s.Label, "enabled": s.Enabled, "reset": reset},
	})
}

// GET /api/v1/admin/embeds: every provider bedocu knows, on or off.
func handleListEmbedProviders(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sts, err := d.Embeds.List(r.Context())
		if err != nil {
			internalError(w, r, d, "list embed providers", err)
			return
		}
		items := make([]EmbedProviderResponse, len(sts))
		for i, s := range sts {
			items[i] = embedProviderResponse(s)
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, map[string]any{"items": items})
	}
}

// PATCH /api/v1/admin/embeds/{id} {enabled}: switches a provider by hand.
func handleUpdateEmbedProvider(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req UpdateEmbedProviderRequest
		if !decodeJSON(w, r, 1<<10, &req) {
			return
		}
		if req.Enabled == nil {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "enabled is required")
			return
		}
		s, changed, err := d.Embeds.SetEnabled(r.Context(), r.PathValue("id"), *req.Enabled, auth.UserFromContext(r.Context()).ID)
		if err != nil {
			writeEmbedError(w, r, d, "update embed provider", err)
			return
		}
		if changed {
			logEmbedUpdate(d, r, s, false)
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, embedProviderResponse(s))
	}
}

// DELETE /api/v1/admin/embeds/{id}: drops the admin's switch, so the
// provider follows BEDOCU_EMBEDS again. 204 also when there was none.
func handleResetEmbedProvider(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, changed, err := d.Embeds.Reset(r.Context(), r.PathValue("id"))
		if err != nil {
			writeEmbedError(w, r, d, "reset embed provider", err)
			return
		}
		if changed {
			logEmbedUpdate(d, r, s, true)
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
