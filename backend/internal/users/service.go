// Package users implements user management for the admin panel: create,
// roles, disable/enable, password reset, delete and session revocation.
//
// Invariant: at least one active (not disabled) admin always exists. Every
// operation that could remove the last one (delete, disable, dropping the
// admin role) checks it inside the same write transaction (BEGIN IMMEDIATE),
// so two concurrent requests can't both pass the check.
package users

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/rbac"
)

// Limits.
const (
	MinUsernameLen    = 2
	MaxUsernameLen    = 32
	MaxEmailLen       = 254
	MaxDisplayNameLen = 100
	MaxPageSize       = 100
)

var (
	// ErrNotFound: no user with that id.
	ErrNotFound = errors.New("user not found")
	// ErrUsernameTaken: the username is in use (case-insensitive).
	ErrUsernameTaken = errors.New("username taken")
	// ErrEmailTaken: another user has this email (case-insensitive).
	ErrEmailTaken = errors.New("email taken")
	// ErrLastAdmin: the operation would leave no active admin.
	ErrLastAdmin = errors.New("last admin")
	// ErrSelf: admins can't disable or delete their own account from the admin panel.
	ErrSelf = errors.New("not allowed on your own account")
	// ErrUnknownRole: a role id in the request does not exist.
	ErrUnknownRole = errors.New("unknown role")
	// ErrSessionNotFound: no such session for that user.
	ErrSessionNotFound = errors.New("session not found")
)

// InvalidError is a validation failure; Msg is safe to show to the user.
type InvalidError struct{ Msg string }

func (e *InvalidError) Error() string { return e.Msg }

func invalid(format string, args ...any) error {
	return &InvalidError{Msg: fmt.Sprintf(format, args...)}
}

// RoleRef is a role assigned to a user.
type RoleRef struct {
	ID   int64
	Name string
}

// User is a user as the admin panel sees it.
type User struct {
	ID              int64
	Username        string
	Email           string
	EmailVerifiedAt *int64 // nil = not verified
	DisplayName     string
	Roles           []RoleRef // sorted by name
	DisabledAt      *int64
	CreatedAt       int64
	LastLoginAt     int64 // 0 = never signed in
	SessionCount    int64
	ProjectCount    int64 // owned projects
	AttachmentCount int64 // attachments the user uploaded
	AttachmentBytes int64 // their total size
	// HasPassword: the account has a password (v6.0.0).
	HasPassword bool
	// MustChangePassword: an admin asked for a new password (stored flag;
	// it only applies while HasPassword).
	MustChangePassword bool
}

// IsAdmin reports whether the user has the built-in admin role.
func (u User) IsAdmin() bool {
	return slices.ContainsFunc(u.Roles, func(r RoleRef) bool { return r.ID == rbac.AdminRoleID })
}

// Config holds the dependencies of a Service.
type Config struct {
	DB                *db.DB
	Hasher            *auth.Hasher
	Notes             *notes.Service // project lock for ownership transfer on delete
	PasswordMinLength int
	// Avatars stores uploaded avatars; nil disables SetAvatar.
	Avatars *AvatarStore
	// MaxAvatarBytes is the upload limit for avatars (uploads.max_avatar_kb).
	MaxAvatarBytes int64
	// RemoveBrandLogo deletes a personal logo file (user_preferences.
	// brand_logo) after its user is deleted; nil = leave it.
	RemoveBrandLogo func(name string)
	Logger          *slog.Logger     // nil: slog.Default()
	Now             func() time.Time // nil: time.Now
}

// Service implements user management.
type Service struct {
	db        *db.DB
	hasher    *auth.Hasher
	notes     *notes.Service
	minPw     int
	avatars   *AvatarStore
	maxAvatar int64
	rmLogo    func(name string)
	logger    *slog.Logger
	now       func() time.Time
}

