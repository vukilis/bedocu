package httpapi

import (
	"errors"
	"fmt"
	"math"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/vukilis/bedocu/internal/attachments"
	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/locks"
	"github.com/vukilis/bedocu/internal/rbac"
	"github.com/vukilis/bedocu/internal/shares"
)

// Public read-only links (AGENTS.md "Public share links"). Managing a
// document's links needs write access to its project (admin, owner, role
// can_write); admins also get a list of every live link. The public API
// under /api/v1/public/ needs no session, is rate-limited per IP and is
// switched off entirely (404) when sharing.public_links is false.

// ShareResponse is a public link.
// Keep in sync with Share in frontend/src/lib/api/types.ts.
type ShareResponse struct {
	ID         int64    `json:"id"`
	DocumentID int64    `json:"document_id"`
	Token      string   `json:"token" doc:"Secret part of the link"`
	URL        string   `json:"url" doc:"The link to give out"`
	CreatedAt  int64    `json:"created_at"`
	ExpiresAt  *int64   `json:"expires_at" doc:"null = never"`
	CreatedBy  *UserRef `json:"created_by" doc:"null = a deleted user"`
}

// AdminShareResponse is a live link in the admin list.
// Keep in sync with AdminShare in frontend/src/lib/api/types.ts.
type AdminShareResponse struct {
	ShareResponse
	DocumentTitle string `json:"document_title"`
	ProjectID     int64  `json:"project_id"`
	ProjectName   string `json:"project_name"`
	RevokedAt     *int64 `json:"revoked_at"` // null = not revoked (expired links carry the sweep's time)
	Status        string `json:"status"`     // live | expired | revoked
}

// BulkRevokeSharesRequest is the body of POST /api/v1/admin/shares/revoke.
type BulkRevokeSharesRequest struct {
	IDs []int64 `json:"ids"`
}

// ShareBulkResult is one item of the bulk revoke answer.
// Keep in sync with ShareBulkResult in frontend/src/lib/api/types.ts.
type ShareBulkResult struct {
	ID    int64  `json:"id"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"` // error code when !ok
}

// UpdateShareRequest is the body of PATCH /api/v1/admin/shares/{sid}.
// expires_at: unix ms in the future, or null = never.
type UpdateShareRequest struct {
	ExpiresAt *int64 `json:"expires_at"`
}

// maxBulkShares caps one bulk revoke.
const maxBulkShares = 500

// ShareList is GET /api/v1/documents/{id}/shares.
type ShareList struct {
	Items []ShareResponse `json:"items"`
}

// CreateShareRequest is the body of POST /api/v1/documents/{id}/shares.
type CreateShareRequest struct {
	ExpiresInDays int `json:"expires_in_days" doc:"0 = never, or 1, 7 or 30"`
}

// PublicDocumentResponse is what /api/v1/public/shares/{token} returns.
// Keep in sync with PublicDocument in frontend/src/lib/api/types.ts.
type PublicDocumentResponse struct {
	Title     string `json:"title"`
	Type      string `json:"type" enum:"$doctype"`
	Content   string `json:"content" doc:"Markdown"`
	Dir       string `json:"dir" doc:"Directory inside the project: collection and folder slugs"`
	UpdatedAt int64  `json:"updated_at"`
	ExpiresAt *int64 `json:"expires_at" doc:"null = never"`
	// Emojis maps the custom emojis the note uses (`:name:`) to their image
	// URLs under the share token.
	Emojis map[string]string `json:"emojis" doc:"Custom emojis the document uses: name → image URL"`
	// Embeds are the ids of the embed providers that are on (the page has no
	// session to ask /api/v1/config).
	Embeds []string `json:"embeds" doc:"Sites whose addresses may be shown embedded, e.g. youtube"`
}

func publicSharingOn(d Deps) bool { return d.Config != nil && d.Config.Sharing.PublicLinks }

func shareURL(d Deps, token string) string {
	base := ""
	if d.Config != nil {
		base = strings.TrimRight(d.Config.Server.BaseURL, "/")
	}
	return base + "/s/" + token
}

