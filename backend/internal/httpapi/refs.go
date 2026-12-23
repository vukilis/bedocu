package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/notify"
	"github.com/vukilis/bedocu/internal/rbac"
)

// Links between notes, @mentions and notifications (decided 2026-12-08).

// Backlink is a note that links to another one.
// Keep in sync with Backlink in frontend/src/lib/api/types.ts.
type Backlink struct {
	ID        int64 `json:"id"`
	ProjectID int64 `json:"project_id"`
	// CollectionID: null = the project root; CollectionName is "" then.
	CollectionID   *int64 `json:"collection_id"`
	CollectionName string `json:"collection_name"`
	Folder         string `json:"folder"` // inside the collection
	Dir            string `json:"dir"`    // relative to the project: [<collection>/][<folder>]
	Slug           string `json:"slug"`
	Title          string `json:"title"`
	Type           string `json:"type"` // documentation | install | diagram
	UpdatedAt      int64  `json:"updated_at"`
}

// BacklinksResponse is the body of GET /api/v1/documents/{id}/backlinks.
type BacklinksResponse struct {
	Items []Backlink `json:"items"`
}

// ProjectMember is a user who can read a project (@mention autocomplete,
// user hover card).
// Keep in sync with ProjectMember in frontend/src/lib/api/types.ts.
type ProjectMember struct {
	ID          int64   `json:"id"`
	Username    string  `json:"username"`
	DisplayName string  `json:"display_name"`
	AvatarURL   *string `json:"avatar_url"` // null = generated initials
}

// ProjectMembersResponse is the body of GET /api/v1/projects/{id}/members.
type ProjectMembersResponse struct {
	Items []ProjectMember `json:"items"`
}

// Notification is one entry of the notification list. Timestamps are unix ms.
// Keep in sync with Notification in frontend/src/lib/api/types.ts.
type Notification struct {
	ID       int64    `json:"id"`
	Kind     string   `json:"kind"`  // "mention" | "change"
	Actor    *UserRef `json:"actor"` // null = deleted user
	Document struct {
		ID    int64  `json:"id"`
		Title string `json:"title"`
	} `json:"document"`
	CreatedAt int64  `json:"created_at"`
	ReadAt    *int64 `json:"read_at"`
}

// NotificationPage is the body of GET /api/v1/me/notifications.
type NotificationPage struct {
	Items      []Notification `json:"items"`
	Unread     int64          `json:"unread"`
	Unseen     int64          `json:"unseen"`
	NextCursor *string        `json:"next_cursor"`
}

// UnreadResponse is the body of GET /api/v1/me/notifications/unread.
// Keep in sync with NotificationCounts in frontend/src/lib/api/types.ts.
type UnreadResponse struct {
	Unread int64 `json:"unread"`
	// Unseen: unread ones that arrived since the panel was last opened (the bell's badge).
	Unseen int64 `json:"unseen"`
}

// SubscriptionResponse is the body of GET/PUT/DELETE
// /api/v1/documents/{id}/subscription.
// Keep in sync with SubscriptionResponse in frontend/src/lib/api/types.ts.
type SubscriptionResponse struct {
	Subscribed bool `json:"subscribed"`
}

// MarkReadRequest is the body of POST /api/v1/me/notifications/read:
// one notification (id), the ones about a note (document_id), or all (neither).
type MarkReadRequest struct {
	ID         int64 `json:"id"`
	DocumentID int64 `json:"document_id"`
}

func registerRefRoutes(api *routeTable, d Deps) {
	api.handleFunc("GET /api/v1/documents/{id}/backlinks", ResDocuments, Read, handleBacklinks(d))
	api.handleFunc("GET /api/v1/projects/{id}/members", ResProjects, Read, handleProjectMembers(d))
}

func registerNotificationRoutes(api *routeTable, d Deps) {
	api.handleFunc("GET /api/v1/me/notifications", ResNotifications, Self, handleListNotifications(d))
	api.handleFunc("GET /api/v1/me/notifications/unread", ResNotifications, Self, handleUnreadNotifications(d))
	api.handleFunc("GET /api/v1/me/notifications/calendar", ResNotifications, Self, handleNotificationCalendar(d))
	api.handleFunc("POST /api/v1/me/notifications/read", ResNotifications, Self, handleMarkNotificationsRead(d))
	api.handleFunc("POST /api/v1/me/notifications/seen", ResNotifications, Self, handleMarkNotificationsSeen(d))
	api.handleFunc("DELETE /api/v1/me/notifications/{id}", ResNotifications, Self, handleDeleteNotification(d))
	api.handleFunc("GET /api/v1/documents/{id}/subscription", ResNotifications, Self, handleGetSubscription(d))
	api.handleFunc("PUT /api/v1/documents/{id}/subscription", ResNotifications, Self, handleSetSubscription(d, true))
	api.handleFunc("DELETE /api/v1/documents/{id}/subscription", ResNotifications, Self, handleSetSubscription(d, false))
}