// NewService returns a Service.
func NewService(c Config) *Service {
	s := &Service{
		db: c.DB, hasher: c.Hasher, notes: c.Notes, minPw: c.PasswordMinLength,
		avatars: c.Avatars, maxAvatar: c.MaxAvatarBytes, rmLogo: c.RemoveBrandLogo, logger: c.Logger, now: c.Now,
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.logger == nil {
		s.logger = slog.Default()
	}
	if s.maxAvatar <= 0 {
		s.maxAvatar = 1 << 20
	}
	return s
}

// PasswordMinLength is the configured minimum password length.
func (s *Service) PasswordMinLength() int { return s.minPw }

func toUser(r gen.ListUsersAdminRow) User {
	u := User{
		ID: r.ID, Username: r.Username, Email: r.Email, EmailVerifiedAt: r.EmailVerifiedAt, DisplayName: r.DisplayName,
		DisabledAt: r.DisabledAt, CreatedAt: r.CreatedAt, LastLoginAt: r.LastLoginAt,
		SessionCount: r.SessionCount, ProjectCount: r.ProjectCount, Roles: []RoleRef{},
		AttachmentCount: r.AttachmentsCount, AttachmentBytes: r.AttachmentsBytes,
		HasPassword: r.HasPassword, MustChangePassword: r.MustChangePassword,
	}
	if r.Roles != "" {
		for p := range strings.SplitSeq(r.Roles, "\x1f") {
			idStr, name, ok := strings.Cut(p, "\x1e")
			id, err := strconv.ParseInt(idStr, 10, 64)
			if !ok || err != nil {
				continue
			}
			u.Roles = append(u.Roles, RoleRef{ID: id, Name: name})
		}
		slices.SortFunc(u.Roles, func(a, b RoleRef) int { return strings.Compare(a.Name, b.Name) })
	}
	return u
}

// ListFilter narrows the admin user list (v6.0.0); zero values = any.
type ListFilter struct {
	Q         string // substring of username, display name or email (case-insensitive)
	Status    string // "" | "active" | "disabled"
	RoleID    int64
	GroupID   int64
	TOTP      string // "" | "on" | "off"
	LastLogin string // "" | "never" | "before" (signed in before LoginBefore)
	// LoginBefore is a unix-ms time, used with LastLogin "before".
	LoginBefore int64
}

// Validate checks the enumerated fields. Errors: *InvalidError.
func (f ListFilter) Validate() error {
	switch {
	case !slices.Contains([]string{"", "active", "disabled"}, f.Status):
		return invalid("status must be active or disabled")
	case !slices.Contains([]string{"", "on", "off"}, f.TOTP):
		return invalid("totp must be on or off")
	case !slices.Contains([]string{"", "never", "before"}, f.LastLogin):
		return invalid("last_login must be never or before")
	case f.LastLogin == "before" && f.LoginBefore <= 0:
		return invalid("login_before is required with last_login=before")
	case utf8.RuneCountInString(f.Q) > MaxEmailLen:
		return invalid("q is too long")
	case f.RoleID < 0 || f.GroupID < 0:
		return invalid("role_id and group_id must be positive")
	}
	return nil
}

// List returns up to limit users with id > afterID matching f, ordered by
// id, and the cursor of the next page ("" = last page).
func (s *Service) List(ctx context.Context, cursor string, limit int, f ListFilter) ([]User, string, error) {
	f.Q = strings.TrimSpace(f.Q)
	if err := f.Validate(); err != nil {
		return nil, "", err
	}
	var afterID int64
	if cursor != "" {
		n, err := strconv.ParseInt(cursor, 10, 64)
		if err != nil || n < 0 {
			return nil, "", invalid("invalid cursor")
		}
		afterID = n
	}
	limit = min(max(limit, 1), MaxPageSize)
	rows, err := s.db.Read.ListUsersAdmin(ctx, gen.ListUsersAdminParams{
		AfterID: afterID, Lim: int64(limit) + 1, Q: f.Q, Status: f.Status, RoleID: f.RoleID, GroupID: f.GroupID,
		Totp: f.TOTP, LastLogin: f.LastLogin, LoginBefore: f.LoginBefore,
	})
	if err != nil {
		return nil, "", fmt.Errorf("users: list: %w", err)
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		next = strconv.FormatInt(rows[len(rows)-1].ID, 10)
	}
	out := make([]User, len(rows))
	for i, r := range rows {
		out[i] = toUser(r)
	}
	return out, next, nil
}

// Get returns one user. Errors: ErrNotFound.
func (s *Service) Get(ctx context.Context, id int64) (User, error) {
	return get(ctx, s.db.Read, id)
}

func get(ctx context.Context, q gen.Querier, id int64) (User, error) {
	if id <= 0 {
		return User{}, ErrNotFound
	}
	rows, err := q.ListUsersAdmin(ctx, gen.ListUsersAdminParams{OnlyID: id, Lim: 1})
	if err != nil {
		return User{}, fmt.Errorf("users: get: %w", err)
	}
	if len(rows) == 0 {
		return User{}, ErrNotFound
	}
	return toUser(rows[0]), nil
}

// CreateInput is the input of Create.
type CreateInput struct {
	Username    string
	Email       string
	DisplayName string // "" = username
	Password    string // temporary password, told to the user out of band
	RoleIDs     []int64
	// NoPassword creates the account without a password (Password is
	// ignored): it signs in by email code or a linked identity until the
	// user sets one.
	NoPassword bool
	// Identity, when set, is linked to the new account in the same
	// transaction.
	Identity *IdentityInput
	// MustChangePassword makes the user replace the temporary password at
	// the first sign-in (ignored with NoPassword).
	MustChangePassword bool
}

// IdentityInput is an external account to link to a new user.
type IdentityInput struct {
	Provider string
	Subject  string
	Email    string
}

// ValidateUsername checks a username: MinUsernameLen..MaxUsernameLen
// letters, digits, '.', '_' or '-'.
func ValidateUsername(name string) error {
	n := utf8.RuneCountInString(name)
	if n < MinUsernameLen || n > MaxUsernameLen {
		return invalid("username must be %d to %d characters", MinUsernameLen, MaxUsernameLen)
	}
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '.' && r != '_' && r != '-' {
			return invalid("username may contain only letters, digits, '.', '_' and '-'")
		}
	}
	return nil
}

