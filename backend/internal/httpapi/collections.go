package httpapi

import (
	"errors"
	"net/http"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/locks"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/rbac"
)

// Collections (v2.0.0 hierarchy) inherit the access rules of their project.

func registerCollectionRoutes(api *http.ServeMux, d Deps) {
	api.HandleFunc("GET /api/v1/projects/{id}/collections", handleListCollections(d))
	api.HandleFunc("POST /api/v1/projects/{id}/collections", handleCreateCollection(d))
	api.HandleFunc("PATCH /api/v1/collections/{id}", handleRenameCollection(d))
	api.HandleFunc("POST /api/v1/collections/{id}/move", handleMoveCollection(d))
	api.HandleFunc("DELETE /api/v1/collections/{id}", handleDeleteCollection(d))
	api.HandleFunc("POST /api/v1/collections/{id}/folders/rename", handleRenameFolder(d))
	api.HandleFunc("POST /api/v1/collections/{id}/folders/move", handleMoveFolder(d))
}

// authorizeCollection loads collection {id} and checks write access to its
// project (every collection change needs it). A missing collection and one
// in a hidden project are both 404; view or read access alone is 403.
func authorizeCollection(w http.ResponseWriter, r *http.Request, d Deps) (gen.Collection, bool) {
	id, ok := pathID(w, r)
	if !ok {
		return gen.Collection{}, false
	}
	c, err := d.Notes.CollectionMeta(r.Context(), id)
	if err != nil {
		writeNotesError(w, r, d, "load collection", err)
		return gen.Collection{}, false
	}
	if !authorize(w, r, d, rbac.Write, c.ProjectID) {
		return gen.Collection{}, false
	}
	return c, true
}

// RenameFolderRequest is the body of POST /collections/{id}/folders/rename.
type RenameFolderRequest struct {
	Folder string `json:"folder"` // current path inside the collection, e.g. "api/v2"
	Name   string `json:"name"`   // new last segment, slugified ("V 3" → "v-3")
}

// RenameFolderResponse carries the folder's new path.
// Keep in sync with RenameFolderResponse in frontend/src/lib/api/types.ts.
type RenameFolderResponse struct {
	Folder string `json:"folder"`
}

// POST /api/v1/collections/{id}/folders/rename: rename a folder's last
// segment; its documents follow (write access to the project).
func handleRenameFolder(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req RenameFolderRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		c, ok := authorizeCollection(w, r, d)
		if !ok {
			return
		}
		folder, n, err := d.Notes.RenameFolder(r.Context(), c.ID, req.Folder, req.Name)
		if err != nil {
			writeNotesError(w, r, d, "rename folder", err)
			return
		}
		if n > 0 {
			p, _, _ := d.RBAC.VisibleOne(r.Context(), auth.UserFromContext(r.Context()), c.ProjectID)
			old, _ := notes.CleanFolder(req.Folder)
			record(d, r, audit.Entry{
				Category: audit.CatProject, Action: "folder_rename", TargetType: "project", TargetID: audit.ID(c.ProjectID),
				Meta: map[string]any{
					"name": p.Name, "collection_id": c.ID, "collection": c.Name,
					"old_folder": old, "folder": folder, "documents": n,
				},
			})
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, RenameFolderResponse{Folder: folder})
	}
}

// MoveFolderRequest is the body of POST /collections/{id}/folders/move.
type MoveFolderRequest struct {
	Folder       string `json:"folder"`        // path inside collection {id}, e.g. "api/v2"
	CollectionID int64  `json:"collection_id"` // target collection
	Parent       string `json:"parent"`        // folder in the target collection, "" = its root
}

// MoveFolderResponse is where the folder is now.
// Keep in sync with MoveFolderResponse in frontend/src/lib/api/types.ts.
type MoveFolderResponse struct {
	Folder       string `json:"folder"`
	CollectionID int64  `json:"collection_id"`
	ProjectID    int64  `json:"project_id"`
	Moved        int64  `json:"moved"`
}

