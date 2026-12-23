// Package rbac is the single place where project access is decided
// (AGENTS.md "Permissions (RBAC)"). Handlers call Checker.Can before every
// service call that touches a project or its documents, and list endpoints
// use Checker.Visible (sidebar) or Checker.Readable (content) for the
// permission-filtered project set.
//
// Access rule for a user U and a project C:
//   - admin:  everything;
//   - owner:  everything (view, read, write, manage, own = rename/delete/
//     transfer);
//   - a subject of U (one of its roles, U itself, one of its groups) with a
//     project grant on C (role binding or ACL entry): the row → view (the
//     project and its document titles), can_read → read (content),
//     can_write → write, can_manage (user and group entries only) →
//     manage (write + that location's permissions and appearance). Own
//     stays with the owner and admins;
//   - inside a collection (and its folders), a collection grant of the same
//     subject replaces that subject's project level (it can narrow or widen
//     it, but never below view); a collection grant of a subject without a
//     project grant counts for nothing. The effective level is the max over
//     U's subjects (v2.4.0, v5.1.0);
//   - nobody else has any access (the API answers 404, not 403).
//
// Can/Access answer for the project root (project-scoped actions); CanAt/
// AccessAt for a location (document-level actions).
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

// Action is what a user wants to do with a project.
type Action int

const (
	// View: see the project and its documents' titles, not their content.
	View Action = iota + 1
	// Read: also read the documents' content, versions and attachments.
	Read
	// Write: create, edit, move and archive documents in the project.
	Write
	// Manage: write plus editing the location's permissions and appearance
	// (owner, admin or a manage entry).
	Manage
	// Own: rename, delete or transfer the project itself (owner or admin).
	Own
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
	case Own:
		return "own"
	default:
		return fmt.Sprintf("Action(%d)", int(a))
	}
}

// Checker answers permission questions from the read pool.
type Checker struct {
	q gen.Querier
}

// New returns a Checker reading from d's read pool.
func New(d *db.DB) *Checker { return &Checker{q: d.Read} }

// Role levels as the SQL of permissions.sql computes them.
const (
	lvlView   = 1
	lvlRead   = 2
	lvlWrite  = 3
	lvlManage = 4
)

// Access is the access a user has at one location of a project (the root
// or a collection).
type Access struct {
	View, Read, Write, Manage bool
	// Own: owner or admin (rename, delete, transfer the project).
	Own   bool
	Owned bool
	// AnyRead / AnyWrite: read / write at some location of the project (the
	// root or any collection), e.g. for attachments.
	AnyRead, AnyWrite bool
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
	case Own:
		return a.Own
	default:
		return false
	}
}

// accessFrom turns role levels into an Access; full is admin or owner.
func accessFrom(full, owned bool, lvl, anyLvl int64) Access {
	return Access{
		View:     full || lvl >= lvlView,
		Read:     full || lvl >= lvlRead,
		Write:    full || lvl >= lvlWrite,
		Manage:   full || lvl >= lvlManage,
		Own:      full,
		Owned:    owned,
		AnyRead:  full || anyLvl >= lvlRead,
		AnyWrite: full || anyLvl >= lvlWrite,
	}
}

// Access returns u's access at the root of project projectID: the level of
// project-scoped actions (collections, project templates, project-root
// notes). A project that does not exist yields the zero Access (no access)
// and no error, so callers answer 404 for "missing" and "hidden" alike.
func (c *Checker) Access(ctx context.Context, u *auth.User, projectID int64) (Access, error) {
	return c.AccessAt(ctx, u, projectID, nil)
}

// AccessAt returns u's access at a location of project projectID:
// collectionID nil is the project root, else a collection of that project
// (its folders inherit it). The rule (closest binding wins, max over roles)
// is computed in one SQL statement (permissions.sql ProjectAccess).
func (c *Checker) AccessAt(ctx context.Context, u *auth.User, projectID int64, collectionID *int64) (Access, error) {
	if u == nil {
		return Access{}, nil
	}
	var coll int64
	if collectionID != nil {
		coll = *collectionID
	}
	row, err := c.q.ProjectAccess(ctx, gen.ProjectAccessParams{UserID: u.ID, CollectionID: coll, ProjectID: projectID})
	if errors.Is(err, sql.ErrNoRows) {
		return Access{}, nil
	}
	if err != nil {
		return Access{}, fmt.Errorf("rbac: project access: %w", err)
	}
	owned := row.Owned == 1
	return accessFrom(owned || u.IsAdmin(), owned, row.Lvl, row.AnyLvl), nil
}

// Can reports whether u may perform act at the root of project projectID
// (project-scoped actions). It is the single permission check point; see
// the package doc for the rule.
func (c *Checker) Can(ctx context.Context, u *auth.User, act Action, projectID int64) (bool, error) {
	return c.CanAt(ctx, u, act, projectID, nil)
}

// CanAt reports whether u may perform act at a location (collectionID nil =
// the project root). Document-level actions use the note's location.
func (c *Checker) CanAt(ctx context.Context, u *auth.User, act Action, projectID int64, collectionID *int64) (bool, error) {
	a, err := c.AccessAt(ctx, u, projectID, collectionID)
	if err != nil {
		return false, err
	}
	return a.Allows(act), nil
}

// CollectionAccess is one collection of a project with u's access in it.
type CollectionAccess struct {
	gen.Collection
	Access
}