func validateEmail(email string) error {
	if email == "" {
		return nil
	}
	local, domain, ok := strings.Cut(email, "@")
	if len(email) > MaxEmailLen || !ok || local == "" || domain == "" || strings.ContainsAny(email, " \t\r\n<>") ||
		strings.Contains(domain, "@") {
		return invalid("email address is not valid")
	}
	return nil
}

func (s *Service) validatePassword(pw string) error {
	switch err := auth.ValidatePassword(pw, s.minPw); {
	case errors.Is(err, auth.ErrPasswordTooShort):
		return invalid("password must be at least %d characters", s.minPw)
	case errors.Is(err, auth.ErrPasswordTooLong):
		return invalid("password is too long")
	case err != nil:
		return invalid("%s", err.Error())
	}
	return nil
}

// Create creates a user with a temporary password. Without any role the
// built-in user role is assigned. An email an admin sets counts as verified
// (decided 2026-12-13). Errors: *InvalidError, ErrUsernameTaken, ErrEmailTaken,
// ErrUnknownRole.
func (s *Service) Create(ctx context.Context, in CreateInput) (User, error) {
	in.Username = strings.TrimSpace(in.Username)
	in.Email = strings.TrimSpace(in.Email)
	in.DisplayName = strings.TrimSpace(in.DisplayName)
	if err := ValidateUsername(in.Username); err != nil {
		return User{}, err
	}
	if err := validateEmail(in.Email); err != nil {
		return User{}, err
	}
	if utf8.RuneCountInString(in.DisplayName) > MaxDisplayNameLen ||
		strings.IndexFunc(in.DisplayName, unicode.IsControl) >= 0 {
		return User{}, invalid("display name is too long or contains control characters")
	}
	if in.DisplayName == "" {
		in.DisplayName = in.Username
	}
	roleIDs := uniqueIDs(in.RoleIDs)
	if len(roleIDs) == 0 {
		roleIDs = []int64{rbac.UserRoleID}
	}
	hash := "" // no password: password sign-in always fails
	if !in.NoPassword {
		if err := s.validatePassword(in.Password); err != nil {
			return User{}, err
		}
		var err error
		if hash, err = s.hasher.Hash(in.Password); err != nil { // slow: before taking the write lock
			return User{}, fmt.Errorf("users: create: %w", err)
		}
	}
	var id int64
	err := s.db.WithTx(ctx, func(q gen.Querier) error {
		taken, err := q.UsernameTaken(ctx, in.Username)
		if err != nil {
			return fmt.Errorf("check username: %w", err)
		}
		if taken {
			return ErrUsernameTaken
		}
		if err := checkEmailFree(ctx, q, in.Email, 0); err != nil {
			return err
		}
		now := s.now().UnixMilli()
		u, err := q.CreateUser(ctx, gen.CreateUserParams{
			Username: in.Username, Email: in.Email, DisplayName: in.DisplayName,
			PasswordHash: hash, Now: now,
		})
		if err != nil {
			return fmt.Errorf("create user: %w", err)
		}
		id = u.ID
		if in.Email != "" {
			if err := q.SetUserEmail(ctx, gen.SetUserEmailParams{Email: in.Email, VerifiedAt: &now, Now: now, ID: id}); err != nil {
				return fmt.Errorf("verify email: %w", err)
			}
		}
		if in.MustChangePassword && !in.NoPassword {
			if err := q.SetUserMustChangePassword(ctx, gen.SetUserMustChangePasswordParams{MustChangePassword: true, Now: now, ID: id}); err != nil {
				return fmt.Errorf("must change password: %w", err)
			}
		}
		if in.Identity != nil {
			err := q.CreateUserIdentity(ctx, gen.CreateUserIdentityParams{
				UserID: id, Provider: in.Identity.Provider, Subject: in.Identity.Subject, Email: in.Identity.Email, Now: now,
			})
			if db.IsUniqueViolation(err) {
				return auth.ErrIdentityTaken
			}
			if err != nil {
				return fmt.Errorf("link identity: %w", err)
			}
		}
		return assignRoles(ctx, q, u.ID, roleIDs)
	})
	if err != nil {
		return User{}, fmt.Errorf("users: create: %w", err)
	}
	return s.Get(ctx, id)
}

