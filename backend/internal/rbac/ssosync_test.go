package rbac

import (
	"context"
	"slices"
	"testing"

	"github.com/vukilis/bedocu/internal/db/dbtest"
	"github.com/vukilis/bedocu/internal/db/gen"
)

func TestSyncSSOGroups(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	m := NewManager(d)
	mkUser := func(name string, roles ...int64) int64 {
		t.Helper()
		u, err := d.Write.CreateUser(ctx, gen.CreateUserParams{Username: name, PasswordHash: "x", Now: 1})
		must(t, err)
		for _, r := range roles {
			must(t, d.Write.AddUserRole(ctx, gen.AddUserRoleParams{UserID: u.ID, RoleID: r}))
		}
		return u.ID
	}
	groupIDs := map[string]int64{}
	for _, name := range []string{"Dev", "Ops", "QA", "Manual"} {
		g, err := m.CreateGroup(ctx, name)
		must(t, err)
		groupIDs[name] = g.ID
	}
	members := func(uid int64) map[string]string {
		t.Helper()
		rows, err := d.Read.ListUserGroupMemberships(ctx, uid)
		must(t, err)
		out := map[string]string{}
		for _, r := range rows {
			out[r.GroupName] = r.Source
		}
		return out
	}
	adminSource := func(uid int64) (string, bool) {
		t.Helper()
		s, err := d.Read.GetUserRoleSource(ctx, gen.GetUserRoleSourceParams{UserID: uid, RoleID: AdminRoleID})
		return s, err == nil
	}

	const src, other = "sso:1", "sso:2"
	alice := mkUser("alice", UserRoleID)
	// A manual membership in a group the provider also claims stays manual.
	if _, _, _, err := m.AddGroupMember(ctx, groupIDs["Manual"], alice); err != nil {
		t.Fatal(err)
	}

	// Add by name, case-insensitively; unknown names are not created.
	res, err := m.SyncSSOGroups(ctx, alice, src, []string{"dev", "OPS", "manual", "nobody"}, "")
	must(t, err)
	if !slices.Equal(res.Added, []string{"Dev", "Ops"}) || len(res.Removed) != 0 || res.Admin != "" {
		t.Fatalf("first sync = %+v", res)
	}
	if got := members(alice); got["Dev"] != src || got["Ops"] != src || got["Manual"] != "" || len(got) != 3 {
		t.Fatalf("members = %v", got)
	}
	// Same claim again: nothing changes.
	res, err = m.SyncSSOGroups(ctx, alice, src, []string{"Dev", "Ops", "Manual"}, "")
	must(t, err)
	if res.Changed() {
		t.Fatalf("repeat = %+v", res)
	}
	// Another provider's membership is not this provider's to remove.
	must(t, d.Write.UpsertGroupMember(ctx, gen.UpsertGroupMemberParams{GroupID: groupIDs["QA"], UserID: alice, Source: other, CreatedAt: 1}))
	// Ops dropped from the claim: removed; Manual dropped: kept (admin's).
	res, err = m.SyncSSOGroups(ctx, alice, src, []string{"Dev"}, "")
	must(t, err)
	if len(res.Added) != 0 || !slices.Equal(res.Removed, []string{"Ops"}) {
		t.Fatalf("drop = %+v", res)
	}
	if got := members(alice); got["Dev"] != src || got["Manual"] != "" || got["QA"] != other || len(got) != 3 {
		t.Fatalf("members after drop = %v", got)
	}
	// Empty claim removes every membership of the source.
	res, err = m.SyncSSOGroups(ctx, alice, src, nil, "")
	must(t, err)
	if !slices.Equal(res.Removed, []string{"Dev"}) {
		t.Fatalf("empty = %+v", res)
	}

	// Admin group: grant, keep, revoke (only its own grant).
	root := mkUser("root", AdminRoleID)
	res, err = m.SyncSSOGroups(ctx, alice, src, []string{"Admins"}, "admins")
	must(t, err)
	if res.Admin != SSOAdminGranted {
		t.Fatalf("grant = %+v", res)
	}
	if s, ok := adminSource(alice); !ok || s != src {
		t.Fatalf("admin source = %q %v", s, ok)
	}
	res, err = m.SyncSSOGroups(ctx, alice, src, []string{"admins"}, "admins")
	must(t, err)
	if res.Changed() {
		t.Fatalf("keep = %+v", res)
	}
	res, err = m.SyncSSOGroups(ctx, alice, src, []string{}, "admins")
	must(t, err)
	if res.Admin != SSOAdminRevoked {
		t.Fatalf("revoke = %+v", res)
	}
	if _, ok := adminSource(alice); ok {
		t.Fatal("admin role still there")
	}
	// A manual admin (source "") is never revoked by the sync.
	res, err = m.SyncSSOGroups(ctx, root, src, []string{}, "admins")
	must(t, err)
	if res.Changed() {
		t.Fatalf("manual admin = %+v", res)
	}
	if _, ok := adminSource(root); !ok {
		t.Fatal("manual admin lost the role")
	}

	// The last active admin keeps the role even when the provider granted it.
	d2 := dbtest.Open(t)
	m2 := NewManager(d2)
	u, err := d2.Write.CreateUser(ctx, gen.CreateUserParams{Username: "solo", PasswordHash: "x", Now: 1})
	must(t, err)
	must(t, d2.Write.AddUserRoleFromSource(ctx, gen.AddUserRoleFromSourceParams{UserID: u.ID, RoleID: AdminRoleID, Source: src}))
	res, err = m2.SyncSSOGroups(ctx, u.ID, src, nil, "admins")
	must(t, err)
	if res.Changed() {
		t.Fatalf("last admin = %+v", res)
	}
	if _, err := d2.Read.GetUserRoleSource(ctx, gen.GetUserRoleSourceParams{UserID: u.ID, RoleID: AdminRoleID}); err != nil {
		t.Fatal("last admin lost the role")
	}
}
