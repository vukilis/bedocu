package users

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/notes"
)

// Admin user management added in v6.0.0: bulk role changes, the user
// detail sheet, the delete preview and invites.

// ValidatePassword checks a new password against the configured rules.
// Errors: *InvalidError.
func (s *Service) ValidatePassword(pw string) error { return s.validatePassword(pw) }

// AddRole gives user id the role; changed is false when they had it.
// Errors: ErrNotFound, ErrUnknownRole.
func (s *Service) AddRole(ctx context.Context, id, roleID int64) (User, bool, error) {
	u, err := s.Get(ctx, id)
	if err != nil {
		return User{}, false, err
	}
	ids := roleIDs(u)
	if slices.Contains(ids, roleID) {
		return u, false, nil
	}
	u, err = s.SetRoles(ctx, id, append(ids, roleID))
	return u, err == nil, err
}

// RemoveRole takes the role from user id; changed is false when they
// didn't have it. Taking the admin role from the last active admin fails.
// A user left without roles gets nothing back (unlike Create). Errors:
// ErrNotFound, ErrLastAdmin.
func (s *Service) RemoveRole(ctx context.Context, id, roleID int64) (User, bool, error) {
	u, err := s.Get(ctx, id)
	if err != nil {
		return User{}, false, err
	}
	ids := roleIDs(u)
	if !slices.Contains(ids, roleID) {
		return u, false, nil
	}
	u, err = s.SetRoles(ctx, id, slices.DeleteFunc(ids, func(r int64) bool { return r == roleID }))
	return u, err == nil, err
}

func roleIDs(u User) []int64 {
	out := make([]int64, len(u.Roles))
	for i, r := range u.Roles {
		out[i] = r.ID
	}
	return out
}

// GroupRef is a group a user belongs to.
type GroupRef struct {
	ID     int64
	Name   string
	Source string // "" = added by an admin, "sso:<id>" = SSO group sync
}

// ProjectRef is a project a user owns.
type ProjectRef struct {
	ID   int64
	Name string
	Slug string
}

// Detail is what the admin user detail sheet shows besides the user row.
type Detail struct {
	Groups   []GroupRef
	Projects []ProjectRef // owned
	Passkeys int64
}

// Detail returns a user's groups, owned projects and passkey count.
// Errors: ErrNotFound.
func (s *Service) Detail(ctx context.Context, id int64) (Detail, error) {
	if _, err := requireUser(ctx, s.db.Read, id); err != nil {
		return Detail{}, err
	}
	groups, err := s.db.Read.ListUserGroupMemberships(ctx, id)
	if err != nil {
		return Detail{}, fmt.Errorf("users: groups: %w", err)
	}
	projects, err := s.db.Read.ListOwnedProjects(ctx, id)
	if err != nil {
		return Detail{}, fmt.Errorf("users: projects: %w", err)
	}
	passkeys, err := s.db.Read.CountUserPasskeys(ctx, id)
	if err != nil {
		return Detail{}, fmt.Errorf("users: passkeys: %w", err)
	}
	out := Detail{Groups: make([]GroupRef, len(groups)), Projects: make([]ProjectRef, len(projects)), Passkeys: passkeys}
	for i, g := range groups {
		out.Groups[i] = GroupRef{ID: g.GroupID, Name: g.GroupName, Source: g.Source}
	}
	slices.SortFunc(out.Groups, func(a, b GroupRef) int { return compareFold(a.Name, b.Name) })
	for i, p := range projects {
		out.Projects[i] = ProjectRef{ID: p.ID, Name: p.Name, Slug: p.Slug}
	}
	slices.SortFunc(out.Projects, func(a, b ProjectRef) int { return compareFold(a.Name, b.Name) })
	return out, nil
}

// DeletePreview is what Delete would do to a user's projects.
type DeletePreview struct {
	// NewOwnerID / NewOwnerName: the admin who would get the projects
	// (0 / "" when the user owns none).
	NewOwnerID   int64
	NewOwnerName string
	Projects     []notes.TransferPlan
}

// PreviewDelete answers which projects deleting user id moves to the first
// admin and the names they get (the rule of Delete), without writing. The
// self and last-admin rules are not checked here. Errors: ErrNotFound.
func (s *Service) PreviewDelete(ctx context.Context, id int64) (DeletePreview, error) {
	u, err := requireUser(ctx, s.db.Read, id)
	if err != nil {
		return DeletePreview{}, err
	}
	out := DeletePreview{Projects: []notes.TransferPlan{}}
	to, err := s.db.Read.FirstAdminIDExcept(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil // the last admin: Delete refuses anyway
	}
	if err != nil {
		return DeletePreview{}, fmt.Errorf("users: delete preview: %w", err)
	}
	plan, err := notes.PlanOwnedProjectsTransfer(ctx, s.db.Read, id, to, u.Username)
	if err != nil {
		return DeletePreview{}, fmt.Errorf("users: delete preview: %w", err)
	}
	if len(plan) == 0 {
		return out, nil
	}
	admin, err := requireUser(ctx, s.db.Read, to)
	if err != nil {
		return DeletePreview{}, err
	}
	out.NewOwnerID, out.NewOwnerName, out.Projects = to, admin.Username, plan
	return out, nil
}

// AcceptInvite sets the password of an invited user (the invite token was
// already used): clears must_change_password, marks email verified when it
// is still the account's address, and revokes every session. Errors:
// *InvalidError, ErrNotFound.
func (s *Service) AcceptInvite(ctx context.Context, id int64, email, password string) error {
	if err := s.validatePassword(password); err != nil {
		return err
	}
	hash, err := s.hasher.Hash(password)
	if err != nil {
		return fmt.Errorf("users: accept invite: %w", err)
	}
	now := s.now().UnixMilli()
	err = s.db.WithTx(ctx, func(q gen.Querier) error {
		if _, err := requireUser(ctx, q, id); err != nil {
			return err
		}
		if err := q.SetUserPassword(ctx, gen.SetUserPasswordParams{PasswordHash: hash, Now: now, ID: id}); err != nil {
			return fmt.Errorf("set password: %w", err)
		}
		if err := q.SetUserMustChangePassword(ctx, gen.SetUserMustChangePasswordParams{MustChangePassword: false, Now: now, ID: id}); err != nil {
			return fmt.Errorf("must change password: %w", err)
		}
		if _, err := q.MarkEmailVerified(ctx, gen.MarkEmailVerifiedParams{Now: &now, ID: id, Email: email}); err != nil {
			return fmt.Errorf("verify email: %w", err)
		}
		if _, err := q.DeleteUserSessionsExcept(ctx, gen.DeleteUserSessionsExceptParams{UserID: id, KeepID: 0}); err != nil {
			return fmt.Errorf("revoke sessions: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("users: accept invite: %w", err)
	}
	return nil
}

func compareFold(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) }
