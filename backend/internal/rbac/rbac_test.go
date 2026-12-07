package rbac

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

type fixture struct {
	d                                              *db.DB
	admin, owner, viewer, reader, writer, stranger *auth.User
	cat, otherCat                                  int64
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "rbac.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })

	f := &fixture{d: d}
	mkUser := func(name string, roles ...string) *auth.User {
		u, err := d.Write.CreateUser(ctx, gen.CreateUserParams{Username: name, PasswordHash: "x", Now: 1})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range roles {
			role, err := d.Write.GetRoleByName(ctx, r)
			if err != nil {
				t.Fatal(err)
			}
			if err := d.Write.AddUserRole(ctx, gen.AddUserRoleParams{UserID: u.ID, RoleID: role.ID}); err != nil {
				t.Fatal(err)
			}
		}
		return &auth.User{ID: u.ID, Username: name, Roles: roles}
	}
	mkRole := func(name string) {
		if _, err := d.Write.CreateRole(ctx, gen.CreateRoleParams{Name: name, CreatedAt: 1}); err != nil {
			t.Fatal(err)
		}
	}
	mkRole("viewers")
	mkRole("readers")
	mkRole("writers")
	mkRole("unrelated")

	f.admin = mkUser("admin", "admin")
	f.owner = mkUser("owner", "user")
	f.viewer = mkUser("viewer", "user", "viewers")
	f.reader = mkUser("reader", "user", "readers")
	f.writer = mkUser("writer", "user", "writers")
	f.stranger = mkUser("stranger", "user", "unrelated")

	mkCat := func(owner int64, name string) int64 {
		c, err := d.Write.CreateCategory(ctx, gen.CreateCategoryParams{OwnerID: owner, Name: name, Slug: name, Now: 1})
		if err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	f.cat = mkCat(f.owner.ID, "shared")
	f.otherCat = mkCat(f.owner.ID, "private")

	// Role grants (role management is Phase 6; plain SQL here).
	for _, q := range []string{
		`INSERT INTO category_permissions (role_id, category_id, can_read, can_write)
		 SELECT id, ?, 0, 0 FROM roles WHERE name = 'viewers'`,
		`INSERT INTO category_permissions (role_id, category_id, can_read, can_write)
		 SELECT id, ?, 1, 0 FROM roles WHERE name = 'readers'`,
		`INSERT INTO category_permissions (role_id, category_id, can_read, can_write)
		 SELECT id, ?, 1, 1 FROM roles WHERE name = 'writers'`,
	} {
		if _, err := d.WriteDB.ExecContext(ctx, q, f.cat); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func TestCan(t *testing.T) {
	f := newFixture(t)
	c := New(f.d)
	ctx := context.Background()

	tests := []struct {
		name string
		user *auth.User
		cat  int64
		want map[Action]bool
	}{
		{"admin", f.admin, f.cat, map[Action]bool{View: true, Read: true, Write: true, Manage: true}},
		{"owner", f.owner, f.cat, map[Action]bool{View: true, Read: true, Write: true, Manage: true}},
		{"role view", f.viewer, f.cat, map[Action]bool{View: true}},
		{"role read", f.reader, f.cat, map[Action]bool{View: true, Read: true}},
		{"role write", f.writer, f.cat, map[Action]bool{View: true, Read: true, Write: true}},
		{"no access", f.stranger, f.cat, map[Action]bool{}},
		{"role view, other category", f.viewer, f.otherCat, map[Action]bool{}},
		{"role read, other category", f.reader, f.otherCat, map[Action]bool{}},
		{"admin, other category", f.admin, f.otherCat, map[Action]bool{View: true, Read: true, Write: true, Manage: true}},
		{"admin, missing category", f.admin, 999, map[Action]bool{}},
		{"anonymous", nil, f.cat, map[Action]bool{}},
	}
	for _, tt := range tests {
		for _, act := range []Action{View, Read, Write, Manage} {
			t.Run(tt.name+"/"+act.String(), func(t *testing.T) {
				got, err := c.Can(ctx, tt.user, act, tt.cat)
				if err != nil {
					t.Fatal(err)
				}
				if got != tt.want[act] {
					t.Fatalf("Can(%s) = %v, want %v", act, got, tt.want[act])
				}
			})
		}
	}
}

func TestVisible(t *testing.T) {
	f := newFixture(t)
	c := New(f.d)
	ctx := context.Background()

	// A category owned by the reader sorts before the shared one.
	if _, err := f.d.Write.CreateCategory(ctx, gen.CreateCategoryParams{OwnerID: f.reader.ID, Name: "zzz mine", Slug: "zzz", Now: 1}); err != nil {
		t.Fatal(err)
	}

	type flags struct {
		name                       string
		owned, read, write, manage bool
	}
	tests := []struct {
		name string
		user *auth.User
		want []flags
	}{
		{"admin sees all", f.admin, []flags{
			{"private", false, true, true, true}, {"shared", false, true, true, true}, {"zzz mine", false, true, true, true},
		}},
		{"owner", f.owner, []flags{{"private", true, true, true, true}, {"shared", true, true, true, true}}},
		{"viewer: view-only", f.viewer, []flags{{"shared", false, false, false, false}}},
		{"reader: owned first", f.reader, []flags{{"zzz mine", true, true, true, true}, {"shared", false, true, false, false}}},
		{"writer", f.writer, []flags{{"shared", false, true, true, false}}},
		{"stranger", f.stranger, []flags{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := c.Visible(ctx, tt.user)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("got %d categories %+v, want %d", len(got), got, len(tt.want))
			}
			for i, w := range tt.want {
				g := got[i]
				if g.Name != w.name || g.Owned != w.owned || g.CanRead != w.read || g.CanWrite != w.write || g.CanManage != w.manage {
					t.Fatalf("[%d] = %+v, want %+v", i, g, w)
				}
			}
		})
	}

	t.Run("VisibleOne hidden", func(t *testing.T) {
		if _, ok, err := c.VisibleOne(ctx, f.stranger, f.cat); err != nil || ok {
			t.Fatalf("ok=%v err=%v, want hidden", ok, err)
		}
		if rc, ok, err := c.VisibleOne(ctx, f.viewer, f.cat); err != nil || !ok || !rc.Shared || rc.CanRead || rc.CanWrite {
			t.Fatalf("viewer: rc=%+v ok=%v err=%v", rc, ok, err)
		}
		if rc, ok, err := c.VisibleOne(ctx, f.writer, f.cat); err != nil || !ok || !rc.CanWrite || !rc.Shared || rc.CanManage {
			t.Fatalf("rc=%+v ok=%v err=%v", rc, ok, err)
		}
	})
	t.Run("admin without role is not shared", func(t *testing.T) {
		rc, ok, err := c.VisibleOne(ctx, f.admin, f.cat)
		if err != nil || !ok || rc.Shared || rc.Owned || !rc.CanManage {
			t.Fatalf("rc=%+v ok=%v err=%v", rc, ok, err)
		}
	})
	t.Run("Readable leaves out view-only", func(t *testing.T) {
		got, err := c.Readable(ctx, f.viewer)
		if err != nil || len(got) != 0 {
			t.Fatalf("readable = %+v, err=%v", got, err)
		}
		ids, err := c.ReadableIDs(ctx, f.viewer)
		if err != nil || len(ids) != 0 {
			t.Fatalf("readable ids = %v, err=%v", ids, err)
		}
		got, err = c.Readable(ctx, f.reader)
		if err != nil || len(got) != 2 {
			t.Fatalf("reader readable = %+v, err=%v", got, err)
		}
	})
	t.Run("Writable", func(t *testing.T) {
		got, err := c.Writable(ctx, f.reader)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].Name != "zzz mine" {
			t.Fatalf("writable = %+v", got)
		}
	})
}
