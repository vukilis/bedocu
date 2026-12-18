package rbac

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

// Fixed ids of the built-in roles (00001_init.sql).
const (
	AdminRoleID int64 = 1
	UserRoleID  int64 = 2
)

// Role name / description limits (runes).
const (
	MaxRoleNameLen        = 50
	MaxRoleDescriptionLen = 200
)

var (
	// ErrRoleNotFound: no role with that id.
	ErrRoleNotFound = errors.New("role not found")
	// ErrProjectNotFound: no project with that id.
	ErrProjectNotFound = errors.New("project not found")
	// ErrBuiltinRole: built-in roles can't be renamed, deleted, or (admin) bound to projects.
	ErrBuiltinRole = errors.New("built-in role")
	// ErrRoleNameTaken: another role already has this name (case-insensitive).
	ErrRoleNameTaken = errors.New("role name taken")
)

// InvalidError is a validation failure; Msg is safe to show to the user.
type InvalidError struct{ Msg string }

func (e *InvalidError) Error() string { return e.Msg }

// Binding is one role-project grant.
type Binding struct {
	ProjectID     int64
	ProjectName   string
	OwnerUsername string
	Grant
}

// Grant is the access a role-project binding gives. Each level implies the
// ones before it: Write → Read → View. The zero Grant means no binding.
type Grant struct {
	View  bool // the project and its document titles
	Read  bool // document content, versions, attachments
	Write bool // create, edit, move, archive documents
	// Manage: write + the location's permissions and appearance. User and
	// group entries only; role bindings ignore it.
	Manage bool
}

// normalized applies the implications (Write → Read → View).
func (g Grant) normalized() Grant {
	g.Write = g.Write || g.Manage
	g.Read = g.Read || g.Write
	g.View = g.View || g.Read
	return g
}

// Role is a role with its member count and project bindings.
type Role struct {
	ID          int64
	Name        string
	Description string
	Builtin     bool
	CreatedAt   int64
	UserCount   int64
	Bindings    []Binding
}

// Manager changes roles and role-project bindings. Only admins may call
// it; handlers enforce that (auth.RequireAdmin).
type Manager struct {
	db  *db.DB
	now func() int64
}

// NewManager returns a Manager writing through d's write pool.
func NewManager(d *db.DB) *Manager { return &Manager{db: d, now: db.NowMillis} }

// ListRoles returns every role (built-in first, then by name) with bindings.
func (m *Manager) ListRoles(ctx context.Context) ([]Role, error) {
	rows, err := m.db.Read.ListRolesWithUserCount(ctx)
	if err != nil {
		return nil, fmt.Errorf("rbac: list roles: %w", err)
	}
	binds, err := m.db.Read.ListRoleBindings(ctx, 0)
	if err != nil {
		return nil, fmt.Errorf("rbac: list bindings: %w", err)
	}
	byRole := make(map[int64][]Binding, len(rows))
	for _, b := range binds {
		byRole[b.RoleID] = append(byRole[b.RoleID], Binding{
			ProjectID: b.ProjectID, ProjectName: b.ProjectName, OwnerUsername: b.OwnerUsername,
			Grant: Grant{View: true, Read: b.CanRead, Write: b.CanWrite},
		})
	}
	out := make([]Role, len(rows))
	for i, r := range rows {
		bs := byRole[r.ID]
		if bs == nil {
			bs = []Binding{}
		}
		out[i] = Role{
			ID: r.ID, Name: r.Name, Description: r.Description, Builtin: r.Builtin,
			CreatedAt: r.CreatedAt, UserCount: r.UserCount, Bindings: bs,
		}
	}
	return out, nil
}

// GetRole returns one role with bindings.
func (m *Manager) GetRole(ctx context.Context, id int64) (Role, error) {
	all, err := m.ListRoles(ctx)
	if err != nil {
		return Role{}, err
	}
	for _, r := range all {
		if r.ID == id {
			return r, nil
		}
	}
	return Role{}, ErrRoleNotFound
}

func cleanRoleInput(name, description string) (string, string, error) {
	name = strings.TrimSpace(name)
	description = strings.TrimSpace(description)
	switch {
	case name == "":
		return "", "", &InvalidError{"role name is required"}
	case !utf8.ValidString(name) || !utf8.ValidString(description):
		return "", "", &InvalidError{"role name and description must be valid UTF-8"}
	case strings.IndexFunc(name, unicode.IsControl) >= 0:
		return "", "", &InvalidError{"role name must not contain control characters"}
	case utf8.RuneCountInString(name) > MaxRoleNameLen:
		return "", "", &InvalidError{fmt.Sprintf("role name is longer than %d characters", MaxRoleNameLen)}
	case utf8.RuneCountInString(description) > MaxRoleDescriptionLen:
		return "", "", &InvalidError{fmt.Sprintf("description is longer than %d characters", MaxRoleDescriptionLen)}
	}
	return name, description, nil
}