// checkEmailFree returns ErrEmailTaken when another user than id (0 = any)
// has the address.
func checkEmailFree(ctx context.Context, q gen.Querier, email string, id int64) error {
	if email == "" {
		return nil
	}
	taken, err := q.EmailTakenByOther(ctx, gen.EmailTakenByOtherParams{Email: email, ID: id})
	if err != nil {
		return fmt.Errorf("check email: %w", err)
	}
	if taken {
		return ErrEmailTaken
	}
	return nil
}

// AdminUpdateInput is what an admin may change on another user's account;
// nil = keep.
type AdminUpdateInput struct {
	Email       *string
	DisplayName *string // "" = the username
	// EmailVerified marks the address verified or not by hand (v6.0.0);
	// applied after Email.
	EmailVerified *bool
	// MustChangePassword sets or clears the flag; true needs a password.
	MustChangePassword *bool
}

// AdminUpdate sets a user's email, display name, email verification and
// must-change-password flag. An email set by an admin counts as verified;
// "" removes it. Returns the changed field names ("email", "display_name",
// "email_verified", "must_change_password").
// Errors: *InvalidError, ErrEmailTaken, ErrNotFound.
func (s *Service) AdminUpdate(ctx context.Context, id int64, in AdminUpdateInput) (User, []string, error) {
	var changed []string
	err := s.db.WithTx(ctx, func(q gen.Querier) error {
		u, err := requireUser(ctx, q, id)
		if err != nil {
			return err
		}
		now := s.now().UnixMilli()
		if in.Email != nil {
			email := strings.TrimSpace(*in.Email)
			if err := validateEmail(email); err != nil {
				return err
			}
			if email != u.Email || (email != "" && u.EmailVerifiedAt == nil) {
				if err := checkEmailFree(ctx, q, email, id); err != nil {
					return err
				}
				var verified *int64
				if email != "" {
					verified = &now
				}
				if err := q.SetUserEmail(ctx, gen.SetUserEmailParams{Email: email, VerifiedAt: verified, Now: now, ID: id}); err != nil {
					return fmt.Errorf("set email: %w", err)
				}
				if email != u.Email {
					changed = append(changed, "email")
				}
				u.Email = email
				u.EmailVerifiedAt = verified
			}
		}
		if in.EmailVerified != nil && *in.EmailVerified != (u.EmailVerifiedAt != nil) {
			if u.Email == "" {
				return invalid("the user has no email to verify")
			}
			var verified *int64
			if *in.EmailVerified {
				verified = &now
			}
			if err := q.SetUserEmail(ctx, gen.SetUserEmailParams{Email: u.Email, VerifiedAt: verified, Now: now, ID: id}); err != nil {
				return fmt.Errorf("set email verification: %w", err)
			}
			changed = append(changed, "email_verified")
		}
		if in.MustChangePassword != nil && *in.MustChangePassword && u.PasswordHash == "" {
			return invalid("the user has no password to change")
		}
		if in.MustChangePassword != nil && *in.MustChangePassword != u.MustChangePassword {
			if err := q.SetUserMustChangePassword(ctx, gen.SetUserMustChangePasswordParams{
				MustChangePassword: *in.MustChangePassword, Now: now, ID: id,
			}); err != nil {
				return fmt.Errorf("set must change password: %w", err)
			}
			changed = append(changed, "must_change_password")
		}
		if in.DisplayName != nil {
			display := strings.TrimSpace(*in.DisplayName)
			if err := validateDisplayName(display); err != nil {
				return err
			}
			if display == "" {
				display = u.Username
			}
			if display != u.DisplayName {
				if err := q.SetUserDisplayName(ctx, gen.SetUserDisplayNameParams{DisplayName: display, Now: now, ID: id}); err != nil {
					return fmt.Errorf("set display name: %w", err)
				}
				changed = append(changed, "display_name")
			}
		}
		return nil
	})
	if err != nil {
		return User{}, nil, fmt.Errorf("users: admin update: %w", err)
	}
	u, err := s.Get(ctx, id)
	return u, changed, err
}

