package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/rbac"
	"github.com/vukilis/bedocu/internal/users"
)

// Admin → Projects (v6.0.0): the richer project list and the effective
// access check. GET /api/v1/admin/projects itself is registered with the
// other admin routes (admin_users.go); its handler is below.

func registerAdminAccessRoutes(api *http.ServeMux, d Deps) {
	api.Handle("GET /api/v1/admin/access", auth.RequireAdmin(handleAdminAccess(d)))
}

// ProjectShareEntry is one role binding, user entry or group entry on a
// project root. Keep in sync with frontend/src/lib/api/types.ts.
type ProjectShareEntry struct {
	Kind   string `json:"kind"` // role | user | group
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Access string `json:"access"` // view | read | write | manage
}

// AdminProjectResponse is one row of GET /admin/projects: the project as
// the sidebar sees it plus admin-only facts. Keep in sync with AdminProject
// in frontend/src/lib/api/types.ts.
type AdminProjectResponse struct {
	ProjectResponse
	SizeBytes        int64               `json:"size_bytes"` // notes + attachments + archive on disk (cached up to a minute)
	CollectionsCount int64               `json:"collections_count"`
	ArchivedCount    int64               `json:"archived_count"`
	AttachmentsCount int64               `json:"attachments_count"`
	LastChangeAt     int64               `json:"last_change_at"`
	SharedWith       []ProjectShareEntry `json:"shared_with"` // roles, then users, then groups
}

// aclAccess names the level of stored ACL flags.
func aclAccess(read, write, manage bool) string {
	switch {
	case manage:
		return string(rbac.LevelManage)
	case write:
		return string(rbac.LevelWrite)
	case read:
		return string(rbac.LevelRead)
	default:
		return string(rbac.LevelView)
	}
}

// GET /api/v1/admin/projects: every project with its owner, sizes, counts
// and who it is shared with. The list is loaded whole; the client filters.
func handleAdminListProjects(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		list, err := d.RBAC.Visible(ctx, auth.UserFromContext(ctx))
		if err != nil {
			internalError(w, r, d, "list projects", err)
			return
		}
		stats, err := d.DB.Read.AdminProjectStats(ctx)
		if err != nil {
			internalError(w, r, d, "list projects stats", err)
			return
		}
		shares, err := adminProjectShares(ctx, d)
		if err != nil {
			internalError(w, r, d, "list projects shares", err)
			return
		}
		sizes := map[string]int64{}
		if d.DiskUsage != nil {
			u, err := d.DiskUsage.Get(ctx)
			if err != nil {
				internalError(w, r, d, "list projects disk usage", err)
				return
			}
			for slug, p := range u.Projects {
				sizes[slug] = p.Total()
			}
		}
		byID := make(map[int64]int, len(stats))
		for i, s := range stats {
			byID[s.ID] = i
		}
		items := make([]AdminProjectResponse, len(list))
		for i, c := range list {
			row := AdminProjectResponse{ProjectResponse: projectResponse(c), SizeBytes: sizes[c.Slug], SharedWith: shares[c.ID]}
			if j, ok := byID[c.ID]; ok {
				s := stats[j]
				row.CollectionsCount, row.ArchivedCount, row.AttachmentsCount, row.LastChangeAt =
					s.CollectionsCount, s.ArchivedCount, s.AttachmentsCount, s.LastChangeAt
			}
			if row.SharedWith == nil {
				row.SharedWith = []ProjectShareEntry{}
			}
			items[i] = row
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, map[string]any{"items": items})
	}
}

// adminProjectShares maps project id → its role bindings, user entries and
// group entries.
func adminProjectShares(ctx context.Context, d Deps) (map[int64][]ProjectShareEntry, error) {
	q := d.DB.Read
	roles, err := q.ListRoles(ctx)
	if err != nil {
		return nil, err
	}
	roleNames := make(map[int64]string, len(roles))
	for _, r := range roles {
		roleNames[r.ID] = r.Name
	}
	binds, err := q.ListRoleBindings(ctx, 0)
	if err != nil {
		return nil, err
	}
	userACL, err := q.AdminListProjectUserACL(ctx)
	if err != nil {
		return nil, err
	}
	groupACL, err := q.AdminListProjectGroupACL(ctx)
	if err != nil {
		return nil, err
	}
	out := map[int64][]ProjectShareEntry{}
	for _, b := range binds {
		out[b.ProjectID] = append(out[b.ProjectID], ProjectShareEntry{
			Kind: rbac.SourceRole, ID: b.RoleID, Name: roleNames[b.RoleID], Access: aclAccess(b.CanRead, b.CanWrite, false),
		})
	}
	for _, a := range userACL {
		out[a.ProjectID] = append(out[a.ProjectID], ProjectShareEntry{
			Kind: rbac.SourceUser, ID: a.UserID, Name: a.Username, Access: aclAccess(a.CanRead, a.CanWrite, a.CanManage),
		})
	}
	for _, a := range groupACL {
		out[a.ProjectID] = append(out[a.ProjectID], ProjectShareEntry{
			Kind: rbac.SourceGroup, ID: a.GroupID, Name: a.GroupName, Access: aclAccess(a.CanRead, a.CanWrite, a.CanManage),
		})
	}
	return out, nil
}

