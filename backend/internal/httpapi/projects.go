package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/rbac"
)

// ProjectResponse is one project as the current user sees it.
// Keep in sync with Project in frontend/src/lib/api/types.ts.
type ProjectResponse struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	Slug          string `json:"slug"`
	OwnerID       int64  `json:"owner_id"`
	OwnerUsername string `json:"owner_username"`
	Owned         bool   `json:"owned"`
	Shared        bool   `json:"shared"`     // visible through a role, not owned
	CanRead       bool   `json:"can_read"`   // read document content (false: view-only, titles only)
	CanWrite      bool   `json:"can_write"`  // create/edit documents
	CanManage     bool   `json:"can_manage"` // rename/delete: owner or admin
	DocumentCount int64  `json:"document_count"`
}

// ProjectRequest is the body of POST /projects and PATCH /projects/{id}.
type ProjectRequest struct {
	Name string `json:"name"`
}

func projectResponse(c rbac.VisibleProject) ProjectResponse {
	return ProjectResponse{
		ID: c.ID, Name: c.Name, Slug: c.Slug, OwnerID: c.OwnerID, OwnerUsername: c.OwnerUsername,
		Owned: c.Owned, Shared: c.Shared, CanRead: c.CanRead, CanWrite: c.CanWrite, CanManage: c.CanManage, DocumentCount: c.DocumentCount,
	}
}

func registerProjectRoutes(api *http.ServeMux, d Deps) {
	api.HandleFunc("GET /api/v1/projects", handleListProjects(d))
	api.HandleFunc("POST /api/v1/projects", handleCreateProject(d))
	api.HandleFunc("PATCH /api/v1/projects/{id}", handleRenameProject(d))
	api.HandleFunc("DELETE /api/v1/projects/{id}", handleDeleteProject(d))
	api.HandleFunc("GET /api/v1/projects/{id}/documents", handleListProjectDocuments(d))
	api.HandleFunc("POST /api/v1/projects/{id}/folders/rename", handleRenameFolder(d))
}

// pathID parses the {id} path value; ok=false means a 404 was written.
func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
		return 0, false
	}
	return id, true
}

// decodeJSON decodes a JSON body of at most limit bytes. Object keys may be
// camelCase, PascalCase or kebab-case as well as snake_case (readJSONBody).
// On failure it writes 413 or 400.
func decodeJSON(w http.ResponseWriter, r *http.Request, limit int64, v any) bool {
	data, ok := readJSONBody(w, r, limit)
	if !ok {
		return false
	}
	if err := json.NewDecoder(bytes.NewReader(data)).Decode(v); err != nil {
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "invalid JSON body")
		return false
	}
	return true
}

// authorize checks act on a project. It answers 404 when the user cannot
// even read it (existence must not leak) and 403 when they can read it but
// not perform act. ok=false means a response was written.
func authorize(w http.ResponseWriter, r *http.Request, d Deps, act rbac.Action, projectID int64) bool {
	a, err := d.RBAC.Access(r.Context(), auth.UserFromContext(r.Context()), projectID)
	switch {
	case err != nil:
		internalError(w, r, d, "rbac", err)
		return false
	case !a.View:
		WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
		return false
	case !a.Allows(act):
		WriteError(w, http.StatusForbidden, CodeForbidden, "you don't have permission to do that")
		return false
	}
	return true
}

func internalError(w http.ResponseWriter, r *http.Request, d Deps, what string, err error) {
	d.Logger.ErrorContext(r.Context(), what, "err", err)
	WriteError(w, http.StatusInternalServerError, CodeInternal, "internal error")
}

// writeNotesError maps notes service errors to API errors.
func writeNotesError(w http.ResponseWriter, r *http.Request, d Deps, what string, err error) {
	var inv *notes.InvalidError
	switch {
	case errors.Is(err, notes.ErrNotFound):
		WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
	case errors.Is(err, notes.ErrNameTaken):
		WriteError(w, http.StatusConflict, CodeProjectNameTaken, "you already have a project with this name")
	case errors.Is(err, notes.ErrNotEmpty):
		WriteError(w, http.StatusConflict, CodeProjectNotEmpty, "the project still has documents (including archived ones) or other files")
	case errors.Is(err, notes.ErrFolderTaken):
		WriteError(w, http.StatusConflict, CodeFolderTaken, "a folder with this name already exists here")
	case errors.As(err, &inv):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, inv.Msg)
	default:
		internalError(w, r, d, what, err)
	}
}

