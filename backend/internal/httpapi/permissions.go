package httpapi

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/rbac"
)

// Permissions and appearance from the side panel (v2.4.0). The project
// owner and admins bind existing roles to a project (view | read | write)
// and override a bound role's level inside a collection. Creating and
// deleting roles stays admin-only (admin_roles.go).

func registerPermissionRoutes(api *http.ServeMux, d Deps) {
	api.HandleFunc("GET /api/v1/projects/{id}/permissions", handleGetProjectPermissions(d))
	api.HandleFunc("PUT /api/v1/projects/{id}/permissions/{role_id}", handleSetProjectPermission(d))
	api.HandleFunc("DELETE /api/v1/projects/{id}/permissions/{role_id}", handleDeleteProjectPermission(d))
	api.HandleFunc("GET /api/v1/collections/{id}/permissions", handleGetCollectionPermissions(d))
	api.HandleFunc("PUT /api/v1/collections/{id}/permissions/{role_id}", handleSetCollectionPermission(d))
	api.HandleFunc("DELETE /api/v1/collections/{id}/permissions/{role_id}", handleDeleteCollectionPermission(d))
}

// RoleAccess is one role with its access level ("view" | "read" | "write").
type RoleAccess struct {
	RoleID   int64  `json:"role_id"`
	RoleName string `json:"role_name"`
	Access   string `json:"access"`
}

// RoleOption is a role the panel offers.
type RoleOption struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// ProjectPermissionsResponse is the answer of the project permission routes.
// Keep in sync with frontend/src/lib/api/types.ts.
type ProjectPermissionsResponse struct {
	Bindings []RoleAccess `json:"bindings"` // by role name
	Roles    []RoleOption `json:"roles"`    // roles that may be bound, by name
}

// CollectionPermissionsResponse is the answer of the collection permission
// routes. Keep in sync with frontend/src/lib/api/types.ts.
type CollectionPermissionsResponse struct {
	Inherited []RoleAccess `json:"inherited"` // the project's bindings
	Overrides []RoleAccess `json:"overrides"`
	Roles     []RoleOption `json:"roles"` // roles bound to the project
}

// AccessRequest is the body of the permission PUT routes.
type AccessRequest struct {
	Access string `json:"access"`
}

func roleAccess(in []rbac.RoleLevel) []RoleAccess {
	out := make([]RoleAccess, len(in))
	for i, b := range in {
		out[i] = RoleAccess{RoleID: b.RoleID, RoleName: b.RoleName, Access: string(b.Level)}
	}
	return out
}

func roleOptions(in []rbac.RoleRef) []RoleOption {
	out := make([]RoleOption, len(in))
	for i, r := range in {
		out[i] = RoleOption{ID: r.ID, Name: r.Name}
	}
	return out
}

// roleIDParam parses {role_id}; ok=false means a 404 was written.
func roleIDParam(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("role_id"), 10, 64)
	if err != nil || id <= 0 {
		WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
		return 0, false
	}
	return id, true
}

// parseAccess decodes {"access": ...}; ok=false means a 400 was written.
func parseAccess(w http.ResponseWriter, r *http.Request) (rbac.Level, bool) {
	var req AccessRequest
	if !decodeJSON(w, r, 1<<10, &req) {
		return "", false
	}
	l, ok := rbac.ParseLevel(req.Access)
	if !ok {
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "access must be view, read or write")
		return "", false
	}
	return l, true
}

// writePermissionError maps rbac errors of the permission routes.
func writePermissionError(w http.ResponseWriter, r *http.Request, d Deps, what string, err error) {
	switch {
	case errors.Is(err, rbac.ErrRoleNotBound):
		WriteError(w, http.StatusBadRequest, CodeRoleNotBound, "the role has no access to the project; give it access to the project first")
	case errors.Is(err, rbac.ErrCollectionNotFound):
		WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
	default:
		writeAdminError(w, r, d, what, err)
	}
}

// ---------------------------------------------------------------- project

// managedProject parses {id} and checks that the caller manages the project
// (admin or owner): hidden 404, visible 403.
func managedProject(w http.ResponseWriter, r *http.Request, d Deps) (int64, bool) {
	id, ok := pathID(w, r)
	if !ok || !authorize(w, r, d, rbac.Manage, id) {
		return 0, false
	}
	return id, true
}

