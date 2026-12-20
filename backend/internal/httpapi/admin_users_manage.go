package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/mail"
	"github.com/vukilis/bedocu/internal/prefs"
	"github.com/vukilis/bedocu/internal/users"
)

// Admin → Users additions of v6.0.0: list filters, bulk actions, the user
// detail sheet, the delete preview and invites by email. Every route is
// admin-only (registered through registerAdminRoutes' h).

// MaxBulkUsers is how many users one bulk request may name.
const MaxBulkUsers = 500

// Bulk actions.
const (
	BulkDisable        = "disable"
	BulkEnable         = "enable"
	BulkAddRole        = "add_role"
	BulkRemoveRole     = "remove_role"
	BulkAddGroup       = "add_group"
	BulkRevokeSessions = "revoke_sessions"
)

var bulkActions = []string{BulkDisable, BulkEnable, BulkAddRole, BulkRemoveRole, BulkAddGroup, BulkRevokeSessions}

// AdminBulkRequest is the body of POST /admin/users/bulk.
type AdminBulkRequest struct {
	IDs     []int64 `json:"ids"`
	Action  string  `json:"action"`
	RoleID  int64   `json:"role_id"`
	GroupID int64   `json:"group_id"`
}

// AdminBulkResult is one user's outcome. Error is the error code (null =
// ok), Message its text.
// Keep in sync with AdminBulkResult in frontend/src/lib/api/types.ts.
type AdminBulkResult struct {
	ID      int64   `json:"id"`
	OK      bool    `json:"ok"`
	Error   *string `json:"error"`
	Message *string `json:"message"`
}

// AdminGroupRef is a group of a user in the detail sheet.
type AdminGroupRef struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Source string `json:"source"` // "" = added by an admin, "sso:<id>" = SSO group sync
}

// AdminProjectRef is a project a user owns.
type AdminProjectRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// AdminUserDetail is GET /admin/users/{id}/detail: what the detail sheet
// shows besides the user row, its sessions and its log.
// Keep in sync with AdminUserDetail in frontend/src/lib/api/types.ts.
type AdminUserDetail struct {
	Groups     []AdminGroupRef    `json:"groups"`
	Projects   []AdminProjectRef  `json:"projects"`
	Passkeys   int64              `json:"passkeys"`
	Identities []IdentityResponse `json:"identities"`
}

// AdminDeletePreview is GET /admin/users/{id}/delete-preview.
// Keep in sync with AdminDeletePreview in frontend/src/lib/api/types.ts.
type AdminDeletePreview struct {
	NewOwner *UserRef              `json:"new_owner"` // null when no project moves
	Projects []AdminDeletedProject `json:"projects"`
}

// AdminDeletedProject is a project that moves on delete.
type AdminDeletedProject struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	NewName string `json:"new_name"`
}

func registerAdminUserManageRoutes(api *routeTable, d Deps) {
	api.handle("POST /api/v1/admin/users/bulk", ResAdmin, Admin, handleAdminBulkUsers(d), sessionOnly())
	api.handle("GET /api/v1/admin/users/{id}/detail", ResAdmin, Admin, handleAdminUserDetail(d))
	api.handle("GET /api/v1/admin/users/{id}/delete-preview", ResAdmin, Admin, handleAdminDeletePreview(d))
	api.handle("POST /api/v1/admin/users/{id}/invite", ResAdmin, Admin, handleAdminInviteUser(d))
}

// inviteAvailable: invites can be mailed (mail works) and redeemed (the
// password method is on).
func inviteAvailable(d Deps) bool {
	return mailOn(d) && methodAvailable(d, config.MethodPassword)
}

