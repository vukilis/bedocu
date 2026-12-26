package httpapi

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/rbac"
)

// Groups (v5.1.0): Admin → Groups manages them (admin only); the directory
// lists users and groups for the permission pickers (any signed-in user).

func registerGroupRoutes(api *routeTable, d Deps) {
	api.handle("GET /api/v1/admin/groups", ResAdmin, Admin, handleAdminListGroups(d))
	api.handle("POST /api/v1/admin/groups", ResAdmin, Admin, handleAdminCreateGroup(d))
	api.handle("PATCH /api/v1/admin/groups/{id}", ResAdmin, Admin, handleAdminRenameGroup(d))
	api.handle("DELETE /api/v1/admin/groups/{id}", ResAdmin, Admin, handleAdminDeleteGroup(d))
	api.handle("GET /api/v1/admin/groups/{id}/members", ResAdmin, Admin, handleAdminListGroupMembers(d))
	api.handle("PUT /api/v1/admin/groups/{id}/members/{user_id}", ResAdmin, Admin, handleAdminAddGroupMember(d))
	api.handle("DELETE /api/v1/admin/groups/{id}/members/{user_id}", ResAdmin, Admin, handleAdminRemoveGroupMember(d))
	api.handleFunc("GET /api/v1/directory", ResMeta, Read, handleDirectory(d),
		doc("Find users and groups", returns(DirectoryResponse{}), query("q", "string", "Part of the name"),
			limited(rbac.MaxDirectoryLimit, rbac.MaxDirectoryLimit), detail("To pick who gets access to something. At most `limit` of each.")))
}

// GroupResponse is one group. Keep in sync with frontend/src/lib/api/types.ts.
type GroupResponse struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	MemberCount int64  `json:"member_count"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
	// Projects are the group's entries on project roots (v6.0.0).
	Projects []GroupProjectRef `json:"projects"`
}

// GroupProjectRef is one project a group has an entry on.
type GroupProjectRef struct {
	ProjectID   int64  `json:"project_id"`
	ProjectName string `json:"project_name"`
	Access      string `json:"access"` // view | read | write | manage
}

// GroupList is the answer of GET /admin/groups.
type GroupList struct {
	Items []GroupResponse `json:"items"`
}

// GroupRequest is the body of POST /admin/groups and PATCH /admin/groups/{id}.
type GroupRequest struct {
	Name string `json:"name"`
}

// GroupMemberResponse is one member of a group. Keep in sync with
// frontend/src/lib/api/types.ts.
type GroupMemberResponse struct {
	UserID      int64  `json:"user_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Source      string `json:"source"` // "" = added by an admin, "sso:<id>" = SSO group sync
	// SourceName is the SSO provider's name for an "sso:<id>" source ("" when
	// added by an admin or the provider is gone).
	SourceName string `json:"source_name"`
	CreatedAt  int64  `json:"created_at"`
}

// GroupMemberList is the answer of GET /admin/groups/{id}/members.
type GroupMemberList struct {
	Items []GroupMemberResponse `json:"items"`
}

// DirectoryUser and DirectoryGroup are the entries of GET /directory.
// Keep in sync with frontend/src/lib/api/types.ts.
type DirectoryUser struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
}

// DirectoryGroup is a group of GET /directory.
type DirectoryGroup struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// DirectoryResponse is the answer of GET /directory.
type DirectoryResponse struct {
	Users  []DirectoryUser  `json:"users"`
	Groups []DirectoryGroup `json:"groups"`
}

func groupResponse(g rbac.Group, projects []GroupProjectRef) GroupResponse {
	if projects == nil {
		projects = []GroupProjectRef{}
	}
	return GroupResponse{ID: g.ID, Name: g.Name, MemberCount: g.MemberCount, CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt, Projects: projects}
}