// writeProject answers with project id as the current user sees it.
func writeProject(w http.ResponseWriter, r *http.Request, d Deps, status int, id int64) {
	c, ok, err := d.RBAC.VisibleOne(r.Context(), auth.UserFromContext(r.Context()), id)
	if err != nil {
		internalError(w, r, d, "load project", err)
		return
	}
	if !ok {
		WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, status, projectResponse(c))
}

// GET /api/v1/projects: the visible set, owned first, then by name.
func handleListProjects(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		list, err := d.RBAC.Visible(r.Context(), auth.UserFromContext(r.Context()))
		if err != nil {
			internalError(w, r, d, "list projects", err)
			return
		}
		items := make([]ProjectResponse, len(list))
		for i, c := range list {
			items[i] = projectResponse(c)
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, map[string]any{"items": items})
	}
}

// POST /api/v1/projects: any user may create a project; they own it.
func handleCreateProject(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req ProjectRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		u := auth.UserFromContext(r.Context())
		c, err := d.Notes.CreateProject(r.Context(), u.ID, req.Name)
		if err != nil {
			writeNotesError(w, r, d, "create project", err)
			return
		}
		record(d, r, audit.Entry{
			Category: audit.CatProject, Action: "create", TargetType: "project", TargetID: audit.ID(c.ID),
			Meta: map[string]any{"name": c.Name},
		})
		writeProject(w, r, d, http.StatusCreated, c.ID)
	}
}

// PATCH /api/v1/projects/{id}: rename (owner or admin).
func handleRenameProject(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		var req ProjectRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		if !authorize(w, r, d, rbac.Manage, id) {
			return
		}
		old, _, _ := d.RBAC.VisibleOne(r.Context(), auth.UserFromContext(r.Context()), id)
		c, err := d.Notes.RenameProject(r.Context(), id, req.Name)
		if err != nil {
			writeNotesError(w, r, d, "rename project", err)
			return
		}
		if old.Name != c.Name {
			record(d, r, audit.Entry{
				Category: audit.CatProject, Action: "rename", TargetType: "project", TargetID: audit.ID(id),
				Meta: map[string]any{"old_name": old.Name, "name": c.Name},
			})
		}
		writeProject(w, r, d, http.StatusOK, id)
	}
}

// RenameFolderRequest is the body of POST /projects/{id}/folders/rename.
type RenameFolderRequest struct {
	Folder string `json:"folder"` // current path, e.g. "api/v2"
	Name   string `json:"name"`   // new last segment, slugified ("V 3" → "v-3")
}

// RenameFolderResponse carries the folder's new path.
// Keep in sync with RenameFolderResponse in frontend/src/lib/api/types.ts.
type RenameFolderResponse struct {
	Folder string `json:"folder"`
}

// POST /api/v1/projects/{id}/folders/rename: rename a folder's last
// segment; its documents follow (write access to the project).
func handleRenameFolder(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		var req RenameFolderRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		if !authorize(w, r, d, rbac.Write, id) {
			return
		}
		folder, n, err := d.Notes.RenameFolder(r.Context(), id, req.Folder, req.Name)
		if err != nil {
			writeNotesError(w, r, d, "rename folder", err)
			return
		}
		if n > 0 {
			c, _, _ := d.RBAC.VisibleOne(r.Context(), auth.UserFromContext(r.Context()), id)
			old, _ := notes.CleanFolder(req.Folder)
			record(d, r, audit.Entry{
				Category: audit.CatProject, Action: "folder_rename", TargetType: "project", TargetID: audit.ID(id),
				Meta: map[string]any{"name": c.Name, "old_folder": old, "folder": folder, "documents": n},
			})
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, RenameFolderResponse{Folder: folder})
	}
}

