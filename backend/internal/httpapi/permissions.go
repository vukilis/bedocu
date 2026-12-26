package httpapi

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/rbac"
)

// Permissions and appearance from the side panel (v2.4.0, v5.1.0). Whoever
// manages a location (admin, project owner or a manage entry) binds existing
// roles to it (view | read | write), adds user and group entries (view |
// read | write | manage) and, in a collection, overrides a subject that has
// a project entry. Creating and deleting roles stays admin-only
// (admin_roles.go).

func registerPermissionRoutes(api *routeTable, d Deps) {
	api.handleFunc("GET /api/v1/projects/{id}/permissions", ResProjects, Read, handleGetProjectPermissions(d),
		doc("List who has access to a project", returns(ProjectPermissionsResponse{}), detail("Needs manage access.")))
	api.handleFunc("PUT /api/v1/projects/{id}/permissions/{role_id}", ResProjects, Write, handleSetProjectPermission(d),
		doc("Give a role access to a project", takes(RoleAccessRequest{}), returns(ProjectPermissionsResponse{}), fails(CodeBuiltinRole),
			detail("Also changes the access it has. The admin role can't be given: admins have access to everything. Needs manage access.")))
	api.handleFunc("DELETE /api/v1/projects/{id}/permissions/{role_id}", ResProjects, Write, handleDeleteProjectPermission(d),
		doc("Remove a role's access to a project", returns(ProjectPermissionsResponse{}),
			detail("Its access to the project's collections goes too. Needs manage access.")))
	api.handleFunc("GET /api/v1/collections/{id}/permissions", ResCollections, Read, handleGetCollectionPermissions(d),
		doc("List who has access to a collection", returns(CollectionPermissionsResponse{}), detail("Needs manage access.")))
	api.handleFunc("PUT /api/v1/collections/{id}/permissions/{role_id}", ResCollections, Write, handleSetCollectionPermission(d),
		doc("Override a role's access in a collection", takes(RoleAccessRequest{}), returns(CollectionPermissionsResponse{}), fails(CodeRoleNotBound, CodeBuiltinRole),
			detail("The role must have access to the project. Needs manage access.")))
	api.handleFunc("DELETE /api/v1/collections/{id}/permissions/{role_id}", ResCollections, Write, handleDeleteCollectionPermission(d),
		doc("Drop a role's override in a collection", returns(CollectionPermissionsResponse{}),
			detail("Its access to the project applies again. Needs manage access.")))
	for _, k := range []rbac.Subject{rbac.SubjectUser, rbac.SubjectGroup} {
		seg := string(k) + "s/{subject_id}"
		api.handleFunc("PUT /api/v1/projects/{id}/permissions/"+seg, ResProjects, Write, handleSetProjectACL(d, k),
			doc("Give a "+string(k)+" access to a project", takes(AccessRequest{}), returns(ProjectPermissionsResponse{}),
				detail("Also changes the access it has. Needs manage access.")))
		api.handleFunc("DELETE /api/v1/projects/{id}/permissions/"+seg, ResProjects, Write, handleDeleteProjectACL(d, k),
			doc("Remove a "+string(k)+"'s access to a project", returns(ProjectPermissionsResponse{}),
				detail("Its access to the project's collections goes too. Needs manage access.")))
		api.handleFunc("PUT /api/v1/collections/{id}/permissions/"+seg, ResCollections, Write, handleSetCollectionACL(d, k),
			doc("Override a "+string(k)+"'s access in a collection", takes(AccessRequest{}), returns(CollectionPermissionsResponse{}), fails(CodeSubjectNotBound),
				detail("The "+string(k)+" must have its own access to the project. Needs manage access.")))
		api.handleFunc("DELETE /api/v1/collections/{id}/permissions/"+seg, ResCollections, Write, handleDeleteCollectionACL(d, k),
			doc("Drop a "+string(k)+"'s override in a collection", returns(CollectionPermissionsResponse{}),
				detail("Its access to the project applies again. Needs manage access.")))
	}
	registerGroupRoutes(api, d)
}

