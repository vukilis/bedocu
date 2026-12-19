package rbac

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/vukilis/bedocu/internal/db/dbtest"
	"github.com/vukilis/bedocu/internal/db/gen"
)

// TestEffectiveAccess: roles, user entries, group entries, collection
// overrides (wider and narrower), a collection-only grant, owner and admin.
func TestEffectiveAccess(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	m := NewManager(d)
	mkUser := func(name string) gen.User {
		u, err := d.Write.CreateUser(ctx, gen.CreateUserParams{Username: name, PasswordHash: "x", Now: 1})
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	owner, alice, bob, carol, dave := mkUser("owner"), mkUser("alice"), mkUser("bob"), mkUser("carol"), mkUser("dave")
	p, err := d.Write.CreateProject(ctx, gen.CreateProjectParams{OwnerID: owner.ID, Name: "Docs", Slug: "docs", Now: 1})
	must(err)
	a, err := d.Write.CreateCollection(ctx, gen.CreateCollectionParams{ProjectID: p.ID, Name: "A", Slug: "a", Now: 1})
	must(err)
	b, err := d.Write.CreateCollection(ctx, gen.CreateCollectionParams{ProjectID: p.ID, Name: "B", Slug: "b", Position: 1, Now: 1})
	must(err)

	team, err := m.CreateRole(ctx, "Team", "")
	must(err)
	solo, err := m.CreateRole(ctx, "Solo", "")
	must(err)
	must(d.Write.AddUserRole(ctx, gen.AddUserRoleParams{UserID: alice.ID, RoleID: team.ID}))
	must(d.Write.AddUserRole(ctx, gen.AddUserRoleParams{UserID: carol.ID, RoleID: solo.ID}))
	must(m.SetBinding(ctx, team.ID, p.ID, Grant{View: true}))
	must(m.SetCollectionOverride(ctx, team.ID, a.ID, LevelWrite))
	must(m.SetProjectACL(ctx, SubjectUser, alice.ID, p.ID, LevelRead))
	must(m.SetCollectionACL(ctx, SubjectUser, alice.ID, b.ID, LevelView))
	ops, err := m.CreateGroup(ctx, "Ops")
	must(err)
	_, _, _, err = m.AddGroupMember(ctx, ops.ID, bob.ID)
	must(err)
	must(m.SetProjectACL(ctx, SubjectGroup, ops.ID, p.ID, LevelManage))
	// A role bound only to a collection (no project binding) grants nothing.
	_, err = d.Writer().ExecContext(ctx,
		"INSERT INTO collection_permissions (role_id, collection_id, can_read, can_write) VALUES (?, ?, true, true)", solo.ID, a.ID)
	must(err)

	role := func(l EffectiveLevel, over bool) AccessSource {
		return AccessSource{Kind: SourceRole, ID: team.ID, Name: "Team", Level: l, Override: over}
	}
	aliceEntry := func(l EffectiveLevel, over bool) AccessSource {
		return AccessSource{Kind: SourceUser, ID: alice.ID, Name: "alice", Level: l, Override: over}
	}
	opsEntry := AccessSource{Kind: SourceGroup, ID: ops.ID, Name: "Ops", Level: EffectiveManage}
	loc := func(l EffectiveLevel, s ...AccessSource) LocationAccess {
		if s == nil {
			s = []AccessSource{}
		}
		return LocationAccess{Level: l, Sources: s}
	}

	for _, tc := range []struct {
		name       string
		user       AccessSubject
		root, a, b LocationAccess
	}{
		{"role and user entry, wider and narrower overrides",
			AccessSubject{ID: alice.ID, Username: "alice"},
			loc(EffectiveRead, role(EffectiveView, false), aliceEntry(EffectiveRead, false)),
			loc(EffectiveWrite, role(EffectiveWrite, true), aliceEntry(EffectiveRead, false)),
			loc(EffectiveView, role(EffectiveView, false), aliceEntry(EffectiveView, true))},
		{"group entry with manage",
			AccessSubject{ID: bob.ID, Username: "bob"},
			loc(EffectiveManage, opsEntry), loc(EffectiveManage, opsEntry), loc(EffectiveManage, opsEntry)},
		{"collection-only role grant gives nothing",
			AccessSubject{ID: carol.ID, Username: "carol"},
			loc(EffectiveNone), loc(EffectiveNone), loc(EffectiveNone)},
		{"no grants", AccessSubject{ID: dave.ID, Username: "dave"},
			loc(EffectiveNone), loc(EffectiveNone), loc(EffectiveNone)},
		{"owner", AccessSubject{ID: owner.ID, Username: "owner"},
			loc(EffectiveFull, AccessSource{Kind: SourceOwner, Level: EffectiveFull}),
			loc(EffectiveFull, AccessSource{Kind: SourceOwner, Level: EffectiveFull}),
			loc(EffectiveFull, AccessSource{Kind: SourceOwner, Level: EffectiveFull})},
		{"admin keeps the grants as extra sources",
			AccessSubject{ID: bob.ID, Username: "bob", IsAdmin: true},
			loc(EffectiveFull, AccessSource{Kind: SourceAdmin, Level: EffectiveFull}, opsEntry),
			loc(EffectiveFull, AccessSource{Kind: SourceAdmin, Level: EffectiveFull}, opsEntry),
			loc(EffectiveFull, AccessSource{Kind: SourceAdmin, Level: EffectiveFull}, opsEntry)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := m.EffectiveAccess(ctx, tc.user, p.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.ProjectName != "Docs" || got.OwnerID != owner.ID || len(got.Collections) != 2 ||
				got.Collections[0].Name != "A" || got.Collections[1].Name != "B" {
				t.Fatalf("project = %+v", got)
			}
			for _, c := range []struct {
				where     string
				got, want LocationAccess
			}{
				{"root", got.Root, tc.root},
				{"A", got.Collections[0].LocationAccess, tc.a},
				{"B", got.Collections[1].LocationAccess, tc.b},
			} {
				if !reflect.DeepEqual(c.got, c.want) {
					t.Errorf("%s = %+v, want %+v", c.where, c.got, c.want)
				}
			}
		})
	}

	if _, err := m.EffectiveAccess(ctx, AccessSubject{ID: alice.ID}, p.ID+100); !errors.Is(err, ErrProjectNotFound) {
		t.Fatalf("missing project: err = %v", err)
	}
}
