package users

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"path/filepath"
	"testing"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/rbac"
)

const pw = "correct horse battery"

type env struct {
	d       *db.DB
	avatars string // avatars directory
	svc     *Service
	auth    *auth.Service
	notes   *notes.Service
	admin   User
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	d, err := db.Open(ctx, filepath.Join(dir, "users.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	store, err := notes.OpenStore(filepath.Join(dir, "notes"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	logger := slog.New(slog.DiscardHandler)
	hasher := auth.NewHasher(auth.Argon2Params{Memory: 64, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32})
	ns := notes.NewService(d, store, notes.Options{Logger: logger})
	avatarsDir := filepath.Join(dir, "data", AvatarsDirName)
	avatars, err := OpenAvatarStore(avatarsDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = avatars.Close() })
	e := &env{
		d:       d,
		avatars: avatarsDir,
		notes:   ns,
		svc: NewService(Config{
			DB: d, Hasher: hasher, Notes: ns, PasswordMinLength: 12,
			Avatars: avatars, MaxAvatarBytes: 256 << 10, Logger: logger,
		}),
		auth: auth.NewService(auth.ServiceConfig{DB: d, Options: auth.DefaultOptions(), Hasher: hasher, Logger: logger}),
	}
	e.admin = e.create(t, "admin", rbac.AdminRoleID)
	return e
}

func (e *env) create(t *testing.T, name string, roles ...int64) User {
	t.Helper()
	u, err := e.svc.Create(context.Background(), CreateInput{Username: name, Password: pw, RoleIDs: roles})
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	return u
}

func (e *env) login(t *testing.T, name string) error {
	t.Helper()
	_, err := e.auth.Login(context.Background(), auth.LoginRequest{
		Username: name, Password: pw, IP: netip.MustParseAddr("192.0.2.1"),
	})
	return err
}

func TestCreate(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	u := e.create(t, "alice")
	if len(u.Roles) != 1 || u.Roles[0].ID != rbac.UserRoleID || u.DisplayName != "alice" || u.IsAdmin() {
		t.Fatalf("default user = %+v", u)
	}
	if err := e.login(t, "alice"); err != nil {
		t.Fatalf("login with temp password: %v", err)
	}

	tests := []struct {
		name string
		in   CreateInput
		want error // nil: *InvalidError
	}{
		{"taken (case-insensitive)", CreateInput{Username: "ALICE", Password: pw}, ErrUsernameTaken},
		{"short password", CreateInput{Username: "bob", Password: "short"}, nil},
		{"bad username", CreateInput{Username: "b o b", Password: pw}, nil},
		{"one-char username", CreateInput{Username: "b", Password: pw}, nil},
		{"bad email", CreateInput{Username: "bob", Email: "nope", Password: pw}, nil},
		{"unknown role", CreateInput{Username: "bob", Password: pw, RoleIDs: []int64{999}}, ErrUnknownRole},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := e.svc.Create(ctx, tt.in)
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
	// Failed creates leave nothing behind (unknown role rolls back the insert).
	if taken, _ := e.d.Read.UsernameTaken(ctx, "bob"); taken {
		t.Fatal("bob exists after failed create")
	}
}

func TestLastAdminGuard(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	alice := e.create(t, "alice")

	// Only one admin: every way of removing it fails.
	if _, err := e.svc.SetRoles(ctx, e.admin.ID, []int64{rbac.UserRoleID}); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("demote last admin: %v", err)
	}
	if _, err := e.svc.SetDisabled(ctx, alice.ID, e.admin.ID, true); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("disable last admin: %v", err)
	}
	if _, err := e.svc.Delete(ctx, alice.ID, e.admin.ID); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("delete last admin: %v", err)
	}
	// Self-protection comes first for disable/delete.
	if _, err := e.svc.SetDisabled(ctx, e.admin.ID, e.admin.ID, true); !errors.Is(err, ErrSelf) {
		t.Fatalf("disable self: %v", err)
	}
	if _, err := e.svc.Delete(ctx, e.admin.ID, e.admin.ID); !errors.Is(err, ErrSelf) {
		t.Fatalf("delete self: %v", err)
	}

	// A second admin unlocks it...
	if _, err := e.svc.SetRoles(ctx, alice.ID, []int64{rbac.AdminRoleID, rbac.UserRoleID}); err != nil {
		t.Fatal(err)
	}
	// ...but a disabled admin does not count.
	if _, err := e.svc.SetDisabled(ctx, e.admin.ID, alice.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SetRoles(ctx, e.admin.ID, []int64{rbac.UserRoleID}); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("demote with only a disabled second admin: %v", err)
	}
	if _, err := e.svc.SetDisabled(ctx, e.admin.ID, alice.ID, false); err != nil {
		t.Fatal(err)
	}
	u, err := e.svc.SetRoles(ctx, e.admin.ID, []int64{rbac.UserRoleID})
	if err != nil || u.IsAdmin() {
		t.Fatalf("demote with another active admin: %+v %v", u, err)
	}
	// Now alice is the last admin.
	if _, err := e.svc.SetRoles(ctx, alice.ID, nil); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("demote new last admin: %v", err)
	}
	// Changing a non-admin's roles is never guarded.
	if _, err := e.svc.SetRoles(ctx, e.admin.ID, nil); err != nil {
		t.Fatal(err)
	}
}

