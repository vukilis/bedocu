package rbac

import (
	"context"
	"errors"
	"testing"

	"github.com/vukilis/bedocu/internal/db/gen"
)

func TestRoleCRUD(t *testing.T) {
	f := newFixture(t)
	m := NewManager(f.d)
	ctx := context.Background()

	r, err := m.CreateRole(ctx, "  Editors ", "can edit docs")
	if err != nil || r.Name != "Editors" || r.Builtin {
		t.Fatalf("create = %+v, %v", r, err)
	}
	for _, tt := range []struct {
		name, role string
		want       error // nil: *InvalidError
	}{
		{"duplicate, case-insensitive", "editors", ErrRoleNameTaken},
		{"clashes with built-in", "ADMIN", ErrRoleNameTaken},
		{"empty", "  ", nil},
		{"too long", string(make([]rune, MaxRoleNameLen+1)), nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := m.CreateRole(ctx, tt.role, "")
			if tt.want == nil {
				var inv *InvalidError
				if !errors.As(err, &inv) {
					t.Fatalf("err = %v, want InvalidError", err)
				}
				return
			}
			if !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
		})
	}

	if err := m.UpdateRole(ctx, r.ID, "Writers2", "x"); err != nil {
		t.Fatal(err)
	}
	if err := m.UpdateRole(ctx, r.ID, "writers", ""); !errors.Is(err, ErrRoleNameTaken) {
		t.Fatalf("rename onto existing: %v", err)
	}
	for _, id := range []int64{AdminRoleID, UserRoleID} {
		if err := m.UpdateRole(ctx, id, "x", ""); !errors.Is(err, ErrBuiltinRole) {
			t.Fatalf("rename built-in %d: %v", id, err)
		}
		if err := m.DeleteRole(ctx, id); !errors.Is(err, ErrBuiltinRole) {
			t.Fatalf("delete built-in %d: %v", id, err)
		}
	}
	if err := m.DeleteRole(ctx, 999); !errors.Is(err, ErrRoleNotFound) {
		t.Fatalf("delete missing: %v", err)
	}

	list, err := m.ListRoles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if list[0].Name != "admin" || list[1].Name != "user" || !list[0].Builtin || list[0].UserCount != 1 {
		t.Fatalf("built-ins first: %+v", list[:2])
	}
	if err := m.DeleteRole(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.GetRole(ctx, r.ID); !errors.Is(err, ErrRoleNotFound) {
		t.Fatalf("get deleted: %v", err)
	}
}

// TestBindingsDriveCan checks that bindings managed through the Manager are
// what Checker.Can sees, for every action and access level.
func TestBindingsDriveCan(t *testing.T) {
	f := newFixture(t)
	m := NewManager(f.d)
	c := New(f.d)
	ctx := context.Background()

	role, err := m.CreateRole(ctx, "team", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.d.Write.AddUserRole(ctx, gen.AddUserRoleParams{UserID: f.stranger.ID, RoleID: role.ID}); err != nil {
		t.Fatal(err)
	}
	check := func(step string, want map[Action]bool) {
		t.Helper()
		for _, act := range []Action{View, Read, Write, Manage} {
			got, err := c.Can(ctx, f.stranger, act, f.otherCat)
			if err != nil {
				t.Fatal(err)
			}
			if got != want[act] {
				t.Fatalf("%s: Can(%s) = %v, want %v", step, act, got, want[act])
			}
		}
	}

	check("no binding", map[Action]bool{})
	if err := m.SetBinding(ctx, role.ID, f.otherCat, Grant{View: true}); err != nil {
		t.Fatal(err)
	}
	check("view", map[Action]bool{View: true})
	if err := m.SetBinding(ctx, role.ID, f.otherCat, Grant{Read: true}); err != nil { // read implies view
		t.Fatal(err)
	}
	check("read", map[Action]bool{View: true, Read: true})
	if err := m.SetBinding(ctx, role.ID, f.otherCat, Grant{Write: true}); err != nil { // write implies read
		t.Fatal(err)
	}
	check("write", map[Action]bool{View: true, Read: true, Write: true})
	if err := m.SetBinding(ctx, role.ID, f.otherCat, Grant{View: true}); err != nil { // downgrade to view-only
		t.Fatal(err)
	}
	check("back to view", map[Action]bool{View: true})
	if err := m.SetBinding(ctx, role.ID, f.otherCat, Grant{}); err != nil { // removes
		t.Fatal(err)
	}
	check("cleared", map[Action]bool{})
	if err := m.SetBinding(ctx, role.ID, f.otherCat, Grant{Read: true, Write: true}); err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteBinding(ctx, role.ID, f.otherCat); err != nil {
		t.Fatal(err)
	}
	check("deleted binding", map[Action]bool{})

	// Binding the built-in user role shares with every regular user.
	if err := m.SetBinding(ctx, UserRoleID, f.otherCat, Grant{Read: true}); err != nil {
		t.Fatal(err)
	}
	check("user role read", map[Action]bool{View: true, Read: true})
	// Deleting a role removes its grants.
	if err := m.SetBinding(ctx, UserRoleID, f.otherCat, Grant{}); err != nil {
		t.Fatal(err)
	}
	if err := m.SetBinding(ctx, role.ID, f.otherCat, Grant{Read: true, Write: true}); err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteRole(ctx, role.ID); err != nil {
		t.Fatal(err)
	}
	check("role deleted", map[Action]bool{})

	for _, tt := range []struct {
		name        string
		role, cat   int64
		want        error
		read, write bool
	}{
		{"admin role", AdminRoleID, f.otherCat, ErrBuiltinRole, true, false},
		{"missing role", 999, f.otherCat, ErrRoleNotFound, true, false},
		{"missing category", UserRoleID, 999, ErrCategoryNotFound, true, false},
	} {
		if err := m.SetBinding(ctx, tt.role, tt.cat, Grant{Read: tt.read, Write: tt.write}); !errors.Is(err, tt.want) {
			t.Fatalf("%s: %v, want %v", tt.name, err, tt.want)
		}
	}
}
