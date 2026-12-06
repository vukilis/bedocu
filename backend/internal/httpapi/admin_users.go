package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/rbac"
	"github.com/vukilis/bedocu/internal/users"
)

// Admin API (Phase 6). Every route is admin-only (auth.RequireAdmin: 403 for
// regular users). TODO(phase7): audit-log every mutating admin action here
// (category "admin": user create/roles/disable/enable/password/delete,
// session revoke, role CRUD, bindings, ownership transfer).

// RoleRefResponse is a role assigned to a user.
type RoleRefResponse struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// AdminUserResponse is one user in the admin panel.
// Keep in sync with AdminUser in frontend/src/lib/api/types.ts.
type AdminUserResponse struct {
	ID            int64             `json:"id"`
	Username      string            `json:"username"`
	Email         string            `json:"email"`
	DisplayName   string            `json:"display_name"`
	Roles         []RoleRefResponse `json:"roles"`
	IsAdmin       bool              `json:"is_admin"`
	Disabled      bool              `json:"disabled"`
	DisabledAt    *int64            `json:"disabled_at"`
	CreatedAt     int64             `json:"created_at"`
	LastSeenAt    *int64            `json:"last_seen_at"` // null = no live session
	SessionCount  int64             `json:"session_count"`
	CategoryCount int64             `json:"category_count"`
}

// AdminCreateUserRequest is the body of POST /admin/users.
type AdminCreateUserRequest struct {
	Username    string  `json:"username"`
	Email       string  `json:"email"`
	DisplayName string  `json:"display_name"`
	Password    string  `json:"password"`
	RoleIDs     []int64 `json:"role_ids"`
}

// AdminSessionResponse is one session in the admin panel.
// Keep in sync with AdminSession in frontend/src/lib/api/types.ts.
type AdminSessionResponse struct {
	ID         int64  `json:"id"`
	OS         string `json:"os"`
	Browser    string `json:"browser"`
	IP         string `json:"ip"`
	Location   string `json:"location"`
	UserAgent  string `json:"user_agent"`
	CreatedAt  int64  `json:"created_at"`
	LastSeenAt int64  `json:"last_seen_at"`
	ExpiresAt  int64  `json:"expires_at"`
	Current    bool   `json:"current"` // the admin's own request session
}

func adminUserResponse(u users.User) AdminUserResponse {
	roles := make([]RoleRefResponse, len(u.Roles))
	for i, r := range u.Roles {
		roles[i] = RoleRefResponse{ID: r.ID, Name: r.Name}
	}
	var lastSeen *int64
	if u.LastSeenAt > 0 {
		lastSeen = &u.LastSeenAt
	}
	return AdminUserResponse{
		ID: u.ID, Username: u.Username, Email: u.Email, DisplayName: u.DisplayName, Roles: roles,
		IsAdmin: u.IsAdmin(), Disabled: u.DisabledAt != nil, DisabledAt: u.DisabledAt, CreatedAt: u.CreatedAt,
		LastSeenAt: lastSeen, SessionCount: u.SessionCount, CategoryCount: u.CategoryCount,
	}
}

func registerAdminRoutes(api *http.ServeMux, d Deps) {
	h := func(pattern string, fn http.HandlerFunc) { api.Handle(pattern, auth.RequireAdmin(fn)) }

	h("GET /api/v1/admin/users", handleAdminListUsers(d))
	h("POST /api/v1/admin/users", handleAdminCreateUser(d))
	h("GET /api/v1/admin/users/{id}", handleAdminGetUser(d))
	h("PUT /api/v1/admin/users/{id}/roles", handleAdminSetUserRoles(d))
	h("POST /api/v1/admin/users/{id}/disable", handleAdminSetDisabled(d, true))
	h("POST /api/v1/admin/users/{id}/enable", handleAdminSetDisabled(d, false))
	h("POST /api/v1/admin/users/{id}/password", handleAdminResetPassword(d))
	h("DELETE /api/v1/admin/users/{id}", handleAdminDeleteUser(d))
	h("GET /api/v1/admin/users/{id}/sessions", handleAdminListSessions(d))
	h("DELETE /api/v1/admin/users/{id}/sessions", handleAdminRevokeSessions(d))
	h("DELETE /api/v1/admin/users/{id}/sessions/{sid}", handleAdminRevokeSession(d))

	h("GET /api/v1/admin/roles", handleAdminListRoles(d))
	h("POST /api/v1/admin/roles", handleAdminCreateRole(d))
	h("PATCH /api/v1/admin/roles/{id}", handleAdminUpdateRole(d))
	h("DELETE /api/v1/admin/roles/{id}", handleAdminDeleteRole(d))
	h("PUT /api/v1/admin/roles/{id}/categories/{cid}", handleAdminSetBinding(d))
	h("DELETE /api/v1/admin/roles/{id}/categories/{cid}", handleAdminDeleteBinding(d))

	h("GET /api/v1/admin/categories", handleAdminListCategories(d))
	h("PUT /api/v1/admin/categories/{id}/owner", handleAdminTransferCategory(d))
}