// GET /api/v1/documents/{id}/backlinks: the notes that link to this one,
// limited to projects the caller can read. Needs read access to the note.
func handleBacklinks(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, _, ok := authorizeDocument(w, r, d, rbac.Read)
		if !ok {
			return
		}
		u := auth.UserFromContext(r.Context())
		rows, err := d.Notes.Backlinks(r.Context(), id, u.ID, u.IsAdmin())
		if err != nil {
			internalError(w, r, d, "backlinks", err)
			return
		}
		out := BacklinksResponse{Items: make([]Backlink, len(rows))}
		for i, b := range rows {
			out.Items[i] = Backlink{
				ID: b.ID, ProjectID: b.ProjectID, CollectionID: b.CollectionID, CollectionName: b.CollectionName,
				Folder: b.Folder, Dir: b.Dir, Slug: b.Slug, Title: b.Title, Type: b.Type, UpdatedAt: b.UpdatedAt}
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, out)
	}
}

// GET /api/v1/projects/{id}/members: the active users who can read the
// project, for the editor's @mention autocomplete and the preview's mention
// chips. Needs read access to the project.
func handleProjectMembers(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		// ?collection_id=<id> (0 = the project root): users who can read
		// there; absent: users who can read anywhere in the project.
		var at *int64
		if s := r.URL.Query().Get("collection_id"); s != "" {
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil || n < 0 {
				WriteError(w, http.StatusBadRequest, CodeBadRequest, "collection_id must be a collection id or 0")
				return
			}
			at = &n
		}
		switch {
		case at == nil:
			if !authorizeAnywhere(w, r, d, rbac.Read, id) {
				return
			}
		case *at == 0:
			if !authorize(w, r, d, rbac.Read, id) {
				return
			}
		default:
			c, err := d.Notes.CollectionMeta(r.Context(), *at)
			if err == nil && c.ProjectID != id {
				err = notes.ErrNotFound
			}
			if err != nil {
				writeNotesError(w, r, d, "load collection", err)
				return
			}
			if !authorizeAt(w, r, d, rbac.Read, id, at) {
				return
			}
		}
		rows, err := d.Notes.ProjectReaders(r.Context(), id, at)
		if err != nil {
			internalError(w, r, d, "project members", err)
			return
		}
		out := ProjectMembersResponse{Items: make([]ProjectMember, len(rows))}
		for i, m := range rows {
			out.Items[i] = ProjectMember{ID: m.ID, Username: m.Username, DisplayName: m.DisplayName, AvatarURL: avatarURL(m.ID, m.AvatarPath)}
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, out)
	}
}

// GET /api/v1/me/notifications?cursor=&limit=[&from=&to=]: newest first, plus the
// unread count; from/to (unix ms, at most 366 days) keep those that arrived then.
func handleListNotifications(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		q := r.URL.Query()
		limit, _ := strconv.Atoi(q.Get("limit"))
		// from/to (v7.0.0, the calendar's day or range): both or neither.
		var from, to int64
		if q.Has("from") || q.Has("to") {
			var ok bool
			if from, to, ok = parseRange(w, q.Get("from"), q.Get("to"), maxRecentRange); !ok {
				return
			}
		}
		rows, next, err := d.Notify.List(r.Context(), u.ID, u.IsAdmin(), q.Get("cursor"), limit, from, to)
		if errors.Is(err, notify.ErrInvalid) {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "invalid cursor")
			return
		}
		if err != nil {
			internalError(w, r, d, "list notifications", err)
			return
		}
		counts, err := notificationCounts(r, d, u.ID, u.IsAdmin())
		if err != nil {
			internalError(w, r, d, "unread notifications", err)
			return
		}
		out := NotificationPage{Items: make([]Notification, len(rows)), Unread: counts.Unread, Unseen: counts.Unseen}
		for i, n := range rows {
			it := Notification{ID: n.ID, Kind: n.Kind, Actor: userRef(n.ActorID, n.ActorUsername), CreatedAt: n.CreatedAt, ReadAt: n.ReadAt}
			it.Document.ID, it.Document.Title = n.DocumentID, n.DocumentTitle
			out.Items[i] = it
		}
		if next != "" {
			out.NextCursor = &next
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, out)
	}
}

