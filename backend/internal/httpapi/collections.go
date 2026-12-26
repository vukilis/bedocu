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

// Collections (v2.0.0 hierarchy) inherit the access rules of their project;
// v2.4.0 collection overrides can narrow or widen a role inside one.
// Managing collections (create, rename, appearance, move, delete) needs
// write at the project root; folder renames and moves need write in the
// collections involved.

func registerCollectionRoutes(api *routeTable, d Deps) {
	api.handleFunc("GET /api/v1/projects/{id}/collections", ResCollections, Read, handleListCollections(d),
		doc("List a project's collections", returns(CollectionList{}), detail("Needs view access.")))
	api.handleFunc("POST /api/v1/projects/{id}/collections", ResCollections, Write, handleCreateCollection(d),
		doc("Create a collection", takes(CollectionRequest{}), creates(CollectionResponse{}), fails(CodeCollectionNameTaken),
			detail("Needs write access to the project.")))
	api.handleFunc("PATCH /api/v1/collections/{id}", ResCollections, Write, handleUpdateCollection(d),
		doc("Rename a collection or change its icon and colour", takes(UpdateCollectionRequest{}), returns(CollectionResponse{}),
			fails(CodeCollectionNameTaken, CodeInvalidIcon, CodeInvalidColor),
			detail("Send at least one field; the others stay. Needs write access to the project; for the icon and colour manage access to the collection is enough.")))
	api.handleFunc("POST /api/v1/collections/{id}/move", ResCollections, Write, handleMoveCollection(d),
		doc("Move a collection to another project", takes(MoveCollectionRequest{}), returns(CollectionResponse{}), respectsLock(),
			fails(CodeCollectionNameTaken),
			detail("Its documents go with it, its own permissions don't. Needs write access to both projects.")))
	api.handleFunc("DELETE /api/v1/collections/{id}", ResCollections, Write, handleDeleteCollection(d),
		doc("Delete an empty collection", returnsNothing(), fails(CodeCollectionNotEmpty),
			detail("Needs write access to the project.")))
	api.handleFunc("POST /api/v1/collections/{id}/folders/rename", ResCollections, Write, handleRenameFolder(d),
		doc("Rename a folder", takes(RenameFolderRequest{}), returns(RenameFolderResponse{}), fails(CodeFolderTaken),
			detail("Its documents and the links to them follow. Needs write access to the collection.")))
	api.handleFunc("POST /api/v1/collections/{id}/folders/move", ResCollections, Write, handleMoveFolder(d),
		doc("Move a folder", takes(MoveFolderRequest{}), returns(MoveFolderResponse{}), respectsLock(),
			fails(CodeFolderTaken, CodeInvalidLocation),
			detail("Moves the folder with everything in it to another folder, collection or project. Needs write access on both sides.")))
}

// authorizeCollection loads collection {id} and checks write access at the
// root of its project (managing a collection needs it). A missing
// collection and one in a hidden project are both 404; view or read access
// alone is 403.
func authorizeCollection(w http.ResponseWriter, r *http.Request, d Deps) (gen.Collection, bool) {
	return loadCollection(w, r, d, false)
}

// authorizeInCollection is authorizeCollection with write inside the
// collection (its overrides apply) instead of at the project root: folder
// operations.
func authorizeInCollection(w http.ResponseWriter, r *http.Request, d Deps) (gen.Collection, bool) {
	return loadCollection(w, r, d, true)
}

// authorizeCollectionAppearance loads collection {id} and checks write at
// the root of its project or manage at the collection (icon and colour).
func authorizeCollectionAppearance(w http.ResponseWriter, r *http.Request, d Deps) (gen.Collection, bool) {
	id, ok := pathID(w, r)
	if !ok {
		return gen.Collection{}, false
	}
	c, err := d.Notes.CollectionMeta(r.Context(), id)
	if err != nil {
		writeNotesError(w, r, d, "load collection", err)
		return gen.Collection{}, false
	}
	u := auth.UserFromContext(r.Context())
	root, err := d.RBAC.Access(r.Context(), u, c.ProjectID)
	if err == nil && root.Write {
		return c, true
	}
	if !authorizeAt(w, r, d, rbac.Manage, c.ProjectID, &c.ID) {
		return gen.Collection{}, false
	}
	return c, true
}

func loadCollection(w http.ResponseWriter, r *http.Request, d Deps, inside bool) (gen.Collection, bool) {
	id, ok := pathID(w, r)
	if !ok {
		return gen.Collection{}, false
	}
	c, err := d.Notes.CollectionMeta(r.Context(), id)
	if err != nil {
		writeNotesError(w, r, d, "load collection", err)
		return gen.Collection{}, false
	}
	var at *int64
	if inside {
		at = &c.ID
	}
	if !authorizeAt(w, r, d, rbac.Write, c.ProjectID, at) {
		return gen.Collection{}, false
	}
	return c, true
}

// RenameFolderRequest is the body of POST /collections/{id}/folders/rename.
type RenameFolderRequest struct {
	Folder string `json:"folder" doc:"Path inside the collection, e.g. api/v2" api:"required"`
	Name   string `json:"name" doc:"New name of its last part" api:"required"`
}

// RenameFolderResponse carries the folder's new path.
// Keep in sync with RenameFolderResponse in frontend/src/lib/api/types.ts.
type RenameFolderResponse struct {
	Folder string `json:"folder" doc:"Its new path"`
}

// POST /api/v1/collections/{id}/folders/rename: rename a folder's last
// segment; its documents follow (write access in the collection).
func handleRenameFolder(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req RenameFolderRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		c, ok := authorizeInCollection(w, r, d)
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
	Folder       string `json:"folder" doc:"Path inside the collection, e.g. api/v2" api:"required"`
	CollectionID int64  `json:"collection_id" doc:"Target collection" api:"required"`
	Parent       string `json:"parent" doc:"Folder in the target collection, empty = its root"`
}

