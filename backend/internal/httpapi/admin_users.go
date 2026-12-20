package httpapi

import (
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/rbac"
	"github.com/vukilis/bedocu/internal/users"
)

// Admin API (Phase 6). Every route is admin-only (auth.RequireAdmin: 403 for
// regular users). Every mutating action is audit-logged under project
// "admin", attributed to the acting admin (see logAdmin).

// RoleRefResponse is a role assigned to a user.
type RoleRefResponse struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// AdminUserResponse is one user in the admin panel.
// Keep in sync with AdminUser in frontend/src/lib/api/types.ts.
type AdminUserResponse struct {
	ID               int64             `json:"id"`
	Username         string            `json:"username"`
	Email            string            `json:"email"`
	EmailVerified    bool              `json:"email_verified"`
	DisplayName      string            `json:"display_name"`
	Roles            []RoleRefResponse `json:"roles"`
	IsAdmin          bool              `json:"is_admin"`
	Disabled         bool              `json:"disabled"`
	DisabledAt       *int64            `json:"disabled_at"`
	CreatedAt        int64             `json:"created_at"`
	LastLoginAt      *int64            `json:"last_login_at"` // null = never signed in
	SessionCount     int64             `json:"session_count"`
	ProjectCount     int64             `json:"project_count"`
	AttachmentsCount int64             `json:"attachments_count"` // uploaded by the user (v5.1.0)
	AttachmentsBytes int64             `json:"attachments_bytes"`
	TOTPEnabled      bool              `json:"totp_enabled"` // two-factor authentication on (v5.1.0)
	HasPassword      bool              `json:"has_password"` // v6.0.0
	// MustChangePassword: the user must set a new password at the next
	// request (only while the account has one; v6.0.0).
	MustChangePassword bool `json:"must_change_password"`
}

// AdminUpdateUserRequest is the body of PATCH /admin/users/{id}; absent =
// keep. An email set here counts as verified; "" removes it.
type AdminUpdateUserRequest struct {
	Email       *string `json:"email"`
	DisplayName *string `json:"display_name"`
	// EmailVerified marks the address verified (or not) by hand (v6.0.0).
	EmailVerified *bool `json:"email_verified"`
	// MustChangePassword asks for a new password at the next request
	// (v6.0.0; true needs an account with a password).
	MustChangePassword *bool `json:"must_change_password"`
}

// AdminCreateUserRequest is the body of POST /admin/users.
type AdminCreateUserRequest struct {
	Username    string  `json:"username"`
	Email       string  `json:"email"`
	DisplayName string  `json:"display_name"`
	Password    string  `json:"password"`
	RoleIDs     []int64 `json:"role_ids"`
	// MustChangePassword makes the user replace the password at the first
	// sign-in (v6.0.0).
	MustChangePassword bool `json:"must_change_password"`
}

func adminUserResponse(u users.User) AdminUserResponse {
	roles := make([]RoleRefResponse, len(u.Roles))
	for i, r := range u.Roles {
		roles[i] = RoleRefResponse{ID: r.ID, Name: r.Name}
	}
	var lastLogin *int64
	if u.LastLoginAt > 0 {
		lastLogin = &u.LastLoginAt
	}
	return AdminUserResponse{
		ID: u.ID, Username: u.Username, Email: u.Email, EmailVerified: u.EmailVerifiedAt != nil, DisplayName: u.DisplayName, Roles: roles,
		IsAdmin: u.IsAdmin(), Disabled: u.DisabledAt != nil, DisabledAt: u.DisabledAt, CreatedAt: u.CreatedAt,
		LastLoginAt: lastLogin, SessionCount: u.SessionCount, ProjectCount: u.ProjectCount,
		AttachmentsCount: u.AttachmentCount, AttachmentsBytes: u.AttachmentBytes,
		HasPassword: u.HasPassword, MustChangePassword: u.MustChangePassword && u.HasPassword,
	}
}

