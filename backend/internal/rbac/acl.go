package rbac

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/vukilis/bedocu/internal/db/gen"
)

// ACL entries for one user or one group on a project or a collection
// (v5.1.0, decided 2026-12-18). They work like role bindings and collection
// overrides (per subject: a collection entry overrides the same subject's
// project entry and counts only while that entry exists), and add the
// manage level. Who may call these (manage at the location) is the
// handler's check.

// Subject is what an ACL entry points at.
type Subject string

// The subject kinds of an ACL entry.
const (
	SubjectUser  Subject = "user"
	SubjectGroup Subject = "group"
)

var (
	// ErrSubjectNotBound: a collection entry needs a project entry of the
	// same subject.
	ErrSubjectNotBound = errors.New("subject not bound to the project")
	// ErrUserNotFound: no user with that id.
	ErrUserNotFound = errors.New("user not found")
	// ErrGroupNotFound: no group with that id.
	ErrGroupNotFound = errors.New("group not found")
)

// UserLevel is a user entry with its level.
type UserLevel struct {
	UserID      int64
	Username    string
	DisplayName string
	Level       Level
}

// GroupLevel is a group entry with its level.
type GroupLevel struct {
	GroupID   int64
	GroupName string
	Level     Level
}

// aclLevel is the level of stored can_read / can_write / can_manage flags.
func aclLevel(canRead, canWrite, canManage bool) Level {
	if canManage {
		return LevelManage
	}
	return levelOf(canRead, canWrite)
}

func projectUserLevels(ctx context.Context, q gen.Querier, projectID int64) ([]UserLevel, error) {
	rows, err := q.ListProjectUserACL(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list user entries: %w", err)
	}
	out := make([]UserLevel, len(rows))
	for i, r := range rows {
		out[i] = UserLevel{UserID: r.UserID, Username: r.Username, DisplayName: r.DisplayName, Level: aclLevel(r.CanRead, r.CanWrite, r.CanManage)}
	}
	return out, nil
}

func projectGroupLevels(ctx context.Context, q gen.Querier, projectID int64) ([]GroupLevel, error) {
	rows, err := q.ListProjectGroupACL(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list group entries: %w", err)
	}
	out := make([]GroupLevel, len(rows))
	for i, r := range rows {
		out[i] = GroupLevel{GroupID: r.GroupID, GroupName: r.GroupName, Level: aclLevel(r.CanRead, r.CanWrite, r.CanManage)}
	}
	return out, nil
}

func collectionUserLevels(ctx context.Context, q gen.Querier, collectionID int64) ([]UserLevel, error) {
	rows, err := q.ListCollectionUserACL(ctx, collectionID)
	if err != nil {
		return nil, fmt.Errorf("list user entries: %w", err)
	}
	out := make([]UserLevel, len(rows))
	for i, r := range rows {
		out[i] = UserLevel{UserID: r.UserID, Username: r.Username, DisplayName: r.DisplayName, Level: aclLevel(r.CanRead, r.CanWrite, r.CanManage)}
	}
	return out, nil
}

func collectionGroupLevels(ctx context.Context, q gen.Querier, collectionID int64) ([]GroupLevel, error) {
	rows, err := q.ListCollectionGroupACL(ctx, collectionID)
	if err != nil {
		return nil, fmt.Errorf("list group entries: %w", err)
	}
	out := make([]GroupLevel, len(rows))
	for i, r := range rows {
		out[i] = GroupLevel{GroupID: r.GroupID, GroupName: r.GroupName, Level: aclLevel(r.CanRead, r.CanWrite, r.CanManage)}
	}
	return out, nil
}

// ProjectACLLevel returns the level of a subject's entry on a project
// ("" = none).
func (m *Manager) ProjectACLLevel(ctx context.Context, kind Subject, subjectID, projectID int64) (Level, error) {
	return projectACLLevel(ctx, m.db.Read, kind, subjectID, projectID)
}

func projectACLLevel(ctx context.Context, q gen.Querier, kind Subject, subjectID, projectID int64) (Level, error) {
	var (
		r, w, mg bool
		err      error
	)
	id := &subjectID
	if kind == SubjectUser {
		var row gen.GetProjectUserACLRow
		row, err = q.GetProjectUserACL(ctx, gen.GetProjectUserACLParams{ProjectID: projectID, UserID: id})
		r, w, mg = row.CanRead, row.CanWrite, row.CanManage
	} else {
		var row gen.GetProjectGroupACLRow
		row, err = q.GetProjectGroupACL(ctx, gen.GetProjectGroupACLParams{ProjectID: projectID, GroupID: id})
		r, w, mg = row.CanRead, row.CanWrite, row.CanManage
	}
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("rbac: get entry: %w", err)
	}
	return aclLevel(r, w, mg), nil
}

// CollectionACLLevel returns the level of a subject's entry on a
// collection ("" = none).
func (m *Manager) CollectionACLLevel(ctx context.Context, kind Subject, subjectID, collectionID int64) (Level, error) {
	var (
		r, w, mg bool
		err      error
	)
	q := m.db.Read
	id := &subjectID
	if kind == SubjectUser {
		var row gen.GetCollectionUserACLRow
		row, err = q.GetCollectionUserACL(ctx, gen.GetCollectionUserACLParams{CollectionID: collectionID, UserID: id})
		r, w, mg = row.CanRead, row.CanWrite, row.CanManage
	} else {
		var row gen.GetCollectionGroupACLRow
		row, err = q.GetCollectionGroupACL(ctx, gen.GetCollectionGroupACLParams{CollectionID: collectionID, GroupID: id})
		r, w, mg = row.CanRead, row.CanWrite, row.CanManage
	}
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("rbac: get entry: %w", err)
	}
	return aclLevel(r, w, mg), nil
}

