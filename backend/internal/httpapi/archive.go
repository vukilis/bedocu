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
	ID          int64  `json:"id"`
	ProjectID   int64  `json:"project_id"`
	ProjectName string `json:"project_name"`
	// CollectionID: null = the project root; CollectionName is "" then.
	CollectionID   *int64   `json:"collection_id" doc:"null = the project root"`
	CollectionName string   `json:"collection_name" doc:"Empty at the project root"`
	Folder         string   `json:"folder" doc:"Folder path inside the collection, empty = its root"`
	Dir            string   `json:"dir" doc:"Directory inside the project: collection and folder slugs"`
	Title          string   `json:"title"`
	Slug           string   `json:"slug"`
	Type           string   `json:"type" enum:"$doctype"`
	ArchivedAt     int64    `json:"archived_at"`
	ArchivedBy     *UserRef `json:"archived_by" doc:"null = a deleted user"`
	// CanWrite: the user may restore and permanently delete it.
	CanWrite bool `json:"can_write" doc:"You can restore it and delete it for good"`
}

func registerArchiveRoutes(api *routeTable, d Deps) {
	api.handleFunc("GET /api/v1/archive", ResArchive, Read, handleListArchive(d),
		doc("List archived documents", returns(Page[ArchivedDocumentResponse]{}), ofProject(), paged(notes.MaxPageSize, notes.MaxPageSize), fails(CodeNotFound),
			detail("Those you can read, last archived first.")))
	api.handleFunc("POST /api/v1/archive/{id}/restore", ResArchive, Write, handleRestoreDocument(d),
		doc("Restore an archived document", returns(DocumentResponse{}), pathText("id", "Document id"),
			detail("Puts it back where it was. Its public links stay revoked. Needs write access.")))
	api.handleFunc("DELETE /api/v1/archive/{id}", ResArchive, Write, handlePurgeDocument(d),
		doc("Delete an archived document for good", returnsNothing(), pathText("id", "Document id"),
			detail("Its versions go too; attachments stay. This can't be undone. Needs write access.")))
}

// listQuery parses the shared ?project_id=&cursor=&limit= of the archive and
// attachments lists. A project_id the user can't read is 404, like every
// other hidden project. It writes the error response when ok is false.
func listQuery(w http.ResponseWriter, r *http.Request, d Deps) (projectID int64, cursor string, limit int, ok bool) {
	q := r.URL.Query()
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "limit must be a positive integer")
			return 0, "", 0, false
		}
		limit = min(n, notes.MaxPageSize)
	}
	if v := q.Get("project_id"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
			return 0, "", 0, false
		}
		// Read somewhere in the project is enough: the list query applies
		// the per-location rule to each archived note.
		if !authorizeAnywhere(w, r, d, rbac.Read, n) {
			return 0, "", 0, false
		}
		projectID = n
	}
	return projectID, q.Get("cursor"), limit, true
}

// GET /api/v1/archive?project_id=&cursor=&limit=: archived documents in the
// readable projects, newest archived first.
func handleListArchive(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		catID, cursor, limit, ok := listQuery(w, r, d)
		if !ok {
			return
		}
		u := auth.UserFromContext(r.Context())
		rows, next, err := d.Notes.ListArchived(r.Context(), notes.ArchiveFilter{
			UserID: u.ID, IsAdmin: u.IsAdmin(), ProjectID: catID, Cursor: cursor, Limit: limit,
		})
		if err != nil {
			writeNotesError(w, r, d, "list archive", err)
			return
		}
		items := make([]ArchivedDocumentResponse, len(rows))
		for i, row := range rows {
			items[i] = ArchivedDocumentResponse{
				ID: row.ID, ProjectID: row.ProjectID, ProjectName: row.ProjectName,
				CollectionID: row.CollectionID, CollectionName: row.CollectionName, Folder: row.Folder, Dir: row.Dir,
				Title: row.Title, Slug: row.Slug, Type: row.Type, ArchivedAt: row.ArchivedAt,
				ArchivedBy: userRef(row.UpdatedBy, row.UpdatedByUsername), CanWrite: row.CanWrite == 1,
			}
		}
		writePage(w, items, next)
	}
}

// Page is one page of a cursor-paginated list.
type Page[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor" doc:"null = the last page"`
}

// writePage answers with a Page of items; next "" = the last one.
func writePage[T any](w http.ResponseWriter, items []T, next string) {
	var nextCursor *string
	if next != "" {
		nextCursor = &next
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusOK, Page[T]{Items: items, NextCursor: nextCursor})
}

// authorizeArchived loads archived document id and checks act at its
// location. Missing, active and hidden documents are all 404.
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
	return meta, authorizeAt(w, r, d, act, meta.ProjectID, meta.CollectionID)
}

// POST /api/v1/archive/{id}/restore: requires write on the project. Answers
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
			Meta: map[string]any{"title": doc.Title, "project_id": doc.ProjectID, "collection_id": doc.CollectionID, "folder": doc.Folder},
		})
		writeDocument(w, http.StatusOK, doc, true)
	}
}

// DELETE /api/v1/archive/{id}: permanently deletes an archived document
// (requires write on the project: admins, the owner, or a role with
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
			Meta: map[string]any{"title": meta.Title, "project_id": meta.ProjectID, "collection_id": meta.CollectionID, "folder": meta.Folder},
		})
		w.WriteHeader(http.StatusNoContent)
	}
}