// CreateRole creates a custom role. Errors: *InvalidError, ErrRoleNameTaken.
func (m *Manager) CreateRole(ctx context.Context, name, description string) (gen.Role, error) {
	name, description, err := cleanRoleInput(name, description)
	if err != nil {
		return gen.Role{}, err
	}
	var out gen.Role
	err = m.db.WithTx(ctx, func(q gen.Querier) error {
		taken, err := q.RoleNameTaken(ctx, gen.RoleNameTakenParams{Name: name})
		if err != nil {
			return fmt.Errorf("check role name: %w", err)
		}
		if taken {
			return ErrRoleNameTaken
		}
		out, err = q.CreateRole(ctx, gen.CreateRoleParams{Name: name, Description: description, CreatedAt: m.now()})
		return err
	})
	if err != nil {
		return gen.Role{}, fmt.Errorf("rbac: create role: %w", err)
	}
	return out, nil
}

// UpdateRole renames a custom role and sets its description. Errors:
// *InvalidError, ErrRoleNotFound, ErrBuiltinRole, ErrRoleNameTaken.
func (m *Manager) UpdateRole(ctx context.Context, id int64, name, description string) error {
	name, description, err := cleanRoleInput(name, description)
	if err != nil {
		return err
	}
	err = m.db.WithTx(ctx, func(q gen.Querier) error {
		if err := requireCustomRole(ctx, q, id); err != nil {
			return err
		}
		taken, err := q.RoleNameTaken(ctx, gen.RoleNameTakenParams{Name: name, ExcludeID: id})
		if err != nil {
			return fmt.Errorf("check role name: %w", err)
		}
		if taken {
			return ErrRoleNameTaken
		}
		_, err = q.UpdateRole(ctx, gen.UpdateRoleParams{Name: name, Description: description, ID: id})
		return err
	})
	if err != nil {
		return fmt.Errorf("rbac: update role: %w", err)
	}
	return nil
}

// DeleteRole deletes a custom role; its user assignments and project
// bindings go with it (ON DELETE CASCADE). Errors: ErrRoleNotFound, ErrBuiltinRole.
func (m *Manager) DeleteRole(ctx context.Context, id int64) error {
	err := m.db.WithTx(ctx, func(q gen.Querier) error {
		if err := requireCustomRole(ctx, q, id); err != nil {
			return err
		}
		_, err := q.DeleteRole(ctx, id)
		return err
	})
	if err != nil {
		return fmt.Errorf("rbac: delete role: %w", err)
	}
	return nil
}

func requireCustomRole(ctx context.Context, q gen.Querier, id int64) error {
	r, err := q.GetRole(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrRoleNotFound
	}
	if err != nil {
		return fmt.Errorf("get role: %w", err)
	}
	if r.Builtin {
		return ErrBuiltinRole
	}
	return nil
}

// SetBinding grants role roleID access to project projectID (any project,
// including one a user owns: this is how a private project gets shared).
// g is normalized (Write → Read → View); the zero Grant removes the
// binding. The built-in admin role already has full access and can't be
// bound; binding the built-in user role shares the project with every
// regular user. Errors: ErrRoleNotFound, ErrProjectNotFound, ErrBuiltinRole.
func (m *Manager) SetBinding(ctx context.Context, roleID, projectID int64, g Grant) error {
	g = g.normalized()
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
		if _, err := q.GetProject(ctx, projectID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrProjectNotFound
			}
			return fmt.Errorf("get project: %w", err)
		}
		if !g.View {
			return deleteBinding(ctx, q, roleID, projectID)
		}
		return q.UpsertProjectPermission(ctx, gen.UpsertProjectPermissionParams{
			RoleID: roleID, ProjectID: projectID, CanRead: g.Read, CanWrite: g.Write,
		})
	})
	if err != nil {
		return fmt.Errorf("rbac: set binding: %w", err)
	}
	return nil
}

// DeleteBinding removes a role-project binding and the role's overrides on
// the project's collections. Missing bindings are not an error
// (idempotent), but a missing role is (ErrRoleNotFound).
func (m *Manager) DeleteBinding(ctx context.Context, roleID, projectID int64) error {
	err := m.db.WithTx(ctx, func(q gen.Querier) error {
		if _, err := q.GetRole(ctx, roleID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrRoleNotFound
			}
			return fmt.Errorf("get role: %w", err)
		}
		return deleteBinding(ctx, q, roleID, projectID)
	})
	if err != nil {
		return fmt.Errorf("rbac: delete binding: %w", err)
	}
	return nil
}

// deleteBinding removes a binding and, in the same transaction, the role's
// collection overrides in that project (they only count through it).
func deleteBinding(ctx context.Context, q gen.Querier, roleID, projectID int64) error {
	if _, err := q.DeleteProjectPermission(ctx, gen.DeleteProjectPermissionParams{RoleID: roleID, ProjectID: projectID}); err != nil {
		return fmt.Errorf("delete binding: %w", err)
	}
	if err := q.DeleteRoleCollectionPermissions(ctx, gen.DeleteRoleCollectionPermissionsParams{RoleID: roleID, ProjectID: projectID}); err != nil {
		return fmt.Errorf("delete overrides: %w", err)
	}
	return nil
}