// groupProjects maps group id → the projects it has a root entry on, by
// project name.
func groupProjects(ctx context.Context, d Deps) (map[int64][]GroupProjectRef, error) {
	rows, err := d.DB.Read.AdminListProjectGroupACL(ctx)
	if err != nil {
		return nil, err
	}
	out := map[int64][]GroupProjectRef{}
	for _, a := range rows {
		out[a.GroupID] = append(out[a.GroupID], GroupProjectRef{
			ProjectID: a.ProjectID, ProjectName: a.ProjectName, Access: aclAccess(a.CanRead, a.CanWrite, a.CanManage),
		})
	}
	for _, list := range out {
		slices.SortFunc(list, func(a, b GroupProjectRef) int {
			if c := strings.Compare(strings.ToLower(a.ProjectName), strings.ToLower(b.ProjectName)); c != 0 {
				return c
			}
			return cmp.Compare(a.ProjectID, b.ProjectID)
		})
	}
	return out, nil
}

// providerNames maps "sso:<id>" → the provider's name.
func providerNames(ctx context.Context, d Deps) (map[string]string, error) {
	rows, err := d.DB.Read.ListAuthProviders(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, p := range rows {
		out["sso:"+strconv.FormatInt(p.ID, 10)] = p.Name
	}
	return out, nil
}

// writeGroupError maps the errors of the group routes.
func writeGroupError(w http.ResponseWriter, r *http.Request, d Deps, what string, err error) {
	var inv *rbac.InvalidError
	switch {
	case errors.Is(err, rbac.ErrGroupNotFound), errors.Is(err, rbac.ErrUserNotFound):
		WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
	case errors.Is(err, rbac.ErrGroupNameTaken):
		WriteError(w, http.StatusConflict, CodeGroupNameTaken, "a group with this name already exists")
	case errors.As(err, &inv):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, inv.Msg)
	default:
		internalError(w, r, d, what, err)
	}
}

// GET /api/v1/admin/groups
func handleAdminListGroups(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		list, err := d.Roles.ListGroups(r.Context())
		if err != nil {
			internalError(w, r, d, "list groups", err)
			return
		}
		projects, err := groupProjects(r.Context(), d)
		if err != nil {
			internalError(w, r, d, "list group projects", err)
			return
		}
		items := make([]GroupResponse, len(list))
		for i, g := range list {
			items[i] = groupResponse(g, projects[g.ID])
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, GroupList{Items: items})
	}
}

// POST /api/v1/admin/groups {name} → 201 group.
func handleAdminCreateGroup(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req GroupRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		g, err := d.Roles.CreateGroup(r.Context(), req.Name)
		if err != nil {
			writeGroupError(w, r, d, "create group", err)
			return
		}
		logAdmin(d, r, audit.ActionGroupCreate, audit.TargetGroup, g.ID, map[string]any{"name": g.Name})
		emitAccess(d, r, 0, 0, "group", g.ID, "")
		WriteJSON(w, http.StatusCreated, groupResponse(g, nil))
	}
}

// PATCH /api/v1/admin/groups/{id} {name} → group.
func handleAdminRenameGroup(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		var req GroupRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		old, err := d.Roles.RenameGroup(r.Context(), id, req.Name)
		if err != nil {
			writeGroupError(w, r, d, "rename group", err)
			return
		}
		g, err := d.Roles.GetGroup(r.Context(), id)
		if err != nil {
			writeGroupError(w, r, d, "get group", err)
			return
		}
		if old != g.Name {
			logAdmin(d, r, audit.ActionGroupRename, audit.TargetGroup, id, map[string]any{"old_name": old, "name": g.Name})
			emitAccess(d, r, 0, 0, "group", id, "")
		}
		projects, err := groupProjects(r.Context(), d)
		if err != nil {
			internalError(w, r, d, "group projects", err)
			return
		}
		WriteJSON(w, http.StatusOK, groupResponse(g, projects[id]))
	}
}

// DELETE /api/v1/admin/groups/{id} → 204; memberships and entries go with it.
func handleAdminDeleteGroup(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		name, err := d.Roles.DeleteGroup(r.Context(), id)
		if err != nil {
			writeGroupError(w, r, d, "delete group", err)
			return
		}
		logAdmin(d, r, audit.ActionGroupDelete, audit.TargetGroup, id, map[string]any{"name": name})
		emitAccess(d, r, 0, 0, "group", id, "")
		w.WriteHeader(http.StatusNoContent)
	}
}