// Collections returns the collections of project projectID (display order)
// with u's effective access in each. The caller has checked that u can see
// the project.
func (c *Checker) Collections(ctx context.Context, u *auth.User, projectID int64) ([]CollectionAccess, error) {
	if u == nil {
		return []CollectionAccess{}, nil
	}
	rows, err := c.q.ListCollectionAccess(ctx, gen.ListCollectionAccessParams{
		IsAdmin: boolInt(u.IsAdmin()), UserID: u.ID, ProjectID: projectID,
	})
	if err != nil {
		return nil, fmt.Errorf("rbac: collection access: %w", err)
	}
	out := make([]CollectionAccess, len(rows))
	for i, r := range rows {
		// The query already maps admin and owner to the manage level; Own
		// and Owned are project facts, not filled in here.
		out[i] = CollectionAccess{Collection: r.Collection, Access: accessFrom(false, false, r.Lvl, r.Lvl)}
	}
	return out, nil
}

// VisibleProject is one entry of the visible set with u's flags.
type VisibleProject struct {
	ID            int64
	Name          string
	Slug          string
	OwnerID       int64
	OwnerUsername string
	Icon          string
	Color         string
	Owned         bool
	Shared        bool  // visible through a role grant and not owned
	CanRead       bool  // at the project root; false: view-only (titles, no content)
	CanWrite      bool  // at the project root
	AnyRead       bool  // read at some location (root or a collection)
	AnyWrite      bool  // write at some location
	CanManage     bool  // manage at the root (permissions, appearance)
	CanRename     bool  // owner or admin (rename, delete, transfer)
	DocumentCount int64 // non-archived
}

// Visible returns the projects u can see (owned ∪ role-granted, view-only
// bindings included; admin: all), owned first, then by name
// (case-insensitive). This is the sidebar set; use Readable for anything
// that exposes document content.
func (c *Checker) Visible(ctx context.Context, u *auth.User) ([]VisibleProject, error) {
	return c.visible(ctx, u, 0)
}

// Readable returns the visible projects where u can read some content
// (AnyRead: the root or at least one collection). Which notes of them u may
// read is decided per location inside the SQL of the content lists.
func (c *Checker) Readable(ctx context.Context, u *auth.User) ([]VisibleProject, error) {
	all, err := c.Visible(ctx, u)
	if err != nil {
		return nil, err
	}
	out := all[:0]
	for _, vc := range all {
		if vc.AnyRead {
			out = append(out, vc)
		}
	}
	return out, nil
}

// ReadableIDs returns the ids of the projects where u can read at some
// location (sorted): the candidate set of search, whose query applies the
// per-location rule itself.
func (c *Checker) ReadableIDs(ctx context.Context, u *auth.User) ([]int64, error) {
	if u == nil {
		return []int64{}, nil
	}
	ids, err := c.q.ListReadableProjectIDs(ctx, gen.ListReadableProjectIDsParams{UserID: u.ID, IsAdmin: boolInt(u.IsAdmin())})
	if err != nil {
		return nil, fmt.Errorf("rbac: readable project ids: %w", err)
	}
	return ids, nil
}

// CanSeeAvatar reports whether u may see the avatar of user targetID: their
// own, any for admins, else that of an active user who can read some project
// that u can read too.
func (c *Checker) CanSeeAvatar(ctx context.Context, u *auth.User, targetID int64) (bool, error) {
	if u == nil {
		return false, nil
	}
	if u.ID == targetID || u.IsAdmin() {
		return true, nil
	}
	n, err := c.q.CountSharedReadableProjects(ctx, gen.CountSharedReadableProjectsParams{TargetID: targetID, ViewerID: u.ID})
	if err != nil {
		return false, fmt.Errorf("rbac: shared readable projects: %w", err)
	}
	return n > 0, nil
}

// VisibleOne returns project id from u's visible set, or ok=false when it
// does not exist or is hidden from u.
func (c *Checker) VisibleOne(ctx context.Context, u *auth.User, id int64) (rc VisibleProject, ok bool, err error) {
	if id <= 0 {
		return rc, false, nil
	}
	list, err := c.visible(ctx, u, id)
	if err != nil || len(list) == 0 {
		return rc, false, err
	}
	return list[0], true, nil
}

// Writable returns the projects u can write at the root (project-scoped
// writes: collections, project templates, backup import targets).
func (c *Checker) Writable(ctx context.Context, u *auth.User) ([]VisibleProject, error) {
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

func (c *Checker) visible(ctx context.Context, u *auth.User, onlyID int64) ([]VisibleProject, error) {
	if u == nil {
		return []VisibleProject{}, nil
	}
	admin := u.IsAdmin()
	rows, err := c.q.ListVisibleProjects(ctx, gen.ListVisibleProjectsParams{
		UserID: u.ID, IsAdmin: boolInt(admin), OnlyID: onlyID,
	})
	if err != nil {
		return nil, fmt.Errorf("rbac: visible projects: %w", err)
	}
	out := make([]VisibleProject, len(rows))
	for i, r := range rows {
		owned := r.Owned == 1
		a := accessFrom(owned || admin, owned, r.Lvl, r.AnyLvl)
		out[i] = VisibleProject{
			ID: r.ID, Name: r.Name, Slug: r.Slug, OwnerID: r.OwnerID, OwnerUsername: r.OwnerUsername,
			Icon: r.Icon, Color: r.Color,
			Owned: owned, Shared: !owned && r.Lvl >= lvlView, CanRead: a.Read, CanWrite: a.Write,
			AnyRead: a.AnyRead, AnyWrite: a.AnyWrite,
			CanManage: a.Manage, CanRename: a.Own, DocumentCount: r.DocumentCount,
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