// DELETE /api/v1/projects/{id}: delete if empty (owner or admin).
func handleDeleteProject(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok || !authorize(w, r, d, rbac.Manage, id) {
			return
		}
		old, _, _ := d.RBAC.VisibleOne(r.Context(), auth.UserFromContext(r.Context()), id)
		if err := d.Notes.DeleteProject(r.Context(), id); err != nil {
			writeNotesError(w, r, d, "delete project", err)
			return
		}
		record(d, r, audit.Entry{
			Category: audit.CatProject, Action: "delete", TargetType: "project", TargetID: audit.ID(id),
			Meta: map[string]any{"name": old.Name},
		})
		w.WriteHeader(http.StatusNoContent)
	}
}

// GET /api/v1/projects/{id}/documents?cursor=&limit=
func handleListProjectDocuments(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		// View is enough: the list carries titles, never content.
		if !ok || !authorize(w, r, d, rbac.View, id) {
			return
		}
		limit := notes.MaxPageSize
		if s := r.URL.Query().Get("limit"); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil || n < 1 {
				WriteError(w, http.StatusBadRequest, CodeBadRequest, "limit must be a positive integer")
				return
			}
			limit = min(n, notes.MaxPageSize)
		}
		rows, next, err := d.Notes.ListDocuments(r.Context(), id, r.URL.Query().Get("cursor"), limit)
		if err != nil {
			writeNotesError(w, r, d, "list documents", err)
			return
		}
		items := make([]DocumentSummary, len(rows))
		for i, row := range rows {
			items[i] = DocumentSummary{
				ID: row.ID, ProjectID: row.ProjectID, Folder: row.Folder, Title: row.Title, Slug: row.Slug,
				Version: row.Version, UpdatedAt: row.UpdatedAt, UpdatedBy: userRef(row.UpdatedBy, row.UpdatedByUsername),
			}
			if d.Locks != nil {
				if l, held := d.Locks.Get(row.ID); held {
					items[i].Editing = &UserRef{ID: l.UserID, Username: l.Username}
				}
			}
		}
		var nextCursor *string
		if next != "" {
			nextCursor = &next
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, DocumentPage{Items: items, NextCursor: nextCursor})
	}
}

// registerDeprecatedCategoryAliases keeps the v1 "category" paths working
// after the rename to "project" (v2.0.0). Each old path is served by the
// handler of its successor (the request is re-dispatched on api with the
// path rewritten), so auth, RBAC and the feature gates stay identical, and
// the response carries Deprecation and Link: rel="successor-version".
// All aliases live here; they go away when the Hierarchy section ships.
func registerDeprecatedCategoryAliases(api *http.ServeMux) {
	aliases := []struct{ pattern, from, to string }{
		{"/api/v1/categories", "/api/v1/categories", "/api/v1/projects"},
		{"/api/v1/categories/", "/api/v1/categories/", "/api/v1/projects/"},
		{"/api/v1/admin/categories", "/api/v1/admin/categories", "/api/v1/admin/projects"},
		{"/api/v1/admin/categories/", "/api/v1/admin/categories/", "/api/v1/admin/projects/"},
		{"/api/v1/admin/roles/{id}/categories/{cid}", "/categories/", "/projects/"},
	}
	for _, a := range aliases {
		api.Handle(a.pattern, deprecated(func(old string) string {
			return strings.Replace(old, a.from, a.to, 1)
		}, api))
	}
}

// deprecated serves a deprecated alias: it marks the response with
// Deprecation and a Link to the successor path, then hands the request,
// rewritten to that path, to next.
func deprecated(successor func(path string) string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := successor(r.URL.Path)
		w.Header().Set("Deprecation", "true")
		w.Header().Set("Link", "<"+path+`>; rel="successor-version"`)
		r2 := r.Clone(r.Context())
		r2.URL.Path = path
		r2.URL.RawPath = ""
		r2.RequestURI = r2.URL.RequestURI()
		next.ServeHTTP(w, r2)
	})
}