// AccessSourceResponse is one reason for a level. Keep in sync with
// frontend/src/lib/api/types.ts.
type AccessSourceResponse struct {
	Kind     string `json:"kind"` // admin | owner | role | user | group
	ID       int64  `json:"id,omitempty"`
	Name     string `json:"name"`
	Level    string `json:"level"`
	Override bool   `json:"override"` // a collection entry replacing the same subject's project entry
}

// LocationAccessResponse is the level at one location with its sources.
type LocationAccessResponse struct {
	Level   string                 `json:"level"` // none | view | read | write | manage | full
	Sources []AccessSourceResponse `json:"sources"`
}

// CollectionAccessResponse is one collection of the access check.
type CollectionAccessResponse struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	LocationAccessResponse
}

// AccessUserRef and AccessProjectRef identify the two sides of the check.
type AccessUserRef struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	IsAdmin     bool   `json:"is_admin"`
	Disabled    bool   `json:"disabled"`
}

// AccessProjectRef is the project of the access check.
type AccessProjectRef struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	OwnerID       int64  `json:"owner_id"`
	OwnerUsername string `json:"owner_username"`
}

// AdminAccessResponse is the answer of GET /admin/access. Keep in sync with
// EffectiveAccess in frontend/src/lib/api/types.ts.
type AdminAccessResponse struct {
	User        AccessUserRef              `json:"user"`
	Project     AccessProjectRef           `json:"project"`
	Root        LocationAccessResponse     `json:"root"`
	Collections []CollectionAccessResponse `json:"collections"`
}

func locationAccessResponse(la rbac.LocationAccess) LocationAccessResponse {
	out := LocationAccessResponse{Level: string(la.Level), Sources: make([]AccessSourceResponse, len(la.Sources))}
	for i, s := range la.Sources {
		out.Sources[i] = AccessSourceResponse{Kind: s.Kind, ID: s.ID, Name: s.Name, Level: string(s.Level), Override: s.Override}
	}
	return out
}

// queryID parses a positive integer query parameter; ok=false means a 400
// was written.
func queryID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	n, err := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get(name)), 10, 64)
	if err != nil || n <= 0 {
		WriteError(w, http.StatusBadRequest, CodeBadRequest, name+" must be a positive integer")
		return 0, false
	}
	return n, true
}

// GET /api/v1/admin/access?user_id=&project_id=: what the user may do at
// the project root and in each collection, and why.
func handleAdminAccess(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, ok := queryID(w, r, "user_id")
		if !ok {
			return
		}
		pid, ok := queryID(w, r, "project_id")
		if !ok {
			return
		}
		ctx := r.Context()
		u, err := d.Users.Get(ctx, uid)
		if err != nil {
			if errors.Is(err, users.ErrNotFound) {
				WriteError(w, http.StatusNotFound, CodeNotFound, "user not found")
				return
			}
			internalError(w, r, d, "access user", err)
			return
		}
		ea, err := d.Roles.EffectiveAccess(ctx, rbac.AccessSubject{ID: u.ID, Username: u.Username, IsAdmin: u.IsAdmin()}, pid)
		if err != nil {
			if errors.Is(err, rbac.ErrProjectNotFound) {
				WriteError(w, http.StatusNotFound, CodeNotFound, "project not found")
				return
			}
			internalError(w, r, d, "effective access", err)
			return
		}
		owner := ""
		if o, err := d.Users.Get(ctx, ea.OwnerID); err == nil {
			owner = o.Username
		}
		out := AdminAccessResponse{
			User: AccessUserRef{ID: u.ID, Username: u.Username, DisplayName: u.DisplayName, IsAdmin: u.IsAdmin(), Disabled: u.DisabledAt != nil},
			Project: AccessProjectRef{
				ID: ea.ProjectID, Name: ea.ProjectName, OwnerID: ea.OwnerID, OwnerUsername: owner,
			},
			Root:        locationAccessResponse(ea.Root),
			Collections: make([]CollectionAccessResponse, len(ea.Collections)),
		}
		for i, c := range ea.Collections {
			out.Collections[i] = CollectionAccessResponse{ID: c.ID, Name: c.Name, LocationAccessResponse: locationAccessResponse(c.LocationAccess)}
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, out)
	}
}
