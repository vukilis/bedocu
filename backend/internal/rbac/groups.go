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

// Groups (v5.1.0): a group is only a set of users; ACL entries point at it.
// Group management is admin-only (the handlers check it); the directory is
// open to every signed-in user (pickers of the permissions panel).

// MaxGroupNameLen is the longest group name (runes).
const MaxGroupNameLen = 64

// MaxDirectoryLimit caps each list of a directory search.
const MaxDirectoryLimit = 20

// ErrGroupNameTaken: another group already has this name (case-insensitive).
var ErrGroupNameTaken = errors.New("group name taken")

// Group is a group with its member count.
type Group struct {
	ID          int64
	Name        string
	MemberCount int64
	CreatedAt   int64
	UpdatedAt   int64
}

// GroupMember is one member of a group.
type GroupMember struct {
	UserID      int64
	Username    string
	DisplayName string
	Source      string // "" = added by an admin, "sso:<id>" = SSO group sync
	CreatedAt   int64
}

// DirectoryUser and DirectoryGroup are the entries of a directory search.
type DirectoryUser struct {
	ID          int64
	Username    string
	DisplayName string
}

// DirectoryGroup is a group of a directory search.
type DirectoryGroup struct {
	ID   int64
	Name string
}

func cleanGroupName(name string) (string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", &InvalidError{"group name is required"}
	case !utf8.ValidString(name):
		return "", &InvalidError{"group name must be valid UTF-8"}
	case strings.IndexFunc(name, unicode.IsControl) >= 0:
		return "", &InvalidError{"group name must not contain control characters"}
	case utf8.RuneCountInString(name) > MaxGroupNameLen:
		return "", &InvalidError{fmt.Sprintf("group name is longer than %d characters", MaxGroupNameLen)}
	}
	return name, nil
}

// ListGroups returns every group with its member count, by name.
func (m *Manager) ListGroups(ctx context.Context) ([]Group, error) {
	rows, err := m.db.Read.ListGroups(ctx)
	if err != nil {
		return nil, fmt.Errorf("rbac: list groups: %w", err)
	}
	out := make([]Group, len(rows))
	for i, r := range rows {
		out[i] = Group{ID: r.ID, Name: r.Name, MemberCount: r.MemberCount, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
	}
	return out, nil
}

// GetGroup returns one group (ErrGroupNotFound).
func (m *Manager) GetGroup(ctx context.Context, id int64) (Group, error) {
	all, err := m.ListGroups(ctx)
	if err != nil {
		return Group{}, err
	}
	for _, g := range all {
		if g.ID == id {
			return g, nil
		}
	}
	return Group{}, ErrGroupNotFound
}

// CreateGroup creates a group. Errors: *InvalidError, ErrGroupNameTaken.
func (m *Manager) CreateGroup(ctx context.Context, name string) (Group, error) {
	name, err := cleanGroupName(name)
	if err != nil {
		return Group{}, err
	}
	var id int64
	err = m.db.WithTx(ctx, func(q gen.Querier) error {
		taken, err := q.GroupNameTaken(ctx, gen.GroupNameTakenParams{Name: name})
		if err != nil {
			return fmt.Errorf("check group name: %w", err)
		}
		if taken {
			return ErrGroupNameTaken
		}
		if err := q.CreateGroup(ctx, gen.CreateGroupParams{Name: name, Now: m.now()}); err != nil {
			return err
		}
		g, err := q.GetGroupByName(ctx, name)
		id = g.ID
		return err
	})
	if db.IsUniqueViolation(err) {
		err = ErrGroupNameTaken
	}
	if err != nil {
		return Group{}, fmt.Errorf("rbac: create group: %w", err)
	}
	return m.GetGroup(ctx, id)
}

// RenameGroup renames a group and returns its old name. Errors:
// *InvalidError, ErrGroupNotFound, ErrGroupNameTaken.
func (m *Manager) RenameGroup(ctx context.Context, id int64, name string) (string, error) {
	name, err := cleanGroupName(name)
	if err != nil {
		return "", err
	}
	var old string
	err = m.db.WithTx(ctx, func(q gen.Querier) error {
		g, err := q.GetGroup(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrGroupNotFound
		}
		if err != nil {
			return fmt.Errorf("get group: %w", err)
		}
		old = g.Name
		taken, err := q.GroupNameTaken(ctx, gen.GroupNameTakenParams{Name: name, ExcludeID: id})
		if err != nil {
			return fmt.Errorf("check group name: %w", err)
		}
		if taken {
			return ErrGroupNameTaken
		}
		_, err = q.RenameGroup(ctx, gen.RenameGroupParams{Name: name, Now: m.now(), ID: id})
		return err
	})
	if db.IsUniqueViolation(err) {
		err = ErrGroupNameTaken
	}
	if err != nil {
		return "", fmt.Errorf("rbac: rename group: %w", err)
	}
	return old, nil
}

// DeleteGroup deletes a group and returns its name; its memberships and
// ACL entries go with it (ON DELETE CASCADE). Errors: ErrGroupNotFound.
func (m *Manager) DeleteGroup(ctx context.Context, id int64) (string, error) {
	var name string
	err := m.db.WithTx(ctx, func(q gen.Querier) error {
		g, err := q.GetGroup(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrGroupNotFound
		}
		if err != nil {
			return fmt.Errorf("get group: %w", err)
		}
		name = g.Name
		_, err = q.DeleteGroup(ctx, id)
		return err
	})
	if err != nil {
		return "", fmt.Errorf("rbac: delete group: %w", err)
	}
	return name, nil
}

// ListGroupMembers returns the members of a group by username. Errors:
// ErrGroupNotFound.
func (m *Manager) ListGroupMembers(ctx context.Context, groupID int64) ([]GroupMember, error) {
	q := m.db.Read
	if _, err := q.GetGroup(ctx, groupID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrGroupNotFound
		}
		return nil, fmt.Errorf("rbac: get group: %w", err)
	}
	rows, err := q.ListGroupMembers(ctx, groupID)
	if err != nil {
		return nil, fmt.Errorf("rbac: list members: %w", err)
	}
	out := make([]GroupMember, len(rows))
	for i, r := range rows {
		out[i] = GroupMember{UserID: r.UserID, Username: r.Username, DisplayName: r.DisplayName, Source: r.Source, CreatedAt: r.CreatedAt}
	}
	return out, nil
}

