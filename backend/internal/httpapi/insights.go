package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/insights"
	"github.com/vukilis/bedocu/internal/locks"
	"github.com/vukilis/bedocu/internal/rbac"
)

// CodeInsightsDisabled: 403, the requesting user has viewer insights off.
const CodeInsightsDisabled = "insights_disabled"

// PresenceTokenHeader carries a read view's presence token on DELETE.
const PresenceTokenHeader = "X-Presence-Token"

// PresenceRequest is the body of PUT /api/v1/documents/{id}/presence.
type PresenceRequest struct {
	Token string `json:"token"`
}

// PresenceResponse lists the other users who have the note open right now
// (empty unless the caller may see viewer insights of the note).
// Keep in sync with PresenceResponse in frontend/src/lib/api/types.ts.
type PresenceResponse struct {
	Online []UserRef `json:"online"`
	// Guests is how many people have the note open through its public link
	// right now (0 unless the caller may see its insights).
	Guests int `json:"guests"`
}

// Viewer is one user in a note's viewer insights. Timestamps are unix ms.
// Keep in sync with Viewer in frontend/src/lib/api/types.ts.
type Viewer struct {
	User          UserRef `json:"user"`
	FirstViewedAt int64   `json:"first_viewed_at"`
	LastViewedAt  int64   `json:"last_viewed_at"`
	ViewCount     int64   `json:"view_count"`
	// Online: the user has the note's read view open right now.
	Online bool `json:"online"`
}

// ViewerInsights is the body of GET /api/v1/documents/{id}/views: totals
// plus one page of viewers (last view first).
// Keep in sync with ViewerInsights in frontend/src/lib/api/types.ts.
type ViewerInsights struct {
	Viewers    int64    `json:"viewers"`
	Views      int64    `json:"views"`
	Items      []Viewer `json:"items"`
	NextCursor *string  `json:"next_cursor"`
}

func registerInsightsRoutes(api *routeTable, d Deps) {
	api.handleFunc("POST /api/v1/documents/{id}/views", ResDocuments, Read, handleRecordView(d))
	api.handleFunc("GET /api/v1/documents/{id}/views", ResDocuments, Read, handleListViews(d))
	api.handleFunc("PUT /api/v1/documents/{id}/presence", ResDocuments, Read, handlePresence(d))
	api.handleFunc("DELETE /api/v1/documents/{id}/presence", ResDocuments, Read, handleLeavePresence(d))
}

// insightsOn reports whether the requesting user has viewer insights on.
func insightsOn(w http.ResponseWriter, r *http.Request, d Deps) (on, ok bool) {
	u := auth.UserFromContext(r.Context())
	p, err := d.Prefs.Get(r.Context(), u.ID)
	if err != nil {
		internalError(w, r, d, "get preferences", err)
		return false, false
	}
	return p.ViewerInsights, true
}

// POST /api/v1/documents/{id}/views: the read view was opened. Needs read
// access; 204 also when nothing is recorded (insights off, archived note).
func handleRecordView(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, meta, ok := authorizeDocument(w, r, d, rbac.Read)
		if !ok {
			return
		}
		on, ok := insightsOn(w, r, d)
		if !ok {
			return
		}
		if on && meta.ArchivedAt == nil {
			if err := d.Insights.Record(r.Context(), id, auth.UserFromContext(r.Context()).ID); err != nil {
				internalError(w, r, d, "record view", err)
				return
			}
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// GET /api/v1/documents/{id}/views?cursor=&limit=: who read the note. Needs
// write access (the same circle that manages share links) and viewer
// insights on for the requesting user (else 403 insights_disabled).
func handleListViews(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, _, ok := authorizeDocument(w, r, d, rbac.Write)
		if !ok {
			return
		}
		on, ok := insightsOn(w, r, d)
		if !ok {
			return
		}
		if !on {
			WriteError(w, http.StatusForbidden, CodeInsightsDisabled, "viewer insights are turned off in your preferences")
			return
		}
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		rows, next, err := d.Insights.Viewers(r.Context(), id, r.URL.Query().Get("cursor"), limit)
		if errors.Is(err, insights.ErrInvalid) {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "invalid cursor")
			return
		}
		if err != nil {
			internalError(w, r, d, "list viewers", err)
			return
		}
		totals, err := d.Insights.Totals(r.Context(), id)
		if err != nil {
			internalError(w, r, d, "view totals", err)
			return
		}
		online := map[int64]bool{}
		for _, o := range d.Insights.Online(id) {
			online[o.ID] = true
		}
		out := ViewerInsights{Viewers: totals.Viewers, Views: totals.Views, Items: make([]Viewer, len(rows))}
		for i, v := range rows {
			out.Items[i] = Viewer{
				User:          UserRef{ID: v.UserID, Username: v.Username},
				FirstViewedAt: v.FirstViewedAt, LastViewedAt: v.LastViewedAt, ViewCount: v.ViewCount,
				Online: online[v.UserID],
			}
		}
		if next != "" {
			out.NextCursor = &next
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, out)
	}
}

// PUT /api/v1/documents/{id}/presence {token}: heartbeat of an open read
// view (every 30 s, insights.PresenceTTL). Needs read access. The view counts
// as online only with viewer insights on (and not for an archived note).
// Answers the other users who have the note open, for callers who may see
// the note's insights (write access, insights on); else an empty list.
func handlePresence(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req PresenceRequest
		if !decodeJSON(w, r, 1<<10, &req) {
			return
		}
		if !locks.ValidToken(req.Token) {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "invalid presence token")
			return
		}
		id, meta, ok := authorizeDocument(w, r, d, rbac.Read)
		if !ok {
			return
		}
		on, ok := insightsOn(w, r, d)
		if !ok {
			return
		}
		out := PresenceResponse{Online: []UserRef{}}
		if !on || meta.ArchivedAt != nil {
			WriteJSON(w, http.StatusOK, out)
			return
		}
		u := auth.UserFromContext(r.Context())
		if d.Insights.Touch(id, req.Token, insights.OnlineUser{ID: u.ID, Username: u.Username}) {
			emit(d, r, events.Event{
				Type: events.PresenceChanged, ProjectID: meta.ProjectID, CollectionID: idOf(meta.CollectionID), DocumentID: id,
			})
		}
		canWrite, err := d.RBAC.CanAt(r.Context(), u, rbac.Write, meta.ProjectID, meta.CollectionID)
		if err != nil {
			internalError(w, r, d, "rbac", err)
			return
		}
		if canWrite {
			out.Guests = d.Insights.Guests(id)
			for _, o := range d.Insights.Online(id) {
				if o.ID != u.ID {
					out.Online = append(out.Online, UserRef{ID: o.ID, Username: o.Username})
				}
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, out)
	}
}

// DELETE /api/v1/documents/{id}/presence with X-Presence-Token: the read
// view closed. Always 204: only the user's own token is dropped, so it needs
// no permission check.
func handleLeavePresence(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		if t := r.Header.Get(PresenceTokenHeader); t != "" {
			if d.Insights.Leave(id, t, auth.UserFromContext(r.Context()).ID) {
				emit(d, r, documentEvent(d, r, events.PresenceChanged, id))
			}
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