// writeAdminError maps users / rbac / notes errors to API errors.
func writeAdminError(w http.ResponseWriter, r *http.Request, d Deps, what string, err error) {
	var uinv *users.InvalidError
	var rinv *rbac.InvalidError
	switch {
	case errors.Is(err, users.ErrNotFound), errors.Is(err, users.ErrSessionNotFound),
		errors.Is(err, rbac.ErrRoleNotFound), errors.Is(err, rbac.ErrCategoryNotFound),
		errors.Is(err, notes.ErrNotFound):
		WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
	case errors.Is(err, users.ErrUsernameTaken):
		WriteError(w, http.StatusConflict, CodeUsernameTaken, "this username is already taken")
	case errors.Is(err, users.ErrLastAdmin):
		WriteError(w, http.StatusConflict, CodeLastAdmin, "at least one active admin must remain: make another user admin first")
	case errors.Is(err, users.ErrSelf):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "you can't do this to your own account here")
	case errors.Is(err, users.ErrUnknownRole):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "unknown role")
	case errors.Is(err, rbac.ErrRoleNameTaken):
		WriteError(w, http.StatusConflict, CodeRoleNameTaken, "a role with this name already exists")
	case errors.Is(err, rbac.ErrBuiltinRole):
		WriteError(w, http.StatusBadRequest, CodeBuiltinRole, "built-in roles can't be changed")
	case errors.Is(err, notes.ErrUserNotFound):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "the new owner does not exist")
	case errors.Is(err, notes.ErrNameTaken):
		WriteError(w, http.StatusConflict, CodeCategoryNameTaken, "The new owner already has a category with this name. Rename one of them first.")
	case errors.As(err, &uinv):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, uinv.Msg)
	case errors.As(err, &rinv):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, rinv.Msg)
	default:
		internalError(w, r, d, what, err)
	}
}

func writeAdminUser(w http.ResponseWriter, status int, u users.User) {
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, status, adminUserResponse(u))
}

// GET /api/v1/admin/users?cursor=&limit=
func handleAdminListUsers(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		limit := users.MaxPageSize
		if s := r.URL.Query().Get("limit"); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil || n < 1 {
				WriteError(w, http.StatusBadRequest, CodeBadRequest, "limit must be a positive integer")
				return
			}
			limit = min(n, users.MaxPageSize)
		}
		list, next, err := d.Users.List(r.Context(), r.URL.Query().Get("cursor"), limit)
		if err != nil {
			writeAdminError(w, r, d, "list users", err)
			return
		}
		items := make([]AdminUserResponse, len(list))
		for i, u := range list {
			items[i] = adminUserResponse(u)
		}
		var nextCursor *string
		if next != "" {
			nextCursor = &next
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": nextCursor})
	}
}

// POST /api/v1/admin/users
func handleAdminCreateUser(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req AdminCreateUserRequest
		if !decodeJSON(w, r, 8<<10, &req) {
			return
		}
		u, err := d.Users.Create(r.Context(), users.CreateInput{
			Username: req.Username, Email: req.Email, DisplayName: req.DisplayName,
			Password: req.Password, RoleIDs: req.RoleIDs,
		})
		if err != nil {
			writeAdminError(w, r, d, "create user", err)
			return
		}
		writeAdminUser(w, http.StatusCreated, u)
	}
}