func registerAdminRoutes(api *routeTable, d Deps) {
	api.handle("GET /api/v1/admin/users", ResAdmin, Admin, handleAdminListUsers(d))
	api.handle("POST /api/v1/admin/users", ResAdmin, Admin, handleAdminCreateUser(d))
	api.handle("GET /api/v1/admin/users/{id}", ResAdmin, Admin, handleAdminGetUser(d))
	api.handle("PATCH /api/v1/admin/users/{id}", ResAdmin, Admin, handleAdminUpdateUser(d))
	api.handle("PUT /api/v1/admin/users/{id}/roles", ResAdmin, Admin, handleAdminSetUserRoles(d))
	api.handle("POST /api/v1/admin/users/{id}/disable", ResAdmin, Admin, handleAdminSetDisabled(d, true))
	api.handle("POST /api/v1/admin/users/{id}/enable", ResAdmin, Admin, handleAdminSetDisabled(d, false))
	api.handle("POST /api/v1/admin/users/{id}/password", ResAdmin, Admin, handleAdminResetPassword(d), sessionOnly())
	api.handle("DELETE /api/v1/admin/users/{id}", ResAdmin, Admin, handleAdminDeleteUser(d))
	api.handle("GET /api/v1/admin/users/{id}/sessions", ResAdmin, Admin, handleAdminListSessions(d), sessionOnly())
	api.handle("DELETE /api/v1/admin/users/{id}/sessions", ResAdmin, Admin, handleAdminRevokeSessions(d), sessionOnly())
	api.handle("DELETE /api/v1/admin/users/{id}/sessions/{sid}", ResAdmin, Admin, handleAdminRevokeSession(d))
	registerAdminUserManageRoutes(api, d)

	api.handle("GET /api/v1/admin/roles", ResAdmin, Admin, handleAdminListRoles(d))
	api.handle("POST /api/v1/admin/roles", ResAdmin, Admin, handleAdminCreateRole(d))
	api.handle("PATCH /api/v1/admin/roles/{id}", ResAdmin, Admin, handleAdminUpdateRole(d))
	api.handle("DELETE /api/v1/admin/roles/{id}", ResAdmin, Admin, handleAdminDeleteRole(d))
	api.handle("PUT /api/v1/admin/roles/{id}/projects/{pid}", ResAdmin, Admin, handleAdminSetBinding(d))
	api.handle("DELETE /api/v1/admin/roles/{id}/projects/{pid}", ResAdmin, Admin, handleAdminDeleteBinding(d))

	api.handle("GET /api/v1/admin/projects", ResAdmin, Admin, handleAdminListProjects(d))
	api.handle("PUT /api/v1/admin/projects/{id}/owner", ResAdmin, Admin, handleAdminTransferProject(d))

	api.handle("GET /api/v1/admin/stats", ResAdmin, Admin, handleAdminStats(d))
}

// writeAdminError maps users / rbac / notes errors to API errors.
func writeAdminError(w http.ResponseWriter, r *http.Request, d Deps, what string, err error) {
	var uinv *users.InvalidError
	var rinv *rbac.InvalidError
	switch {
	case errors.Is(err, users.ErrNotFound), errors.Is(err, users.ErrSessionNotFound),
		errors.Is(err, rbac.ErrRoleNotFound), errors.Is(err, rbac.ErrProjectNotFound),
		errors.Is(err, notes.ErrNotFound):
		WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
	case errors.Is(err, users.ErrUsernameTaken):
		WriteError(w, http.StatusConflict, CodeUsernameTaken, "this username is already taken")
	case errors.Is(err, users.ErrEmailTaken):
		WriteError(w, http.StatusConflict, CodeEmailTaken, "another account already uses this email")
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
		WriteError(w, http.StatusConflict, CodeProjectNameTaken, "The new owner already has a project with this name. Rename one of them first.")
	case errors.As(err, &uinv):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, uinv.Msg)
	case errors.As(err, &rinv):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, rinv.Msg)
	default:
		internalError(w, r, d, what, err)
	}
}

// logAdmin records an admin action on a target.
func logAdmin(d Deps, r *http.Request, action, targetType string, targetID int64, meta map[string]any) {
	record(d, r, audit.Entry{
		Category: audit.CatAdmin, Action: action, TargetType: targetType, TargetID: audit.ID(targetID), Meta: meta,
	})
}

func roleNames(rs []users.RoleRef) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = r.Name
	}
	return out
}

func writeAdminUser(w http.ResponseWriter, r *http.Request, d Deps, status int, u users.User) {
	res := adminUserResponse(u)
	if d.TOTP != nil {
		on, err := d.TOTP.Enabled(r.Context(), u.ID)
		if err != nil {
			d.Logger.WarnContext(r.Context(), "totp status", "err", err)
		}
		res.TOTPEnabled = on
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, status, res)
}

