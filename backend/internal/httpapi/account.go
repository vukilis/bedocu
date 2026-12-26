package httpapi

import (
	"errors"
	"io"
	"math"
	"net/http"
	"path"
	"strconv"
	"time"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/users"
)

// Self-service account API (Settings): profile, password, avatar, sessions,
// account deletion and backup. Everything acts on the session's own user.

// ProfilePatch is the body of PATCH /api/v1/me; absent fields are kept.
type ProfilePatch struct {
	Username    *string `json:"username"`
	Email       *string `json:"email" doc:"Empty = none; a new address must be confirmed again"`
	DisplayName *string `json:"display_name"`
}

// PasswordChangeRequest is the body of PUT /api/v1/me/password.
type PasswordChangeRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

// DeleteAccountRequest is the body of DELETE /api/v1/me.
type DeleteAccountRequest struct {
	Password string `json:"password"`
}

func registerAccountRoutes(api *routeTable, d Deps) {
	api.handleFunc("PATCH /api/v1/me", ResMe, Self, handleUpdateProfile(d),
		doc("Change your profile", takes(ProfilePatch{}), returns(UserResponse{}), fails(CodeUsernameTaken, CodeEmailTaken),
			detail("Fields you leave out stay. A new email has to be verified again.")))
	api.handleFunc("DELETE /api/v1/me", ResMe, Self, handleDeleteAccount(d), sessionOnly())
	api.handleFunc("PUT /api/v1/me/password", ResMe, Self, handleChangePassword(d), sessionOnly(), passwordChangeOK())
	api.handleFunc("POST /api/v1/me/avatar", ResMe, Self, handleUploadAvatar(d),
		doc("Set your avatar", takesUpload("A PNG, JPEG, GIF or WebP image; it is cropped to a square"), returns(UserResponse{}), fails(CodeTooLarge, CodeUnsupportedType)))
	api.handleFunc("DELETE /api/v1/me/avatar", ResMe, Self, handleRemoveAvatar(d),
		doc("Remove your avatar", returns(UserResponse{})))
	api.handleFunc("GET /api/v1/users/{id}/avatar", ResUsers, Read, handleGetAvatar(d),
		doc("Get a user's avatar", returnsFile("image/png", "image/jpeg"), cacheable(),
			detail("404 when the user has none or shares no project with you.")))
	api.handleFunc("GET /api/v1/me/sessions", ResMe, Self, handleListMySessions(d), sessionOnly())
	api.handleFunc("DELETE /api/v1/me/sessions", ResMe, Self, handleRevokeMyOtherSessions(d), sessionOnly())
	api.handleFunc("DELETE /api/v1/me/sessions/{sid}", ResMe, Self, handleRevokeMySession(d), sessionOnly())
}

// selfResponse is the /me response after a change to the user row.
func selfResponse(cur *auth.User, u gen.User) UserResponse {
	next := *cur
	next.Username, next.Email, next.DisplayName, next.AvatarPath = u.Username, u.Email, u.DisplayName, u.AvatarPath
	next.HasPassword = u.PasswordHash != ""
	return userResponse(&next)
}

func writeSelf(w http.ResponseWriter, cur *auth.User, u gen.User) {
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusOK, selfResponse(cur, u))
}

// checkPassword verifies the current password before a sensitive change.
// ok=false means a response was written.
func checkPassword(w http.ResponseWriter, r *http.Request, d Deps, password, action string) bool {
	u := auth.UserFromContext(r.Context())
	err := d.Auth.CheckPassword(r.Context(), u.ID, d.Auth.ClientIP(r), password)
	var rl *auth.RateLimitedError
	switch {
	case err == nil:
		return true
	case errors.As(err, &rl):
		record(d, r, audit.Entry{Level: audit.Warn, Category: audit.CatAuth, Action: "password_check_rate_limited", Meta: map[string]any{"for": action}})
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(rl.RetryAfter.Seconds()))))
		WriteError(w, http.StatusTooManyRequests, CodeTooManyRequests, "too many attempts, try again later")
	case errors.Is(err, auth.ErrInvalidCredentials):
		record(d, r, audit.Entry{Level: audit.Warn, Category: audit.CatAuth, Action: "password_check_failed", Meta: map[string]any{"for": action}})
		WriteError(w, http.StatusBadRequest, CodeWrongPassword, "the current password is wrong")
	default:
		internalError(w, r, d, "check password", err)
	}
	return false
}