// POST /api/v1/collections/{id}/folders/move: move a folder with everything
// below it to parent/<its name> in another (or the same) collection, possibly
// of another project (write access to both projects). A note another user is
// editing refuses the move with 423, like a collection move.
func handleMoveFolder(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req MoveFolderRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		src, ok := authorizeCollection(w, r, d)
		if !ok {
			return
		}
		if req.CollectionID <= 0 {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "collection_id is required")
			return
		}
		dst := src
		if req.CollectionID != src.ID {
			var err error
			if dst, err = d.Notes.CollectionMeta(r.Context(), req.CollectionID); err != nil {
				writeNotesError(w, r, d, "load collection", err)
				return
			}
			if dst.ProjectID != src.ProjectID && !authorize(w, r, d, rbac.Write, dst.ProjectID) {
				return
			}
		}
		var canChange notes.LockCheck
		if d.Locks != nil {
			owner := lockOwner(r)
			canChange = func(docID int64) (locks.Lock, bool) { return d.Locks.Check(docID, owner) }
		}
		u := auth.UserFromContext(r.Context())
		res, err := d.Notes.MoveFolder(r.Context(), u.ID, src.ID, req.Folder, dst.ID, req.Parent, canChange)
		var le *notes.LockedError
		var loc *notes.LocationError
		switch {
		case errors.As(err, &le):
			writeLocked(w, le.Lock)
			return
		case errors.As(err, &loc):
			WriteError(w, http.StatusBadRequest, CodeInvalidLocation, loc.Msg)
			return
		case err != nil:
			writeNotesError(w, r, d, "move folder", err)
			return
		}
		old, _ := notes.CleanFolder(req.Folder)
		record(d, r, audit.Entry{
			Category: audit.CatProject, Action: "folder_move", TargetType: "folder",
			Meta: map[string]any{
				"folder": old, "new_folder": res.Folder,
				"collection": src.Name, "collection_id": src.ID,
				"to_collection": dst.Name, "to_collection_id": dst.ID,
				"project": projectName(r, d, src.ProjectID), "to_project": projectName(r, d, dst.ProjectID),
				"moved": res.Moved,
			},
		})
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, MoveFolderResponse(res))
	}
}

// CollectionRequest is the body of POST /projects/{id}/collections and
// PATCH /collections/{id}.
type CollectionRequest struct {
	Name string `json:"name"`
}

// MoveCollectionRequest is the body of POST /collections/{id}/move.
type MoveCollectionRequest struct {
	ProjectID int64 `json:"project_id"`
}

// CollectionList is the answer of GET /projects/{id}/collections. Items are
// gen.Collection (snake_case JSON); keep in sync with Collection in
// frontend/src/lib/api/types.ts.
type CollectionList struct {
	Items []gen.Collection `json:"items"`
}

// projectName is the name of project id as the current user sees it, for
// audit Meta ("" if it is not visible).
func projectName(r *http.Request, d Deps, id int64) string {
	p, _, _ := d.RBAC.VisibleOne(r.Context(), auth.UserFromContext(r.Context()), id)
	return p.Name
}

func writeCollection(w http.ResponseWriter, status int, c gen.Collection) {
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, status, c)
}

// GET /api/v1/projects/{id}/collections: view access to the project.
func handleListCollections(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok || !authorize(w, r, d, rbac.View, id) {
			return
		}
		items, err := d.Notes.ListCollections(r.Context(), id)
		if err != nil {
			internalError(w, r, d, "list collections", err)
			return
		}
		if items == nil {
			items = []gen.Collection{}
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, CollectionList{Items: items})
	}
}

