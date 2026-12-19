package rbac

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/vukilis/bedocu/internal/db/gen"
)

// Effective access (v6.0.0): Admin → Projects "Check access…" explains what
// one user may do in one project and why. The levels come from the same
// views as every permission check (acl_project_grants, acl_collection_grants);
// the resolution below mirrors the lvl fragment of queries/permissions.sql.

// EffectiveLevel is a resolved level: none, the four grant levels, or full
// (admin or owner).
type EffectiveLevel string

// The resolved levels, lowest first.
const (
	EffectiveNone   EffectiveLevel = "none"
	EffectiveView   EffectiveLevel = "view"
	EffectiveRead   EffectiveLevel = "read"
	EffectiveWrite  EffectiveLevel = "write"
	EffectiveManage EffectiveLevel = "manage"
	EffectiveFull   EffectiveLevel = "full"
)

// effectiveOf maps a numeric level (1 view .. 4 manage) to its name.
func effectiveOf(lvl int64) EffectiveLevel {
	switch {
	case lvl >= lvlManage:
		return EffectiveManage
	case lvl >= lvlWrite:
		return EffectiveWrite
	case lvl >= lvlRead:
		return EffectiveRead
	case lvl >= lvlView:
		return EffectiveView
	default:
		return EffectiveNone
	}
}

// Source kinds: why a user has a level somewhere.
const (
	SourceAdmin = "admin"
	SourceOwner = "owner"
	SourceRole  = "role"
	SourceUser  = "user"
	SourceGroup = "group"
)

// AccessSource is one reason for a level: the admin role, ownership, or a
// role binding, a user entry or a group entry. Override marks a collection
// entry that replaces the same subject's project entry there.
type AccessSource struct {
	Kind     string // admin | owner | role | user | group
	ID       int64  // the role, user or group (0 for admin and owner)
	Name     string
	Level    EffectiveLevel
	Override bool
}

// LocationAccess is the level at one location and its sources.
type LocationAccess struct {
	Level   EffectiveLevel
	Sources []AccessSource
}

// CollectionEffective is one collection with the user's level in it.
type CollectionEffective struct {
	ID   int64
	Name string
	LocationAccess
}

// AccessSubject is the user whose access is resolved.
type AccessSubject struct {
	ID       int64
	Username string
	IsAdmin  bool
}

// EffectiveAccess is a user's access at the root and in every collection of
// a project.
type EffectiveAccess struct {
	ProjectID   int64
	ProjectName string
	OwnerID     int64
	Root        LocationAccess
	Collections []CollectionEffective
}

type subjectKey struct {
	kind string // r | u | g as the views spell it
	id   int64
}

// EffectiveAccess resolves u's access in project projectID
// (ErrProjectNotFound).
func (m *Manager) EffectiveAccess(ctx context.Context, u AccessSubject, projectID int64) (EffectiveAccess, error) {
	q := m.db.Read
	p, err := q.GetProject(ctx, projectID)
	if errors.Is(err, sql.ErrNoRows) {
		return EffectiveAccess{}, ErrProjectNotFound
	}
	if err != nil {
		return EffectiveAccess{}, fmt.Errorf("rbac: effective access: %w", err)
	}
	pgs, err := q.AdminAccessProjectGrants(ctx, gen.AdminAccessProjectGrantsParams{UserID: u.ID, ProjectID: projectID})
	if err != nil {
		return EffectiveAccess{}, fmt.Errorf("rbac: effective access grants: %w", err)
	}
	cgs, err := q.AdminAccessCollectionGrants(ctx, gen.AdminAccessCollectionGrantsParams{UserID: u.ID, ProjectID: projectID})
	if err != nil {
		return EffectiveAccess{}, fmt.Errorf("rbac: effective access collection grants: %w", err)
	}
	colls, err := q.ListProjectCollections(ctx, projectID)
	if err != nil {
		return EffectiveAccess{}, fmt.Errorf("rbac: effective access collections: %w", err)
	}
	names, err := m.subjectNames(ctx, u, pgs)
	if err != nil {
		return EffectiveAccess{}, err
	}

	// Admin and owner come first and make the level full everywhere.
	var full []AccessSource
	if u.IsAdmin {
		full = append(full, AccessSource{Kind: SourceAdmin, Level: EffectiveFull})
	}
	if p.OwnerID == u.ID {
		full = append(full, AccessSource{Kind: SourceOwner, Level: EffectiveFull})
	}
	resolve := func(override func(subjectKey) (int64, bool)) LocationAccess {
		la := LocationAccess{Level: EffectiveNone, Sources: append([]AccessSource{}, full...)}
		var best int64
		for _, g := range pgs {
			k := subjectKey{g.Kind, g.SubjectID}
			lvl, over := g.Lvl, false
			if override != nil {
				if cl, ok := override(k); ok {
					lvl, over = cl, true
				}
			}
			best = max(best, lvl)
			la.Sources = append(la.Sources, AccessSource{
				Kind: sourceKind(g.Kind), ID: g.SubjectID, Name: names[k], Level: effectiveOf(lvl), Override: over,
			})
		}
		la.Level = effectiveOf(best)
		if len(full) > 0 {
			la.Level = EffectiveFull
		}
		return la
	}

	out := EffectiveAccess{ProjectID: p.ID, ProjectName: p.Name, OwnerID: p.OwnerID, Root: resolve(nil)}
	byColl := make(map[int64]map[subjectKey]int64)
	for _, g := range cgs {
		if byColl[g.CollectionID] == nil {
			byColl[g.CollectionID] = map[subjectKey]int64{}
		}
		byColl[g.CollectionID][subjectKey{g.Kind, g.SubjectID}] = g.Lvl
	}
	out.Collections = make([]CollectionEffective, len(colls))
	for i, c := range colls {
		over := byColl[c.ID]
		out.Collections[i] = CollectionEffective{ID: c.ID, Name: c.Name, LocationAccess: resolve(func(k subjectKey) (int64, bool) {
			l, ok := over[k]
			return l, ok
		})}
	}
	return out, nil
}

func sourceKind(k string) string {
	switch k {
	case "r":
		return SourceRole
	case "u":
		return SourceUser
	default:
		return SourceGroup
	}
}

// subjectNames names the roles and groups of the grants (the user entry
// is the user itself).
func (m *Manager) subjectNames(ctx context.Context, u AccessSubject, gs []gen.AdminAccessProjectGrantsRow) (map[subjectKey]string, error) {
	out := make(map[subjectKey]string, len(gs))
	var needRoles, needGroups bool
	for _, g := range gs {
		switch g.Kind {
		case "r":
			needRoles = true
		case "g":
			needGroups = true
		default:
			out[subjectKey{g.Kind, g.SubjectID}] = u.Username
		}
	}
	if needRoles {
		roles, err := m.db.Read.ListRoles(ctx)
		if err != nil {
			return nil, fmt.Errorf("rbac: effective access roles: %w", err)
		}
		for _, r := range roles {
			out[subjectKey{"r", r.ID}] = r.Name
		}
	}
	if needGroups {
		groups, err := m.db.Read.ListGroups(ctx)
		if err != nil {
			return nil, fmt.Errorf("rbac: effective access groups: %w", err)
		}
		for _, g := range groups {
			out[subjectKey{"g", g.ID}] = g.Name
		}
	}
	return out, nil
}