func registerShareRoutes(api *routeTable, d Deps) {
	api.handleFunc("GET /api/v1/documents/{id}/shares", ResShares, Read, handleListDocumentShares(d),
		doc("List the public links of a document", returns(ShareList{}), detail("Needs write access.")))
	api.handleFunc("POST /api/v1/documents/{id}/shares", ResShares, Write, handleCreateShare(d),
		doc("Create a public link", takes(CreateShareRequest{}), creates(ShareResponse{}), fails(CodeShareExists),
			detail("Anyone with the link can read the document without signing in. A document has at most one link. Needs write access.")))
	api.handleFunc("DELETE /api/v1/documents/{id}/shares/{sid}", ResShares, Write, handleRevokeShare(d),
		doc("Revoke a public link", returnsNothing(), pathText("sid", "Link id (`id` in the list of links)"), detail("Needs write access.")))
	api.handle("GET /api/v1/admin/shares", ResAdmin, Admin, handleAdminListShares(d))
	api.handle("DELETE /api/v1/admin/shares/{sid}", ResAdmin, Admin, handleAdminRevokeShare(d))
	api.handle("PATCH /api/v1/admin/shares/{sid}", ResAdmin, Admin, handleAdminUpdateShare(d))
	api.handle("POST /api/v1/admin/shares/revoke", ResAdmin, Admin, handleAdminBulkRevokeShares(d))
}

func writeShareError(w http.ResponseWriter, r *http.Request, d Deps, what string, err error) {
	switch {
	case errors.Is(err, shares.ErrNotFound):
		WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
	case errors.Is(err, shares.ErrExists):
		WriteError(w, http.StatusConflict, CodeShareExists, "this note already has a public link")
	case errors.Is(err, shares.ErrInvalid):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, strings.TrimPrefix(err.Error(), "shares: "))
	default:
		internalError(w, r, d, what, err)
	}
}

func shareID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("sid"), 10, 64)
	if err != nil || id <= 0 {
		WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
		return 0, false
	}
	return id, true
}

// GET /api/v1/documents/{id}/shares: live links (write access required:
// whoever may revoke a link may see it).
func handleListDocumentShares(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, _, ok := authorizeDocument(w, r, d, rbac.Write)
		if !ok {
			return
		}
		rows, err := d.Shares.ListLive(r.Context(), id)
		if err != nil {
			internalError(w, r, d, "list shares", err)
			return
		}
		items := make([]ShareResponse, len(rows))
		for i, s := range rows {
			items[i] = ShareResponse{
				ID: s.ID, DocumentID: s.DocumentID, Token: s.Token, URL: shareURL(d, s.Token),
				CreatedAt: s.CreatedAt, ExpiresAt: s.ExpiresAt, CreatedBy: userRef(s.CreatedBy, s.CreatedByUsername),
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, ShareList{Items: items})
	}
}

// POST /api/v1/documents/{id}/shares {"expires_in_days": 0|1|7|30}
func handleCreateShare(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, meta, ok := authorizeDocument(w, r, d, rbac.Write)
		if !ok {
			return
		}
		var req CreateShareRequest
		if !decodeJSON(w, r, 1<<10, &req) {
			return
		}
		u := auth.UserFromContext(r.Context())
		s, err := d.Shares.Create(r.Context(), u.ID, id, req.ExpiresInDays)
		if err != nil {
			writeShareError(w, r, d, "create share", err)
			return
		}
		record(d, r, audit.Entry{
			Category: audit.CatDocument, Action: "share_create", TargetType: "document", TargetID: audit.ID(id),
			Meta: map[string]any{"title": meta.Title, "share_id": s.ID, "expires_at": s.ExpiresAt},
		})
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusCreated, ShareResponse{
			ID: s.ID, DocumentID: s.DocumentID, Token: s.Token, URL: shareURL(d, s.Token),
			CreatedAt: s.CreatedAt, ExpiresAt: s.ExpiresAt, CreatedBy: &UserRef{ID: u.ID, Username: u.Username},
		})
	}
}