// SubjectName returns the username of a user or the name of a group (for
// audit meta). Errors: ErrUserNotFound, ErrGroupNotFound.
func (m *Manager) SubjectName(ctx context.Context, kind Subject, id int64) (string, error) {
	return subjectName(ctx, m.db.Read, kind, id)
}

func subjectName(ctx context.Context, q gen.Querier, kind Subject, id int64) (string, error) {
	if kind == SubjectUser {
		u, err := q.GetUserByID(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrUserNotFound
		}
		if err != nil {
			return "", fmt.Errorf("get user: %w", err)
		}
		return u.Username, nil
	}
	g, err := q.GetGroup(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrGroupNotFound
	}
	if err != nil {
		return "", fmt.Errorf("get group: %w", err)
	}
	return g.Name, nil
}

// SetProjectACL gives a user or group level l on a project (creates or
// changes the entry). Errors: ErrUserNotFound, ErrGroupNotFound,
// ErrProjectNotFound.
func (m *Manager) SetProjectACL(ctx context.Context, kind Subject, subjectID, projectID int64, l Level) error {
	g := l.Grant()
	err := m.db.WithTx(ctx, func(q gen.Querier) error {
		if _, err := subjectName(ctx, q, kind, subjectID); err != nil {
			return err
		}
		if _, err := q.GetProject(ctx, projectID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrProjectNotFound
			}
			return fmt.Errorf("get project: %w", err)
		}
		id := &subjectID
		if kind == SubjectUser {
			return q.UpsertProjectUserACL(ctx, gen.UpsertProjectUserACLParams{
				ProjectID: projectID, UserID: id, CanRead: g.Read, CanWrite: g.Write, CanManage: g.Manage,
			})
		}
		return q.UpsertProjectGroupACL(ctx, gen.UpsertProjectGroupACLParams{
			ProjectID: projectID, GroupID: id, CanRead: g.Read, CanWrite: g.Write, CanManage: g.Manage,
		})
	})
	if err != nil {
		return fmt.Errorf("rbac: set entry: %w", err)
	}
	return nil
}

// DeleteProjectACL removes a subject's project entry and, in the same
// transaction, its entries on the project's collections (idempotent).
func (m *Manager) DeleteProjectACL(ctx context.Context, kind Subject, subjectID, projectID int64) error {
	err := m.db.WithTx(ctx, func(q gen.Querier) error {
		id := &subjectID
		if kind == SubjectUser {
			if _, err := q.DeleteProjectUserACL(ctx, gen.DeleteProjectUserACLParams{ProjectID: projectID, UserID: id}); err != nil {
				return fmt.Errorf("delete entry: %w", err)
			}
			return q.DeleteUserCollectionACLInProject(ctx, gen.DeleteUserCollectionACLInProjectParams{UserID: id, ProjectID: projectID})
		}
		if _, err := q.DeleteProjectGroupACL(ctx, gen.DeleteProjectGroupACLParams{ProjectID: projectID, GroupID: id}); err != nil {
			return fmt.Errorf("delete entry: %w", err)
		}
		return q.DeleteGroupCollectionACLInProject(ctx, gen.DeleteGroupCollectionACLInProjectParams{GroupID: id, ProjectID: projectID})
	})
	if err != nil {
		return fmt.Errorf("rbac: delete entry: %w", err)
	}
	return nil
}

// SetCollectionACL gives a user or group level l inside a collection. The
// subject needs an entry on the collection's project (ErrSubjectNotBound).
// Errors: ErrUserNotFound, ErrGroupNotFound, ErrCollectionNotFound,
// ErrSubjectNotBound.
func (m *Manager) SetCollectionACL(ctx context.Context, kind Subject, subjectID, collectionID int64, l Level) error {
	g := l.Grant()
	err := m.db.WithTx(ctx, func(q gen.Querier) error {
		if _, err := subjectName(ctx, q, kind, subjectID); err != nil {
			return err
		}
		c, err := q.GetCollection(ctx, collectionID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrCollectionNotFound
		}
		if err != nil {
			return fmt.Errorf("get collection: %w", err)
		}
		bound, err := projectACLLevel(ctx, q, kind, subjectID, c.ProjectID)
		if err != nil {
			return err
		}
		if bound == "" {
			return ErrSubjectNotBound
		}
		id := &subjectID
		if kind == SubjectUser {
			return q.UpsertCollectionUserACL(ctx, gen.UpsertCollectionUserACLParams{
				CollectionID: collectionID, UserID: id, CanRead: g.Read, CanWrite: g.Write, CanManage: g.Manage,
			})
		}
		return q.UpsertCollectionGroupACL(ctx, gen.UpsertCollectionGroupACLParams{
			CollectionID: collectionID, GroupID: id, CanRead: g.Read, CanWrite: g.Write, CanManage: g.Manage,
		})
	})
	if err != nil {
		return fmt.Errorf("rbac: set collection entry: %w", err)
	}
	return nil
}

// DeleteCollectionACL removes a subject's entry on a collection
// (idempotent); its project level applies there again.
func (m *Manager) DeleteCollectionACL(ctx context.Context, kind Subject, subjectID, collectionID int64) error {
	err := m.db.WithTx(ctx, func(q gen.Querier) error {
		id := &subjectID
		var err error
		if kind == SubjectUser {
			_, err = q.DeleteCollectionUserACL(ctx, gen.DeleteCollectionUserACLParams{CollectionID: collectionID, UserID: id})
		} else {
			_, err = q.DeleteCollectionGroupACL(ctx, gen.DeleteCollectionGroupACLParams{CollectionID: collectionID, GroupID: id})
		}
		return err
	})
	if err != nil {
		return fmt.Errorf("rbac: delete collection entry: %w", err)
	}
	return nil
}