// GET /api/v1/admin/users?cursor=&limit= plus the filters of
// adminUserFilter (v6.0.0). The answer also says whether invites can be
// sent (invite_available).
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
		f, ok := adminUserFilter(w, r)
		if !ok {
			return
		}
		list, next, err := d.Users.List(r.Context(), r.URL.Query().Get("cursor"), limit, f)
		if err != nil {
			writeAdminError(w, r, d, "list users", err)
			return
		}
		items := make([]AdminUserResponse, len(list))
		totpOn := totpEnabledSet(r, d)
		for i, u := range list {
			items[i] = adminUserResponse(u)
			items[i].TOTPEnabled = totpOn[u.ID]
		}
		var nextCursor *string
		if next != "" {
			nextCursor = &next
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": nextCursor, "invite_available": inviteAvailable(d)})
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
			Password: req.Password, RoleIDs: req.RoleIDs, MustChangePassword: req.MustChangePassword,
		})
		if err != nil {
			writeAdminError(w, r, d, "create user", err)
			return
		}
		logAdmin(d, r, "user_create", "user", u.ID, map[string]any{
			"username": u.Username, "roles": roleNames(u.Roles), "must_change_password": req.MustChangePassword,
		})
		writeAdminUser(w, r, d, http.StatusCreated, u)
	}
}

// PATCH /api/v1/admin/users/{id} {"email", "display_name"}
func handleAdminUpdateUser(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		var req AdminUpdateUserRequest
		if !decodeJSON(w, r, 8<<10, &req) {
			return
		}
		before, err := d.Users.Get(r.Context(), id)
		if err != nil {
			writeAdminError(w, r, d, "update user", err)
			return
		}
		u, changed, err := d.Users.AdminUpdate(r.Context(), id, users.AdminUpdateInput{
			Email: req.Email, DisplayName: req.DisplayName, EmailVerified: req.EmailVerified, MustChangePassword: req.MustChangePassword,
		})
		if err != nil {
			writeAdminError(w, r, d, "update user", err)
			return
		}
		// A hand-made verification change has its own action (v6.0.0).
		if slices.Contains(changed, "email_verified") {
			logAdmin(d, r, "user_email_verify", "user", u.ID, map[string]any{
				"username": u.Username, "email": u.Email, "verified": u.EmailVerifiedAt != nil,
			})
			changed = slices.DeleteFunc(changed, func(f string) bool { return f == "email_verified" })
		}
		if len(changed) > 0 {
			meta := map[string]any{"username": u.Username, "changed": changed}
			for _, f := range changed {
				switch f {
				case "email":
					meta["old_email"], meta["new_email"] = before.Email, u.Email
				case "display_name":
					meta["old_display_name"], meta["new_display_name"] = before.DisplayName, u.DisplayName
				case "must_change_password":
					meta["must_change_password"] = u.MustChangePassword
				}
			}
			logAdmin(d, r, "user_update", "user", u.ID, meta)
		}
		writeAdminUser(w, r, d, http.StatusOK, u)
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
		writeAdminUser(w, r, d, http.StatusOK, u)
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
		logAdmin(d, r, "user_roles", "user", u.ID, map[string]any{"username": u.Username, "roles": roleNames(u.Roles)})
		emitUserAccess(d, r, u.ID, "user_roles")
		writeAdminUser(w, r, d, http.StatusOK, u)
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
		action := "user_enable"
		if disabled {
			action = "user_disable"
		}
		logAdmin(d, r, action, "user", u.ID, map[string]any{"username": u.Username})
		emitUserAccess(d, r, u.ID, action)
		writeAdminUser(w, r, d, http.StatusOK, u)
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
			// MustChangePassword: the user must replace it (v6.0.0).
			MustChangePassword bool `json:"must_change_password"`
		}
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		actor := auth.UserFromContext(r.Context())
		var keep int64
		if actor.ID == id {
			keep = actor.SessionID
		}
		if err := d.Users.ResetPassword(r.Context(), id, req.Password, keep, req.MustChangePassword); err != nil {
			writeAdminError(w, r, d, "reset password", err)
			return
		}
		logAdmin(d, r, "user_password_reset", "user", id, map[string]any{"must_change_password": req.MustChangePassword})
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
		target, err := d.Users.Get(r.Context(), id)
		if err != nil {
			writeAdminError(w, r, d, "delete user", err)
			return
		}
		res, err := d.Users.Delete(r.Context(), actor.ID, id)
		if err != nil {
			writeAdminError(w, r, d, "delete user", err)
			return
		}
		logAdmin(d, r, "user_delete", "user", id, map[string]any{
			"username": target.Username, "projects_transferred": res.ProjectsTransferred, "new_owner_id": res.NewOwnerID,
		})
		emitUserAccess(d, r, id, "user_delete")
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, map[string]any{
			"projects_transferred": res.ProjectsTransferred,
			"new_owner_id":         res.NewOwnerID,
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
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, map[string]any{"items": sessionResponses(list, cur)})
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
		logAdmin(d, r, "sessions_revoke_all", "user", id, map[string]any{"count": n})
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
		logAdmin(d, r, "session_revoke", "user", id, map[string]any{"session_id": sid})
		w.WriteHeader(http.StatusNoContent)
	}
}