func uniqueIDs(ids []int64) []int64 {
	out := slices.Clone(ids)
	slices.Sort(out)
	return slices.Compact(out)
}

func assignRoles(ctx context.Context, q gen.Querier, userID int64, roleIDs []int64) error {
	for _, rid := range roleIDs {
		if _, err := q.GetRole(ctx, rid); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrUnknownRole
			}
			return fmt.Errorf("get role: %w", err)
		}
		if err := q.AddUserRole(ctx, gen.AddUserRoleParams{UserID: userID, RoleID: rid}); err != nil {
			return fmt.Errorf("add role: %w", err)
		}
	}
	return nil
}

// guardLastAdmin returns ErrLastAdmin when id is an active admin and no other
// active admin exists. Runs inside the caller's write transaction.
func guardLastAdmin(ctx context.Context, q gen.Querier, id int64) error {
	active, err := q.IsActiveAdmin(ctx, id)
	if err != nil {
		return fmt.Errorf("check admin: %w", err)
	}
	if !active {
		return nil
	}
	others, err := q.CountActiveAdminsExcept(ctx, id)
	if err != nil {
		return fmt.Errorf("count admins: %w", err)
	}
	if others == 0 {
		return ErrLastAdmin
	}
	return nil
}

func requireUser(ctx context.Context, q gen.Querier, id int64) (gen.User, error) {
	u, err := q.GetUserByID(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return gen.User{}, ErrNotFound
	}
	if err != nil {
		return gen.User{}, fmt.Errorf("get user: %w", err)
	}
	return u, nil
}