// PATCH /api/v1/me {"username"?, "email"?, "display_name"?}
func handleUpdateProfile(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cur := auth.UserFromContext(r.Context())
		var req ProfilePatch
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		ch, err := d.Users.UpdateProfile(r.Context(), cur.ID, users.ProfileInput{
			Username: req.Username, Email: req.Email, DisplayName: req.DisplayName,
		})
		if err != nil {
			writeAdminError(w, r, d, "update profile", err)
			return
		}
		if len(ch.Fields) > 0 {
			meta := map[string]any{"fields": ch.Fields}
			if ch.OldUsername != ch.User.Username {
				meta["old_username"], meta["new_username"] = ch.OldUsername, ch.User.Username
				record(d, r, audit.Entry{Category: audit.CatSettings, Action: "username_change", TargetType: "user", TargetID: audit.ID(cur.ID), Meta: meta})
			} else {
				record(d, r, audit.Entry{Category: audit.CatSettings, Action: "profile_update", TargetType: "user", TargetID: audit.ID(cur.ID), Meta: meta})
			}
		}
		writeSelf(w, cur, ch.User)
	}
}

// hasPassword reads whether the user has a password now (the session's
// copy may be older). ok=false means a response was written.
func hasPassword(w http.ResponseWriter, r *http.Request, d Deps, id int64) (has, ok bool) {
	u, err := d.Users.Profile(r.Context(), id)
	if err != nil {
		writeAdminError(w, r, d, "load profile", err)
		return false, false
	}
	return u.PasswordHash != "", true
}

// PUT /api/v1/me/password {"current_password","new_password"}: revokes every
// other session of the user. An account without a password sets its first
// one without current_password.
func handleChangePassword(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cur := auth.UserFromContext(r.Context())
		var req PasswordChangeRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		has, ok := hasPassword(w, r, d, cur.ID)
		if !ok || (has && !checkPassword(w, r, d, req.CurrentPassword, "password_change")) {
			return
		}
		if err := d.Users.ResetPassword(r.Context(), cur.ID, req.NewPassword, cur.SessionID, false); err != nil {
			writeAdminError(w, r, d, "change password", err)
			return
		}
		record(d, r, audit.Entry{
			Category: audit.CatSettings, Action: "password_change", TargetType: "user", TargetID: audit.ID(cur.ID),
			Meta: map[string]any{"first": !has},
		})
		w.WriteHeader(http.StatusNoContent)
	}
}

// DELETE /api/v1/me {"password"}: deletes the account (owned projects go
// to the first admin), ends the session and clears the cookie.
func handleDeleteAccount(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cur := auth.UserFromContext(r.Context())
		var req DeleteAccountRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		// An account without a password confirms with its session alone
		// (whoever holds it could set a password first anyway).
		has, ok := hasPassword(w, r, d, cur.ID)
		if !ok || (has && !checkPassword(w, r, d, req.Password, "account_delete")) {
			return
		}
		res, err := d.Users.DeleteSelf(r.Context(), cur.ID)
		if err != nil {
			writeAdminError(w, r, d, "delete account", err)
			return
		}
		record(d, r, audit.Entry{
			UserID: audit.Anonymous, Category: audit.CatSettings, Action: "account_delete",
			TargetType: "user", TargetID: audit.ID(cur.ID),
			Meta: map[string]any{
				"username": cur.Username, "projects_transferred": res.ProjectsTransferred,
				"new_owner_id": res.NewOwnerID,
			},
		})
		auth.ClearSessionCookie(w, d.Auth.Options().CookieSecure)
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
	}
}

// POST /api/v1/me/avatar: multipart/form-data with one "file" part (PNG,
// JPEG, GIF or WebP, at most uploads.max_avatar_kb). Stored as a 256×256
// square without metadata.
func handleUploadAvatar(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cur := auth.UserFromContext(r.Context())
		r.Body = http.MaxBytesReader(w, r.Body, d.Users.MaxAvatarBytes()+64<<10)
		mr, err := r.MultipartReader()
		if err != nil {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "expected multipart/form-data with a file part")
			return
		}
		for {
			part, err := mr.NextPart()
			if errors.Is(err, io.EOF) {
				WriteError(w, http.StatusBadRequest, CodeBadRequest, "missing file part")
				return
			}
			if err != nil {
				writeAvatarError(w, r, d, err)
				return
			}
			if part.FormName() != "file" {
				_ = part.Close()
				continue
			}
			u, err := d.Users.SetAvatar(r.Context(), cur.ID, part)
			_ = part.Close()
			if err != nil {
				writeAvatarError(w, r, d, err)
				return
			}
			record(d, r, audit.Entry{Category: audit.CatSettings, Action: "avatar_update", TargetType: "user", TargetID: audit.ID(cur.ID)})
			writeSelf(w, cur, u)
			return
		}
	}
}

