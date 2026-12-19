package httpapi

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db/dbtest"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/diskusage"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/rbac"
	"github.com/vukilis/bedocu/internal/users"
)

type adminEnv struct {
	*authEnv
	cookies map[string]string
}

// newAdminEnv: a full router (auth, notes, rbac, admin API) with the
// bootstrap admin logged in.
func newAdminEnv(t *testing.T) *adminEnv {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	d := dbtest.Open(t)
	logger := slog.New(slog.DiscardHandler)
	opts := auth.DefaultOptions()
	opts.BaseURL = testOrigin
	hasher := auth.NewHasher(auth.Argon2Params{Memory: 64, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32})
	svc := auth.NewService(auth.ServiceConfig{DB: d, Options: opts, Hasher: hasher, Logger: logger})
	if _, err := auth.Bootstrap(ctx, d, hasher, auth.AdminCredentials{Username: "admin", Password: testPassword}, 12, logger); err != nil {
		t.Fatal(err)
	}
	store, err := notes.OpenStore(filepath.Join(dir, "notes"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	ns := notes.NewService(d, store, notes.Options{Logger: logger})
	h := NewRouter(Deps{
		Logger: logger, DB: d, Auth: svc, Notes: ns, RBAC: rbac.New(d),
		Users:     users.NewService(users.Config{DB: d, Hasher: hasher, Notes: ns, PasswordMinLength: 12}),
		Roles:     rbac.NewManager(d),
		DiskUsage: diskusage.New(diskusage.Options{NotesDir: filepath.Join(dir, "notes"), DataDir: filepath.Join(dir, "data"), DB: d, TTL: time.Nanosecond}),
	})
	e := &adminEnv{authEnv: &authEnv{h: h, db: d, svc: svc}, cookies: map[string]string{}}
	e.login(t, "admin", testPassword)
	return e
}

func (e *adminEnv) login(t *testing.T, user, password string) {
	t.Helper()
	rec := e.do(http.MethodPost, "/api/v1/auth/login", `{"username":`+jsonString(user)+`,"password":`+jsonString(password)+`}`)
	c := sessionCookie(t, rec)
	if rec.Code != http.StatusOK || c == nil {
		t.Fatalf("login %s: %d %s", user, rec.Code, rec.Body.String())
	}
	e.cookies[user] = c.Value
}

func (e *adminEnv) as(user, method, path, body string) *httptest.ResponseRecorder {
	return e.do(method, path, body, withCookie(e.cookies[user]))
}

func TestAdminAPIRequiresAdmin(t *testing.T) {
	e := newAdminEnv(t)
	rec := e.as("admin", http.MethodPost, "/api/v1/admin/users",
		`{"username":"alice","password":"`+testPassword+`","role_ids":[2]}`)
	wantStatus(t, rec, http.StatusCreated, "")
	e.login(t, "alice", testPassword)

	for _, rt := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/admin/users", ""},
		{http.MethodPost, "/api/v1/admin/users", `{}`},
		{http.MethodGet, "/api/v1/admin/roles", ""},
		{http.MethodPost, "/api/v1/admin/roles", `{"name":"x"}`},
		{http.MethodGet, "/api/v1/admin/projects", ""},
		{http.MethodPut, "/api/v1/admin/projects/1/owner", `{"owner_id":2}`},
		{http.MethodDelete, "/api/v1/admin/users/1", ""},
		{http.MethodGet, "/api/v1/admin/users/1/sessions", ""},
		{http.MethodGet, "/api/v1/admin/stats", ""},
		{http.MethodGet, "/api/v1/admin/access?user_id=1&project_id=1", ""},
	} {
		t.Run(rt.method+" "+rt.path, func(t *testing.T) {
			wantStatus(t, e.as("alice", rt.method, rt.path, rt.body), http.StatusForbidden, CodeForbidden)
			wantStatus(t, e.do(rt.method, rt.path, rt.body), http.StatusUnauthorized, CodeUnauthorized)
		})
	}
}

// TestAdminShareFlow: admin creates a user and a role, binds the role to
// another user's project, and access follows the binding.
func TestAdminShareFlow(t *testing.T) {
	e := newAdminEnv(t)
	for _, u := range []string{"alice", "bob"} {
		wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/users",
			`{"username":"`+u+`","email":"`+u+`@example.com","password":"`+testPassword+`"}`), http.StatusCreated, "")
		e.login(t, u, testPassword)
	}
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/users",
		`{"username":"ALICE","password":"`+testPassword+`"}`), http.StatusConflict, CodeUsernameTaken)
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/users",
		`{"username":"carol","password":"short"}`), http.StatusBadRequest, CodeBadRequest)

	rec := e.as("alice", http.MethodPost, "/api/v1/projects", `{"name":"Secret"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	cat := decodeBody[ProjectResponse](t, rec)
	catPath := fmt.Sprintf("/api/v1/projects/%d/documents", cat.ID)

	// Without a binding bob can't see it: 404, not 403.
	wantStatus(t, e.as("bob", http.MethodGet, catPath, ""), http.StatusNotFound, CodeNotFound)

	rec = e.as("admin", http.MethodPost, "/api/v1/admin/roles", `{"name":"Team","description":"shared docs"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	role := decodeBody[RoleResponse](t, rec)
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/roles", `{"name":"team"}`), http.StatusConflict, CodeRoleNameTaken)
	wantStatus(t, e.as("admin", http.MethodPatch, "/api/v1/admin/roles/1", `{"name":"boss"}`), http.StatusBadRequest, CodeBuiltinRole)
	wantStatus(t, e.as("admin", http.MethodDelete, "/api/v1/admin/roles/2", ""), http.StatusBadRequest, CodeBuiltinRole)

	bobID := e.userID(t, "bob")
	rec = e.as("admin", http.MethodPut, fmt.Sprintf("/api/v1/admin/users/%d/roles", bobID), fmt.Sprintf(`{"role_ids":[2,%d]}`, role.ID))
	wantStatus(t, rec, http.StatusOK, "")
	if u := decodeBody[AdminUserResponse](t, rec); len(u.Roles) != 2 {
		t.Fatalf("roles = %+v", u.Roles)
	}

	bind := fmt.Sprintf("/api/v1/admin/roles/%d/projects/%d", role.ID, cat.ID)
	// View-only: the list works, the content does not.
	rec = e.as("admin", http.MethodPut, bind, `{"can_view":true}`)
	wantStatus(t, rec, http.StatusOK, "")
	if r := decodeBody[RoleResponse](t, rec); len(r.Bindings) != 1 || !r.Bindings[0].CanView || r.Bindings[0].CanRead || r.Bindings[0].CanWrite {
		t.Fatalf("view binding = %+v", r.Bindings)
	}
	wantStatus(t, e.as("bob", http.MethodGet, catPath, ""), http.StatusOK, "")

	rec = e.as("admin", http.MethodPut, bind, `{"can_read":true,"can_write":false}`)
	wantStatus(t, rec, http.StatusOK, "")
	if r := decodeBody[RoleResponse](t, rec); len(r.Bindings) != 1 || r.Bindings[0].ProjectName != "Secret" || r.Bindings[0].OwnerUsername != "alice" || !r.Bindings[0].CanView || !r.Bindings[0].CanRead {
		t.Fatalf("bindings = %+v", r.Bindings)
	}
	// Read: list works, creating a document is forbidden (readable, so 403).
	wantStatus(t, e.as("bob", http.MethodGet, catPath, ""), http.StatusOK, "")
	docBody := fmt.Sprintf(`{"project_id":%d,"title":"Hi","content":"x"}`, cat.ID)
	wantStatus(t, e.as("bob", http.MethodPost, "/api/v1/documents", docBody), http.StatusForbidden, CodeForbidden)

	wantStatus(t, e.as("admin", http.MethodPut, bind, `{"can_read":true,"can_write":true}`), http.StatusOK, "")
	wantStatus(t, e.as("bob", http.MethodPost, "/api/v1/documents", docBody), http.StatusCreated, "")
	// Manage stays with owner/admin.
	wantStatus(t, e.as("bob", http.MethodPatch, fmt.Sprintf("/api/v1/projects/%d", cat.ID), `{"name":"x"}`), http.StatusForbidden, CodeForbidden)

	// A collection override of the role goes with the binding (v2.4.0).
	coll, err := e.db.Write.CreateCollection(context.Background(), gen.CreateCollectionParams{ProjectID: cat.ID, Name: "c", Slug: "c", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.db.Write.UpsertCollectionPermission(context.Background(), gen.UpsertCollectionPermissionParams{RoleID: role.ID, CollectionID: coll.ID}); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, e.as("admin", http.MethodDelete, bind, ""), http.StatusOK, "")
	wantStatus(t, e.as("bob", http.MethodGet, catPath, ""), http.StatusNotFound, CodeNotFound)
	if _, err := e.db.Read.GetCollectionPermission(context.Background(), gen.GetCollectionPermissionParams{RoleID: role.ID, CollectionID: coll.ID}); err == nil {
		t.Fatal("override survived the admin binding delete")
	}

	// Admin project list shows owners; transfer to bob.
	rec = e.as("admin", http.MethodGet, "/api/v1/admin/projects", "")
	wantStatus(t, rec, http.StatusOK, "")
	list := decodeBody[struct{ Items []ProjectResponse }](t, rec)
	if len(list.Items) != 1 || list.Items[0].OwnerUsername != "alice" {
		t.Fatalf("admin projects = %+v", list.Items)
	}
	owner := fmt.Sprintf("/api/v1/admin/projects/%d/owner", cat.ID)
	wantStatus(t, e.as("bob", http.MethodPost, "/api/v1/projects", `{"name":"secret"}`), http.StatusCreated, "")
	wantStatus(t, e.as("admin", http.MethodPut, owner, fmt.Sprintf(`{"owner_id":%d}`, bobID)), http.StatusConflict, CodeProjectNameTaken)
	wantStatus(t, e.as("admin", http.MethodPut, owner, `{"owner_id":999}`), http.StatusBadRequest, CodeBadRequest)
	adminID := e.userID(t, "admin")
	rec = e.as("admin", http.MethodPut, owner, fmt.Sprintf(`{"owner_id":%d}`, adminID))
	wantStatus(t, rec, http.StatusOK, "")
	if c := decodeBody[ProjectResponse](t, rec); c.OwnerUsername != "admin" || !c.Owned {
		t.Fatalf("after transfer = %+v", c)
	}
	// alice lost access with ownership.
	wantStatus(t, e.as("alice", http.MethodGet, catPath, ""), http.StatusNotFound, CodeNotFound)
}

func (e *adminEnv) userID(t *testing.T, name string) int64 {
	t.Helper()
	u, err := e.db.Read.GetUserByUsername(context.Background(), name)
	if err != nil {
		t.Fatal(err)
	}
	return u.ID
}

func TestAdminUserLifecycle(t *testing.T) {
	e := newAdminEnv(t)
	adminID := e.userID(t, "admin")
	rec := e.as("admin", http.MethodPost, "/api/v1/admin/users", `{"username":"alice","password":"`+testPassword+`"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	alice := decodeBody[AdminUserResponse](t, rec)
	e.login(t, "alice", testPassword)
	base := fmt.Sprintf("/api/v1/admin/users/%d", alice.ID)
	self := fmt.Sprintf("/api/v1/admin/users/%d", adminID)

	// Last-admin guard: clear error code for demote / disable / delete.
	wantStatus(t, e.as("admin", http.MethodPut, self+"/roles", `{"role_ids":[2]}`), http.StatusConflict, CodeLastAdmin)
	wantStatus(t, e.as("admin", http.MethodPost, self+"/disable", ""), http.StatusBadRequest, CodeBadRequest) // self
	wantStatus(t, e.as("admin", http.MethodDelete, self, ""), http.StatusBadRequest, CodeBadRequest)          // self

	// Sessions: admin sees alice's session and the current flag is false.
	rec = e.as("admin", http.MethodGet, base+"/sessions", "")
	wantStatus(t, rec, http.StatusOK, "")
	sess := decodeBody[struct{ Items []SessionResponse }](t, rec)
	if len(sess.Items) != 1 || sess.Items[0].Current {
		t.Fatalf("sessions = %+v", sess.Items)
	}
	// Own sessions: current flagged.
	rec = e.as("admin", http.MethodGet, self+"/sessions", "")
	if own := decodeBody[struct{ Items []SessionResponse }](t, rec); len(own.Items) != 1 || !own.Items[0].Current {
		t.Fatalf("own sessions = %+v", own.Items)
	}

	// Disable ends alice's session and blocks login.
	rec = e.as("admin", http.MethodPost, base+"/disable", "")
	wantStatus(t, rec, http.StatusOK, "")
	if u := decodeBody[AdminUserResponse](t, rec); !u.Disabled || u.SessionCount != 0 {
		t.Fatalf("disabled = %+v", u)
	}
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/me", ""), http.StatusUnauthorized, CodeUnauthorized)
	wantStatus(t, e.do(http.MethodPost, "/api/v1/auth/login", `{"username":"alice","password":"`+testPassword+`"}`),
		http.StatusForbidden, CodeAccountDisabled)
	wantStatus(t, e.as("admin", http.MethodPost, base+"/enable", ""), http.StatusOK, "")
	e.login(t, "alice", testPassword)

	// Reset password revokes alice's sessions.
	const newPw = "temporary password 2"
	wantStatus(t, e.as("admin", http.MethodPost, base+"/password", `{"password":"x"}`), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("admin", http.MethodPost, base+"/password", `{"password":"`+newPw+`"}`), http.StatusNoContent, "")
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/me", ""), http.StatusUnauthorized, CodeUnauthorized)
	e.login(t, "alice", newPw)

	// Revoke one session, then all.
	rec = e.as("admin", http.MethodGet, base+"/sessions", "")
	sess = decodeBody[struct{ Items []SessionResponse }](t, rec)
	wantStatus(t, e.as("admin", http.MethodDelete, fmt.Sprintf("%s/sessions/%d", self, sess.Items[0].ID), ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("admin", http.MethodDelete, fmt.Sprintf("%s/sessions/%d", base, sess.Items[0].ID), ""), http.StatusNoContent, "")
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/me", ""), http.StatusUnauthorized, CodeUnauthorized)
	e.login(t, "alice", newPw)
	wantStatus(t, e.as("admin", http.MethodDelete, base+"/sessions", ""), http.StatusOK, "")
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/me", ""), http.StatusUnauthorized, CodeUnauthorized)
	// Revoking all of your own keeps the current session.
	wantStatus(t, e.as("admin", http.MethodDelete, self+"/sessions", ""), http.StatusOK, "")
	wantStatus(t, e.as("admin", http.MethodGet, "/api/v1/me", ""), http.StatusOK, "")

	// Promote alice, then the original admin can be demoted; alice is now last.
	wantStatus(t, e.as("admin", http.MethodPut, base+"/roles", `{"role_ids":[1]}`), http.StatusOK, "")
	e.login(t, "alice", newPw)
	wantStatus(t, e.as("admin", http.MethodPut, self+"/roles", `{"role_ids":[2]}`), http.StatusOK, "")
	// The demoted user loses admin access immediately.
	wantStatus(t, e.as("admin", http.MethodGet, "/api/v1/admin/users", ""), http.StatusForbidden, CodeForbidden)
	wantStatus(t, e.as("alice", http.MethodDelete, base, ""), http.StatusBadRequest, CodeBadRequest) // self
	wantStatus(t, e.as("alice", http.MethodPut, base+"/roles", `{"role_ids":[]}`), http.StatusConflict, CodeLastAdmin)

	// Delete: owned projects go to the first (remaining) admin.
	rec = e.as("admin", http.MethodPost, "/api/v1/projects", `{"name":"Mine"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	rec = e.as("alice", http.MethodDelete, self, "")
	wantStatus(t, rec, http.StatusOK, "")
	if res := decodeBody[map[string]int64](t, rec); res["projects_transferred"] != 1 || res["new_owner_id"] != alice.ID {
		t.Fatalf("delete result = %v", res)
	}
	wantStatus(t, e.as("alice", http.MethodGet, self, ""), http.StatusNotFound, CodeNotFound)
	rec = e.as("alice", http.MethodGet, "/api/v1/admin/users", "")
	wantStatus(t, rec, http.StatusOK, "")
	if l := decodeBody[struct{ Items []AdminUserResponse }](t, rec); len(l.Items) != 1 || l.Items[0].ProjectCount != 1 {
		t.Fatalf("users after delete = %+v", l.Items)
	}
}

// TestAdminUsersAttachments: admin user rows count the attachments each
// user uploaded and their total size.
func TestAdminUsersAttachments(t *testing.T) {
	e := newAdminEnv(t)
	rec := e.as("admin", http.MethodPost, "/api/v1/admin/users", `{"username":"alice","password":"`+testPassword+`"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	alice := decodeBody[AdminUserResponse](t, rec)
	rec = e.as("admin", http.MethodPost, "/api/v1/projects", `{"name":"Docs"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	p := decodeBody[ProjectResponse](t, rec)

	ctx := t.Context()
	for i, a := range []struct {
		by   *int64
		size int64
	}{{&alice.ID, 1000}, {&alice.ID, 2500}, {nil, 99}} {
		if _, err := e.db.Writer().ExecContext(ctx, `INSERT INTO attachments
			(project_id, stored_name, name, mime_type, size_bytes, uploaded_by, created_at)
			VALUES (?, ?, 'f.png', 'image/png', ?, ?, 1)`, p.ID, fmt.Sprintf("u%d-f.png", i), a.size, a.by); err != nil {
			t.Fatal(err)
		}
	}

	rec = e.as("admin", http.MethodGet, "/api/v1/admin/users", "")
	wantStatus(t, rec, http.StatusOK, "")
	for _, u := range decodeBody[struct{ Items []AdminUserResponse }](t, rec).Items {
		want := [2]int64{}
		if u.ID == alice.ID {
			want = [2]int64{2, 3500}
		}
		if got := [2]int64{u.AttachmentsCount, u.AttachmentsBytes}; got != want {
			t.Errorf("%s attachments = %v, want %v", u.Username, got, want)
		}
	}
}
