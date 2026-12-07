package httpapi

import (
	"net/http"
	"strconv"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/rbac"
)

// ArchivedDocumentResponse is one entry of the archive list. Timestamps are unix ms.
// Keep in sync with ArchivedDocument in frontend/src/lib/api/types.ts.
type ArchivedDocumentResponse struct {
	ID           int64    `json:"id"`
	CategoryID   int64    `json:"category_id"`
	CategoryName string   `json:"category_name"`
	Folder       string   `json:"folder"`
	Title        string   `json:"title"`
	Slug         string   `json:"slug"`
	ArchivedAt   int64    `json:"archived_at"`
	ArchivedBy   *UserRef `json:"archived_by"` // null = deleted user
	// CanWrite: the user may restore and permanently delete it.
	CanWrite bool `json:"can_write"`
}

func registerArchiveRoutes(api *http.ServeMux, d Deps) {
	api.HandleFunc("GET /api/v1/archive", handleListArchive(d))
	api.HandleFunc("POST /api/v1/archive/{id}/restore", handleRestoreDocument(d))
	api.HandleFunc("DELETE /api/v1/archive/{id}", handlePurgeDocument(d))
}

// listQuery parses the shared ?category_id=&cursor=&limit= of the archive and
// attachments lists. A category_id the user can't read is 404, like every
// other hidden category. It writes the error response when ok is false.
func listQuery(w http.ResponseWriter, r *http.Request, d Deps) (categoryID int64, cursor string, limit int, ok bool) {
	q := r.URL.Query()
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "limit must be a positive integer")
			return 0, "", 0, false
		}
		limit = min(n, notes.MaxPageSize)
	}
	if v := q.Get("category_id"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
			return 0, "", 0, false
		}
		if !authorize(w, r, d, rbac.Read, n) {
			return 0, "", 0, false
		}
		categoryID = n
	}
	return categoryID, q.Get("cursor"), limit, true
}

// GET /api/v1/archive?category_id=&cursor=&limit=: archived documents in the
// readable categories, newest archived first.
func handleListArchive(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		catID, cursor, limit, ok := listQuery(w, r, d)
		if !ok {
			return
		}
		u := auth.UserFromContext(r.Context())
		rows, next, err := d.Notes.ListArchived(r.Context(), notes.ArchiveFilter{
			UserID: u.ID, IsAdmin: u.IsAdmin(), CategoryID: catID, Cursor: cursor, Limit: limit,
		})
		if err != nil {
			writeNotesError(w, r, d, "list archive", err)
			return
		}
		items := make([]ArchivedDocumentResponse, len(rows))
		for i, row := range rows {
			items[i] = ArchivedDocumentResponse{
				ID: row.ID, CategoryID: row.CategoryID, CategoryName: row.CategoryName, Folder: row.Folder,
				Title: row.Title, Slug: row.Slug, ArchivedAt: row.ArchivedAt,
				ArchivedBy: userRef(row.UpdatedBy, row.UpdatedByUsername), CanWrite: row.CanWrite == 1,
			}
		}
		writePage(w, items, next)
	}
}

// writePage answers with {"items": [...], "next_cursor": "..." | null}.
func writePage[T any](w http.ResponseWriter, items []T, next string) {
	var nextCursor *string
	if next != "" {
		nextCursor = &next
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": nextCursor})
}

// authorizeArchived loads archived document id and checks act on its
// category. Missing, active and hidden documents are all 404.
func authorizeArchived(w http.ResponseWriter, r *http.Request, d Deps, act rbac.Action) (meta gen.GetDocumentRow, ok bool) {
	id, ok := pathID(w, r)
	if !ok {
		return meta, false
	}
	meta, err := d.Notes.ArchivedDocumentMeta(r.Context(), id)
	if err != nil {
		writeNotesError(w, r, d, "load archived document", err)
		return meta, false
	}
	return meta, authorize(w, r, d, act, meta.CategoryID)
}

// POST /api/v1/archive/{id}/restore: requires write on the category. Answers
// with the restored document.
func handleRestoreDocument(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		meta, ok := authorizeArchived(w, r, d, rbac.Write)
		if !ok {
			return
		}
		doc, err := d.Notes.RestoreDocument(r.Context(), auth.UserFromContext(r.Context()).ID, meta.ID)
		if err != nil {
			writeNotesError(w, r, d, "restore document", err)
			return
		}
		record(d, r, audit.Entry{
			Category: audit.CatDocument, Action: "restore", TargetType: "document", TargetID: audit.ID(doc.ID),
			Meta: map[string]any{"title": doc.Title, "category_id": doc.CategoryID, "folder": doc.Folder},
		})
		writeDocument(w, http.StatusOK, doc)
	}
}

// DELETE /api/v1/archive/{id}: permanently deletes an archived document
// (requires write on the category: admins, the owner, or a role with
// can_write). Active documents are 404; archive them first.
func handlePurgeDocument(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		meta, ok := authorizeArchived(w, r, d, rbac.Write)
		if !ok {
			return
		}
		if _, err := d.Notes.PurgeDocument(r.Context(), meta.ID); err != nil {
			writeNotesError(w, r, d, "purge document", err)
			return
		}
		record(d, r, audit.Entry{
			Category: audit.CatDocument, Action: "delete", TargetType: "document", TargetID: audit.ID(meta.ID),
			Meta: map[string]any{"title": meta.Title, "category_id": meta.CategoryID, "folder": meta.Folder},
		})
		w.WriteHeader(http.StatusNoContent)
	}
}