// adminUserFilter reads the list filters: q, status (active|disabled),
// role_id, group_id, totp (on|off), last_login=never or inactive_days=N
// (signed in, but not in the last N days). ok=false means a 400 was written.
func adminUserFilter(w http.ResponseWriter, r *http.Request) (users.ListFilter, bool) {
	q := r.URL.Query()
	f := users.ListFilter{Q: q.Get("q"), Status: q.Get("status"), TOTP: q.Get("totp")}
	num := func(name string, dst *int64) bool {
		s := q.Get(name)
		if s == "" {
			return true
		}
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n < 1 {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, name+" must be a positive integer")
			return false
		}
		*dst = n
		return true
	}
	var days int64
	if !num("role_id", &f.RoleID) || !num("group_id", &f.GroupID) || !num("inactive_days", &days) {
		return f, false
	}
	switch ll := q.Get("last_login"); {
	case ll != "" && ll != "never":
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "last_login must be never")
		return f, false
	case ll == "never" && days > 0:
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "use last_login or inactive_days, not both")
		return f, false
	case ll == "never":
		f.LastLogin = "never"
	case days > 0:
		if days > 36500 {
			days = 36500
		}
		f.LastLogin = "before"
		f.LoginBefore = time.Now().Add(-time.Duration(days) * 24 * time.Hour).UnixMilli()
	}
	if err := f.Validate(); err != nil {
		var inv *users.InvalidError
		if errors.As(err, &inv) {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, inv.Msg)
			return f, false
		}
	}
	return f, true
}

// errorCapture is a ResponseWriter that keeps an error answer, so a bulk
// action reports each user's error with the same code and message as the
// single action (writeAdminError / writeGroupError).
type errorCapture struct {
	h      http.Header
	status int
	body   bytes.Buffer
}

func (c *errorCapture) Header() http.Header {
	if c.h == nil {
		c.h = http.Header{}
	}
	return c.h
}
func (c *errorCapture) Write(b []byte) (int, error) { return c.body.Write(b) }
func (c *errorCapture) WriteHeader(s int)           { c.status = s }

func (c *errorCapture) result(id int64) AdminBulkResult {
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	code, msg := CodeInternal, "internal error"
	if json.Unmarshal(c.body.Bytes(), &body) == nil && body.Error.Code != "" {
		code, msg = body.Error.Code, body.Error.Message
	}
	return AdminBulkResult{ID: id, Error: &code, Message: &msg}
}

// POST /api/v1/admin/users/bulk {ids, action, role_id?, group_id?} →
// {items: [{id, ok, error, message}]}: each user on its own (the self and
// last-admin rules apply per user); one audit entry per changed user, as for
// the single action.
func handleAdminBulkUsers(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req AdminBulkRequest
		if !decodeJSON(w, r, 64<<10, &req) {
			return
		}
		ids := slices.Compact(slices.Sorted(slices.Values(req.IDs)))
		switch {
		case !slices.Contains(bulkActions, req.Action):
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "action must be one of "+strings.Join(bulkActions, ", "))
			return
		case len(ids) == 0 || len(ids) > MaxBulkUsers:
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "ids must name 1 to "+strconv.Itoa(MaxBulkUsers)+" users")
			return
		case (req.Action == BulkAddRole || req.Action == BulkRemoveRole) && req.RoleID <= 0:
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "role_id is required")
			return
		case req.Action == BulkAddGroup && req.GroupID <= 0:
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "group_id is required")
			return
		}
		ctx := r.Context()
		if req.Action == BulkAddRole || req.Action == BulkRemoveRole {
			if _, err := d.Roles.GetRole(ctx, req.RoleID); err != nil {
				writeAdminError(w, r, d, "bulk users", err)
				return
			}
		}
		if req.Action == BulkAddGroup {
			if _, err := d.Roles.GetGroup(ctx, req.GroupID); err != nil {
				writeGroupError(w, r, d, "bulk users", err)
				return
			}
		}
		actor := auth.UserFromContext(ctx)
		items := make([]AdminBulkResult, 0, len(ids))
		for _, id := range ids {
			if id <= 0 {
				msg, code := "not found", CodeNotFound
				items = append(items, AdminBulkResult{ID: id, Error: &code, Message: &msg})
				continue
			}
			var c errorCapture
			if bulkOne(&c, r, d, actor, id, req) {
				items = append(items, AdminBulkResult{ID: id, OK: true})
			} else {
				items = append(items, c.result(id))
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, map[string]any{"items": items})
	}
}