func writeAvatarError(w http.ResponseWriter, r *http.Request, d Deps, err error) {
	var mbe *http.MaxBytesError
	switch {
	case errors.Is(err, users.ErrAvatarTooLarge), errors.As(err, &mbe):
		WriteError(w, http.StatusRequestEntityTooLarge, CodeTooLarge,
			"the image is larger than "+strconv.FormatInt(d.Users.MaxAvatarBytes()>>10, 10)+" KB")
	case errors.Is(err, users.ErrAvatarType):
		WriteError(w, http.StatusUnsupportedMediaType, CodeUnsupportedType, "use a PNG, JPEG, GIF or WebP image")
	case errors.Is(err, users.ErrAvatarInvalid):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "the image can't be read or is too large in pixels")
	default:
		writeAdminError(w, r, d, "upload avatar", err)
	}
}

// DELETE /api/v1/me/avatar: back to the generated initials avatar.
func handleRemoveAvatar(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cur := auth.UserFromContext(r.Context())
		u, err := d.Users.RemoveAvatar(r.Context(), cur.ID)
		if err != nil {
			writeAdminError(w, r, d, "remove avatar", err)
			return
		}
		if cur.AvatarPath != "" {
			record(d, r, audit.Entry{Category: audit.CatSettings, Action: "avatar_remove", TargetType: "user", TargetID: audit.ID(cur.ID)})
		}
		writeSelf(w, cur, u)
	}
}

// GET /api/v1/users/{id}/avatar: the user's own avatar, any for admins, and
// that of an active user the caller shares a readable project with (404 otherwise, and when there is no uploaded avatar). The URL carries a
// version (?v=), so the response may be cached for good.
func handleGetAvatar(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		cur := auth.UserFromContext(r.Context())
		seen, err := d.RBAC.CanSeeAvatar(r.Context(), cur, id)
		if err != nil {
			internalError(w, r, d, "avatar access", err)
			return
		}
		if !seen {
			WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
			return
		}
		u, f, err := d.Users.OpenAvatar(r.Context(), id)
		if err != nil {
			writeAdminError(w, r, d, "get avatar", err)
			return
		}
		defer func() { _ = f.Close() }()
		ct := "image/jpeg"
		if path.Ext(u.AvatarPath) == ".png" {
			ct = "image/png"
		}
		h := w.Header()
		h.Set("Content-Type", ct)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "private, max-age=31536000, immutable")
		http.ServeContent(w, r, "", time.UnixMilli(u.UpdatedAt), f)
	}
}

// SessionResponse is one session (settings and admin panel).
// Keep in sync with Session in frontend/src/lib/api/types.ts.
type SessionResponse struct {
	ID         int64  `json:"id"`
	OS         string `json:"os"`
	Browser    string `json:"browser"`
	IP         string `json:"ip"`
	Location   string `json:"location"`
	UserAgent  string `json:"user_agent"`
	Method     string `json:"method"` // sign-in method: password|email_code|magic_link|passkey|sso
	CreatedAt  int64  `json:"created_at"`
	LastSeenAt int64  `json:"last_seen_at"`
	ExpiresAt  int64  `json:"expires_at"`
	Current    bool   `json:"current"` // the session making this request
}

func sessionResponses(list []users.Session, current int64) []SessionResponse {
	items := make([]SessionResponse, len(list))
	for i, s := range list {
		items[i] = SessionResponse{
			ID: s.ID, OS: s.Os, Browser: s.Browser, IP: s.Ip, Location: s.Location, UserAgent: s.UserAgent,
			Method: s.Method, CreatedAt: s.CreatedAt, LastSeenAt: s.LastSeenAt, ExpiresAt: s.ExpiresAt, Current: s.ID == current,
		}
	}
	return items
}

// GET /api/v1/me/sessions
func handleListMySessions(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cur := auth.UserFromContext(r.Context())
		list, err := d.Users.Sessions(r.Context(), cur.ID)
		if err != nil {
			writeAdminError(w, r, d, "list sessions", err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, map[string]any{"items": sessionResponses(list, cur.SessionID)})
	}
}