// DELETE /api/v1/documents/{id}/shares/{sid}
func handleRevokeShare(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, meta, ok := authorizeDocument(w, r, d, rbac.Write)
		if !ok {
			return
		}
		sid, ok := shareID(w, r)
		if !ok {
			return
		}
		s, err := d.Shares.Get(r.Context(), sid)
		if err == nil && s.DocumentID != id {
			err = shares.ErrNotFound
		}
		if err == nil {
			err = d.Shares.Revoke(r.Context(), sid)
		}
		if err != nil {
			writeShareError(w, r, d, "revoke share", err)
			return
		}
		record(d, r, audit.Entry{
			Category: audit.CatDocument, Action: "share_revoke", TargetType: "document", TargetID: audit.ID(id),
			Meta: map[string]any{"title": meta.Title, "share_id": sid},
		})
		w.WriteHeader(http.StatusNoContent)
	}
}

// GET /api/v1/admin/shares?status=live|expired|revoked&project_id=&created_by=&cursor=&limit=:
// links in one state (default live), newest first.
func handleAdminListShares(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		status, ok := shares.ParseStatus(q.Get("status"))
		if !ok {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "status must be live, expired or revoked")
			return
		}
		f := shares.Filter{Status: status}
		for _, p := range []struct {
			name string
			dst  *int64
		}{{"project_id", &f.ProjectID}, {"created_by", &f.CreatedBy}} {
			if v := q.Get(p.name); v != "" {
				n, err := strconv.ParseInt(v, 10, 64)
				if err != nil || n < 1 {
					WriteError(w, http.StatusBadRequest, CodeBadRequest, p.name+" must be a positive integer")
					return
				}
				*p.dst = n
			}
		}
		limit := shares.MaxPageSize
		if s := q.Get("limit"); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil || n < 1 {
				WriteError(w, http.StatusBadRequest, CodeBadRequest, "limit must be a positive integer")
				return
			}
			limit = min(n, shares.MaxPageSize)
		}
		rows, next, err := d.Shares.ListAll(r.Context(), f, q.Get("cursor"), limit)
		if err != nil {
			writeShareError(w, r, d, "list all shares", err)
			return
		}
		items := make([]AdminShareResponse, len(rows))
		for i, s := range rows {
			items[i] = AdminShareResponse{
				ShareResponse: ShareResponse{
					ID: s.ID, DocumentID: s.DocumentID, Token: s.Token, URL: shareURL(d, s.Token),
					CreatedAt: s.CreatedAt, ExpiresAt: s.ExpiresAt, CreatedBy: userRef(s.CreatedBy, s.CreatedByUsername),
				},
				DocumentTitle: s.DocumentTitle, ProjectID: s.ProjectID, ProjectName: s.ProjectName,
				RevokedAt: s.RevokedAt, Status: statusName(status),
			}
		}
		var nextCursor *string
		if next != "" {
			nextCursor = &next
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": nextCursor})
	}
}

// DELETE /api/v1/admin/shares/{sid}
func handleAdminRevokeShare(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sid, ok := shareID(w, r)
		if !ok {
			return
		}
		s, err := d.Shares.Get(r.Context(), sid)
		if err == nil {
			err = d.Shares.Revoke(r.Context(), sid)
		}
		if err != nil {
			writeShareError(w, r, d, "admin revoke share", err)
			return
		}
		logAdmin(d, r, "share_revoke", "document", s.DocumentID, map[string]any{"share_id": sid})
		w.WriteHeader(http.StatusNoContent)
	}
}

func statusName(s shares.Status) string {
	switch s {
	case shares.StatusExpired:
		return "expired"
	case shares.StatusRevoked:
		return "revoked"
	}
	return "live"
}

