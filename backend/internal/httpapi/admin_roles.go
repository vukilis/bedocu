package httpapi

import (
	"net/http"
	"strconv"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/rbac"
)

// BindingResponse is one role-project grant.
// Keep in sync with RoleBinding in frontend/src/lib/api/types.ts.
type BindingResponse struct {
	ProjectID     int64  `json:"project_id"`
	ProjectName   string `json:"project_name"`
	OwnerUsername string `json:"owner_username"`
	CanView       bool   `json:"can_view"` // always true: the binding itself grants view
	CanRead       bool   `json:"can_read"`
	CanWrite      bool   `json:"can_write"`
}

// RoleResponse is one role in the admin panel.
// Keep in sync with Role in frontend/src/lib/api/types.ts.
type RoleResponse struct {
	ID          int64             `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Builtin     bool              `json:"builtin"`
	CreatedAt   int64             `json:"created_at"`
	UserCount   int64             `json:"user_count"`
	Bindings    []BindingResponse `json:"bindings"`
}

// RoleRequest is the body of POST /admin/roles and PATCH /admin/roles/{id}.
type RoleRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// BindingRequest is the body of PUT /admin/roles/{id}/projects/{pid}.
type BindingRequest struct {
	CanView  bool `json:"can_view"`
	CanRead  bool `json:"can_read"`
	CanWrite bool `json:"can_write"`
}

func roleResponse(r rbac.Role) RoleResponse {
	bs := make([]BindingResponse, len(r.Bindings))
	for i, b := range r.Bindings {
		bs[i] = BindingResponse{
			ProjectID: b.ProjectID, ProjectName: b.ProjectName, OwnerUsername: b.OwnerUsername,
			CanView: b.View, CanRead: b.Read, CanWrite: b.Write,
		}
	}
	return RoleResponse{
		ID: r.ID, Name: r.Name, Description: r.Description, Builtin: r.Builtin,
		CreatedAt: r.CreatedAt, UserCount: r.UserCount, Bindings: bs,
	}
}

func writeRole(w http.ResponseWriter, r *http.Request, d Deps, status int, id int64) {
	role, err := d.Roles.GetRole(r.Context(), id)
	if err != nil {
		writeAdminError(w, r, d, "get role", err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, status, roleResponse(role))
}

// GET /api/v1/admin/roles: all roles (built-in first) with bindings.
func handleAdminListRoles(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		list, err := d.Roles.ListRoles(r.Context())
		if err != nil {
			writeAdminError(w, r, d, "list roles", err)
			return
		}
		items := make([]RoleResponse, len(list))
		for i, role := range list {
			items[i] = roleResponse(role)
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, map[string]any{"items": items})
	}
}

// POST /api/v1/admin/roles
func handleAdminCreateRole(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req RoleRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		role, err := d.Roles.CreateRole(r.Context(), req.Name, req.Description)
		if err != nil {
			writeAdminError(w, r, d, "create role", err)
			return
		}
		logAdmin(d, r, "role_create", "role", role.ID, map[string]any{"name": role.Name})
		writeRole(w, r, d, http.StatusCreated, role.ID)
	}
}

// PATCH /api/v1/admin/roles/{id}: rename / describe a custom role.
func handleAdminUpdateRole(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		var req RoleRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		old, err := d.Roles.GetRole(r.Context(), id)
		if err != nil {
			writeAdminError(w, r, d, "update role", err)
			return
		}
		if err := d.Roles.UpdateRole(r.Context(), id, req.Name, req.Description); err != nil {
			writeAdminError(w, r, d, "update role", err)
			return
		}
		logAdmin(d, r, "role_update", "role", id, map[string]any{"old_name": old.Name, "name": req.Name})
		writeRole(w, r, d, http.StatusOK, id)
	}
}

// DELETE /api/v1/admin/roles/{id}
func handleAdminDeleteRole(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		old, err := d.Roles.GetRole(r.Context(), id)
		if err != nil {
			writeAdminError(w, r, d, "delete role", err)
			return
		}
		if err := d.Roles.DeleteRole(r.Context(), id); err != nil {
			writeAdminError(w, r, d, "delete role", err)
			return
		}
		logAdmin(d, r, "role_delete", "role", id, map[string]any{"name": old.Name})
		w.WriteHeader(http.StatusNoContent)
	}
}

// bindingIDs parses {id} (role) and {pid} (project); ok=false means a 404 was written.
func bindingIDs(w http.ResponseWriter, r *http.Request) (roleID, projID int64, ok bool) {
	roleID, ok = pathID(w, r)
	if !ok {
		return 0, 0, false
	}
	projID, err := strconv.ParseInt(r.PathValue("pid"), 10, 64)
	if err != nil || projID <= 0 {
		WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
		return 0, 0, false
	}
	return roleID, projID, true
}

// PUT /api/v1/admin/roles/{id}/projects/{pid} {"can_view":true,"can_read":false,"can_write":false}
// can_write implies can_read, which implies can_view; all false removes the
// binding. can_view alone is view-only: titles, no content.
func handleAdminSetBinding(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		roleID, projID, ok := bindingIDs(w, r)
		if !ok {
			return
		}
		var req BindingRequest
		if !decodeJSON(w, r, 1<<10, &req) {
			return
		}
		g := rbac.Grant{View: req.CanView, Read: req.CanRead, Write: req.CanWrite}
		if err := d.Roles.SetBinding(r.Context(), roleID, projID, g); err != nil {
			writeAdminError(w, r, d, "set binding", err)
			return
		}
		logAdmin(d, r, "binding_set", "role", roleID, map[string]any{
			"project_id": projID, "can_view": g.View || g.Read || g.Write, "can_read": g.Read || g.Write, "can_write": g.Write,
		})
		writeRole(w, r, d, http.StatusOK, roleID)
	}
}

// DELETE /api/v1/admin/roles/{id}/projects/{pid}
func handleAdminDeleteBinding(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		roleID, projID, ok := bindingIDs(w, r)
		if !ok {
			return
		}
		if err := d.Roles.DeleteBinding(r.Context(), roleID, projID); err != nil {
			writeAdminError(w, r, d, "delete binding", err)
			return
		}
		logAdmin(d, r, "binding_delete", "role", roleID, map[string]any{"project_id": projID})
		writeRole(w, r, d, http.StatusOK, roleID)
	}
}

// GET /api/v1/admin/projects: every project with its owner. Uses the
// same readable-set query as the sidebar (an admin's readable set is all
// projects).
func handleAdminListProjects(d Deps) http.HandlerFunc {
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

// PUT /api/v1/admin/projects/{id}/owner {"owner_id": N}: transfer
// ownership. 409 project_name_taken when the new owner already has a
// project with the same name.
func handleAdminTransferProject(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		var req struct {
			OwnerID int64 `json:"owner_id"`
		}
		if !decodeJSON(w, r, 1<<10, &req) {
			return
		}
		c, err := d.Notes.TransferProject(r.Context(), id, req.OwnerID)
		if err != nil {
			writeAdminError(w, r, d, "transfer project", err)
			return
		}
		logAdmin(d, r, "project_transfer", "project", id, map[string]any{"name": c.Name, "new_owner_id": req.OwnerID})
		writeProject(w, r, d, http.StatusOK, id)
	}
}