func writeProjectPermissions(w http.ResponseWriter, r *http.Request, d Deps, projectID int64) {
	p, err := d.Roles.ProjectPermissions(r.Context(), projectID)
	if err != nil {
		internalError(w, r, d, "project permissions", err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusOK, ProjectPermissionsResponse{Bindings: roleAccess(p.Bindings), Roles: roleOptions(p.Roles)})
}

// GET /api/v1/projects/{id}/permissions (admin or owner).
func handleGetProjectPermissions(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if id, ok := managedProject(w, r, d); ok {
			writeProjectPermissions(w, r, d, id)
		}
	}
}

// PUT /api/v1/projects/{id}/permissions/{role_id} {"access": "read"}: bind
// a role to the project or change its level (admin or owner).
func handleSetProjectPermission(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := managedProject(w, r, d)
		if !ok {
			return
		}
		roleID, ok := roleIDParam(w, r)
		if !ok {
			return
		}
		level, ok := parseAccess(w, r)
		if !ok {
			return
		}
		old, err := d.Roles.ProjectLevel(r.Context(), roleID, id)
		if err != nil {
			internalError(w, r, d, "project permission", err)
			return
		}
		if err := d.Roles.SetBinding(r.Context(), roleID, id, level.Grant()); err != nil {
			writePermissionError(w, r, d, "set project permission", err)
			return
		}
		if old != level {
			record(d, r, audit.Entry{
				Category: audit.CatProject, Action: audit.ActionPermissionSet,
				TargetType: audit.TargetProject, TargetID: audit.ID(id),
				Meta: map[string]any{
					"role": roleName(r, d, roleID), "role_id": roleID, "access": string(level), "old_access": string(old),
					"project": projectName(r, d, id), "project_id": id,
				},
			})
		}
		writeProjectPermissions(w, r, d, id)
	}
}

// DELETE /api/v1/projects/{id}/permissions/{role_id}: unbind a role; its
// overrides on the project's collections go with it (admin or owner).
func handleDeleteProjectPermission(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := managedProject(w, r, d)
		if !ok {
			return
		}
		roleID, ok := roleIDParam(w, r)
		if !ok {
			return
		}
		old, err := d.Roles.ProjectLevel(r.Context(), roleID, id)
		if err != nil {
			internalError(w, r, d, "project permission", err)
			return
		}
		if err := d.Roles.DeleteBinding(r.Context(), roleID, id); err != nil {
			writePermissionError(w, r, d, "delete project permission", err)
			return
		}
		if old != "" {
			record(d, r, audit.Entry{
				Category: audit.CatProject, Action: audit.ActionPermissionDelete,
				TargetType: audit.TargetProject, TargetID: audit.ID(id),
				Meta: map[string]any{
					"role": roleName(r, d, roleID), "role_id": roleID, "old_access": string(old),
					"project": projectName(r, d, id), "project_id": id,
				},
			})
		}
		writeProjectPermissions(w, r, d, id)
	}
}

// ---------------------------------------------------------------- collection

// managedCollection loads collection {id} and checks that the caller
// manages its project (admin or owner): missing or hidden 404, visible 403.
func managedCollection(w http.ResponseWriter, r *http.Request, d Deps) (gen.Collection, bool) {
	id, ok := pathID(w, r)
	if !ok {
		return gen.Collection{}, false
	}
	c, err := d.Notes.CollectionMeta(r.Context(), id)
	if err != nil {
		writeNotesError(w, r, d, "load collection", err)
		return gen.Collection{}, false
	}
	if !authorize(w, r, d, rbac.Manage, c.ProjectID) {
		return gen.Collection{}, false
	}
	return c, true
}

func writeCollectionPermissions(w http.ResponseWriter, r *http.Request, d Deps, collectionID int64) {
	p, err := d.Roles.CollectionPermissions(r.Context(), collectionID)
	if err != nil {
		writePermissionError(w, r, d, "collection permissions", err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusOK, CollectionPermissionsResponse{
		Inherited: roleAccess(p.Inherited), Overrides: roleAccess(p.Overrides), Roles: roleOptions(p.Roles),
	})
}

// GET /api/v1/collections/{id}/permissions (admin or project owner).
func handleGetCollectionPermissions(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if c, ok := managedCollection(w, r, d); ok {
			writeCollectionPermissions(w, r, d, c.ID)
		}
	}
}