func TestDisable(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	alice := e.create(t, "alice")
	res, err := e.auth.Login(ctx, auth.LoginRequest{Username: "alice", Password: pw})
	if err != nil {
		t.Fatal(err)
	}

	u, err := e.svc.SetDisabled(ctx, e.admin.ID, alice.ID, true)
	if err != nil || u.DisabledAt == nil || u.SessionCount != 0 {
		t.Fatalf("disable: %+v %v", u, err)
	}
	if _, err := e.auth.Authenticate(ctx, res.Token); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("session after disable: %v", err)
	}
	if err := e.login(t, "alice"); !errors.Is(err, auth.ErrUserDisabled) {
		t.Fatalf("login while disabled: %v", err)
	}
	if u, err = e.svc.SetDisabled(ctx, e.admin.ID, alice.ID, false); err != nil || u.DisabledAt != nil {
		t.Fatalf("enable: %+v %v", u, err)
	}
	if err := e.login(t, "alice"); err != nil {
		t.Fatalf("login after enable: %v", err)
	}
	if _, err := e.svc.SetDisabled(ctx, e.admin.ID, 999, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("disable missing: %v", err)
	}
}

func TestResetPasswordAndSessions(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	alice := e.create(t, "alice")
	for range 2 {
		if err := e.login(t, "alice"); err != nil {
			t.Fatal(err)
		}
	}
	list, err := e.svc.Sessions(ctx, alice.ID)
	if err != nil || len(list) != 2 {
		t.Fatalf("sessions = %d, %v", len(list), err)
	}
	if err := e.svc.RevokeSession(ctx, e.admin.ID, list[0].ID); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("revoke another user's session: %v", err)
	}
	if err := e.svc.RevokeSession(ctx, alice.ID, list[0].ID); err != nil {
		t.Fatal(err)
	}
	if list, _ = e.svc.Sessions(ctx, alice.ID); len(list) != 1 {
		t.Fatalf("after revoke: %d sessions", len(list))
	}

	if err := e.svc.ResetPassword(ctx, alice.ID, "short", 0); err == nil {
		t.Fatal("short password accepted")
	}
	const newPw = "a brand new temporary pw"
	if err := e.svc.ResetPassword(ctx, alice.ID, newPw, 0); err != nil {
		t.Fatal(err)
	}
	if list, _ = e.svc.Sessions(ctx, alice.ID); len(list) != 0 {
		t.Fatalf("sessions after reset: %d", len(list))
	}
	if err := e.login(t, "alice"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("old password: %v", err)
	}
	if _, err := e.auth.Login(ctx, auth.LoginRequest{Username: "alice", Password: newPw}); err != nil {
		t.Fatalf("new password: %v", err)
	}
	if n, err := e.svc.RevokeSessions(ctx, alice.ID, 0); err != nil || n != 1 {
		t.Fatalf("revoke all = %d, %v", n, err)
	}
}

func TestDeleteTransfersProjects(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	alice := e.create(t, "alice")

	// The admin already has "Ideas"; alice has "Ideas" and "Plans".
	if _, err := e.notes.CreateProject(ctx, e.admin.ID, "Ideas"); err != nil {
		t.Fatal(err)
	}
	ideas, err := e.notes.CreateProject(ctx, alice.ID, "ideas")
	if err != nil {
		t.Fatal(err)
	}
	plans, err := e.notes.CreateProject(ctx, alice.ID, "Plans")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := e.notes.CreateDocument(ctx, alice.ID, notes.CreateInput{Location: notes.Location{ProjectID: plans.ID}, Title: "Q1", Content: "x"})
	if err != nil {
		t.Fatal(err)
	}

	res, err := e.svc.Delete(ctx, e.admin.ID, alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res.ProjectsTransferred != 2 || res.NewOwnerID != e.admin.ID {
		t.Fatalf("result = %+v", res)
	}
	for _, c := range []struct {
		id         int64
		name, slug string
	}{{ideas.ID, "ideas (alice)", ideas.Slug}, {plans.ID, "Plans", plans.Slug}} {
		got, err := e.d.Read.GetProject(ctx, c.id)
		if err != nil {
			t.Fatal(err)
		}
		if got.OwnerID != e.admin.ID || got.Name != c.name || got.Slug != c.slug {
			t.Fatalf("project = %+v, want owner %d name %q slug %q", got, e.admin.ID, c.name, c.slug)
		}
	}
	d, err := e.d.Read.GetDocument(ctx, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.CreatedBy != nil || d.UpdatedBy != nil || d.CreatedByUsername != "" {
		t.Fatalf("document attribution = %v %v %q, want deleted user", d.CreatedBy, d.UpdatedBy, d.CreatedByUsername)
	}
	if _, err := e.svc.Get(ctx, alice.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get deleted: %v", err)
	}
	if _, err := e.svc.Delete(ctx, e.admin.ID, alice.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
}

func TestList(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for _, n := range []string{"u1", "u2", "u3"} {
		e.create(t, n)
	}
	var names []string
	cursor := ""
	for {
		page, next, err := e.svc.List(ctx, cursor, 2)
		if err != nil {
			t.Fatal(err)
		}
		for _, u := range page {
			names = append(names, u.Username)
		}
		if next == "" {
			break
		}
		cursor = next
	}
	if len(names) != 4 || names[0] != "admin" || names[3] != "u3" {
		t.Fatalf("names = %v", names)
	}
	if _, _, err := e.svc.List(ctx, "x", 10); err == nil {
		t.Fatal("bad cursor accepted")
	}
}