// MoveFolderResponse is where the folder is now.
// Keep in sync with MoveFolderResponse in frontend/src/lib/api/types.ts.
type MoveFolderResponse struct {
	Folder       string `json:"folder" doc:"Its new path"`
	CollectionID int64  `json:"collection_id"`
	ProjectID    int64  `json:"project_id"`
	Moved        int64  `json:"moved" doc:"Documents that moved"`
}

// POST /api/v1/collections/{id}/folders/move: move a folder with everything
// below it to parent/<its name> in another (or the same) collection, possibly
// of another project (write access in both collections). A note another
// user is editing refuses the move with 423, like a collection move.
func handleMoveFolder(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req MoveFolderRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		src, ok := authorizeInCollection(w, r, d)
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
			if !authorizeAt(w, r, d, rbac.Write, dst.ProjectID, &dst.ID) {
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

// CollectionRequest is the body of POST /projects/{id}/collections.
type CollectionRequest struct {
	Name string `json:"name" api:"required"`
}

// UpdateCollectionRequest is the body of PATCH /collections/{id} (and
// PATCH /projects/{id}): at least one field; absent fields stay.
type UpdateCollectionRequest struct {
	Name  *string `json:"name"`
	Icon  *string `json:"icon" doc:"Up to 48 characters of a-z, 0-9 and -, empty = the default"`
	Color *string `json:"color" doc:"Empty = the default" enum:"$color"`
}

// CollectionResponse is a collection with the caller's effective access in
// it. Keep in sync with Collection in frontend/src/lib/api/types.ts.
type CollectionResponse struct {
	gen.Collection
	CanRead   bool `json:"can_read" doc:"You can read documents in it"`
	CanWrite  bool `json:"can_write" doc:"You can write documents in it"`
	CanManage bool `json:"can_manage" doc:"You can change its permissions, icon and colour"`
}

// MoveCollectionRequest is the body of POST /collections/{id}/move.
type MoveCollectionRequest struct {
	ProjectID int64 `json:"project_id" doc:"Target project" api:"required"`
}

// CollectionList is the answer of GET /projects/{id}/collections.
type CollectionList struct {
	Items []CollectionResponse `json:"items"`
}

// projectName is the name of project id as the current user sees it, for
// audit Meta ("" if it is not visible).
func projectName(r *http.Request, d Deps, id int64) string {
	p, _, _ := d.RBAC.VisibleOne(r.Context(), auth.UserFromContext(r.Context()), id)
	return p.Name
}

// writeCollection answers with c and the caller's access in it.
func writeCollection(w http.ResponseWriter, r *http.Request, d Deps, status int, c gen.Collection) {
	a, err := d.RBAC.AccessAt(r.Context(), auth.UserFromContext(r.Context()), c.ProjectID, &c.ID)
	if err != nil {
		internalError(w, r, d, "rbac", err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, status, CollectionResponse{Collection: c, CanRead: a.Read, CanWrite: a.Write, CanManage: a.Manage})
}

// GET /api/v1/projects/{id}/collections: view access to the project.
func handleListCollections(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok || !authorize(w, r, d, rbac.View, id) {
			return
		}
		list, err := d.RBAC.Collections(r.Context(), auth.UserFromContext(r.Context()), id)
		if err != nil {
			internalError(w, r, d, "list collections", err)
			return
		}
		items := make([]CollectionResponse, len(list))
		for i, c := range list {
			items[i] = CollectionResponse{Collection: c.Collection, CanRead: c.Read, CanWrite: c.Write, CanManage: c.Manage}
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
		writeCollection(w, r, d, http.StatusCreated, c)
	}
}

// PATCH /api/v1/collections/{id} {name?, icon?, color?}: rename (write
// access at the root of its project) and/or change the appearance (write at
// the root or manage at the collection).
func handleUpdateCollection(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req UpdateCollectionRequest
		if !decodeJSON(w, r, 4<<10, &req) || !validateAppearance(w, req) {
			return
		}
		rename := req.Name != nil
		var before gen.Collection
		var ok bool
		if rename {
			before, ok = authorizeCollection(w, r, d)
		} else {
			before, ok = authorizeCollectionAppearance(w, r, d)
		}
		if !ok {
			return
		}
		u := auth.UserFromContext(r.Context())
		c := before
		if rename {
			var err error
			if c, err = d.Notes.RenameCollection(r.Context(), u.ID, before.ID, *req.Name); err != nil {
				writeNotesError(w, r, d, "rename collection", err)
				return
			}
		}
		if icon, color, changed := appearanceChange(req, before.Icon, before.Color); changed {
			var err error
			if c, err = d.Notes.SetCollectionAppearance(r.Context(), c.ID, icon, color); err != nil {
				writeNotesError(w, r, d, "collection appearance", err)
				return
			}
			record(d, r, audit.Entry{
				Category: audit.CatProject, Action: audit.ActionAppearanceUpdate,
				TargetType: audit.TargetCollection, TargetID: audit.ID(c.ID),
				Meta: map[string]any{
					"name": c.Name, "icon": icon, "old_icon": before.Icon, "color": color, "old_color": before.Color,
					"project_id": c.ProjectID, "project": projectName(r, d, c.ProjectID),
				},
			})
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
		writeCollection(w, r, d, http.StatusOK, c)
	}
}

// POST /api/v1/collections/{id}/move: move the collection with its notes to
// another project (write access at the root of both). A note another user
// is editing refuses the move with 423, like a document move. Its
// permission overrides are dropped (they belong to the old project's
// bindings).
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
		writeCollection(w, r, d, http.StatusOK, c)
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