// POST /api/v1/projects/{id}/collections: write access to the project.
func handleCreateCollection(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		var req CollectionRequest
		if !decodeJSON(w, r, 4<<10, &req) || !authorize(w, r, d, rbac.Write, id) {
			return
		}
		u := auth.UserFromContext(r.Context())
		c, err := d.Notes.CreateCollection(r.Context(), u.ID, id, req.Name)
		if err != nil {
			writeNotesError(w, r, d, "create collection", err)
			return
		}
		record(d, r, audit.Entry{
			Category: audit.CatProject, Action: audit.ActionCollectionCreate,
			TargetType: audit.TargetCollection, TargetID: audit.ID(c.ID),
			Meta: map[string]any{"name": c.Name, "project_id": c.ProjectID, "project": projectName(r, d, c.ProjectID)},
		})
		writeCollection(w, http.StatusCreated, c)
	}
}

// PATCH /api/v1/collections/{id}: rename (write access to its project).
func handleRenameCollection(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req CollectionRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		before, ok := authorizeCollection(w, r, d)
		if !ok {
			return
		}
		u := auth.UserFromContext(r.Context())
		c, err := d.Notes.RenameCollection(r.Context(), u.ID, before.ID, req.Name)
		if err != nil {
			writeNotesError(w, r, d, "rename collection", err)
			return
		}
		if c.Name != before.Name || c.Slug != before.Slug {
			record(d, r, audit.Entry{
				Category: audit.CatProject, Action: audit.ActionCollectionRename,
				TargetType: audit.TargetCollection, TargetID: audit.ID(c.ID),
				Meta: map[string]any{
					"old_name": before.Name, "name": c.Name,
					"project_id": c.ProjectID, "project": projectName(r, d, c.ProjectID),
				},
			})
		}
		writeCollection(w, http.StatusOK, c)
	}
}

// POST /api/v1/collections/{id}/move: move the collection with its notes to
// another project (write access to both). A note another user is editing
// refuses the move with 423, like a document move.
func handleMoveCollection(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req MoveCollectionRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		before, ok := authorizeCollection(w, r, d)
		if !ok {
			return
		}
		if req.ProjectID <= 0 {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "project_id is required")
			return
		}
		if req.ProjectID != before.ProjectID && !authorize(w, r, d, rbac.Write, req.ProjectID) {
			return
		}
		var canChange notes.LockCheck
		if d.Locks != nil {
			owner := lockOwner(r)
			canChange = func(docID int64) (locks.Lock, bool) { return d.Locks.Check(docID, owner) }
		}
		u := auth.UserFromContext(r.Context())
		c, err := d.Notes.MoveCollection(r.Context(), u.ID, before.ID, req.ProjectID, canChange)
		var le *notes.LockedError
		if errors.As(err, &le) {
			writeLocked(w, le.Lock)
			return
		}
		if err != nil {
			writeNotesError(w, r, d, "move collection", err)
			return
		}
		if c.ProjectID != before.ProjectID {
			record(d, r, audit.Entry{
				Category: audit.CatProject, Action: audit.ActionCollectionMove,
				TargetType: audit.TargetCollection, TargetID: audit.ID(c.ID),
				Meta: map[string]any{
					"name":            c.Name,
					"from_project_id": before.ProjectID, "from_project": projectName(r, d, before.ProjectID),
					"project_id": c.ProjectID, "project": projectName(r, d, c.ProjectID),
				},
			})
		}
		writeCollection(w, http.StatusOK, c)
	}
}

// DELETE /api/v1/collections/{id}: delete an empty collection (write access
// to its project); one that still holds notes, archived ones included, is
// 409 collection_not_empty.
func handleDeleteCollection(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, ok := authorizeCollection(w, r, d)
		if !ok {
			return
		}
		u := auth.UserFromContext(r.Context())
		if err := d.Notes.DeleteCollection(r.Context(), u.ID, c.ID); err != nil {
			writeNotesError(w, r, d, "delete collection", err)
			return
		}
		record(d, r, audit.Entry{
			Category: audit.CatProject, Action: audit.ActionCollectionDelete,
			TargetType: audit.TargetCollection, TargetID: audit.ID(c.ID),
			Meta: map[string]any{"name": c.Name, "project_id": c.ProjectID, "project": projectName(r, d, c.ProjectID)},
		})
		w.WriteHeader(http.StatusNoContent)
	}
}