// bulkOne applies a bulk action to one user; false means the error was
// written to w.
func bulkOne(w http.ResponseWriter, r *http.Request, d Deps, actor *auth.User, id int64, req AdminBulkRequest) bool {
	ctx := r.Context()
	before, err := d.Users.Get(ctx, id)
	if err != nil {
		writeAdminError(w, r, d, "bulk users", err)
		return false
	}
	switch req.Action {
	case BulkDisable, BulkEnable:
		disable := req.Action == BulkDisable
		u, err := d.Users.SetDisabled(ctx, actor.ID, id, disable)
		if err != nil {
			writeAdminError(w, r, d, "bulk set disabled", err)
			return false
		}
		if (before.DisabledAt != nil) != disable {
			logAdmin(d, r, "user_"+req.Action, "user", id, map[string]any{"username": u.Username})
			emitUserAccess(d, r, id, "user_"+req.Action)
		}
	case BulkAddRole, BulkRemoveRole:
		var u users.User
		var changed bool
		if req.Action == BulkAddRole {
			u, changed, err = d.Users.AddRole(ctx, id, req.RoleID)
		} else {
			u, changed, err = d.Users.RemoveRole(ctx, id, req.RoleID)
		}
		if err != nil {
			writeAdminError(w, r, d, "bulk roles", err)
			return false
		}
		if changed {
			logAdmin(d, r, "user_roles", "user", id, map[string]any{"username": u.Username, "roles": roleNames(u.Roles)})
			emitUserAccess(d, r, id, "user_roles")
		}
	case BulkAddGroup:
		group, username, added, err := d.Roles.AddGroupMember(ctx, req.GroupID, id)
		if err != nil {
			writeGroupError(w, r, d, "bulk add group member", err)
			return false
		}
		if added {
			logAdmin(d, r, audit.ActionGroupMemberAdd, audit.TargetGroup, req.GroupID, map[string]any{"name": group, "username": username, "user_id": id})
			emitMembership(d, r, req.GroupID, id, true)
		}
	case BulkRevokeSessions:
		var keep int64
		if actor.ID == id {
			keep = actor.SessionID
		}
		n, err := d.Users.RevokeSessions(ctx, id, keep)
		if err != nil {
			writeAdminError(w, r, d, "bulk revoke sessions", err)
			return false
		}
		if n > 0 {
			logAdmin(d, r, "sessions_revoke_all", "user", id, map[string]any{"count": n})
		}
	}
	return true
}

// GET /api/v1/admin/users/{id}/detail
func handleAdminUserDetail(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		det, err := d.Users.Detail(r.Context(), id)
		if err != nil {
			writeAdminError(w, r, d, "user detail", err)
			return
		}
		res := AdminUserDetail{
			Groups: make([]AdminGroupRef, len(det.Groups)), Projects: make([]AdminProjectRef, len(det.Projects)),
			Passkeys: det.Passkeys, Identities: []IdentityResponse{},
		}
		for i, g := range det.Groups {
			res.Groups[i] = AdminGroupRef{ID: g.ID, Name: g.Name, Source: g.Source}
		}
		for i, p := range det.Projects {
			res.Projects[i] = AdminProjectRef{ID: p.ID, Name: p.Name, Slug: p.Slug}
		}
		if d.Auth != nil {
			ids, err := d.Auth.Identities(r.Context(), id)
			if err != nil {
				internalError(w, r, d, "user identities", err)
				return
			}
			for _, it := range ids {
				label, template := identityLabel(r.Context(), d, it.Provider)
				res.Identities = append(res.Identities, IdentityResponse{
					ID: it.ID, Provider: it.Provider, Label: label, Template: template,
					Email: it.Email, CreatedAt: it.CreatedAt, LastUsedAt: it.LastUsedAt,
				})
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, res)
	}
}

// GET /api/v1/admin/users/{id}/delete-preview: the projects that move to
// the first admin on delete, with the names they get.
func handleAdminDeletePreview(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		p, err := d.Users.PreviewDelete(r.Context(), id)
		if err != nil {
			writeAdminError(w, r, d, "delete preview", err)
			return
		}
		res := AdminDeletePreview{Projects: make([]AdminDeletedProject, len(p.Projects))}
		if p.NewOwnerID != 0 {
			res.NewOwner = &UserRef{ID: p.NewOwnerID, Username: p.NewOwnerName}
		}
		for i, pr := range p.Projects {
			res.Projects[i] = AdminDeletedProject{ID: pr.ID, Name: pr.Name, NewName: pr.NewName}
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, res)
	}
}

