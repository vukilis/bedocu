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
	CollectionID   *int64 `json:"collection_id" doc:"null = the project root"`
	CollectionName string `json:"collection_name" doc:"Empty at the project root"`
	Folder         string `json:"folder" doc:"Folder path inside the collection, empty = its root"`
	Dir            string `json:"dir" doc:"Directory inside the project: collection and folder slugs"`
	Slug           string `json:"slug"`
	Title          string `json:"title"`
	Type           string `json:"type" enum:"$doctype"`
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
	AvatarURL   *string `json:"avatar_url" doc:"null = no picture"`
}

// ProjectMembersResponse is the body of GET /api/v1/projects/{id}/members.
type ProjectMembersResponse struct {
	Items []ProjectMember `json:"items"`
}

// Notification is one entry of the notification list. Timestamps are unix ms.
// Keep in sync with Notification in frontend/src/lib/api/types.ts.
type Notification struct {
	ID    int64    `json:"id"`
	Kind  string   `json:"kind" doc:"mention = you were mentioned, change = a document you follow changed, flagged = a content rule matched (admins), webhook_disabled = bedocu switched off a webhook that kept failing" enum:"mention,change,flagged,webhook_disabled"`
	Actor *UserRef `json:"actor" doc:"Who caused it, null = a deleted user or bedocu itself (webhook_disabled)"`
	// Document is the note it is about; null for webhook_disabled.
	Document *NotificationDocument `json:"document" doc:"The document it is about, null for webhook_disabled"`
	// Webhook is the webhook that was switched off; null for the other kinds.
	Webhook   *NotificationWebhook `json:"webhook" doc:"The webhook that was switched off, null for the other kinds"`
	CreatedAt int64                `json:"created_at"`
	ReadAt    *int64               `json:"read_at" doc:"null = unread"`
}

// NotificationDocument is the note of a Notification.
type NotificationDocument struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

// NotificationWebhook is the webhook of a Notification.
type NotificationWebhook struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// Instance: an instance-wide one (Admin → Applications), else the
	// user's own (Settings → Webhooks).
	Instance bool `json:"instance" doc:"A webhook of the whole instance, else your own"`
}

// NotificationPage is the body of GET /api/v1/me/notifications.
type NotificationPage struct {
	Items      []Notification `json:"items"`
	Unread     int64          `json:"unread" doc:"All your unread notifications"`
	Unseen     int64          `json:"unseen" doc:"Those that arrived since the list was last opened"`
	NextCursor *string        `json:"next_cursor" doc:"null = the last page"`
}

// UnreadResponse is the body of GET /api/v1/me/notifications/unread.
// Keep in sync with NotificationCounts in frontend/src/lib/api/types.ts.
type UnreadResponse struct {
	Unread int64 `json:"unread"`
	// Unseen: unread ones that arrived since the panel was last opened (the bell's badge).
	Unseen int64 `json:"unseen" doc:"Those that arrived since the list was last opened"`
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
	ID         int64 `json:"id" doc:"Only this notification"`
	DocumentID int64 `json:"document_id" doc:"Only the notifications about this document"`
}

func registerRefRoutes(api *routeTable, d Deps) {
	api.handleFunc("GET /api/v1/documents/{id}/backlinks", ResDocuments, Read, handleBacklinks(d),
		doc("List the documents that link to a document", returns(BacklinksResponse{}), detail("Only those you can read.")))
	api.handleFunc("GET /api/v1/projects/{id}/members", ResProjects, Read, handleProjectMembers(d),
		doc("List the users who can read a project", returns(ProjectMembersResponse{}),
			query("collection_id", "integer", "Those who can read this collection, 0 = the project root (default: anywhere in the project)"),
			detail("Needs read access.")))
}

func registerNotificationRoutes(api *routeTable, d Deps) {
	api.handleFunc("GET /api/v1/me/notifications", ResNotifications, Self, handleListNotifications(d),
		doc("List your notifications", returns(NotificationPage{}), paged(notify.MaxPageSize, notify.MaxPageSize), inRange(query, 366),
			detail("Newest first. `from` and `to` go together.")))
	api.handleFunc("GET /api/v1/me/notifications/unread", ResNotifications, Self, handleUnreadNotifications(d),
		doc("Count your unread notifications", returns(UnreadResponse{})))
	api.handleFunc("GET /api/v1/me/notifications/calendar", ResNotifications, Self, handleNotificationCalendar(d),
		doc("Count your unread notifications per day", returns(CalendarDays{}), inRange(needsQuery, 62),
			query("tz", "string", "Time zone of the days, e.g. `Europe/Belgrade` (default UTC)")))
	api.handleFunc("POST /api/v1/me/notifications/read", ResNotifications, Self, handleMarkNotificationsRead(d),
		doc("Mark notifications as read", takes(MarkReadRequest{}), returnsNothing(),
			detail("One notification (`id`), those about a document (`document_id`), or all of them (`{}`).")))
	api.handleFunc("POST /api/v1/me/notifications/seen", ResNotifications, Self, handleMarkNotificationsSeen(d),
		doc("Clear the badge of the bell", returnsNothing(), detail("Notifications stay unread.")))
	api.handleFunc("DELETE /api/v1/me/notifications/{id}", ResNotifications, Self, handleDeleteNotification(d),
		doc("Delete a notification", returnsNothing()))
	api.handleFunc("GET /api/v1/documents/{id}/subscription", ResNotifications, Self, handleGetSubscription(d),
		doc("Check whether you follow a document", returns(SubscriptionResponse{})))
	api.handleFunc("PUT /api/v1/documents/{id}/subscription", ResNotifications, Self, handleSetSubscription(d, true),
		doc("Follow a document", returns(SubscriptionResponse{}), detail("You get a notification when someone else changes it.")))
	api.handleFunc("DELETE /api/v1/documents/{id}/subscription", ResNotifications, Self, handleSetSubscription(d, false),
		doc("Stop following a document", returns(SubscriptionResponse{})))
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
			switch {
			case n.DocumentID != nil:
				it.Document = &NotificationDocument{ID: *n.DocumentID, Title: n.DocumentTitle}
			case n.WebhookID != nil:
				it.Webhook = &NotificationWebhook{ID: *n.WebhookID, Name: n.WebhookName, Instance: n.WebhookUserID == nil}
			}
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