// POST /api/v1/admin/shares/revoke {ids}: revokes each live link on its
// own; the answer lists {id, ok, error} per id (error not_found when the
// link is unknown or no longer live). One audit entry per revoked link.
func handleAdminBulkRevokeShares(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req BulkRevokeSharesRequest
		if !decodeJSON(w, r, 64<<10, &req) {
			return
		}
		if len(req.IDs) == 0 || len(req.IDs) > maxBulkShares {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, fmt.Sprintf("ids must hold 1 to %d links", maxBulkShares))
			return
		}
		items := make([]ShareBulkResult, 0, len(req.IDs))
		seen := make(map[int64]bool, len(req.IDs))
		for _, sid := range req.IDs {
			if seen[sid] {
				continue
			}
			seen[sid] = true
			s, err := d.Shares.Get(r.Context(), sid)
			if err == nil {
				err = d.Shares.Revoke(r.Context(), sid)
			}
			switch {
			case err == nil:
				logAdmin(d, r, "share_revoke", "document", s.DocumentID, map[string]any{"share_id": sid, "bulk": true})
				items = append(items, ShareBulkResult{ID: sid, OK: true})
			case errors.Is(err, shares.ErrNotFound):
				items = append(items, ShareBulkResult{ID: sid, Error: CodeNotFound})
			default:
				internalError(w, r, d, "admin bulk revoke shares", err)
				return
			}
		}
		WriteJSON(w, http.StatusOK, map[string]any{"items": items})
	}
}

// PATCH /api/v1/admin/shares/{sid} {expires_at}: changes when a live link
// expires (null = never; a time in the past is 400). Answers {id, expires_at}.
func handleAdminUpdateShare(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sid, ok := shareID(w, r)
		if !ok {
			return
		}
		var req UpdateShareRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		old, err := d.Shares.SetExpiry(r.Context(), sid, req.ExpiresAt)
		if err != nil {
			writeShareError(w, r, d, "admin update share", err)
			return
		}
		logAdmin(d, r, "share_update", "document", old.DocumentID, map[string]any{
			"share_id": sid, "old_expires_at": old.ExpiresAt, "expires_at": req.ExpiresAt,
		})
		WriteJSON(w, http.StatusOK, map[string]any{"id": sid, "expires_at": req.ExpiresAt})
	}
}

// ------------------------------------------------------------------ public

// registerPublicRoutes mounts the unauthenticated share API and the /s/ SPA
// page on mux. With sharing off (or no share service) both answer 404.
func registerPublicRoutes(root *routeTable, d Deps, spa http.Handler) {
	if !publicSharingOn(d) || d.Shares == nil {
		root.fallback("/api/v1/public/", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
		}))
		root.fallback("/s/", http.NotFoundHandler())
		return
	}
	perMin := 60
	if d.Config.Sharing.PublicRateLimitPerMin > 0 {
		perMin = d.Config.Sharing.PublicRateLimitPerMin
	}
	lim := newIPLimiter(perMin, time.Minute)
	publicMux := http.NewServeMux()
	public := root.on(publicMux)
	public.handleFunc("GET /api/v1/public/shares/{token}", ResPublic, Public, handlePublicShare(d),
		doc("Get a shared document", returns(PublicDocumentResponse{})))
	public.handleFunc("GET /api/v1/public/shares/{token}/attachments/{name}", ResPublic, Public, handlePublicAttachment(d),
		doc("Download an attachment of a shared document", returnsFile("*/*"),
			pathText("name", "The file name in the document's link"), detail("Only files the document links to.")))
	public.handleFunc("GET /api/v1/public/shares/{token}/emojis/{name}", ResPublic, Public, handlePublicEmoji(d),
		doc("Get a custom emoji of a shared document", returnsFile("image/png"), cacheable(), detail("Only emojis the document uses.")))
	if d.Insights != nil {
		public.handleFunc("PUT /api/v1/public/shares/{token}/presence", ResPublic, Public, handlePublicPresence(d))
		public.handleFunc("DELETE /api/v1/public/shares/{token}/presence", ResPublic, Public, handlePublicLeave(d))
	}
	public.fallback("/api/v1/public/", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		WriteError(w, http.StatusNotFound, CodeNotFound, "route not found")
	}))
	var publicAPI http.Handler = publicMux
	if d.Auth != nil {
		// Only the presence routes mutate; same CSRF rule as the app's API.
		publicAPI = auth.CSRF(d.Auth.Options().BaseURL)(publicMux)
	}
	root.fallback("/api/v1/public/", publicHeaders(rateLimited(d, lim, publicAPI)))
	// The page itself is the SPA (the /s/$token route); only the headers differ.
	root.fallback("/s/", publicHeaders(spa))
}