// PUT /api/v1/collections/{id}/permissions/{role_id} {"access": "view"}:
// override a bound role's level inside the collection (400 role_not_bound
// when the role has no binding on the project).
func handleSetCollectionPermission(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, ok := managedCollection(w, r, d)
		if !ok {
			return
		}
		roleID, ok := roleIDParam(w, r)
		if !ok {
			return
		}
		level, ok := parseAccess(w, r)
		if !ok {
			return
		}
		old, err := d.Roles.CollectionLevel(r.Context(), roleID, c.ID)
		if err != nil {
			internalError(w, r, d, "collection permission", err)
			return
		}
		if err := d.Roles.SetCollectionOverride(r.Context(), roleID, c.ID, level); err != nil {
			writePermissionError(w, r, d, "set collection permission", err)
			return
		}
		if old != level {
			record(d, r, audit.Entry{
				Category: audit.CatProject, Action: audit.ActionPermissionSet,
				TargetType: audit.TargetCollection, TargetID: audit.ID(c.ID),
				Meta: map[string]any{
					"role": roleName(r, d, roleID), "role_id": roleID, "access": string(level), "old_access": string(old),
					"project": projectName(r, d, c.ProjectID), "project_id": c.ProjectID, "collection": c.Name,
				},
			})
		}
		writeCollectionPermissions(w, r, d, c.ID)
	}
}

// DELETE /api/v1/collections/{id}/permissions/{role_id}: drop an override;
// the role's project level applies again.
func handleDeleteCollectionPermission(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, ok := managedCollection(w, r, d)
		if !ok {
			return
		}
		roleID, ok := roleIDParam(w, r)
		if !ok {
			return
		}
		old, err := d.Roles.CollectionLevel(r.Context(), roleID, c.ID)
		if err != nil {
			internalError(w, r, d, "collection permission", err)
			return
		}
		if err := d.Roles.DeleteCollectionOverride(r.Context(), roleID, c.ID); err != nil {
			writePermissionError(w, r, d, "delete collection permission", err)
			return
		}
		if old != "" {
			record(d, r, audit.Entry{
				Category: audit.CatProject, Action: audit.ActionPermissionDelete,
				TargetType: audit.TargetCollection, TargetID: audit.ID(c.ID),
				Meta: map[string]any{
					"role": roleName(r, d, roleID), "role_id": roleID, "old_access": string(old),
					"project": projectName(r, d, c.ProjectID), "project_id": c.ProjectID, "collection": c.Name,
				},
			})
		}
		writeCollectionPermissions(w, r, d, c.ID)
	}
}

// roleName is role id's name for audit Meta ("" if it is gone).
func roleName(r *http.Request, d Deps, id int64) string {
	name, _ := d.Roles.RoleName(r.Context(), id)
	return name
}

// ---------------------------------------------------------------- appearance

var iconRe = regexp.MustCompile(`^[a-z0-9-]{0,48}$`)

// validColors is the palette of project and collection colors ("" = default).
var validColors = map[string]bool{
	"": true, "gray": true, "red": true, "orange": true, "amber": true, "green": true,
	"teal": true, "blue": true, "indigo": true, "violet": true, "pink": true,
}

// validateAppearance checks a PATCH body of a project or collection: at
// least one field, a valid icon and color. ok=false means a 400 was written.
func validateAppearance(w http.ResponseWriter, req UpdateCollectionRequest) bool {
	switch {
	case req.Name == nil && req.Icon == nil && req.Color == nil:
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "name, icon or color is required")
	case req.Icon != nil && !iconRe.MatchString(*req.Icon):
		WriteError(w, http.StatusBadRequest, CodeInvalidIcon, "icon must be up to 48 characters of a-z, 0-9 and -")
	case req.Color != nil && !validColors[*req.Color]:
		WriteError(w, http.StatusBadRequest, CodeInvalidColor, "color must be empty or one of gray, red, orange, amber, green, teal, blue, indigo, violet, pink")
	default:
		return true
	}
	return false
}

// appearanceChange is the icon and color after req, and whether they differ
// from the current ones.
func appearanceChange(req UpdateCollectionRequest, icon, color string) (string, string, bool) {
	newIcon, newColor := icon, color
	if req.Icon != nil {
		newIcon = *req.Icon
	}
	if req.Color != nil {
		newColor = *req.Color
	}
	return newIcon, newColor, newIcon != icon || newColor != color
}
