package httpapi

import (
	"net/http"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/locks"
	"github.com/vukilis/bedocu/internal/present"
	"github.com/vukilis/bedocu/internal/rbac"
)

// CodePresentationActive: 409, another presenter tab's session is live; the
// body also has "presentation".
const CodePresentationActive = "presentation_active"

// PresentationTokenHeader carries a presenter's or follower's token on DELETE.
const PresentationTokenHeader = "X-Presentation-Token"

// PresentationInfo is a live presentation. Timestamps are unix ms; slide is
// 0-based. Keep in sync with PresentationInfo in frontend/src/lib/api/types.ts.
type PresentationInfo struct {
	Presenter UserRef `json:"presenter"`
	Slide     int     `json:"slide" doc:"Current slide, the first is 0"`
	Slides    int     `json:"slides" doc:"Number of slides"`
	Followers int     `json:"followers" doc:"How many are watching"`
	StartedAt int64   `json:"started_at"`
	ExpiresAt int64   `json:"expires_at"`
}

// PresentationResponse is the body of the presentation routes; null = none.
type PresentationResponse struct {
	Presentation *PresentationInfo `json:"presentation" doc:"null = nobody is presenting"`
}

// PresentationActiveBody is the 409 body when another tab presents.
type PresentationActiveBody struct {
	Error        ErrorDetail      `json:"error"`
	Presentation PresentationInfo `json:"presentation"`
}

// PresentRequest is the body of PUT /documents/{id}/presentation.
type PresentRequest struct {
	Token  string `json:"token" doc:"Your own random token, 16 to 64 characters of A-Z, a-z, 0-9, _ and -" api:"required"`
	Slide  int    `json:"slide" doc:"The first is 0"`
	Slides int    `json:"slides" doc:"Number of slides" api:"required"`
	Force  bool   `json:"force" doc:"Take over your own presentation from another token"`
}

// FollowRequest is the body of PUT /documents/{id}/presentation/viewers.
type FollowRequest struct {
	Token string `json:"token" doc:"Your own random token, 16 to 64 characters of A-Z, a-z, 0-9, _ and -" api:"required"`
}

func presentationInfo(s present.Session) *PresentationInfo {
	return &PresentationInfo{
		Presenter: UserRef{ID: s.UserID, Username: s.Username},
		Slide:     s.Slide, Slides: s.Slides, Followers: s.Followers,
		StartedAt: s.StartedAt.UnixMilli(), ExpiresAt: s.Expires.UnixMilli(),
	}
}

func writePresentation(w http.ResponseWriter, s present.Session, ok bool) {
	var resp PresentationResponse
	if ok {
		resp.Presentation = presentationInfo(s)
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusOK, resp)
}

func registerPresentRoutes(api *routeTable, d Deps) {
	api.handleFunc("GET /api/v1/documents/{id}/presentation", ResDocuments, Read, handleGetPresentation(d),
		doc("Get the live presentation of a document", returns(PresentationResponse{})))
	api.handleFunc("PUT /api/v1/documents/{id}/presentation", ResDocuments, Read, handlePresent(d),
		doc("Present a document or change the slide", takes(PresentRequest{}), returns(PresentationResponse{}), fails(CodePresentationActive),
			detail("Starts a live presentation others can watch. It ends after 2 minutes without a renewal, so send the current slide at least every 30 seconds.")))
	api.handleFunc("DELETE /api/v1/documents/{id}/presentation", ResDocuments, Read, handleEndPresentation(d),
		doc("End your presentation", returnsNothing(),
			param(paramDoc{In: "header", Name: PresentationTokenHeader, Type: "string", Text: "The token it was started with; without it nothing happens"})))
	api.handleFunc("PUT /api/v1/documents/{id}/presentation/viewers", ResDocuments, Read, handleFollowPresentation(d),
		doc("Watch a presentation", takes(FollowRequest{}), returns(PresentationResponse{}),
			detail("Counts you as a viewer for 75 seconds, so repeat it every 30 seconds. The answer has the current slide, or null when the presentation is over.")))
	api.handleFunc("DELETE /api/v1/documents/{id}/presentation/viewers", ResDocuments, Read, handleUnfollowPresentation(d),
		doc("Stop watching a presentation", returnsNothing(),
			param(paramDoc{In: "header", Name: PresentationTokenHeader, Type: "string", Text: "The token you watch with; without it nothing happens"})))
}

