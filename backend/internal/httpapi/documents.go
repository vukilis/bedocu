package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/rbac"
)

// UserRef identifies a user inside another resource; null = deleted user.
type UserRef struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

func userRef(id *int64, username string) *UserRef {
	if id == nil {
		return nil
	}
	return &UserRef{ID: *id, Username: username}
}

// DocumentSummary is a document in a list (no content). Timestamps are unix ms.
// Keep in sync with DocumentSummary in frontend/src/lib/api/types.ts.
type DocumentSummary struct {
	ID         int64    `json:"id"`
	CategoryID int64    `json:"category_id"`
	Folder     string   `json:"folder"` // slug path inside the category, "" = root, e.g. "api/v2"
	Title      string   `json:"title"`
	Slug       string   `json:"slug"`
	Version    int64    `json:"version"`
	UpdatedAt  int64    `json:"updated_at"`
	UpdatedBy  *UserRef `json:"updated_by"`
	// Editing is who holds the note's edit lock; set only in category
	// document lists (the sidebar), omitted when nobody is editing.
	Editing *UserRef `json:"editing,omitempty"`
}

// DocumentPage is the cursor-paginated document list.
type DocumentPage struct {
	Items      []DocumentSummary `json:"items"`
	NextCursor *string           `json:"next_cursor"`
}

// DocumentResponse is a document with its content.
// Keep in sync with Document in frontend/src/lib/api/types.ts.
type DocumentResponse struct {
	DocumentSummary
	Content   string   `json:"content"`
	CreatedAt int64    `json:"created_at"`
	CreatedBy *UserRef `json:"created_by"`
	Missing   bool     `json:"missing"` // the file is gone from disk (reconcile); content is ""
}

// ViewOnlyBody is the 403 body of GET /documents/{id} for a user who can see
// the category (view-only role binding) but not read its content: the error
// envelope plus the document's summary, so the client can show the title.
type ViewOnlyBody struct {
	Error    ErrorDetail     `json:"error"`
	Document DocumentSummary `json:"document"`
}

// VersionConflictBody is the 409 body of a stale save: the error envelope
// plus the server's current document.
type VersionConflictBody struct {
	Error   ErrorDetail      `json:"error"`
	Current DocumentResponse `json:"current"`
}

// CreateDocumentRequest is the body of POST /api/v1/documents.
type CreateDocumentRequest struct {
	CategoryID int64  `json:"category_id"`
	Folder     string `json:"folder"` // free text, slugified per segment ("API docs/v2" → "api-docs/v2")
	Title      string `json:"title"`
	Content    string `json:"content"`
}

// UpdateDocumentRequest is the body of PUT /api/v1/documents/{id}.
type UpdateDocumentRequest struct {
	CategoryID int64   `json:"category_id"` // 0/absent: keep the current category
	Folder     *string `json:"folder"`      // absent/null: keep the current folder; "" = category root
	Title      string  `json:"title"`
	Content    string  `json:"content"`
}

// MoveDocumentRequest is the body of POST /api/v1/documents/{id}/move.
type MoveDocumentRequest struct {
	CategoryID int64  `json:"category_id"` // 0/absent: keep the current category
	Folder     string `json:"folder"`      // target folder; "" = category root
}

// maxDocumentBody is the raw request body limit for document saves. JSON
// escaping can blow content up (\n → 2 bytes, control chars → 6), so it is
// generous; the service enforces the real limit (notes.max_document_mb).
func maxDocumentBody(svc *notes.Service) int64 { return 4*svc.MaxContentBytes() + 16<<10 }

func documentResponse(doc notes.Document) DocumentResponse {
	return DocumentResponse{
		DocumentSummary: DocumentSummary{
			ID: doc.ID, CategoryID: doc.CategoryID, Folder: doc.Folder, Title: doc.Title, Slug: doc.Slug, Version: doc.Version,
			UpdatedAt: doc.UpdatedAt, UpdatedBy: userRef(doc.UpdatedBy, doc.UpdatedByUsername),
		},
		Content:   doc.Content,
		CreatedAt: doc.CreatedAt,
		CreatedBy: userRef(doc.CreatedBy, doc.CreatedByUsername),
		Missing:   doc.Missing,
	}
}

func writeDocument(w http.ResponseWriter, status int, doc notes.Document) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("ETag", `"`+strconv.FormatInt(doc.Version, 10)+`"`)
	WriteJSON(w, status, documentResponse(doc))
}

