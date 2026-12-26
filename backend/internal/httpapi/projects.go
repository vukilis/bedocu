package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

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
	Slug          string `json:"slug" doc:"Name of its directory and first part of the paths of its documents"`
	OwnerID       int64  `json:"owner_id"`
	OwnerUsername string `json:"owner_username"`
	Icon          string `json:"icon" doc:"Icon name, empty = the default"`
	Color         string `json:"color" doc:"Empty = the default" enum:"$color"`
	Owned         bool   `json:"owned" doc:"You are the owner"`
	Shared        bool   `json:"shared" doc:"Someone else owns it and you have access"`
	CanRead       bool   `json:"can_read" doc:"You can read documents at the project root"`
	CanWrite      bool   `json:"can_write" doc:"You can write at the project root and manage collections and templates"`
	// CanReadAny / CanWriteAny: read / write at the root or in at least
	// one collection (collection overrides can widen a role).
	CanReadAny    bool  `json:"can_read_any" doc:"You can read at the root or in at least one collection"`
	CanWriteAny   bool  `json:"can_write_any" doc:"You can write at the root or in at least one collection"`
	CanManage     bool  `json:"can_manage" doc:"You can change permissions, icon and colour"`
	CanRename     bool  `json:"can_rename" doc:"You can rename and delete it"`
	DocumentCount int64 `json:"document_count" doc:"Active documents"`
}

// ProjectList is GET /api/v1/projects.
type ProjectList struct {
	Items []ProjectResponse `json:"items"`
}

// ProjectRequest is the body of POST /projects.
type ProjectRequest struct {
	Name string `json:"name" api:"required"`
}

func projectResponse(c rbac.VisibleProject) ProjectResponse {
	return ProjectResponse{
		ID: c.ID, Name: c.Name, Slug: c.Slug, OwnerID: c.OwnerID, OwnerUsername: c.OwnerUsername,
		Icon: c.Icon, Color: c.Color,
		Owned: c.Owned, Shared: c.Shared, CanRead: c.CanRead, CanWrite: c.CanWrite,
		CanReadAny: c.AnyRead, CanWriteAny: c.AnyWrite, CanManage: c.CanManage, CanRename: c.CanRename, DocumentCount: c.DocumentCount,
	}
}