// GET /api/v1/admin/users/{id}
func handleAdminGetUser(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		u, err := d.Users.Get(r.Context(), id)
		if err != nil {
			writeAdminError(w, r, d, "get user", err)
			return
		}
		writeAdminUser(w, http.StatusOK, u)
	}
}

// PUT /api/v1/admin/users/{id}/roles {"role_ids":[...]}
func handleAdminSetUserRoles(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		var req struct {
			RoleIDs []int64 `json:"role_ids"`
		}
		if !decodeJSON(w, r, 8<<10, &req) {
			return
		}
		u, err := d.Users.SetRoles(r.Context(), id, req.RoleIDs)
		if err != nil {
			writeAdminError(w, r, d, "set roles", err)
			return
		}
		writeAdminUser(w, http.StatusOK, u)
	}
}

// POST /api/v1/admin/users/{id}/disable and /enable
func handleAdminSetDisabled(d Deps, disabled bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		actor := auth.UserFromContext(r.Context())
		u, err := d.Users.SetDisabled(r.Context(), actor.ID, id, disabled)
		if err != nil {
			writeAdminError(w, r, d, "set disabled", err)
			return
		}
		writeAdminUser(w, http.StatusOK, u)
	}
}

// POST /api/v1/admin/users/{id}/password {"password":"..."}: sets a
// temporary password and revokes the user's sessions (except the admin's
// own current session when they reset their own password).
func handleAdminResetPassword(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		var req struct {
			Password string `json:"password"`
		}
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		actor := auth.UserFromContext(r.Context())
		var keep int64
		if actor.ID == id {
			keep = actor.SessionID
		}
		if err := d.Users.ResetPassword(r.Context(), id, req.Password, keep); err != nil {
			writeAdminError(w, r, d, "reset password", err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// DELETE /api/v1/admin/users/{id}
func handleAdminDeleteUser(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		actor := auth.UserFromContext(r.Context())
		res, err := d.Users.Delete(r.Context(), actor.ID, id)
		if err != nil {
			writeAdminError(w, r, d, "delete user", err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, map[string]any{
			"categories_transferred": res.CategoriesTransferred,
			"new_owner_id":           res.NewOwnerID,
		})
	}
}

// GET /api/v1/admin/users/{id}/sessions
func handleAdminListSessions(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		list, err := d.Users.Sessions(r.Context(), id)
		if err != nil {
			writeAdminError(w, r, d, "list sessions", err)
			return
		}
		cur := auth.UserFromContext(r.Context()).SessionID
		items := make([]AdminSessionResponse, len(list))
		for i, s := range list {
			items[i] = AdminSessionResponse{
				ID: s.ID, OS: s.Os, Browser: s.Browser, IP: s.Ip, Location: s.Location, UserAgent: s.UserAgent,
				CreatedAt: s.CreatedAt, LastSeenAt: s.LastSeenAt, ExpiresAt: s.ExpiresAt, Current: s.ID == cur,
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, map[string]any{"items": items})
	}
}

// DELETE /api/v1/admin/users/{id}/sessions: revoke all (the admin's own
// current session is kept when they revoke their own).
func handleAdminRevokeSessions(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		actor := auth.UserFromContext(r.Context())
		var keep int64
		if actor.ID == id {
			keep = actor.SessionID
		}
		n, err := d.Users.RevokeSessions(r.Context(), id, keep)
		if err != nil {
			writeAdminError(w, r, d, "revoke sessions", err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, map[string]int64{"revoked": n})
	}
}

// DELETE /api/v1/admin/users/{id}/sessions/{sid}
func handleAdminRevokeSession(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		sid, err := strconv.ParseInt(r.PathValue("sid"), 10, 64)
		if err != nil || sid <= 0 {
			WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
			return
		}
		if err := d.Users.RevokeSession(r.Context(), id, sid); err != nil {
			writeAdminError(w, r, d, "revoke session", err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