func registerDocumentRoutes(api *http.ServeMux, d Deps) {
	api.HandleFunc("GET /api/v1/documents/resolve", handleResolveDocumentPath(d))
	api.HandleFunc("GET /api/v1/documents/{id}", handleGetDocument(d))
	api.HandleFunc("POST /api/v1/documents", handleCreateDocument(d))
	api.HandleFunc("PUT /api/v1/documents/{id}", handleUpdateDocument(d))
	api.HandleFunc("POST /api/v1/documents/{id}/move", handleMoveDocument(d))
	api.HandleFunc("DELETE /api/v1/documents/{id}", handleArchiveDocument(d))
}

// authorizeDocument loads document id's metadata and checks act on its
// category. Missing, archived and hidden documents are all 404.
func authorizeDocument(w http.ResponseWriter, r *http.Request, d Deps, act rbac.Action) (id int64, meta gen.GetDocumentRow, ok bool) {
	id, ok = pathID(w, r)
	if !ok {
		return 0, meta, false
	}
	meta, err := d.Notes.DocumentMeta(r.Context(), id)
	if err != nil {
		writeNotesError(w, r, d, "load document", err)
		return 0, meta, false
	}
	if !authorize(w, r, d, act, meta.CategoryID) {
		return 0, meta, false
	}
	return id, meta, true
}

// ResolvedDocumentResponse is the body of GET /documents/resolve.
type ResolvedDocumentResponse struct {
	ID int64 `json:"id"`
}

// GET /api/v1/documents/resolve?path=<category>/[<folder>/...]<doc>[.md]:
// the note a readable /docs/... link names, also after it was renamed or
// moved (the client then shows it at its current path). Needs view access;
// a hidden or unknown path is 404.
func handleResolveDocumentPath(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.Trim(r.URL.Query().Get("path"), "/"), "/")
		if len(parts) < 2 {
			WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
			return
		}
		docSlug := strings.TrimSuffix(parts[len(parts)-1], ".md")
		folder := strings.Join(parts[1:len(parts)-1], "/")
		id, categoryID, err := d.Notes.ResolvePath(r.Context(), parts[0], folder, docSlug)
		if err != nil {
			writeNotesError(w, r, d, "resolve document path", err)
			return
		}
		if !authorize(w, r, d, rbac.View, categoryID) {
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, ResolvedDocumentResponse{ID: id})
	}
}

// GET /api/v1/documents/{id}. A view-only user gets 403 view_only with the
// document's summary (title, folder, last change), never its content.
func handleGetDocument(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, meta, ok := authorizeDocument(w, r, d, rbac.View)
		if !ok {
			return
		}
		if ok, err := d.RBAC.Can(r.Context(), auth.UserFromContext(r.Context()), rbac.Read, meta.CategoryID); err != nil {
			internalError(w, r, d, "rbac", err)
			return
		} else if !ok {
			w.Header().Set("Cache-Control", "no-store")
			WriteJSON(w, http.StatusForbidden, ViewOnlyBody{
				Error: ErrorDetail{Code: CodeViewOnly, Message: "you can see this document but not its content"},
				Document: DocumentSummary{
					ID: meta.ID, CategoryID: meta.CategoryID, Folder: meta.Folder, Title: meta.Title, Slug: meta.Slug,
					Version: meta.Version, UpdatedAt: meta.UpdatedAt, UpdatedBy: userRef(meta.UpdatedBy, meta.UpdatedByUsername),
				},
			})
			return
		}
		doc, err := d.Notes.GetDocument(r.Context(), id)
		if err != nil {
			writeNotesError(w, r, d, "get document", err)
			return
		}
		writeDocument(w, http.StatusOK, doc)
	}
}

// POST /api/v1/documents: requires write on the category.
func handleCreateDocument(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req CreateDocumentRequest
		if !decodeJSON(w, r, maxDocumentBody(d.Notes), &req) {
			return
		}
		if req.CategoryID <= 0 {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "category_id is required")
			return
		}
		if !authorize(w, r, d, rbac.Write, req.CategoryID) {
			return
		}
		u := auth.UserFromContext(r.Context())
		doc, err := d.Notes.CreateDocument(r.Context(), u.ID, notes.CreateInput{
			CategoryID: req.CategoryID, Folder: req.Folder, Title: req.Title, Content: req.Content,
		})
		if err != nil {
			writeNotesError(w, r, d, "create document", err)
			return
		}
		record(d, r, audit.Entry{
			Category: audit.CatDocument, Action: "create", TargetType: "document", TargetID: audit.ID(doc.ID),
			Meta: map[string]any{"title": doc.Title, "category_id": doc.CategoryID, "folder": doc.Folder},
		})
		writeDocument(w, http.StatusCreated, doc)
	}
}

// parseIfMatch accepts `3`, `"3"` and `W/"3"`.
func parseIfMatch(v string) (int64, bool) {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "W/")
	v = strings.Trim(v, `"`)
	n, err := strconv.ParseInt(v, 10, 64)
	return n, err == nil && n > 0
}