// AddGroupMember adds a user to a group as a manual (admin) membership; a
// membership the SSO sync made becomes manual. It returns the group name,
// the username and whether the user was not a member before. Errors:
// ErrGroupNotFound, ErrUserNotFound.
func (m *Manager) AddGroupMember(ctx context.Context, groupID, userID int64) (group, username string, added bool, err error) {
	err = m.db.WithTx(ctx, func(q gen.Querier) error {
		if group, err = subjectName(ctx, q, SubjectGroup, groupID); err != nil {
			return err
		}
		if username, err = subjectName(ctx, q, SubjectUser, userID); err != nil {
			return err
		}
		_, err := q.GetGroupMember(ctx, gen.GetGroupMemberParams{GroupID: groupID, UserID: userID})
		switch {
		case errors.Is(err, sql.ErrNoRows):
			added = true
		case err != nil:
			return fmt.Errorf("get member: %w", err)
		}
		return q.UpsertGroupMember(ctx, gen.UpsertGroupMemberParams{GroupID: groupID, UserID: userID, Source: "", CreatedAt: m.now()})
	})
	if err != nil {
		return "", "", false, fmt.Errorf("rbac: add member: %w", err)
	}
	return group, username, added, nil
}

// RemoveGroupMember removes a user from a group (idempotent). It returns
// the group name, the username and whether a membership was removed.
// Errors: ErrGroupNotFound.
func (m *Manager) RemoveGroupMember(ctx context.Context, groupID, userID int64) (group, username string, removed bool, err error) {
	err = m.db.WithTx(ctx, func(q gen.Querier) error {
		if group, err = subjectName(ctx, q, SubjectGroup, groupID); err != nil {
			return err
		}
		username, _ = subjectName(ctx, q, SubjectUser, userID)
		n, err := q.DeleteGroupMember(ctx, gen.DeleteGroupMemberParams{GroupID: groupID, UserID: userID})
		removed = n > 0
		return err
	})
	if err != nil {
		return "", "", false, fmt.Errorf("rbac: remove member: %w", err)
	}
	return group, username, removed, nil
}

// Directory returns active users and groups whose name contains q
// (case-insensitive; "" = all), at most limit of each (1..MaxDirectoryLimit).
func (m *Manager) Directory(ctx context.Context, q string, limit int) ([]DirectoryUser, []DirectoryGroup, error) {
	limit = min(max(limit, 1), MaxDirectoryLimit)
	q = strings.TrimSpace(q)
	urows, err := m.db.Read.SearchDirectoryUsers(ctx, gen.SearchDirectoryUsersParams{Q: q, Lim: int64(limit)})
	if err != nil {
		return nil, nil, fmt.Errorf("rbac: directory users: %w", err)
	}
	grows, err := m.db.Read.SearchDirectoryGroups(ctx, gen.SearchDirectoryGroupsParams{Q: q, Lim: int64(limit)})
	if err != nil {
		return nil, nil, fmt.Errorf("rbac: directory groups: %w", err)
	}
	users := make([]DirectoryUser, len(urows))
	for i, r := range urows {
		users[i] = DirectoryUser{ID: r.ID, Username: r.Username, DisplayName: r.DisplayName}
	}
	groups := make([]DirectoryGroup, len(grows))
	for i, r := range grows {
		groups[i] = DirectoryGroup{ID: r.ID, Name: r.Name}
	}
	return users, groups, nil
}