// GET /api/v1/admin/groups/{id}/members
func handleAdminListGroupMembers(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		list, err := d.Roles.ListGroupMembers(r.Context(), id)
		if err != nil {
			writeGroupError(w, r, d, "list group members", err)
			return
		}
		var names map[string]string
		for _, m := range list {
			if strings.HasPrefix(m.Source, "sso:") {
				if names, err = providerNames(r.Context(), d); err != nil {
					internalError(w, r, d, "group member sources", err)
					return
				}
				break
			}
		}
		items := make([]GroupMemberResponse, len(list))
		for i, m := range list {
			items[i] = GroupMemberResponse{
				UserID: m.UserID, Username: m.Username, DisplayName: m.DisplayName,
				Source: m.Source, SourceName: names[m.Source], CreatedAt: m.CreatedAt,
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, GroupMemberList{Items: items})
	}
}

// groupMemberParams parses {id} and {user_id}; ok=false means a 404 was written.
func groupMemberParams(w http.ResponseWriter, r *http.Request) (int64, int64, bool) {
	id, ok := pathID(w, r)
	if !ok {
		return 0, 0, false
	}
	uid, err := strconv.ParseInt(r.PathValue("user_id"), 10, 64)
	if err != nil || uid <= 0 {
		WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
		return 0, 0, false
	}
	return id, uid, true
}

// PUT /api/v1/admin/groups/{id}/members/{user_id} → 204 (idempotent; an
// SSO-synced membership becomes manual).
func handleAdminAddGroupMember(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, uid, ok := groupMemberParams(w, r)
		if !ok {
			return
		}
		group, username, added, err := d.Roles.AddGroupMember(r.Context(), id, uid)
		if err != nil {
			writeGroupError(w, r, d, "add group member", err)
			return
		}
		if added {
			logAdmin(d, r, audit.ActionGroupMemberAdd, audit.TargetGroup, id, map[string]any{"name": group, "username": username, "user_id": uid})
			emitMembership(d, r, id, uid, true)
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// DELETE /api/v1/admin/groups/{id}/members/{user_id} → 204 (idempotent).
func handleAdminRemoveGroupMember(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, uid, ok := groupMemberParams(w, r)
		if !ok {
			return
		}
		group, username, removed, err := d.Roles.RemoveGroupMember(r.Context(), id, uid)
		if err != nil {
			writeGroupError(w, r, d, "remove group member", err)
			return
		}
		if removed {
			logAdmin(d, r, audit.ActionGroupMemberRemove, audit.TargetGroup, id, map[string]any{"name": group, "username": username, "user_id": uid})
			emitMembership(d, r, id, uid, false)
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// GET /api/v1/directory?q=&limit= (any signed-in user): active users and
// groups whose name contains q, at most limit (default and max 20) each.
func handleDirectory(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		limit := rbac.MaxDirectoryLimit
		if s := r.URL.Query().Get("limit"); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil || n < 1 {
				WriteError(w, http.StatusBadRequest, CodeBadRequest, "limit must be a positive integer")
				return
			}
			limit = min(n, rbac.MaxDirectoryLimit)
		}
		us, gs, err := d.Roles.Directory(r.Context(), r.URL.Query().Get("q"), limit)
		if err != nil {
			internalError(w, r, d, "directory", err)
			return
		}
		out := DirectoryResponse{Users: make([]DirectoryUser, len(us)), Groups: make([]DirectoryGroup, len(gs))}
		for i, u := range us {
			out.Users[i] = DirectoryUser{ID: u.ID, Username: u.Username, DisplayName: u.DisplayName}
		}
		for i, g := range gs {
			out.Groups[i] = DirectoryGroup{ID: g.ID, Name: g.Name}
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, out)
	}
}
