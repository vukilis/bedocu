package rbac

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/vukilis/bedocu/internal/db/gen"
)

// Level is an access level of a binding or override as the API spells it.
type Level string

// The levels of a binding, ACL entry or collection override. There is no
// "none": an entry is removed instead, and an override can't go below view.
// Manage exists only for user and group entries (v5.1.0).
const (
	LevelView   Level = "view"
	LevelRead   Level = "read"
	LevelWrite  Level = "write"
	LevelManage Level = "manage"
)

// ParseLevel parses a role level: "view" | "read" | "write".
func ParseLevel(s string) (Level, bool) {
	switch l := Level(s); l {
	case LevelView, LevelRead, LevelWrite:
		return l, true
	}
	return "", false
}

// ParseACLLevel parses a user or group entry level: "view" | "read" |
// "write" | "manage".
func ParseACLLevel(s string) (Level, bool) {
	if Level(s) == LevelManage {
		return LevelManage, true
	}
	return ParseLevel(s)
}

// Grant returns the flags of the level (role grants ignore Manage).
func (l Level) Grant() Grant {
	return Grant{
		View:   true,
		Read:   l == LevelRead || l == LevelWrite || l == LevelManage,
		Write:  l == LevelWrite || l == LevelManage,
		Manage: l == LevelManage,
	}
}

// levelOf is the level of stored can_read / can_write flags.
func levelOf(canRead, canWrite bool) Level {
	switch {
	case canWrite:
		return LevelWrite
	case canRead:
		return LevelRead
	default:
		return LevelView
	}
}

// ErrRoleNotBound: a collection override needs the role to be bound to the
// collection's project.
var ErrRoleNotBound = errors.New("role not bound to the project")

// ErrCollectionNotFound: no collection with that id.
var ErrCollectionNotFound = errors.New("collection not found")

// RoleLevel is one role with its level (a project binding or a collection
// override).
type RoleLevel struct {
	RoleID   int64
	RoleName string
	Level    Level
}

// RoleRef is a role that may be bound.
type RoleRef struct {
	ID   int64
	Name string
}

// ProjectPermissions is the permissions panel of a project.
type ProjectPermissions struct {
	Bindings []RoleLevel  // by role name
	Roles    []RoleRef    // bindable roles, by name
	Users    []UserLevel  // user entries, by username
	Groups   []GroupLevel // group entries, by name
}

// CollectionPermissions is the permissions panel of a collection.
type CollectionPermissions struct {
	Inherited []RoleLevel // the project's bindings
	Overrides []RoleLevel
	Roles     []RoleRef // roles bound to the project (what an override can target)
	// User and group entries of the project (inherited) and of the
	// collection (overrides).
	InheritedUsers  []UserLevel
	InheritedGroups []GroupLevel
	OverrideUsers   []UserLevel
	OverrideGroups  []GroupLevel
}

func projectBindings(ctx context.Context, q gen.Querier, projectID int64) ([]RoleLevel, error) {
	rows, err := q.ListProjectBindings(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list bindings: %w", err)
	}
	out := make([]RoleLevel, len(rows))
	for i, r := range rows {
		out[i] = RoleLevel{RoleID: r.RoleID, RoleName: r.RoleName, Level: levelOf(r.CanRead, r.CanWrite)}
	}
	return out, nil
}

// ProjectPermissions returns the role bindings of a project and the roles
// that may be bound. Who may call it (admin or owner) is the handler's check.
func (m *Manager) ProjectPermissions(ctx context.Context, projectID int64) (ProjectPermissions, error) {
	q := m.db.Read
	binds, err := projectBindings(ctx, q, projectID)
	if err != nil {
		return ProjectPermissions{}, fmt.Errorf("rbac: %w", err)
	}
	roles, err := q.ListBindableRoles(ctx)
	if err != nil {
		return ProjectPermissions{}, fmt.Errorf("rbac: list roles: %w", err)
	}
	refs := make([]RoleRef, len(roles))
	for i, r := range roles {
		refs[i] = RoleRef{ID: r.ID, Name: r.Name}
	}
	users, err := projectUserLevels(ctx, q, projectID)
	if err != nil {
		return ProjectPermissions{}, fmt.Errorf("rbac: %w", err)
	}
	groups, err := projectGroupLevels(ctx, q, projectID)
	if err != nil {
		return ProjectPermissions{}, fmt.Errorf("rbac: %w", err)
	}
	return ProjectPermissions{Bindings: binds, Roles: refs, Users: users, Groups: groups}, nil
}

