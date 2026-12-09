package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/prefs"
)

// PreferencesPatch is the body of PATCH /api/v1/me/preferences: every
// field is optional, absent fields are kept.
// Keep in sync with PreferencesPatch in frontend/src/lib/api/types.ts.
type PreferencesPatch = prefs.Patch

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
		data, ok := readJSONBody(w, r, 4<<10)
		if !ok {
			return
		}
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "invalid JSON body or unknown preference")
			return
		}
		if req.Empty() {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "nothing to update")
			return
		}
		p, changed, err := d.Prefs.Update(r.Context(), u.ID, req)
		var inv *prefs.InvalidError
		switch {
		case err == nil:
		case errors.As(err, &inv):
			WriteError(w, http.StatusBadRequest, CodeBadRequest, inv.Field+" "+inv.Msg)
			return
		default:
			d.Logger.ErrorContext(r.Context(), "update preferences", "err", err)
			WriteError(w, http.StatusInternalServerError, CodeInternal, "internal error")
			return
		}
		if d.Insights != nil && !p.ViewerInsights {
			d.Insights.LeaveAll(u.ID) // opted out: no longer shown as online
		}
		if d.Notify != nil && slices.Contains(changed, "silent_notifications") {
			// What arrived while silent stays quiet once the badge is back.
			if err := d.Notify.MarkSeen(r.Context(), u.ID); err != nil {
				d.Logger.ErrorContext(r.Context(), "mark notifications seen", "err", err)
			}
		}
		if len(changed) > 0 {
			record(d, r, audit.Entry{Category: audit.CatSettings, Action: "preferences_update", Meta: map[string]any{"changed": changed}})
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, p)
	}
}