// SetRoles replaces the user's roles. Removing the admin role from the last
// active admin fails with ErrLastAdmin. Errors: ErrNotFound, ErrUnknownRole,
// ErrLastAdmin.
func (s *Service) SetRoles(ctx context.Context, id int64, roleIDs []int64) (User, error) {
	roleIDs = uniqueIDs(roleIDs)
	err := s.db.WithTx(ctx, func(q gen.Querier) error {
		if _, err := requireUser(ctx, q, id); err != nil {
			return err
		}
		if !slices.Contains(roleIDs, rbac.AdminRoleID) {
			if err := guardLastAdmin(ctx, q, id); err != nil {
				return err
			}
		}
		if err := q.DeleteUserRoles(ctx, id); err != nil {
			return fmt.Errorf("clear roles: %w", err)
		}
		return assignRoles(ctx, q, id, roleIDs)
	})
	if err != nil {
		return User{}, fmt.Errorf("users: set roles: %w", err)
	}
	return s.Get(ctx, id)
}

// SetDisabled disables or enables user id. Disabling revokes all of the
// user's sessions, API keys and OAuth app authorizations in the same
// transaction (and login refuses disabled accounts). actorID can't disable
// themselves. Errors: ErrNotFound, ErrSelf, ErrLastAdmin.
func (s *Service) SetDisabled(ctx context.Context, actorID, id int64, disabled bool) (User, error) {
	if disabled && actorID == id {
		return User{}, ErrSelf
	}
	now := s.now().UnixMilli()
	err := s.db.WithTx(ctx, func(q gen.Querier) error {
		if _, err := requireUser(ctx, q, id); err != nil {
			return err
		}
		if !disabled {
			return q.EnableUser(ctx, gen.EnableUserParams{Now: now, ID: id})
		}
		if err := guardLastAdmin(ctx, q, id); err != nil {
			return err
		}
		if _, err := q.DisableUser(ctx, gen.DisableUserParams{Now: &now, ID: id}); err != nil {
			return fmt.Errorf("disable: %w", err)
		}
		if _, err := q.DeleteUserSessions(ctx, id); err != nil {
			return fmt.Errorf("revoke sessions: %w", err)
		}
		if _, err := q.RevokeUserAPIKeys(ctx, gen.RevokeUserAPIKeysParams{Now: &now, UserID: id}); err != nil {
			return fmt.Errorf("revoke api keys: %w", err)
		}
		if _, err := q.DeleteUserOAuthGrants(ctx, id); err != nil {
			return fmt.Errorf("revoke oauth grants: %w", err)
		}
		return nil
	})
	if err != nil {
		return User{}, fmt.Errorf("users: set disabled: %w", err)
	}
	return s.Get(ctx, id)
}

