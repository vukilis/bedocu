package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/branding"
	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/prefs"
)

// PreferencesPatch is the body of PATCH /api/v1/me/preferences: every
// field is optional, absent fields are kept.
// Keep in sync with PreferencesPatch in frontend/src/lib/api/types.ts.
type PreferencesPatch = prefs.Patch

func registerPrefsRoutes(api *routeTable, d Deps) {
	api.handleFunc("GET /api/v1/me/preferences", ResMe, Self, handleGetPrefs(d),
		doc("Get your preferences", returns(prefs.Preferences{})))
	api.handleFunc("PATCH /api/v1/me/preferences", ResMe, Self, handlePatchPrefs(d),
		doc("Change your preferences", takes(PreferencesPatch{}), returns(prefs.Preferences{}),
			detail("Send only the preferences to change; an unknown one is refused.")))
	api.handleFunc("DELETE /api/v1/me/preferences", ResMe, Self, handleResetPrefs(d),
		doc("Reset your preferences", returns(prefs.Preferences{}),
			detail("Everything goes back to the defaults of this instance, except keyboard shortcuts.")))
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
		before, p, changed, err := d.Prefs.UpdateDiff(r.Context(), u.ID, req)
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
		prefsSideEffects(d, r, u.ID, p, changed)
		// Personal branding is logged per key with its values; everything
		// else as one list of names.
		brand := map[string][2]string{
			"brand_name":        {before.BrandName, p.BrandName},
			"brand_description": {before.BrandDescription, p.BrandDescription},
		}
		changed = slices.DeleteFunc(changed, func(name string) bool {
			v, ok := brand[name]
			if ok {
				record(d, r, audit.Entry{
					Category: audit.CatSettings, Action: "brand_update", TargetType: "user", TargetID: audit.ID(u.ID),
					Meta: map[string]any{"key": name, "old": truncAudit(v[0]), "new": truncAudit(v[1])},
				})
			}
			return ok
		})
		if len(changed) > 0 {
			record(d, r, audit.Entry{Category: audit.CatSettings, Action: "preferences_update", Meta: map[string]any{"changed": changed}})
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, p)
	}
}

// handleResetPrefs is DELETE /api/v1/me/preferences: every preference of
// the Preferences page back to its default, the personal logo removed;
// keyboard shortcuts stay. Answers the effective set.
func handleResetPrefs(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		_, p, changed, err := d.Prefs.Reset(r.Context(), u.ID)
		if err != nil {
			internalError(w, r, d, "reset preferences", err)
			return
		}
		if d.Branding != nil {
			switch err := d.Branding.DeleteUserLogo(r.Context(), u.ID); {
			case err == nil:
				changed = append(changed, "brand_logo")
			case errors.Is(err, branding.ErrNoLogo):
			default:
				internalError(w, r, d, "reset preferences: delete user logo", err)
				return
			}
			if p, err = d.Prefs.Get(r.Context(), u.ID); err != nil {
				internalError(w, r, d, "get preferences", err)
				return
			}
		}
		prefsSideEffects(d, r, u.ID, p, changed)
		if len(changed) > 0 {
			record(d, r, audit.Entry{Category: audit.CatSettings, Action: "preferences_reset", Meta: map[string]any{"changed": changed}})
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, p)
	}
}

// prefsSideEffects follows a preferences change (PATCH or reset).
func prefsSideEffects(d Deps, r *http.Request, userID int64, p prefs.Preferences, changed []string) {
	if d.Insights != nil && !p.ViewerInsights {
		// Opted out: no longer shown as online.
		for _, id := range d.Insights.LeaveAll(userID) {
			emit(d, r, documentEvent(d, r, events.PresenceChanged, id))
		}
	}
	if d.Notify != nil && slices.Contains(changed, "silent_notifications") {
		// What arrived while silent stays quiet once the badge is back.
		if err := d.Notify.MarkSeen(r.Context(), userID); err != nil {
			d.Logger.ErrorContext(r.Context(), "mark notifications seen", "err", err)
		} else {
			emit(d, r, events.Event{Type: events.NotificationSeen, ActorID: userID, UserIDs: []int64{userID}})
		}
	}
}