// RoleAccess is one role with its access level ("view" | "read" | "write").
type RoleAccess struct {
	RoleID   int64  `json:"role_id"`
	RoleName string `json:"role_name"`
	Access   string `json:"access" enum:"$role_access"`
}

// RoleOption is a role the panel offers.
type RoleOption struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// UserAccess is a user entry ("view" | "read" | "write" | "manage").
// Keep in sync with frontend/src/lib/api/types.ts.
type UserAccess struct {
	UserID      int64  `json:"user_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Access      string `json:"access" enum:"$access"`
}

// GroupAccess is a group entry ("view" | "read" | "write" | "manage").
// Keep in sync with frontend/src/lib/api/types.ts.
type GroupAccess struct {
	GroupID   int64  `json:"group_id"`
	GroupName string `json:"group_name"`
	Access    string `json:"access" enum:"$access"`
}

// ProjectPermissionsResponse is the answer of the project permission routes.
// Keep in sync with frontend/src/lib/api/types.ts.
type ProjectPermissionsResponse struct {
	Bindings []RoleAccess  `json:"bindings" doc:"Roles with access"`
	Roles    []RoleOption  `json:"roles" doc:"Roles that can get access"`
	Users    []UserAccess  `json:"users" doc:"Users with their own access"`
	Groups   []GroupAccess `json:"groups" doc:"Groups with access"`
}

// CollectionPermissionsResponse is the answer of the collection permission
// routes. Keep in sync with frontend/src/lib/api/types.ts.
type CollectionPermissionsResponse struct {
	Inherited       []RoleAccess  `json:"inherited" doc:"Access of roles to the project"`
	Overrides       []RoleAccess  `json:"overrides" doc:"Roles whose access differs here"`
	Roles           []RoleOption  `json:"roles" doc:"Roles that can be overridden"`
	InheritedUsers  []UserAccess  `json:"inherited_users" doc:"Access of users to the project"`
	InheritedGroups []GroupAccess `json:"inherited_groups" doc:"Access of groups to the project"`
	OverrideUsers   []UserAccess  `json:"override_users" doc:"Users whose access differs here"`
	OverrideGroups  []GroupAccess `json:"override_groups" doc:"Groups whose access differs here"`
}

// RoleAccessRequest is the body of the permission PUT routes of a role.
type RoleAccessRequest struct {
	Access string `json:"access" enum:"$role_access" api:"required"`
}

// AccessRequest is the body of the permission PUT routes of a user or group.
type AccessRequest struct {
	Access string `json:"access" enum:"$access" api:"required"`
}

func roleAccess(in []rbac.RoleLevel) []RoleAccess {
	out := make([]RoleAccess, len(in))
	for i, b := range in {
		out[i] = RoleAccess{RoleID: b.RoleID, RoleName: b.RoleName, Access: string(b.Level)}
	}
	return out
}

func userAccess(in []rbac.UserLevel) []UserAccess {
	out := make([]UserAccess, len(in))
	for i, u := range in {
		out[i] = UserAccess{UserID: u.UserID, Username: u.Username, DisplayName: u.DisplayName, Access: string(u.Level)}
	}
	return out
}

func groupAccess(in []rbac.GroupLevel) []GroupAccess {
	out := make([]GroupAccess, len(in))
	for i, g := range in {
		out[i] = GroupAccess{GroupID: g.GroupID, GroupName: g.GroupName, Access: string(g.Level)}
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

// parseAccess decodes {"access": ...} of a role route (view | read |
// write); ok=false means a 400 was written.
func parseAccess(w http.ResponseWriter, r *http.Request) (rbac.Level, bool) {
	var req RoleAccessRequest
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

// parseACLAccess is parseAccess for user and group entries, which also
// take manage.
func parseACLAccess(w http.ResponseWriter, r *http.Request) (rbac.Level, bool) {
	var req AccessRequest
	if !decodeJSON(w, r, 1<<10, &req) {
		return "", false
	}
	l, ok := rbac.ParseACLLevel(req.Access)
	if !ok {
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "access must be view, read, write or manage")
		return "", false
	}
	return l, true
}

// subjectIDParam parses {subject_id}; ok=false means a 404 was written.
func subjectIDParam(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("subject_id"), 10, 64)
	if err != nil || id <= 0 {
		WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
		return 0, false
	}
	return id, true
}

// writePermissionError maps rbac errors of the permission routes.
func writePermissionError(w http.ResponseWriter, r *http.Request, d Deps, what string, err error) {
	switch {
	case errors.Is(err, rbac.ErrRoleNotBound):
		WriteError(w, http.StatusBadRequest, CodeRoleNotBound, "the role has no access to the project; give it access to the project first")
	case errors.Is(err, rbac.ErrSubjectNotBound):
		WriteError(w, http.StatusBadRequest, CodeSubjectNotBound, "this user or group has no access to the project; give it access to the project first")
	case errors.Is(err, rbac.ErrCollectionNotFound), errors.Is(err, rbac.ErrUserNotFound), errors.Is(err, rbac.ErrGroupNotFound):
		WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
	default:
		writeAdminError(w, r, d, what, err)
	}
}

// ---------------------------------------------------------------- project

// managedProject parses {id} and checks that the caller manages the project
// root (admin, owner or a manage entry): hidden 404, visible 403.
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
	WriteJSON(w, http.StatusOK, ProjectPermissionsResponse{
		Bindings: roleAccess(p.Bindings), Roles: roleOptions(p.Roles), Users: userAccess(p.Users), Groups: groupAccess(p.Groups),
	})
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
			emitAccess(d, r, id, 0, "role", roleID, level)
			record(d, r, audit.Entry{
				Category: audit.CatProject, Action: audit.ActionPermissionSet,
				TargetType: audit.TargetProject, TargetID: audit.ID(id),
				Meta: map[string]any{
					"subject": "role", "role": roleName(r, d, roleID), "role_id": roleID, "access": string(level), "old_access": string(old),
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
			emitAccess(d, r, id, 0, "role", roleID, "")
			record(d, r, audit.Entry{
				Category: audit.CatProject, Action: audit.ActionPermissionDelete,
				TargetType: audit.TargetProject, TargetID: audit.ID(id),
				Meta: map[string]any{
					"subject": "role", "role": roleName(r, d, roleID), "role_id": roleID, "old_access": string(old),
					"project": projectName(r, d, id), "project_id": id,
				},
			})
		}
		writeProjectPermissions(w, r, d, id)
	}
}

// ---------------------------------------------------------------- collection

// managedCollection loads collection {id} and checks that the caller
// manages the collection (admin, project owner or manage there): missing or
// hidden 404, visible 403.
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
	if !authorizeAt(w, r, d, rbac.Manage, c.ProjectID, &c.ID) {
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
		InheritedUsers: userAccess(p.InheritedUsers), InheritedGroups: groupAccess(p.InheritedGroups),
		OverrideUsers: userAccess(p.OverrideUsers), OverrideGroups: groupAccess(p.OverrideGroups),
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
			emitAccess(d, r, c.ProjectID, c.ID, "role", roleID, level)
			record(d, r, audit.Entry{
				Category: audit.CatProject, Action: audit.ActionPermissionSet,
				TargetType: audit.TargetCollection, TargetID: audit.ID(c.ID),
				Meta: map[string]any{
					"subject": "role", "role": roleName(r, d, roleID), "role_id": roleID, "access": string(level), "old_access": string(old),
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
			emitAccess(d, r, c.ProjectID, c.ID, "role", roleID, "")
			record(d, r, audit.Entry{
				Category: audit.CatProject, Action: audit.ActionPermissionDelete,
				TargetType: audit.TargetCollection, TargetID: audit.ID(c.ID),
				Meta: map[string]any{
					"subject": "role", "role": roleName(r, d, roleID), "role_id": roleID, "old_access": string(old),
					"project": projectName(r, d, c.ProjectID), "project_id": c.ProjectID, "collection": c.Name,
				},
			})
		}
		writeCollectionPermissions(w, r, d, c.ID)
	}
}

// ---------------------------------------------------------------- user and group entries

// subjectMeta is the audit meta naming a user or group subject.
func subjectMeta(r *http.Request, d Deps, kind rbac.Subject, id int64) map[string]any {
	name, _ := d.Roles.SubjectName(r.Context(), kind, id)
	return map[string]any{"subject": string(kind), string(kind): name, string(kind) + "_id": id}
}

// PUT /api/v1/projects/{id}/permissions/{users|groups}/{subject_id}
// {"access": "manage"}: add or change a user or group entry (manage at the
// project root).
func handleSetProjectACL(d Deps, kind rbac.Subject) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := managedProject(w, r, d)
		if !ok {
			return
		}
		sid, ok := subjectIDParam(w, r)
		if !ok {
			return
		}
		level, ok := parseACLAccess(w, r)
		if !ok {
			return
		}
		old, err := d.Roles.ProjectACLLevel(r.Context(), kind, sid, id)
		if err != nil {
			internalError(w, r, d, "project entry", err)
			return
		}
		if err := d.Roles.SetProjectACL(r.Context(), kind, sid, id, level); err != nil {
			writePermissionError(w, r, d, "set project entry", err)
			return
		}
		if old != level {
			emitAccess(d, r, id, 0, string(kind), sid, level)
			meta := subjectMeta(r, d, kind, sid)
			meta["access"], meta["old_access"] = string(level), string(old)
			meta["project"], meta["project_id"] = projectName(r, d, id), id
			record(d, r, audit.Entry{
				Category: audit.CatProject, Action: audit.ActionPermissionSet,
				TargetType: audit.TargetProject, TargetID: audit.ID(id), Meta: meta,
			})
		}
		writeProjectPermissions(w, r, d, id)
	}
}

// DELETE /api/v1/projects/{id}/permissions/{users|groups}/{subject_id}:
// remove an entry; the subject's entries on the project's collections go
// with it.
func handleDeleteProjectACL(d Deps, kind rbac.Subject) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := managedProject(w, r, d)
		if !ok {
			return
		}
		sid, ok := subjectIDParam(w, r)
		if !ok {
			return
		}
		old, err := d.Roles.ProjectACLLevel(r.Context(), kind, sid, id)
		if err != nil {
			internalError(w, r, d, "project entry", err)
			return
		}
		if err := d.Roles.DeleteProjectACL(r.Context(), kind, sid, id); err != nil {
			writePermissionError(w, r, d, "delete project entry", err)
			return
		}
		if old != "" {
			emitAccess(d, r, id, 0, string(kind), sid, "")
			meta := subjectMeta(r, d, kind, sid)
			meta["old_access"] = string(old)
			meta["project"], meta["project_id"] = projectName(r, d, id), id
			record(d, r, audit.Entry{
				Category: audit.CatProject, Action: audit.ActionPermissionDelete,
				TargetType: audit.TargetProject, TargetID: audit.ID(id), Meta: meta,
			})
		}
		writeProjectPermissions(w, r, d, id)
	}
}

// PUT /api/v1/collections/{id}/permissions/{users|groups}/{subject_id}
// {"access": "read"}: override a subject's project entry inside the
// collection (400 subject_not_bound without a project entry).
func handleSetCollectionACL(d Deps, kind rbac.Subject) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, ok := managedCollection(w, r, d)
		if !ok {
			return
		}
		sid, ok := subjectIDParam(w, r)
		if !ok {
			return
		}
		level, ok := parseACLAccess(w, r)
		if !ok {
			return
		}
		old, err := d.Roles.CollectionACLLevel(r.Context(), kind, sid, c.ID)
		if err != nil {
			internalError(w, r, d, "collection entry", err)
			return
		}
		if err := d.Roles.SetCollectionACL(r.Context(), kind, sid, c.ID, level); err != nil {
			writePermissionError(w, r, d, "set collection entry", err)
			return
		}
		if old != level {
			emitAccess(d, r, c.ProjectID, c.ID, string(kind), sid, level)
			meta := subjectMeta(r, d, kind, sid)
			meta["access"], meta["old_access"] = string(level), string(old)
			meta["project"], meta["project_id"], meta["collection"] = projectName(r, d, c.ProjectID), c.ProjectID, c.Name
			record(d, r, audit.Entry{
				Category: audit.CatProject, Action: audit.ActionPermissionSet,
				TargetType: audit.TargetCollection, TargetID: audit.ID(c.ID), Meta: meta,
			})
		}
		writeCollectionPermissions(w, r, d, c.ID)
	}
}

// DELETE /api/v1/collections/{id}/permissions/{users|groups}/{subject_id}:
// drop an override; the subject's project level applies again.
func handleDeleteCollectionACL(d Deps, kind rbac.Subject) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, ok := managedCollection(w, r, d)
		if !ok {
			return
		}
		sid, ok := subjectIDParam(w, r)
		if !ok {
			return
		}
		old, err := d.Roles.CollectionACLLevel(r.Context(), kind, sid, c.ID)
		if err != nil {
			internalError(w, r, d, "collection entry", err)
			return
		}
		if err := d.Roles.DeleteCollectionACL(r.Context(), kind, sid, c.ID); err != nil {
			writePermissionError(w, r, d, "delete collection entry", err)
			return
		}
		if old != "" {
			emitAccess(d, r, c.ProjectID, c.ID, string(kind), sid, "")
			meta := subjectMeta(r, d, kind, sid)
			meta["old_access"] = string(old)
			meta["project"], meta["project_id"], meta["collection"] = projectName(r, d, c.ProjectID), c.ProjectID, c.Name
			record(d, r, audit.Entry{
				Category: audit.CatProject, Action: audit.ActionPermissionDelete,
				TargetType: audit.TargetCollection, TargetID: audit.ID(c.ID), Meta: meta,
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

// emitAccess publishes access.changed for a binding or entry of subject
// (role, user, group) at a project or collection; access "" = removed.
func emitAccess(d Deps, r *http.Request, projectID, collectionID int64, subject string, subjectID int64, access rbac.Level) {
	emit(d, r, events.Event{
		Type: events.AccessChanged, ProjectID: projectID, CollectionID: collectionID,
		Meta: map[string]any{"subject": subject, "subject_id": subjectID, "access": string(access)},
	})
}

// emitMembership publishes a global access.changed for a user added to
// (member) or removed from a group.
func emitMembership(d Deps, r *http.Request, groupID, userID int64, member bool) {
	emit(d, r, events.Event{
		Type: events.AccessChanged, UserIDs: []int64{userID},
		Meta: map[string]any{"subject": "group", "subject_id": groupID, "user_id": userID, "member": member},
	})
}

// emitUserAccess publishes a global access.changed for a change to one
// user's roles or account (disable, delete); reason names it.
func emitUserAccess(d Deps, r *http.Request, userID int64, reason string) {
	emit(d, r, events.Event{
		Type: events.AccessChanged, UserIDs: []int64{userID},
		Meta: map[string]any{"subject": "user", "subject_id": userID, "reason": reason},
	})
}

// grantLevel is the level of a role binding grant ("" = no binding).
func grantLevel(g rbac.Grant) rbac.Level {
	switch {
	case g.Write:
		return rbac.LevelWrite
	case g.Read:
		return rbac.LevelRead
	case g.View:
		return rbac.LevelView
	}
	return ""
}