// ResetPassword sets a new password and revokes the user's sessions,
// except keepSessionID (the admin's own session when resetting their own
// password, or the user's current one on a self-service change; 0 = revoke
// all). mustChange sets users.must_change_password (an admin's temporary
// password) or clears it (the user's own change). Errors: *InvalidError,
// ErrNotFound.
func (s *Service) ResetPassword(ctx context.Context, id int64, password string, keepSessionID int64, mustChange bool) error {
	if err := s.validatePassword(password); err != nil {
		return err
	}
	if _, err := requireUser(ctx, s.db.Read, id); err != nil {
		return err
	}
	hash, err := s.hasher.Hash(password)
	if err != nil {
		return fmt.Errorf("users: reset password: %w", err)
	}
	now := s.now().UnixMilli()
	err = s.db.WithTx(ctx, func(q gen.Querier) error {
		if _, err := requireUser(ctx, q, id); err != nil {
			return err
		}
		if err := q.SetUserPassword(ctx, gen.SetUserPasswordParams{PasswordHash: hash, Now: now, ID: id}); err != nil {
			return fmt.Errorf("set password: %w", err)
		}
		if err := q.SetUserMustChangePassword(ctx, gen.SetUserMustChangePasswordParams{MustChangePassword: mustChange, Now: now, ID: id}); err != nil {
			return fmt.Errorf("must change password: %w", err)
		}
		if _, err := q.DeleteUserSessionsExcept(ctx, gen.DeleteUserSessionsExceptParams{UserID: id, KeepID: keepSessionID}); err != nil {
			return fmt.Errorf("revoke sessions: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("users: reset password: %w", err)
	}
	return nil
}

// DeleteResult reports what Delete did.
type DeleteResult struct {
	ProjectsTransferred int
	NewOwnerID          int64 // 0 when no projects were transferred
}

// Delete deletes user id. Their projects are transferred to the first
// admin (see notes.TransferOwnedProjects for name collisions); documents,
// versions and attachments stay with the user reference set to NULL, which
// the UI shows as "deleted user". Sessions, roles and preferences go with the
// row. actorID can't delete themselves here (that is Settings → Delete
// account). Errors: ErrNotFound, ErrSelf, ErrLastAdmin.
func (s *Service) Delete(ctx context.Context, actorID, id int64) (DeleteResult, error) {
	if actorID == id {
		return DeleteResult{}, ErrSelf
	}
	return s.deleteUser(ctx, id)
}

func (s *Service) deleteUser(ctx context.Context, id int64) (DeleteResult, error) {
	var res DeleteResult
	var avatar, logo string
	err := s.notes.WithProjectLock(func() error {
		return s.db.WithTx(ctx, func(q gen.Querier) error {
			u, err := requireUser(ctx, q, id)
			if err != nil {
				return err
			}
			avatar = u.AvatarPath
			switch p, err := q.GetUserPreferences(ctx, id); {
			case err == nil && p.BrandLogo != nil:
				logo = *p.BrandLogo
			case err != nil && !errors.Is(err, sql.ErrNoRows):
				return fmt.Errorf("read preferences: %w", err)
			}
			if err := guardLastAdmin(ctx, q, id); err != nil {
				return err
			}
			owned, err := q.ListOwnedProjects(ctx, id)
			if err != nil {
				return fmt.Errorf("list projects: %w", err)
			}
			if len(owned) > 0 {
				to, err := q.FirstAdminIDExcept(ctx, id)
				if err != nil {
					// Unreachable while the last-admin guard holds.
					return fmt.Errorf("find admin for projects: %w", err)
				}
				n, err := notes.TransferOwnedProjects(ctx, q, id, to, u.Username, s.now().UnixMilli())
				if err != nil {
					return err
				}
				res = DeleteResult{ProjectsTransferred: n, NewOwnerID: to}
			}
			if _, err := q.DeleteUser(ctx, id); err != nil {
				return fmt.Errorf("delete user: %w", err)
			}
			return nil
		})
	})
	if err != nil {
		return DeleteResult{}, fmt.Errorf("users: delete: %w", err)
	}
	s.removeAvatarFile(ctx, avatar)
	if logo != "" && s.rmLogo != nil {
		s.rmLogo(logo)
	}
	return res, nil
}

// Session is a live session of a user.
type Session = gen.ListUserSessionsRow

// Sessions lists the user's live sessions, most recently active first.
// Errors: ErrNotFound.
func (s *Service) Sessions(ctx context.Context, id int64) ([]Session, error) {
	if _, err := requireUser(ctx, s.db.Read, id); err != nil {
		return nil, err
	}
	rows, err := s.db.Read.ListUserSessions(ctx, gen.ListUserSessionsParams{UserID: id, Now: s.now().UnixMilli()})
	if err != nil {
		return nil, fmt.Errorf("users: sessions: %w", err)
	}
	return rows, nil
}

// RevokeSession deletes one session of user id. Errors: ErrSessionNotFound.
func (s *Service) RevokeSession(ctx context.Context, id, sessionID int64) error {
	n, err := s.db.Write.DeleteUserSession(ctx, gen.DeleteUserSessionParams{ID: sessionID, UserID: id})
	if err != nil {
		return fmt.Errorf("users: revoke session: %w", err)
	}
	if n == 0 {
		return ErrSessionNotFound
	}
	return nil
}

// RevokeSessions deletes every session of user id except keepSessionID
// (0 = all) and returns how many were deleted. Errors: ErrNotFound.
func (s *Service) RevokeSessions(ctx context.Context, id, keepSessionID int64) (int64, error) {
	if _, err := requireUser(ctx, s.db.Read, id); err != nil {
		return 0, err
	}
	n, err := s.db.Write.DeleteUserSessionsExcept(ctx, gen.DeleteUserSessionsExceptParams{UserID: id, KeepID: keepSessionID})
	if err != nil {
		return 0, fmt.Errorf("users: revoke sessions: %w", err)
	}
	return n, nil
}