// notificationCounts is the bell's counts for userID. With silent
// notifications on, nothing counts as unseen, so the bell shows no badge.
func notificationCounts(r *http.Request, d Deps, userID int64, isAdmin bool) (notify.Counts, error) {
	c, err := d.Notify.Unread(r.Context(), userID, isAdmin)
	if err != nil || d.Prefs == nil || c.Unseen == 0 {
		return c, err
	}
	p, err := d.Prefs.Get(r.Context(), userID)
	if err != nil {
		return notify.Counts{}, err
	}
	if p.SilentNotifications {
		c.Unseen = 0
	}
	return c, nil
}

// GET /api/v1/me/notifications/unread: the bell's counts (polled by the client).
func handleUnreadNotifications(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		c, err := notificationCounts(r, d, u.ID, u.IsAdmin())
		if err != nil {
			internalError(w, r, d, "unread notifications", err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, UnreadResponse{Unread: c.Unread, Unseen: c.Unseen})
	}
}

// POST /api/v1/me/notifications/seen: the panel was opened; clears the bell's badge. 204.
func handleMarkNotificationsSeen(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := d.Notify.MarkSeen(r.Context(), auth.UserFromContext(r.Context()).ID); err != nil {
			internalError(w, r, d, "mark notifications seen", err)
			return
		}
		emitNotification(d, r, events.NotificationSeen, nil)
		w.WriteHeader(http.StatusNoContent)
	}
}

// DELETE /api/v1/me/notifications/{id}: dismisses one of the caller's
// notifications. 204; someone else's or an unknown id is 404.
func handleDeleteNotification(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		err := d.Notify.Delete(r.Context(), auth.UserFromContext(r.Context()).ID, id)
		if errors.Is(err, notify.ErrNotFound) {
			WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
			return
		}
		if err != nil {
			internalError(w, r, d, "delete notification", err)
			return
		}
		emitNotification(d, r, events.NotificationDeleted, map[string]any{"id": id})
		w.WriteHeader(http.StatusNoContent)
	}
}

// POST /api/v1/me/notifications/read {id | document_id}: marks the caller's
// notifications read (all of them without either field). 204.
func handleMarkNotificationsRead(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req MarkReadRequest
		if !decodeJSON(w, r, 1<<10, &req) {
			return
		}
		if req.ID < 0 || req.DocumentID < 0 {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "invalid id")
			return
		}
		u := auth.UserFromContext(r.Context())
		var err error
		if req.DocumentID > 0 {
			err = d.Notify.MarkDocumentRead(r.Context(), u.ID, req.DocumentID)
		} else {
			err = d.Notify.MarkRead(r.Context(), u.ID, req.ID)
		}
		if err != nil {
			internalError(w, r, d, "mark notifications read", err)
			return
		}
		var meta map[string]any
		switch {
		case req.DocumentID > 0:
			meta = map[string]any{"document_id": req.DocumentID}
		case req.ID > 0:
			meta = map[string]any{"id": req.ID}
		default:
			meta = map[string]any{"all": true}
		}
		emitNotification(d, r, events.NotificationRead, meta)
		w.WriteHeader(http.StatusNoContent)
	}
}

// GET /api/v1/documents/{id}/subscription: whether the caller follows the
// note. Needs read access.
func handleGetSubscription(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, _, ok := authorizeDocument(w, r, d, rbac.Read)
		if !ok {
			return
		}
		on, err := d.Notify.Subscribed(r.Context(), auth.UserFromContext(r.Context()).ID, id)
		if err != nil {
			internalError(w, r, d, "get subscription", err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, SubscriptionResponse{Subscribed: on})
	}
}

// PUT|DELETE /api/v1/documents/{id}/subscription: follow or stop following
// the note; a change by someone else then notifies the caller. Needs read
// access; an archived note can't be followed (404), only unfollowed.
func handleSetSubscription(d Deps, on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, meta, ok := authorizeDocument(w, r, d, rbac.Read)
		if !ok {
			return
		}
		if on && meta.ArchivedAt != nil {
			WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
			return
		}
		if err := d.Notify.SetSubscribed(r.Context(), auth.UserFromContext(r.Context()).ID, id, on); err != nil {
			internalError(w, r, d, "set subscription", err)
			return
		}
		WriteJSON(w, http.StatusOK, SubscriptionResponse{Subscribed: on})
	}
}

// emitNotification publishes a change to the caller's own notifications
// (read, deleted, seen); the caller is the only recipient.
func emitNotification(d Deps, r *http.Request, typ events.Type, meta map[string]any) {
	u := auth.UserFromContext(r.Context())
	if u == nil {
		return
	}
	emit(d, r, events.Event{Type: typ, UserIDs: []int64{u.ID}, Meta: meta})
}
