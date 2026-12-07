// Package rbac is the single place where category access is decided
// (AGENTS.md "Permissions (RBAC)"). Handlers call Checker.Can before every
// service call that touches a category or its documents, and list endpoints
// use Checker.Readable for the permission-filtered category set.
//
// Access rule for a user U and a category C:
//   - admin:  everything;
//   - owner:  everything (read, write, manage = rename/delete);
//   - a role of U with a category_permissions row for C: can_read → read,
//     can_write → read + write. Manage stays with the owner and admins;
//   - nobody else has any access (the API answers 404, not 403).
//
// The SQL predicates live in internal/db/queries/permissions.sql. All
// lookups use the read pool.
package rbac

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

// Action is what a user wants to do with a category.
type Action int

const (
	// Read: see the category and its documents.
	Read Action = iota + 1
	// Write: create, edit, move and archive documents in the category.
	Write
	// Manage: rename or delete the category itself (owner or admin only).
	Manage
)

func (a Action) String() string {
	switch a {
	case Read:
		return "read"
	case Write:
		return "write"
	case Manage:
		return "manage"
	default:
		return fmt.Sprintf("Action(%d)", int(a))
	}
}

// Checker answers permission questions from the read pool.
type Checker struct {
	q *gen.Queries
}

// New returns a Checker reading from d's read pool.
func New(d *db.DB) *Checker { return &Checker{q: d.Read} }

// Access is the access a user has to one category.
type Access struct {
	Read, Write, Manage bool
	Owned               bool
}

// Allows reports whether the access level permits a.
func (a Access) Allows(act Action) bool {
	switch act {
	case Read:
		return a.Read
	case Write:
		return a.Write
	case Manage:
		return a.Manage
	default:
		return false
	}
}

// Access returns u's access to category categoryID. A category that does not
// exist yields the zero Access (no access) and no error, so callers answer 404
// for "missing" and "hidden" alike.
func (c *Checker) Access(ctx context.Context, u *auth.User, categoryID int64) (Access, error) {
	if u == nil {
		return Access{}, nil
	}
	row, err := c.q.CategoryAccess(ctx, gen.CategoryAccessParams{UserID: u.ID, CategoryID: categoryID})
	if errors.Is(err, sql.ErrNoRows) {
		return Access{}, nil
	}
	if err != nil {
		return Access{}, fmt.Errorf("rbac: category access: %w", err)
	}
	owned := row.Owned == 1
	full := owned || u.IsAdmin()
	return Access{
		Read:   full || row.RoleRead == 1 || row.RoleWrite == 1,
		Write:  full || row.RoleWrite == 1,
		Manage: full,
		Owned:  owned,
	}, nil
}

// Can reports whether u may perform act on category categoryID. It is the
// single permission check point; see the package doc for the rule.
func (c *Checker) Can(ctx context.Context, u *auth.User, act Action, categoryID int64) (bool, error) {
	a, err := c.Access(ctx, u, categoryID)
	if err != nil {
		return false, err
	}
	return a.Allows(act), nil
}

// ReadableCategory is one entry of the readable set with u's flags.
type ReadableCategory struct {
	ID            int64
	Name          string
	Slug          string
	OwnerID       int64
	OwnerUsername string
	Owned         bool
	Shared        bool // visible through a role grant and not owned
	CanWrite      bool
	CanManage     bool
	DocumentCount int64 // non-archived
}

// Readable returns the categories u can read (owned ∪ role-granted; admin:
// all), owned first, then by name (case-insensitive).
func (c *Checker) Readable(ctx context.Context, u *auth.User) ([]ReadableCategory, error) {
	return c.readable(ctx, u, 0)
}

// ReadableIDs returns just the ids of u's readable set (sorted), for
// permission filters applied inside other SQL queries (search).
func (c *Checker) ReadableIDs(ctx context.Context, u *auth.User) ([]int64, error) {
	if u == nil {
		return []int64{}, nil
	}
	ids, err := c.q.ListReadableCategoryIDs(ctx, gen.ListReadableCategoryIDsParams{UserID: u.ID, IsAdmin: boolInt(u.IsAdmin())})
	if err != nil {
		return nil, fmt.Errorf("rbac: readable category ids: %w", err)
	}
	return ids, nil
}

// ReadableOne returns category id from u's readable set, or ok=false when it
// does not exist or is hidden from u.
func (c *Checker) ReadableOne(ctx context.Context, u *auth.User, id int64) (rc ReadableCategory, ok bool, err error) {
	if id <= 0 {
		return rc, false, nil
	}
	list, err := c.readable(ctx, u, id)
	if err != nil || len(list) == 0 {
		return rc, false, err
	}
	return list[0], true, nil
}

// Writable returns the categories u can create and edit documents in.
func (c *Checker) Writable(ctx context.Context, u *auth.User) ([]ReadableCategory, error) {
	all, err := c.Readable(ctx, u)
	if err != nil {
		return nil, err
	}
	out := all[:0]
	for _, rc := range all {
		if rc.CanWrite {
			out = append(out, rc)
		}
	}
	return out, nil
}

func (c *Checker) readable(ctx context.Context, u *auth.User, onlyID int64) ([]ReadableCategory, error) {
	if u == nil {
		return []ReadableCategory{}, nil
	}
	admin := u.IsAdmin()
	rows, err := c.q.ListReadableCategories(ctx, gen.ListReadableCategoriesParams{
		UserID: u.ID, IsAdmin: boolInt(admin), OnlyID: onlyID,
	})
	if err != nil {
		return nil, fmt.Errorf("rbac: readable categories: %w", err)
	}
	out := make([]ReadableCategory, len(rows))
	for i, r := range rows {
		owned := r.Owned == 1
		out[i] = ReadableCategory{
			ID: r.ID, Name: r.Name, Slug: r.Slug, OwnerID: r.OwnerID, OwnerUsername: r.OwnerUsername,
			Owned: owned, Shared: !owned && r.RoleRead == 1, CanWrite: r.CanWrite == 1, CanManage: owned || admin, DocumentCount: r.DocumentCount,
		}
	}
	return out, nil
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