// GET /api/v1/documents/{id}/presentation: the note's live presentation
// (read access), or null.
func handleGetPresentation(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, _, ok := authorizeDocument(w, r, d, rbac.Read)
		if !ok {
			return
		}
		s, live := d.Present.Get(id)
		writePresentation(w, s, live)
	}
}

// PUT /api/v1/documents/{id}/presentation {token, slide, slides, force}:
// starts, renews (heartbeat) or moves the presenter's session (read access).
// Another tab's live session answers 409 presentation_active, unless force
// and it is the same user's (takeover).
func handlePresent(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req PresentRequest
		if !decodeJSON(w, r, 1<<10, &req) {
			return
		}
		if !locks.ValidToken(req.Token) {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "invalid presentation token")
			return
		}
		if req.Slides < 1 || req.Slides > present.MaxSlides || req.Slide < 0 || req.Slide >= req.Slides {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "invalid slide")
			return
		}
		id, meta, ok := authorizeDocument(w, r, d, rbac.Read)
		if !ok {
			return
		}
		if meta.ArchivedAt != nil {
			WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
			return
		}
		u := auth.UserFromContext(r.Context())
		res := d.Present.Start(id, present.Owner{Token: req.Token, UserID: u.ID, Username: u.Username}, req.Slide, req.Slides, req.Force)
		ev := events.Event{ProjectID: meta.ProjectID, CollectionID: idOf(meta.CollectionID), DocumentID: id}
		switch res.Outcome {
		case present.Refused:
			w.Header().Set("Cache-Control", "no-store")
			WriteJSON(w, http.StatusConflict, PresentationActiveBody{
				Error:        ErrorDetail{Code: CodePresentationActive, Message: res.Session.Username + " is presenting this note"},
				Presentation: *presentationInfo(res.Session),
			})
			return
		case present.Started, present.TakenOver:
			takeover := res.Outcome == present.TakenOver
			ev.Type = events.PresentationStarted
			ev.Meta = map[string]any{"slide": req.Slide, "slides": req.Slides, "takeover": takeover}
			emit(d, r, ev)
			auditMeta := map[string]any{"title": meta.Title}
			if takeover {
				auditMeta["takeover"] = true
			}
			record(d, r, audit.Entry{
				Category: audit.CatDocument, Action: "present_start", TargetType: "document", TargetID: audit.ID(id),
				Meta: auditMeta,
			})
		case present.Renewed:
			if res.SlideChanged && len(res.Followers) > 0 {
				ev.Type = events.PresentationSlide
				ev.UserIDs = res.Followers
				ev.Meta = map[string]any{"slide": req.Slide, "slides": req.Slides}
				emit(d, r, ev)
			}
		}
		writePresentation(w, res.Session, true)
	}
}

// DELETE /api/v1/documents/{id}/presentation with X-Presentation-Token: the
// presenter ended the session. Always 204: only the presenter's own token
// ends it, so it needs no permission check.
func handleEndPresentation(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		u := auth.UserFromContext(r.Context())
		if t := r.Header.Get(PresentationTokenHeader); t != "" {
			if _, ended := d.Present.End(id, t, u.ID); ended {
				ev := events.Event{Type: events.PresentationEnded, DocumentID: id}
				title := ""
				if meta, err := d.Notes.DocumentMeta(r.Context(), id); err == nil {
					ev.ProjectID, ev.CollectionID, title = meta.ProjectID, idOf(meta.CollectionID), meta.Title
				}
				emit(d, r, ev)
				record(d, r, audit.Entry{
					Category: audit.CatDocument, Action: "present_end", TargetType: "document", TargetID: audit.ID(id),
					Meta: map[string]any{"title": title},
				})
			}
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// PUT /api/v1/documents/{id}/presentation/viewers {token}: a follower's
// heartbeat (read access, every 30 s). Answers the live presentation, or
// null when it ended (the client leaves).
func handleFollowPresentation(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req FollowRequest
		if !decodeJSON(w, r, 1<<10, &req) {
			return
		}
		if !locks.ValidToken(req.Token) {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "invalid presentation token")
			return
		}
		id, _, ok := authorizeDocument(w, r, d, rbac.Read)
		if !ok {
			return
		}
		s, live := d.Present.Follow(id, req.Token, auth.UserFromContext(r.Context()).ID)
		writePresentation(w, s, live)
	}
}

// DELETE /api/v1/documents/{id}/presentation/viewers with
// X-Presentation-Token: the follower left. Always 204.
func handleUnfollowPresentation(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		if t := r.Header.Get(PresentationTokenHeader); t != "" {
			d.Present.Unfollow(id, t, auth.UserFromContext(r.Context()).ID)
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