func registerProjectRoutes(api *routeTable, d Deps) {
	api.handleFunc("GET /api/v1/projects", ResProjects, Read, handleListProjects(d),
		doc("List projects", returns(ProjectList{}),
			detail("Every project you can see, your own first, then by name.")))
	api.handleFunc("POST /api/v1/projects", ResProjects, Write, handleCreateProject(d),
		doc("Create a project", takes(ProjectRequest{}), creates(ProjectResponse{}), fails(CodeProjectNameTaken),
			detail("You own the new project. It stays private until someone gets access to it.")))
	api.handleFunc("PATCH /api/v1/projects/{id}", ResProjects, Write, handleUpdateProject(d),
		doc("Rename a project or change its icon and colour", takes(UpdateCollectionRequest{}), returns(ProjectResponse{}),
			fails(CodeProjectNameTaken, CodeInvalidIcon, CodeInvalidColor),
			detail("Send at least one field; the others stay. Renaming needs the owner or an admin, the icon and colour need manage access.")))
	api.handleFunc("DELETE /api/v1/projects/{id}", ResProjects, Write, handleDeleteProject(d),
		doc("Delete an empty project", returnsNothing(), fails(CodeProjectNotEmpty),
			detail("Owner or admin only. Delete or move its documents first, archived ones too.")))
	api.handleFunc("GET /api/v1/projects/{id}/documents", ResDocuments, Read, handleListProjectDocuments(d),
		doc("List a project's documents", returns(DocumentPage{}), paged(notes.MaxPageSize, notes.MaxPageSize),
			detail("The active documents by title, without their content. Needs view access.")))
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
//
// It checks the project root: project-scoped actions (collections, project
// templates) and notes at the project root. Notes in a collection use
// authorizeAt with their collection.
func authorize(w http.ResponseWriter, r *http.Request, d Deps, act rbac.Action, projectID int64) bool {
	return authorizeAt(w, r, d, act, projectID, nil)
}

// authorizeAt is authorize at a location: collectionID nil = the project
// root, else a collection of the project (its folders inherit it).
func authorizeAt(w http.ResponseWriter, r *http.Request, d Deps, act rbac.Action, projectID int64, collectionID *int64) bool {
	a, err := d.RBAC.AccessAt(r.Context(), auth.UserFromContext(r.Context()), projectID, collectionID)
	return writeAccess(w, r, d, a, err, act)
}

// authorizeAnywhere is authorize where act at any location of the project
// (the root or any collection) is enough: Read and Write mean AnyRead and
// AnyWrite (project attachments).
func authorizeAnywhere(w http.ResponseWriter, r *http.Request, d Deps, act rbac.Action, projectID int64) bool {
	a, err := d.RBAC.Access(r.Context(), auth.UserFromContext(r.Context()), projectID)
	a.Read, a.Write = a.AnyRead, a.AnyWrite
	return writeAccess(w, r, d, a, err, act)
}

func writeAccess(w http.ResponseWriter, r *http.Request, d Deps, a rbac.Access, err error, act rbac.Action) bool {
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
	var blocked *notes.ContentBlockedError
	switch {
	case errors.As(err, &blocked):
		writeContentBlocked(w, r, d, blocked)
	case errors.Is(err, notes.ErrNotFound):
		WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
	case errors.Is(err, notes.ErrNameTaken):
		WriteError(w, http.StatusConflict, CodeProjectNameTaken, "you already have a project with this name")
	case errors.Is(err, notes.ErrNotEmpty):
		WriteError(w, http.StatusConflict, CodeProjectNotEmpty, "the project still has documents (including archived ones) or other files")
	case errors.Is(err, notes.ErrCollectionNameTaken):
		WriteError(w, http.StatusConflict, CodeCollectionNameTaken, "the project already has a collection with this name")
	case errors.Is(err, notes.ErrCollectionNotEmpty):
		WriteError(w, http.StatusConflict, CodeCollectionNotEmpty, "the collection still has documents (including archived ones) or other files")
	case errors.Is(err, notes.ErrFolderTaken):
		WriteError(w, http.StatusConflict, CodeFolderTaken, "a folder with this name already exists here")
	case errors.Is(err, notes.ErrInvalidType):
		WriteError(w, http.StatusBadRequest, CodeInvalidType, "type must be documentation, install, diagram or todo")
	case errors.Is(err, notes.ErrInvalidLocation):
		WriteError(w, http.StatusBadRequest, CodeInvalidLocation, "the collection is not part of the project, or a folder has no collection")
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
		WriteJSON(w, http.StatusOK, ProjectList{Items: items})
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

// PATCH /api/v1/projects/{id} {name?, icon?, color?}: rename (owner or
// admin) and/or change the appearance (manage at the root).
func handleUpdateProject(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		var req UpdateCollectionRequest
		if !decodeJSON(w, r, 4<<10, &req) || !validateAppearance(w, req) {
			return
		}
		if !authorize(w, r, d, rbac.Manage, id) {
			return
		}
		old, _, _ := d.RBAC.VisibleOne(r.Context(), auth.UserFromContext(r.Context()), id)
		if req.Name != nil && *req.Name != old.Name && !authorize(w, r, d, rbac.Own, id) {
			return
		}
		name := old.Name
		if req.Name != nil && *req.Name != old.Name {
			c, err := d.Notes.RenameProject(r.Context(), id, *req.Name)
			if err != nil {
				writeNotesError(w, r, d, "rename project", err)
				return
			}
			name = c.Name
		}
		if icon, color, changed := appearanceChange(req, old.Icon, old.Color); changed {
			if err := d.Notes.SetProjectAppearance(r.Context(), id, icon, color); err != nil {
				writeNotesError(w, r, d, "project appearance", err)
				return
			}
			record(d, r, audit.Entry{
				Category: audit.CatProject, Action: audit.ActionAppearanceUpdate,
				TargetType: audit.TargetProject, TargetID: audit.ID(id),
				Meta: map[string]any{"name": name, "icon": icon, "old_icon": old.Icon, "color": color, "old_color": old.Color},
			})
		}
		if old.Name != name {
			record(d, r, audit.Entry{
				Category: audit.CatProject, Action: "rename", TargetType: "project", TargetID: audit.ID(id),
				Meta: map[string]any{"old_name": old.Name, "name": name},
			})
		}
		writeProject(w, r, d, http.StatusOK, id)
	}
}

// DELETE /api/v1/projects/{id}: delete if empty (owner or admin).
func handleDeleteProject(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok || !authorize(w, r, d, rbac.Own, id) {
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
		// can_write per row: the caller's level at the root and in each
		// collection (computed in SQL, permissions.sql).
		u := auth.UserFromContext(r.Context())
		root, err := d.RBAC.Access(r.Context(), u, id)
		if err != nil {
			internalError(w, r, d, "rbac", err)
			return
		}
		colls, err := d.RBAC.Collections(r.Context(), u, id)
		if err != nil {
			internalError(w, r, d, "rbac", err)
			return
		}
		writeIn := make(map[int64]bool, len(colls))
		for _, c := range colls {
			writeIn[c.ID] = c.Write
		}
		items := make([]DocumentSummary, len(rows))
		for i, row := range rows {
			items[i] = DocumentSummary{
				ID: row.ID, ProjectID: row.ProjectID, CollectionID: row.CollectionID, Folder: row.Folder, Dir: row.Dir,
				Title: row.Title, Slug: row.Slug, Type: row.Type,
				Version: row.Version, UpdatedAt: row.UpdatedAt, UpdatedBy: userRef(row.UpdatedBy, row.UpdatedByUsername),
				CanWrite: root.Write,
			}
			if row.CollectionID != nil {
				items[i].CanWrite = writeIn[*row.CollectionID]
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
