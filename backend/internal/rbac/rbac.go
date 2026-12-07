// Package rbac is the single place where category access is decided
// (AGENTS.md "Permissions (RBAC)"). Handlers call Checker.Can before every
// service call that touches a category or its documents, and list endpoints
// use Checker.Visible (sidebar) or Checker.Readable (content) for the
// permission-filtered category set.
//
// Access rule for a user U and a category C:
//   - admin:  everything;
//   - owner:  everything (view, read, write, manage = rename/delete);
//   - a role of U with a category_permissions row for C: the row → view
//     (the category and its document titles), can_read → view + read
//     (content), can_write → view + read + write. Manage stays with the
//     owner and admins;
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
	// View: see the category and its documents' titles, not their content.
	View Action = iota + 1
	// Read: also read the documents' content, versions and attachments.
	Read
	// Write: create, edit, move and archive documents in the category.
	Write
	// Manage: rename or delete the category itself (owner or admin only).
	Manage
)

func (a Action) String() string {
	switch a {
	case View:
		return "view"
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
	View, Read, Write, Manage bool
	Owned                     bool
}

// Allows reports whether the access level permits a.
func (a Access) Allows(act Action) bool {
	switch act {
	case View:
		return a.View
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
		View:   full || row.RoleView == 1,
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

// VisibleCategory is one entry of the visible set with u's flags.
type VisibleCategory struct {
	ID            int64
	Name          string
	Slug          string
	OwnerID       int64
	OwnerUsername string
	Owned         bool
	Shared        bool // visible through a role grant and not owned
	CanRead       bool // false: view-only (titles, no content)
	CanWrite      bool
	CanManage     bool
	DocumentCount int64 // non-archived
}

// Visible returns the categories u can see (owned ∪ role-granted, view-only
// bindings included; admin: all), owned first, then by name
// (case-insensitive). This is the sidebar set; use Readable for anything
// that exposes document content.
func (c *Checker) Visible(ctx context.Context, u *auth.User) ([]VisibleCategory, error) {
	return c.visible(ctx, u, 0)
}

// Readable returns the visible categories whose content u can read.
func (c *Checker) Readable(ctx context.Context, u *auth.User) ([]VisibleCategory, error) {
	all, err := c.Visible(ctx, u)
	if err != nil {
		return nil, err
	}
	out := all[:0]
	for _, vc := range all {
		if vc.CanRead {
			out = append(out, vc)
		}
	}
	return out, nil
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

// VisibleOne returns category id from u's visible set, or ok=false when it
// does not exist or is hidden from u.
func (c *Checker) VisibleOne(ctx context.Context, u *auth.User, id int64) (rc VisibleCategory, ok bool, err error) {
	if id <= 0 {
		return rc, false, nil
	}
	list, err := c.visible(ctx, u, id)
	if err != nil || len(list) == 0 {
		return rc, false, err
	}
	return list[0], true, nil
}

// Writable returns the categories u can create and edit documents in.
func (c *Checker) Writable(ctx context.Context, u *auth.User) ([]VisibleCategory, error) {
	all, err := c.Visible(ctx, u)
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

func (c *Checker) visible(ctx context.Context, u *auth.User, onlyID int64) ([]VisibleCategory, error) {
	if u == nil {
		return []VisibleCategory{}, nil
	}
	admin := u.IsAdmin()
	rows, err := c.q.ListVisibleCategories(ctx, gen.ListVisibleCategoriesParams{
		UserID: u.ID, IsAdmin: boolInt(admin), OnlyID: onlyID,
	})
	if err != nil {
		return nil, fmt.Errorf("rbac: visible categories: %w", err)
	}
	out := make([]VisibleCategory, len(rows))
	for i, r := range rows {
		owned := r.Owned == 1
		out[i] = VisibleCategory{
			ID: r.ID, Name: r.Name, Slug: r.Slug, OwnerID: r.OwnerID, OwnerUsername: r.OwnerUsername,
			Owned: owned, Shared: !owned && r.RoleView == 1, CanRead: r.CanRead == 1, CanWrite: r.CanWrite == 1,
			CanManage: owned || admin, DocumentCount: r.DocumentCount,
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