// POST /api/v1/admin/users/{id}/invite → 204: mails the user a one-time
// link <BASE_URL>/invite#<token> (valid auth.InviteTTL) to set a password;
// a new invite revokes the earlier one. 400 email_missing, 409
// mail_unavailable (or the password method is off), 409 account_disabled.
func handleAdminInviteUser(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		u, err := d.Users.Get(r.Context(), id)
		if err != nil {
			writeAdminError(w, r, d, "invite user", err)
			return
		}
		switch {
		case d.Auth == nil || !mailOn(d):
			WriteError(w, http.StatusConflict, CodeMailUnavailable, "this server can't send mail")
			return
		case !methodAvailable(d, config.MethodPassword):
			WriteError(w, http.StatusConflict, CodeMethodDisabled, "password sign-in is turned off, so an invite can't set a password")
			return
		case u.Email == "":
			WriteError(w, http.StatusBadRequest, CodeEmailMissing, "the user has no email address")
			return
		case u.DisabledAt != nil:
			WriteError(w, http.StatusConflict, CodeAccountDisabled, "the account is disabled: enable it first")
			return
		}
		token, err := d.Auth.IssueInvite(r.Context(), id, u.Email)
		if errors.Is(err, auth.ErrTooManyTokens) {
			WriteError(w, http.StatusTooManyRequests, CodeTooManyRequests, "too many invites sent to this user, try again later")
			return
		}
		if err != nil {
			internalError(w, r, d, "issue invite", err)
			return
		}
		// The token travels in the fragment, like magic links.
		m, err := mail.Invite(u.Email, prefs.DefaultBrandName, baseURL(d)+"/invite#"+token, u.Username, auth.InviteTTL)
		if err == nil {
			err = d.Mail.Send(m)
		}
		if err != nil {
			internalError(w, r, d, "send invite", err)
			return
		}
		logAdmin(d, r, "user_invite", "user", id, map[string]any{"username": u.Username, "email": u.Email})
		w.WriteHeader(http.StatusNoContent)
	}
}

// InviteAcceptRequest is the body of POST /api/v1/auth/invite.
type InviteAcceptRequest struct {
	Token    string `json:"token"`
	Password string `json:"password"`
}

// registerInviteRoutes: redeeming an invite needs no session (root mux,
// CSRF, rate-limited per IP and by the login limiter).
func registerInviteRoutes(root *routeTable, d Deps) {
	csrf := auth.CSRF(d.Auth.Options().BaseURL)
	lim := newIPLimiter(emailSendsPerIP, emailSendWindow)
	root.handle("POST /api/v1/auth/invite", ResAuth, Public, csrf(rateLimited(d, lim, d.Auth.LoadSession(handleAcceptInvite(d)))), sessionOnly())
}

// POST /api/v1/auth/invite {token, password}: sets the password, marks the
// email verified and signs in (session method password; TOTP still asked
// when the user has it on). 401 invalid_code for an unknown, used or
// expired link; 400 for a password the rules refuse (the link stays valid).
func handleAcceptInvite(d Deps) http.HandlerFunc {
	a := d.Auth
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !requireMethod(w, d, config.MethodPassword) {
			return
		}
		var req InviteAcceptRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		if err := d.Users.ValidatePassword(req.Password); err != nil {
			writeAdminError(w, r, d, "accept invite", err)
			return
		}
		ip := a.ClientIP(r)
		if writeRateLimited(w, a.ReserveAttempt(ip, "invite")) {
			failedSignIn(r, d, config.MethodPassword, 0, "", "too_many_attempts", "login_rate_limited")
			return
		}
		uid, email, err := a.UseInvite(r.Context(), strings.TrimSpace(req.Token))
		if errors.Is(err, auth.ErrInvalidCode) {
			failedSignIn(r, d, config.MethodPassword, 0, "", "invalid_invite", "login_failed")
			WriteError(w, http.StatusUnauthorized, CodeInvalidCode, "the invite link is invalid, used or expired")
			return
		}
		if err != nil {
			internalError(w, r, d, "use invite", err)
			return
		}
		if err := d.Users.AcceptInvite(r.Context(), uid, email, req.Password); err != nil {
			writeAdminError(w, r, d, "accept invite", err)
			return
		}
		record(d, r, audit.Entry{
			UserID: uid, Category: audit.CatAuth, Action: "invite_accept", TargetType: "user", TargetID: audit.ID(uid),
			Meta: map[string]any{"email": email},
		})
		a.AttemptSucceeded(ip, "invite")
		signInFirstFactor(w, r, d, uid, config.MethodPassword, email, nil, nil)
	}
}
