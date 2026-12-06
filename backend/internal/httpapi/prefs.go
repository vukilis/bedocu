package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/prefs"
)

// PreferencesPatch is the body of PATCH /api/v1/me/preferences. Only the
// theme can be changed for now; the settings page (Phase 7) adds the rest.
type PreferencesPatch struct {
	Theme *string `json:"theme"`
}

func registerPrefsRoutes(api *http.ServeMux, d Deps) {
	api.HandleFunc("GET /api/v1/me/preferences", handleGetPrefs(d))
	api.HandleFunc("PATCH /api/v1/me/preferences", handlePatchPrefs(d))
}

// handleGetPrefs returns the user's effective preferences (row over defaults).
func handleGetPrefs(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		p, err := d.Prefs.Get(r.Context(), u.ID)
		if err != nil {
			d.Logger.ErrorContext(r.Context(), "get preferences", "err", err)
			WriteError(w, http.StatusInternalServerError, CodeInternal, "internal error")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, p)
	}
}

// handlePatchPrefs updates the given preferences and returns the effective set.
func handlePatchPrefs(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		var req PreferencesPatch
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "invalid JSON body (only theme can be changed)")
			return
		}
		if req.Theme == nil {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "nothing to update")
			return
		}
		p, err := d.Prefs.SetTheme(r.Context(), u.ID, *req.Theme)
		switch {
		case err == nil:
		case errors.Is(err, prefs.ErrInvalid):
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "theme must be light, dark or system")
			return
		default:
			d.Logger.ErrorContext(r.Context(), "set theme", "err", err)
			WriteError(w, http.StatusInternalServerError, CodeInternal, "internal error")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, p)
	}
}