// PUT /api/v1/documents/{id} with If-Match: <version>. Requires write on the
// document's category and, when moving, on the target category.
// ?autosave=1 applies the version_interval rule to the version snapshot.
func handleUpdateDocument(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		version, ok := requireIfMatch(w, r)
		if !ok {
			return
		}
		id, before, ok := authorizeDocument(w, r, d, rbac.Write)
		if !ok {
			return
		}
		fromCategory := before.CategoryID
		var req UpdateDocumentRequest
		if !decodeJSON(w, r, maxDocumentBody(d.Notes), &req) {
			return
		}
		if req.CategoryID <= 0 {
			req.CategoryID = fromCategory
		}
		if req.CategoryID != fromCategory && !authorize(w, r, d, rbac.Write, req.CategoryID) {
			return
		}
		if !checkLock(w, r, d, id) {
			return
		}
		u := auth.UserFromContext(r.Context())
		autosave := r.URL.Query().Get("autosave")
		isAutosave := autosave == "1" || autosave == "true"
		doc, err := d.Notes.UpdateDocument(r.Context(), u.ID, id, version, notes.UpdateInput{
			CategoryID: req.CategoryID, Folder: req.Folder, Title: req.Title, Content: req.Content,
			Autosave: isAutosave,
		})
		var ce *notes.ConflictError
		if errors.As(err, &ce) {
			writeVersionConflict(w, ce)
			return
		}
		if err != nil {
			writeNotesError(w, r, d, "update document", err)
			return
		}
		logDocumentUpdate(d, r, before, doc, isAutosave)
		writeDocument(w, http.StatusOK, doc)
	}
}

// POST /api/v1/documents/{id}/move with If-Match: <version>: moves the
// document to another category and/or folder without sending its content
// (sidebar drag and drop). Requires write on both categories.
func handleMoveDocument(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		version, ok := requireIfMatch(w, r)
		if !ok {
			return
		}
		id, before, ok := authorizeDocument(w, r, d, rbac.Write)
		if !ok {
			return
		}
		var req MoveDocumentRequest
		if !decodeJSON(w, r, 16<<10, &req) {
			return
		}
		if req.CategoryID <= 0 {
			req.CategoryID = before.CategoryID
		}
		if req.CategoryID != before.CategoryID && !authorize(w, r, d, rbac.Write, req.CategoryID) {
			return
		}
		if !checkLock(w, r, d, id) {
			return
		}
		u := auth.UserFromContext(r.Context())
		doc, err := d.Notes.MoveDocument(r.Context(), u.ID, id, version, req.CategoryID, req.Folder)
		var ce *notes.ConflictError
		if errors.As(err, &ce) {
			writeVersionConflict(w, ce)
			return
		}
		if err != nil {
			writeNotesError(w, r, d, "move document", err)
			return
		}
		logDocumentUpdate(d, r, before, doc, false)
		writeDocument(w, http.StatusOK, doc)
	}
}

// DELETE /api/v1/documents/{id}: archive (requires write on the category).
func handleArchiveDocument(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, meta, ok := authorizeDocument(w, r, d, rbac.Write)
		if !ok || !checkLock(w, r, d, id) {
			return
		}
		u := auth.UserFromContext(r.Context())
		if err := d.Notes.ArchiveDocument(r.Context(), u.ID, id); err != nil {
			writeNotesError(w, r, d, "archive document", err)
			return
		}
		if d.Locks != nil {
			d.Locks.Drop(id)
		}
		record(d, r, audit.Entry{
			Category: audit.CatDocument, Action: "archive", TargetType: "document", TargetID: audit.ID(id),
			Meta: map[string]any{"title": meta.Title, "category_id": meta.CategoryID},
		})
		w.WriteHeader(http.StatusNoContent)
	}
}

// logDocumentUpdate records a save. Autosaves run every second while typing,
// so they are logged only when they rename or move the document; explicit
// saves are always logged.
func logDocumentUpdate(d Deps, r *http.Request, before gen.GetDocumentRow, doc notes.Document, autosave bool) {
	renamed := before.Title != doc.Title
	moved := before.CategoryID != doc.CategoryID || before.Folder != doc.Folder
	if autosave && !renamed && !moved {
		return
	}
	meta := map[string]any{"title": doc.Title, "version": doc.Version}
	if renamed {
		meta["old_title"] = before.Title
	}
	if moved {
		meta["from_category_id"], meta["from_folder"] = before.CategoryID, before.Folder
		meta["category_id"], meta["folder"] = doc.CategoryID, doc.Folder
	}
	if autosave {
		meta["autosave"] = true
	}
	record(d, r, audit.Entry{
		Category: audit.CatDocument, Action: "update", TargetType: "document", TargetID: audit.ID(doc.ID), Meta: meta,
	})
}