// CollectionPermissions returns the project bindings, the overrides of a
// collection and the roles an override may target.
func (m *Manager) CollectionPermissions(ctx context.Context, collectionID int64) (CollectionPermissions, error) {
	q := m.db.Read
	c, err := q.GetCollection(ctx, collectionID)
	if errors.Is(err, sql.ErrNoRows) {
		return CollectionPermissions{}, ErrCollectionNotFound
	}
	if err != nil {
		return CollectionPermissions{}, fmt.Errorf("rbac: get collection: %w", err)
	}
	binds, err := projectBindings(ctx, q, c.ProjectID)
	if err != nil {
		return CollectionPermissions{}, fmt.Errorf("rbac: %w", err)
	}
	rows, err := q.ListCollectionOverrides(ctx, collectionID)
	if err != nil {
		return CollectionPermissions{}, fmt.Errorf("rbac: list overrides: %w", err)
	}
	ovs := make([]RoleLevel, len(rows))
	for i, r := range rows {
		ovs[i] = RoleLevel{RoleID: r.RoleID, RoleName: r.RoleName, Level: levelOf(r.CanRead, r.CanWrite)}
	}
	refs := make([]RoleRef, len(binds))
	for i, b := range binds {
		refs[i] = RoleRef{ID: b.RoleID, Name: b.RoleName}
	}
	out := CollectionPermissions{Inherited: binds, Overrides: ovs, Roles: refs}
	if out.InheritedUsers, err = projectUserLevels(ctx, q, c.ProjectID); err != nil {
		return CollectionPermissions{}, fmt.Errorf("rbac: %w", err)
	}
	if out.InheritedGroups, err = projectGroupLevels(ctx, q, c.ProjectID); err != nil {
		return CollectionPermissions{}, fmt.Errorf("rbac: %w", err)
	}
	if out.OverrideUsers, err = collectionUserLevels(ctx, q, collectionID); err != nil {
		return CollectionPermissions{}, fmt.Errorf("rbac: %w", err)
	}
	if out.OverrideGroups, err = collectionGroupLevels(ctx, q, collectionID); err != nil {
		return CollectionPermissions{}, fmt.Errorf("rbac: %w", err)
	}
	return out, nil
}

// ProjectLevel returns role roleID's binding level on a project ("" = none).
func (m *Manager) ProjectLevel(ctx context.Context, roleID, projectID int64) (Level, error) {
	p, err := m.db.Read.GetProjectPermission(ctx, gen.GetProjectPermissionParams{RoleID: roleID, ProjectID: projectID})
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("rbac: get binding: %w", err)
	}
	return levelOf(p.CanRead, p.CanWrite), nil
}

// CollectionLevel returns role roleID's override level on a collection
// ("" = none).
func (m *Manager) CollectionLevel(ctx context.Context, roleID, collectionID int64) (Level, error) {
	p, err := m.db.Read.GetCollectionPermission(ctx, gen.GetCollectionPermissionParams{RoleID: roleID, CollectionID: collectionID})
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("rbac: get override: %w", err)
	}
	return levelOf(p.CanRead, p.CanWrite), nil
}

// SetCollectionOverride sets role roleID's level inside a collection. The
// role must be bound to the collection's project (ErrRoleNotBound). Errors:
// ErrRoleNotFound, ErrCollectionNotFound, ErrBuiltinRole (admin),
// ErrRoleNotBound.
func (m *Manager) SetCollectionOverride(ctx context.Context, roleID, collectionID int64, l Level) error {
	g := l.Grant()
	err := m.db.WithTx(ctx, func(q gen.Querier) error {
		if _, err := q.GetRole(ctx, roleID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrRoleNotFound
			}
			return fmt.Errorf("get role: %w", err)
		}
		if roleID == AdminRoleID {
			return ErrBuiltinRole
		}
		c, err := q.GetCollection(ctx, collectionID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrCollectionNotFound
		}
		if err != nil {
			return fmt.Errorf("get collection: %w", err)
		}
		if _, err := q.GetProjectPermission(ctx, gen.GetProjectPermissionParams{RoleID: roleID, ProjectID: c.ProjectID}); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrRoleNotBound
			}
			return fmt.Errorf("get binding: %w", err)
		}
		return q.UpsertCollectionPermission(ctx, gen.UpsertCollectionPermissionParams{
			RoleID: roleID, CollectionID: collectionID, CanRead: g.Read, CanWrite: g.Write,
		})
	})
	if err != nil {
		return fmt.Errorf("rbac: set override: %w", err)
	}
	return nil
}

// DeleteCollectionOverride removes role roleID's override on a collection
// (idempotent).
func (m *Manager) DeleteCollectionOverride(ctx context.Context, roleID, collectionID int64) error {
	err := m.db.WithTx(ctx, func(q gen.Querier) error {
		_, err := q.DeleteCollectionPermission(ctx, gen.DeleteCollectionPermissionParams{RoleID: roleID, CollectionID: collectionID})
		return err
	})
	if err != nil {
		return fmt.Errorf("rbac: delete override: %w", err)
	}
	return nil
}

// RoleName returns role id's name (ErrRoleNotFound if it does not exist).
func (m *Manager) RoleName(ctx context.Context, id int64) (string, error) {
	r, err := m.db.Read.GetRole(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrRoleNotFound
	}
	if err != nil {
		return "", fmt.Errorf("rbac: get role: %w", err)
	}
	return r.Name, nil
}
