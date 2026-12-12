package rbac

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

// level is an Access as a number: 0 none, 1 view, 2 read, 3 write.
func level(a Access) int {
	switch {
	case a.Write:
		return 3
	case a.Read:
		return 2
	case a.View:
		return 1
	}
	return 0
}

// grantOf maps 1/2/3 to a Grant (0: no row).
func grantOf(l int) Grant {
	return Grant{View: l >= 1, Read: l >= 2, Write: l >= 3}
}

func levelName(l int) Level {
	return [...]Level{"", LevelView, LevelRead, LevelWrite}[l]
}

// TestCollectionOverrideMatrix: every project binding × collection override
// for one role, the effective level at the project root and inside the
// collection (and inside a sibling collection without an override).
func TestCollectionOverrideMatrix(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	c, m := New(d), NewManager(d)

	owner, err := d.Write.CreateUser(ctx, gen.CreateUserParams{Username: "owner", PasswordHash: "x", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	// One user per case, each with its own role, so the cases are independent.
	for pl := 0; pl <= 3; pl++ {
		for ol := 0; ol <= 3; ol++ {
			t.Run(fmt.Sprintf("project=%s/override=%s", levelName(pl), levelName(ol)), func(t *testing.T) {
				name := fmt.Sprintf("u%d%d", pl, ol)
				u, err := d.Write.CreateUser(ctx, gen.CreateUserParams{Username: name, PasswordHash: "x", Now: 1})
				if err != nil {
					t.Fatal(err)
				}
				role, err := d.Write.CreateRole(ctx, gen.CreateRoleParams{Name: "r" + name, CreatedAt: 1})
				if err != nil {
					t.Fatal(err)
				}
				if err := d.Write.AddUserRole(ctx, gen.AddUserRoleParams{UserID: u.ID, RoleID: role.ID}); err != nil {
					t.Fatal(err)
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
					if err := m.SetBinding(ctx, role.ID, p.ID, grantOf(pl)); err != nil {
						t.Fatal(err)
					}
				}
				if ol > 0 {
					err := m.SetCollectionOverride(ctx, role.ID, coll.ID, levelName(ol))
					if pl == 0 {
						// The API refuses an override without a binding...
						if !errors.Is(err, ErrRoleNotBound) {
							t.Fatalf("override without binding: err = %v", err)
						}
						// ...and a stray row (e.g. raw SQL) still counts for nothing.
						if err := d.Write.UpsertCollectionPermission(ctx, gen.UpsertCollectionPermissionParams{
							RoleID: role.ID, CollectionID: coll.ID, CanRead: ol >= 2, CanWrite: ol >= 3,
						}); err != nil {
							t.Fatal(err)
						}
					} else if err != nil {
						t.Fatal(err)
					}
				}
				user := &auth.User{ID: u.ID, Username: name, Roles: []string{"user", role.Name}}

				wantColl := pl
				if pl > 0 && ol > 0 {
					wantColl = ol // the override replaces the binding, narrower or wider
				}
				root, err := c.Access(ctx, user, p.ID)
				if err != nil {
					t.Fatal(err)
				}
				in, err := c.AccessAt(ctx, user, p.ID, &coll.ID)
				if err != nil {
					t.Fatal(err)
				}
				other, err := c.AccessAt(ctx, user, p.ID, &sib.ID)
				if err != nil {
					t.Fatal(err)
				}
				if got := level(root); got != pl {
					t.Errorf("root = %d, want %d", got, pl)
				}
				if got := level(in); got != wantColl {
					t.Errorf("collection = %d, want %d", got, wantColl)
				}
				if got := level(other); got != pl {
					t.Errorf("sibling collection = %d, want %d", got, pl)
				}
				anyLvl := max(pl, wantColl)
				if root.AnyRead != (anyLvl >= 2) || root.AnyWrite != (anyLvl >= 3) {
					t.Errorf("any read/write = %v/%v, want level %d", root.AnyRead, root.AnyWrite, anyLvl)
				}
				if root.Manage || in.Manage {
					t.Error("a role never manages")
				}

				// The list paths agree with the single checks.
				list, err := c.Collections(ctx, user, p.ID)
				if err != nil {
					t.Fatal(err)
				}
				if len(list) != 2 || level(list[0].Access) != wantColl || level(list[1].Access) != pl {
					t.Errorf("Collections = %+v, want %d, %d", list, wantColl, pl)
				}
				vp, ok, err := c.VisibleOne(ctx, user, p.ID)
				if err != nil {
					t.Fatal(err)
				}
				if ok != (pl > 0) {
					t.Fatalf("visible = %v, want %v (visibility is project-level)", ok, pl > 0)
				}
				if ok && (vp.CanRead != (pl >= 2) || vp.CanWrite != (pl >= 3) || vp.AnyRead != (anyLvl >= 2) || vp.AnyWrite != (anyLvl >= 3)) {
					t.Errorf("visible flags = %+v", vp)
				}
				ids, err := c.ReadableIDs(ctx, user)
				if err != nil {
					t.Fatal(err)
				}
				if slices.Contains(ids, p.ID) != (anyLvl >= 2) {
					t.Errorf("ReadableIDs = %v, want project %d: %v", ids, p.ID, anyLvl >= 2)
				}
			})
		}
	}
}

// TestCollectionOverrideRoles: several roles take the max, admin and owner
// are never narrowed, hidden projects stay hidden, and deleting a binding
// or moving the collection drops the overrides.
func TestCollectionOverrideRoles(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	c, m := New(f.d), NewManager(f.d)

	coll, err := f.d.Write.CreateCollection(ctx, gen.CreateCollectionParams{ProjectID: f.cat, Name: "c", Slug: "c", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	roleID := func(name string) int64 {
		r, err := f.d.Write.GetRoleByName(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		return r.ID
	}
	writers, readers := roleID("writers"), roleID("readers")
	// "multi" holds writers and readers; writers is narrowed to view in c.
	multi := &auth.User{ID: f.writer.ID, Username: "writer", Roles: []string{"user", "writers"}}
	if err := f.d.Write.AddUserRole(ctx, gen.AddUserRoleParams{UserID: f.writer.ID, RoleID: readers}); err != nil {
		t.Fatal(err)
	}
	if err := m.SetCollectionOverride(ctx, writers, coll.ID, LevelView); err != nil {
		t.Fatal(err)
	}
	// readers narrowed too: an override for every role of the owner/admin
	// must not matter either.
	if err := m.SetCollectionOverride(ctx, readers, coll.ID, LevelView); err != nil {
		t.Fatal(err)
	}
	if err := f.d.Write.AddUserRole(ctx, gen.AddUserRoleParams{UserID: f.owner.ID, RoleID: writers}); err != nil {
		t.Fatal(err)
	}
	if err := m.SetCollectionOverride(ctx, readers, coll.ID, LevelRead); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		user *auth.User
		want int
	}{
		{"max over roles: view (writers) vs read (readers)", multi, 2},
		{"owner with a narrowed role is full", f.owner, 3},
		{"admin is full", f.admin, 3},
		{"stranger: hidden", f.stranger, 0},
		{"viewer: no override, inherits view", f.viewer, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, err := c.AccessAt(ctx, tt.user, f.cat, &coll.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got := level(a); got != tt.want {
				t.Fatalf("level = %d, want %d", got, tt.want)
			}
		})
	}

	t.Run("deleting the binding drops the role's overrides", func(t *testing.T) {
		if err := m.DeleteBinding(ctx, readers, f.cat); err != nil {
			t.Fatal(err)
		}
		if l, err := m.CollectionLevel(ctx, readers, coll.ID); err != nil || l != "" {
			t.Fatalf("override after unbind = %q, %v", l, err)
		}
		if l, err := m.CollectionLevel(ctx, writers, coll.ID); err != nil || l != LevelView {
			t.Fatalf("other role's override = %q, %v", l, err)
		}
		// Rebinding does not resurrect it.
		if err := m.SetBinding(ctx, readers, f.cat, grantOf(2)); err != nil {
			t.Fatal(err)
		}
		if l, _ := m.CollectionLevel(ctx, readers, coll.ID); l != "" {
			t.Fatalf("override came back: %q", l)
		}
		// A zero Grant through SetBinding is a delete too.
		if err := m.SetCollectionOverride(ctx, readers, coll.ID, LevelWrite); err != nil {
			t.Fatal(err)
		}
		if err := m.SetBinding(ctx, readers, f.cat, Grant{}); err != nil {
			t.Fatal(err)
		}
		if l, _ := m.CollectionLevel(ctx, readers, coll.ID); l != "" {
			t.Fatalf("override after SetBinding(zero) = %q", l)
		}
	})

	t.Run("panel answers", func(t *testing.T) {
		pp, err := m.ProjectPermissions(ctx, f.cat)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, b := range pp.Bindings {
			names = append(names, string(b.Level)+":"+b.RoleName)
		}
		if !slices.Equal(names, []string{"view:viewers", "write:writers"}) {
			t.Fatalf("bindings = %v", names)
		}
		for _, r := range pp.Roles {
			if r.ID == AdminRoleID {
				t.Fatal("admin role is bindable")
			}
		}
		cp, err := m.CollectionPermissions(ctx, coll.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(cp.Inherited) != 2 || len(cp.Roles) != 2 || len(cp.Overrides) != 1 || cp.Overrides[0].RoleName != "writers" {
			t.Fatalf("collection panel = %+v", cp)
		}
		if err := m.SetCollectionOverride(ctx, roleID("unrelated"), coll.ID, LevelRead); !errors.Is(err, ErrRoleNotBound) {
			t.Fatalf("unbound role: err = %v", err)
		}
		if err := m.SetCollectionOverride(ctx, AdminRoleID, coll.ID, LevelRead); !errors.Is(err, ErrBuiltinRole) {
			t.Fatalf("admin role: err = %v", err)
		}
		if err := m.SetCollectionOverride(ctx, writers, 9999, LevelRead); !errors.Is(err, ErrCollectionNotFound) {
			t.Fatalf("missing collection: err = %v", err)
		}
	})
}