// DELETE /api/v1/me/sessions: revoke every session except the current one.
func handleRevokeMyOtherSessions(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cur := auth.UserFromContext(r.Context())
		n, err := d.Users.RevokeSessions(r.Context(), cur.ID, cur.SessionID)
		if err != nil {
			writeAdminError(w, r, d, "revoke sessions", err)
			return
		}
		if n > 0 {
			record(d, r, audit.Entry{Category: audit.CatSession, Action: "revoke_others", Meta: map[string]any{"count": n}})
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, map[string]int64{"revoked": n})
	}
}

// DELETE /api/v1/me/sessions/{sid}: revoke one other session (the current
// one ends with logout).
func handleRevokeMySession(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cur := auth.UserFromContext(r.Context())
		sid, err := strconv.ParseInt(r.PathValue("sid"), 10, 64)
		if err != nil || sid <= 0 {
			WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
			return
		}
		if sid == cur.SessionID {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "this is your current session: log out instead")
			return
		}
		if err := d.Users.RevokeSession(r.Context(), cur.ID, sid); err != nil {
			writeAdminError(w, r, d, "revoke session", err)
			return
		}
		record(d, r, audit.Entry{Category: audit.CatSession, Action: "revoke", TargetType: "session", TargetID: audit.ID(sid)})
		w.WriteHeader(http.StatusNoContent)
	}
}

// ---------------------------------------------------------------- backup

func registerBackupRoutes(api *routeTable, d Deps) {
	api.handleFunc("GET /api/v1/me/backup", ResMe, Self, handleBackup(d), alsoScope(auth.ReadScope(string(ResDocuments))),
		doc("Download a backup", returnsFile("application/zip"),
			detail("A zip with every document you can read as Markdown, the attachments of those projects and a manifest.")))
	api.handleFunc("POST /api/v1/me/backup/import", ResMe, Self, handleBackupImport(d), alsoScope(auth.WriteScope(string(ResDocuments))),
		doc("Import a backup", takesRaw("application/zip", "A backup zip, or any zip with Markdown files in folders"), returns(ImportResponse{}), fails(CodeTooLarge),
			queryOf("conflict", "skip,overwrite,copy", "What to do with a document that exists (default `skip`)"),
			detail("Folders become projects you own, or go into a project you can write with the same name. Files that can't be imported are listed in `issues`.")))
}

// backupFileDeadline is how long writing one file of the backup may take;
// the response's write deadline is pushed forward before each file.
const backupFileDeadline = 2 * time.Minute

// GET /api/v1/me/backup: streams a zip of every document the user can read
// plus those projects' attachments (see notes.WriteBackup).
func handleBackup(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		// Content only: projects with nothing readable are left out, and the
		// notes of the others are filtered per location in SQL.
		readable, err := d.RBAC.Readable(r.Context(), u)
		if err != nil {
			internalError(w, r, d, "backup: readable projects", err)
			return
		}
		cats := make([]notes.BackupProject, len(readable))
		for i, c := range readable {
			cats[i] = notes.BackupProject{ID: c.ID, Name: c.Name, Slug: c.Slug, NoTemplates: !c.CanRead}
			if !c.CanRename { // not owner or admin: per-location rule
				cats[i].ReadAs = u.ID
			}
		}
		h := w.Header()
		h.Set("Content-Type", "application/zip")
		h.Set("Content-Disposition", `attachment; filename="bedocu-backup-`+time.Now().UTC().Format("2006-01-02")+`.zip"`)
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		rc := http.NewResponseController(w)
		st, err := d.Notes.WriteBackup(r.Context(), w, cats, func() {
			_ = rc.SetWriteDeadline(time.Now().Add(backupFileDeadline))
		})
		meta := map[string]any{"projects": len(cats), "documents": st.Documents, "attachments": st.Attachments, "templates": st.Templates, "skipped": st.Skipped}
		if err != nil {
			// Headers are gone: the client sees a truncated download.
			d.Logger.ErrorContext(r.Context(), "backup", "err", err)
			meta["error"] = "interrupted"
			record(d, r, audit.Entry{Level: audit.Error, Category: audit.CatDocument, Action: "backup_download", Meta: meta})
			return
		}
		record(d, r, audit.Entry{Category: audit.CatDocument, Action: "backup_download", Meta: meta})
	}
}