// publicHeaders keeps public pages out of search engines and stops the
// token from leaking through the Referer header.
func publicHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Robots-Tag", "noindex, nofollow")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func rateLimited(d Deps, lim *ipLimiter, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ok, wait := lim.allow(clientIP(d, r)); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
			WriteError(w, http.StatusTooManyRequests, CodeTooManyRequests, "too many requests, try again later")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// GET /api/v1/public/shares/{token}
func handlePublicShare(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		doc, err := d.Shares.Resolve(r.Context(), r.PathValue("token"))
		if err != nil {
			writeShareError(w, r, d, "public share", err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, PublicDocumentResponse{
			Title: doc.Title, Type: string(doc.Type), Content: doc.Content, Dir: doc.Dir, UpdatedAt: doc.UpdatedAt, ExpiresAt: doc.ExpiresAt,
			Emojis: publicEmojis(r, d, r.PathValue("token"), doc.Content),
			Embeds: d.Embeds.Current().Enabled,
		})
	}
}

// PUT /api/v1/public/shares/{token}/presence {token}: heartbeat of a public
// share page (a guest). Counted only while the link is live; who the guest is
// isn't known or stored, only that someone has the page open (in memory,
// insights.PresenceTTL). Always 204 for a live link.
func handlePublicPresence(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req PresenceRequest
		if !decodeJSON(w, r, 1<<10, &req) {
			return
		}
		if !locks.ValidToken(req.Token) {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "invalid presence token")
			return
		}
		docID, err := d.Shares.LiveDocumentID(r.Context(), r.PathValue("token"))
		if err != nil {
			writeShareError(w, r, d, "public presence", err)
			return
		}
		if d.Insights.TouchGuest(docID, req.Token) {
			emit(d, r, documentEvent(d, r, events.PresenceChanged, docID))
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// DELETE /api/v1/public/shares/{token}/presence with X-Presence-Token: the
// share page closed. Always 204.
func handlePublicLeave(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		t := r.Header.Get(PresenceTokenHeader)
		if t != "" {
			if docID, err := d.Shares.LiveDocumentID(r.Context(), r.PathValue("token")); err == nil {
				if d.Insights.LeaveGuest(docID, t) {
					emit(d, r, documentEvent(d, r, events.PresenceChanged, docID))
				}
			}
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// GET /api/v1/public/shares/{token}/attachments/{name}: only attachments the
// shared document links to (relative links into its project's
// _attachments/), served like the authenticated attachment route.
func handlePublicAttachment(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if d.Attachments == nil {
			WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
			return
		}
		doc, err := d.Shares.Resolve(r.Context(), r.PathValue("token"))
		if err != nil {
			writeShareError(w, r, d, "public share attachment", err)
			return
		}
		name := r.PathValue("name")
		if !doc.LinkedAttachment(name) {
			WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
			return
		}
		row, f, err := d.Attachments.Open(r.Context(), doc.ProjectID, name)
		if errors.Is(err, attachments.ErrNotFound) {
			WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
			return
		}
		if err != nil {
			internalError(w, r, d, "open public attachment", err)
			return
		}
		defer f.Close()

		h := w.Header()
		h.Set("Content-Type", row.MimeType)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
		// The link can be revoked at any time: no shared caches, short reuse.
		h.Set("Cache-Control", "private, max-age=300")
		disposition := "attachment"
		if attachments.IsImage(row.MimeType) {
			disposition = "inline"
		}
		h.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": row.Name}))
		http.ServeContent(w, r, "", time.UnixMilli(row.CreatedAt), f)
	}
}
