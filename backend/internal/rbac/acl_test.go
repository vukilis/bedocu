package rbac

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db/dbtest"
	"github.com/vukilis/bedocu/internal/db/gen"
)

// aclLevelNum is an Access as a number: 0 none .. 4 manage.
func aclLevelNum(a Access) int {
	if a.Manage {
		return 4
	}
	return level(a)
}

var aclLevels = [...]Level{"", LevelView, LevelRead, LevelWrite, LevelManage}

// TestACLMatrix: every project entry × collection entry, for a user entry
// and a group entry, gives the effective level at the root, inside the
// collection and in a sibling collection.
func TestACLMatrix(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	c, m := New(d), NewManager(d)
	owner, err := d.Write.CreateUser(ctx, gen.CreateUserParams{Username: "owner", PasswordHash: "x", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []Subject{SubjectUser, SubjectGroup} {
		for pl := 0; pl <= 4; pl++ {
			for ol := 0; ol <= 4; ol++ {
				t.Run(fmt.Sprintf("%s/project=%s/collection=%s", kind, aclLevels[pl], aclLevels[ol]), func(t *testing.T) {
					name := fmt.Sprintf("%s%d%d", kind[:1], pl, ol)
					u, err := d.Write.CreateUser(ctx, gen.CreateUserParams{Username: name, PasswordHash: "x", Now: 1})
					if err != nil {
						t.Fatal(err)
					}
					sid := u.ID
					if kind == SubjectGroup {
						g, err := m.CreateGroup(ctx, "g"+name)
						if err != nil {
							t.Fatal(err)
						}
						if _, _, _, err := m.AddGroupMember(ctx, g.ID, u.ID); err != nil {
							t.Fatal(err)
						}
						sid = g.ID
					}
					p, err := d.Write.CreateProject(ctx, gen.CreateProjectParams{OwnerID: owner.ID, Name: "p" + name, Slug: "p" + name, Now: 1})
					if err != nil {
						t.Fatal(err)
					}
					coll, err := d.Write.CreateCollection(ctx, gen.CreateCollectionParams{ProjectID: p.ID, Name: "c", Slug: "c", Now: 1})
					if err != nil {
						t.Fatal(err)
					}
					sib, err := d.Write.CreateCollection(ctx, gen.CreateCollectionParams{ProjectID: p.ID, Name: "s", Slug: "s", Now: 1})
					if err != nil {
						t.Fatal(err)
					}
					if pl > 0 {
						if err := m.SetProjectACL(ctx, kind, sid, p.ID, aclLevels[pl]); err != nil {
							t.Fatal(err)
						}
					}
					if ol > 0 {
						err := m.SetCollectionACL(ctx, kind, sid, coll.ID, aclLevels[ol])
						if pl == 0 {
							if !errors.Is(err, ErrSubjectNotBound) {
								t.Fatalf("entry without project entry: err = %v", err)
							}
						} else if err != nil {
							t.Fatal(err)
						}
					}
					au := &auth.User{ID: u.ID, Username: u.Username}
					want := map[string]int{"root": pl, "coll": pl, "sib": pl}
					if pl > 0 && ol > 0 {
						want["coll"] = ol
					}
					for where, at := range map[string]*int64{"root": nil, "coll": &coll.ID, "sib": &sib.ID} {
						a, err := c.AccessAt(ctx, au, p.ID, at)
						if err != nil {
							t.Fatal(err)
						}
						if got := aclLevelNum(a); got != want[where] {
							t.Errorf("%s: level %d, want %d", where, got, want[where])
						}
						if a.Own {
							t.Errorf("%s: Own for a non-owner", where)
						}
					}
					// Collections() agrees with AccessAt.
					list, err := c.Collections(ctx, au, p.ID)
					if err != nil {
						t.Fatal(err)
					}
					for _, ca := range list {
						w := want["sib"]
						if ca.ID == coll.ID {
							w = want["coll"]
						}
						if got := aclLevelNum(ca.Access); got != w {
							t.Errorf("Collections %s: level %d, want %d", ca.Name, got, w)
						}
					}
					// Visible / flags.
					vp, ok, err := c.VisibleOne(ctx, au, p.ID)
					if err != nil {
						t.Fatal(err)
					}
					if ok != (pl > 0) {
						t.Fatalf("visible = %v, want %v", ok, pl > 0)
					}
					if ok && (vp.CanManage != (pl == 4) || vp.CanRename) {
						t.Errorf("flags: manage %v rename %v", vp.CanManage, vp.CanRename)
					}
				})
			}
		}
	}
}

// Subjects combine (max over role, user and group), and a collection entry
// overrides only the same subject's project entry.
func TestACLSubjectsCombine(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	c, m := New(d), NewManager(d)
	owner, _ := d.Write.CreateUser(ctx, gen.CreateUserParams{Username: "owner", PasswordHash: "x", Now: 1})
	u, _ := d.Write.CreateUser(ctx, gen.CreateUserParams{Username: "bob", PasswordHash: "x", Now: 1})
	au := &auth.User{ID: u.ID, Username: u.Username}
	p, err := d.Write.CreateProject(ctx, gen.CreateProjectParams{OwnerID: owner.ID, Name: "p", Slug: "p", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	coll, err := d.Write.CreateCollection(ctx, gen.CreateCollectionParams{ProjectID: p.ID, Name: "c", Slug: "c", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	g, err := m.CreateGroup(ctx, "Team")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.CreateGroup(ctx, "team"); !errors.Is(err, ErrGroupNameTaken) {
		t.Fatalf("duplicate group name: %v", err)
	}
	at := func(coll *int64) int {
		t.Helper()
		a, err := c.AccessAt(ctx, au, p.ID, coll)
		if err != nil {
			t.Fatal(err)
		}
		return aclLevelNum(a)
	}

	// Group write at the project, user view: write everywhere.
	must(t, m.SetProjectACL(ctx, SubjectGroup, g.ID, p.ID, LevelWrite))
	must(t, m.SetProjectACL(ctx, SubjectUser, u.ID, p.ID, LevelView))
	if got := at(nil); got != 1 {
		t.Fatalf("not a member yet (user view only): %d", got)
	}
	if _, _, added, err := m.AddGroupMember(ctx, g.ID, u.ID); err != nil || !added {
		t.Fatalf("add member: %v %v", added, err)
	}
	if got := at(&coll.ID); got != 3 {
		t.Fatalf("group write: %d", got)
	}
	// The user's own collection entry (manage) wins in the collection; the
	// group's project grant is untouched by it.
	must(t, m.SetCollectionACL(ctx, SubjectUser, u.ID, coll.ID, LevelManage))
	if got := at(&coll.ID); got != 4 {
		t.Fatalf("user manage override: %d", got)
	}
	// Narrowing the group inside the collection does not narrow the user entry.
	must(t, m.SetCollectionACL(ctx, SubjectGroup, g.ID, coll.ID, LevelView))
	if got, root := at(&coll.ID), at(nil); got != 4 || root != 3 {
		t.Fatalf("coll %d root %d", got, root)
	}
	// Dropping the user's project entry drops its collection entry too.
	must(t, m.DeleteProjectACL(ctx, SubjectUser, u.ID, p.ID))
	if lvl, _ := m.CollectionACLLevel(ctx, SubjectUser, u.ID, coll.ID); lvl != "" {
		t.Fatalf("collection entry left: %q", lvl)
	}
	if got := at(&coll.ID); got != 1 {
		t.Fatalf("group view in collection: %d", got)
	}
	// Leaving the group removes its grant.
	if _, _, removed, err := m.RemoveGroupMember(ctx, g.ID, u.ID); err != nil || !removed {
		t.Fatalf("remove member: %v %v", removed, err)
	}
	if got := at(nil); got != 0 {
		t.Fatalf("after leaving: %d", got)
	}
	// A role binding still combines with a group entry.
	role, err := d.Write.CreateRole(ctx, gen.CreateRoleParams{Name: "r", CreatedAt: 1})
	if err != nil {
		t.Fatal(err)
	}
	must(t, d.Write.AddUserRole(ctx, gen.AddUserRoleParams{UserID: u.ID, RoleID: role.ID}))
	must(t, m.SetBinding(ctx, role.ID, p.ID, Grant{View: true, Read: true}))
	if got := at(nil); got != 2 {
		t.Fatalf("role read: %d", got)
	}
	// Deleting the group removes its entries (cascade).
	if _, err := m.DeleteGroup(ctx, g.ID); err != nil {
		t.Fatal(err)
	}
	perms, err := m.ProjectPermissions(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(perms.Groups) != 0 || len(perms.Users) != 0 || len(perms.Bindings) != 1 {
		t.Fatalf("permissions after group delete: %+v", perms)
	}
	// Readable set and members follow the entries.
	ids, err := c.ReadableIDs(ctx, au)
	if err != nil || len(ids) != 1 {
		t.Fatalf("readable: %v %v", ids, err)
	}
}

func TestDirectory(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	m := NewManager(d)
	for _, n := range []string{"alice", "alfred", "bob"} {
		if _, err := d.Write.CreateUser(ctx, gen.CreateUserParams{Username: n, PasswordHash: "x", Now: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.CreateGroup(ctx, "Alpha team"); err != nil {
		t.Fatal(err)
	}
	us, gs, err := m.Directory(ctx, "AL", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(us) != 2 || us[0].Username != "alfred" || len(gs) != 1 {
		t.Fatalf("directory: %+v %+v", us, gs)
	}
	us, _, err = m.Directory(ctx, "", 1)
	if err != nil || len(us) != 1 {
		t.Fatalf("limit: %+v %v", us, err)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
