package httpapi

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db/dbtest"
	"github.com/vukilis/bedocu/internal/mail"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/rbac"
	"github.com/vukilis/bedocu/internal/users"
)

// newAdminMailEnv is newAdminEnv with a config and mail in dev mode (or
// without mail when mailOn is false), for invites.
func newAdminMailEnv(t *testing.T, mailOn bool) (*adminEnv, *lockedBuffer) {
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
	cfg := config.Default()
	cfg.Auth.Methods = []string{config.MethodPassword}
	buf := &lockedBuffer{}
	var sender *mail.Sender
	if mailOn {
		cfg.Mail = config.Mail{Dev: true, From: "docs@example.com", Port: 587, TLS: "starttls"}
		sender = mail.New(cfg.Mail, slog.New(slog.NewTextHandler(buf, nil)))
		mctx, cancel := context.WithCancel(ctx)
		go sender.Run(mctx)
		t.Cleanup(func() { cancel(); _ = sender.Close(context.Background()) })
	}
	h := NewRouter(Deps{
		Logger: logger, DB: d, Auth: svc, Notes: ns, RBAC: rbac.New(d), Config: &cfg, Mail: sender,
		Users: users.NewService(users.Config{DB: d, Hasher: hasher, Notes: ns, PasswordMinLength: 12}),
		Roles: rbac.NewManager(d),
	})
	e := &adminEnv{authEnv: &authEnv{h: h, db: d, svc: svc}, cookies: map[string]string{}}
	e.login(t, "admin", testPassword)
	return e, buf
}

// createUser makes a user through the admin API and returns its row.
func (e *adminEnv) createUser(t *testing.T, body string) AdminUserResponse {
	t.Helper()
	rec := e.as("admin", http.MethodPost, "/api/v1/admin/users", body)
	wantStatus(t, rec, http.StatusCreated, "")
	return decodeBody[AdminUserResponse](t, rec)
}

type adminUserPage struct {
	Items           []AdminUserResponse `json:"items"`
	NextCursor      *string             `json:"next_cursor"`
	InviteAvailable bool                `json:"invite_available"`
}

func listUsernames(t *testing.T, e *adminEnv, query string) []string {
	t.Helper()
	rec := e.as("admin", http.MethodGet, "/api/v1/admin/users"+query, "")
	wantStatus(t, rec, http.StatusOK, "")
	var out []string
	for _, u := range decodeBody[adminUserPage](t, rec).Items {
		out = append(out, u.Username)
	}
	return out
}

func TestAdminUserListFilters(t *testing.T) {
	e := newAdminEnv(t)
	pw := testPassword
	alice := e.createUser(t, `{"username":"alice","email":"alice@corp.example","display_name":"Alice Liddell","password":"`+pw+`"}`)
	e.createUser(t, `{"username":"bob","password":"`+pw+`"}`)
	carol := e.createUser(t, `{"username":"carol","display_name":"Wonder","password":"`+pw+`"}`)
	e.login(t, "bob", pw)

	rec := e.as("admin", http.MethodPost, "/api/v1/admin/roles", `{"name":"Team"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	role := decodeBody[RoleResponse](t, rec)
	wantStatus(t, e.as("admin", http.MethodPut, fmt.Sprintf("/api/v1/admin/users/%d/roles", carol.ID),
		fmt.Sprintf(`{"role_ids":[2,%d]}`, role.ID)), http.StatusOK, "")
	rec = e.as("admin", http.MethodPost, "/api/v1/admin/groups", `{"name":"Writers"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	group := decodeBody[GroupResponse](t, rec)
	wantStatus(t, e.as("admin", http.MethodPut, fmt.Sprintf("/api/v1/admin/groups/%d/members/%d", group.ID, alice.ID), ""), http.StatusNoContent, "")
	wantStatus(t, e.as("admin", http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%d/disable", alice.ID), ""), http.StatusOK, "")

	tests := []struct {
		query string
		want  []string
	}{
		{"", []string{"admin", "alice", "bob", "carol"}},
		{"?q=ALI", []string{"alice"}},
		{"?q=corp.example", []string{"alice"}},
		{"?q=wonder", []string{"carol"}},
		{"?q=nobody", nil},
		{"?status=disabled", []string{"alice"}},
		{"?status=active", []string{"admin", "bob", "carol"}},
		{fmt.Sprintf("?role_id=%d", role.ID), []string{"carol"}},
		{"?role_id=1", []string{"admin"}},
		{fmt.Sprintf("?group_id=%d", group.ID), []string{"alice"}},
		{"?totp=on", nil},
		{"?totp=off", []string{"admin", "alice", "bob", "carol"}},
		{"?last_login=never", []string{"alice", "carol"}},
		{"?inactive_days=30", nil},
		{"?status=active&last_login=never", []string{"carol"}},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			if got := listUsernames(t, e, tt.query); !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
	for _, bad := range []string{"?status=gone", "?totp=maybe", "?last_login=yesterday", "?inactive_days=0", "?role_id=x", "?last_login=never&inactive_days=5"} {
		wantStatus(t, e.as("admin", http.MethodGet, "/api/v1/admin/users"+bad, ""), http.StatusBadRequest, CodeBadRequest)
	}

	// Paging keeps the filter.
	rec = e.as("admin", http.MethodGet, "/api/v1/admin/users?status=active&limit=2", "")
	page := decodeBody[adminUserPage](t, rec)
	if len(page.Items) != 2 || page.NextCursor == nil {
		t.Fatalf("first page: %+v", page)
	}
	if got := listUsernames(t, e, "?status=active&limit=2&cursor="+*page.NextCursor); !slices.Equal(got, []string{"carol"}) {
		t.Errorf("second page: %v", got)
	}
}

func TestAdminBulkUsers(t *testing.T) {
	e := newAdminEnv(t)
	pw := testPassword
	alice := e.createUser(t, `{"username":"alice","password":"`+pw+`"}`)
	bob := e.createUser(t, `{"username":"bob","password":"`+pw+`"}`)
	e.login(t, "bob", pw)
	admin := e.userID(t, "admin")

	type result struct {
		ID    int64   `json:"id"`
		OK    bool    `json:"ok"`
		Error *string `json:"error"`
	}
	bulk := func(body string) map[int64]result {
		t.Helper()
		rec := e.as("admin", http.MethodPost, "/api/v1/admin/users/bulk", body)
		wantStatus(t, rec, http.StatusOK, "")
		out := map[int64]result{}
		for _, r := range decodeBody[struct{ Items []result }](t, rec).Items {
			out[r.ID] = r
		}
		return out
	}
	wantErr := func(t *testing.T, r result, code string) {
		t.Helper()
		if r.OK || r.Error == nil || *r.Error != code {
			t.Errorf("result %+v, want error %s", r, code)
		}
	}

	// Disable: self refused, unknown not found, the rest done.
	res := bulk(fmt.Sprintf(`{"ids":[%d,%d,%d,99999,%d],"action":"disable"}`, admin, alice.ID, bob.ID, alice.ID))
	if len(res) != 4 || !res[alice.ID].OK || !res[bob.ID].OK {
		t.Fatalf("disable: %+v", res)
	}
	wantErr(t, res[admin], CodeBadRequest)
	wantErr(t, res[99999], CodeNotFound)
	// bob's session went with the disable.
	wantStatus(t, e.as("bob", http.MethodGet, "/api/v1/me", ""), http.StatusUnauthorized, CodeUnauthorized)

	res = bulk(fmt.Sprintf(`{"ids":[%d,%d],"action":"enable"}`, alice.ID, bob.ID))
	if !res[alice.ID].OK || !res[bob.ID].OK {
		t.Fatalf("enable: %+v", res)
	}

	// Roles: add admin to alice, take it back; the last admin keeps it.
	res = bulk(fmt.Sprintf(`{"ids":[%d],"action":"add_role","role_id":1}`, alice.ID))
	if !res[alice.ID].OK {
		t.Fatalf("add_role: %+v", res)
	}
	res = bulk(fmt.Sprintf(`{"ids":[%d],"action":"remove_role","role_id":1}`, alice.ID))
	if !res[alice.ID].OK {
		t.Fatalf("remove_role: %+v", res)
	}
	res = bulk(fmt.Sprintf(`{"ids":[%d,%d],"action":"remove_role","role_id":1}`, admin, bob.ID))
	wantErr(t, res[admin], CodeLastAdmin)
	if !res[bob.ID].OK { // bob never had it: nothing to do
		t.Fatalf("remove_role bob: %+v", res)
	}

	// Groups.
	rec := e.as("admin", http.MethodPost, "/api/v1/admin/groups", `{"name":"Ops"}`)
	group := decodeBody[GroupResponse](t, rec)
	res = bulk(fmt.Sprintf(`{"ids":[%d,%d],"action":"add_group","group_id":%d}`, alice.ID, bob.ID, group.ID))
	if !res[alice.ID].OK || !res[bob.ID].OK {
		t.Fatalf("add_group: %+v", res)
	}
	if got := listUsernames(t, e, fmt.Sprintf("?group_id=%d", group.ID)); !slices.Equal(got, []string{"alice", "bob"}) {
		t.Errorf("group members: %v", got)
	}

	// Sessions: the admin's own current session survives.
	e.login(t, "bob", pw)
	res = bulk(fmt.Sprintf(`{"ids":[%d,%d],"action":"revoke_sessions"}`, admin, bob.ID))
	if !res[admin].OK || !res[bob.ID].OK {
		t.Fatalf("revoke_sessions: %+v", res)
	}
	wantStatus(t, e.as("bob", http.MethodGet, "/api/v1/me", ""), http.StatusUnauthorized, CodeUnauthorized)
	wantStatus(t, e.as("admin", http.MethodGet, "/api/v1/me", ""), http.StatusOK, "")

	for _, bad := range []struct {
		body   string
		status int
		code   string
	}{
		{`{"ids":[2],"action":"explode"}`, http.StatusBadRequest, CodeBadRequest},
		{`{"ids":[],"action":"disable"}`, http.StatusBadRequest, CodeBadRequest},
		{`{"ids":[2],"action":"add_role"}`, http.StatusBadRequest, CodeBadRequest},
		{`{"ids":[2],"action":"add_group"}`, http.StatusBadRequest, CodeBadRequest},
		{`{"ids":[2],"action":"add_role","role_id":999}`, http.StatusNotFound, CodeNotFound},
		{`{"ids":[2],"action":"add_group","group_id":999}`, http.StatusNotFound, CodeNotFound},
	} {
		wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/users/bulk", bad.body), bad.status, bad.code)
	}
	e.login(t, "alice", pw)
	wantStatus(t, e.as("bob", http.MethodPost, "/api/v1/admin/users/bulk", `{"ids":[2],"action":"disable"}`), http.StatusUnauthorized, CodeUnauthorized)
}

func TestMustChangePassword(t *testing.T) {
	e := newAdminEnv(t)
	pw := testPassword
	alice := e.createUser(t, `{"username":"alice","password":"`+pw+`","must_change_password":true}`)
	if !alice.MustChangePassword || !alice.HasPassword {
		t.Fatalf("created: %+v", alice)
	}
	rec := e.do(http.MethodPost, "/api/v1/auth/login", `{"username":"alice","password":"`+pw+`"}`)
	wantStatus(t, rec, http.StatusOK, "")
	if !decodeBody[UserResponse](t, rec).MustChangePassword {
		t.Fatal("login answer without must_change_password")
	}
	e.cookies["alice"] = sessionCookie(t, rec).Value

	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/me", ""), http.StatusOK, "")
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/auth/session", ""), http.StatusOK, "")
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/projects", ""), http.StatusForbidden, CodePasswordChangeRequired)
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/projects", `{"name":"x"}`), http.StatusForbidden, CodePasswordChangeRequired)
	wantStatus(t, e.as("alice", http.MethodPatch, "/api/v1/me", `{"display_name":"A"}`), http.StatusForbidden, CodePasswordChangeRequired)

	newPw := "a brand new password"
	wantStatus(t, e.as("alice", http.MethodPut, "/api/v1/me/password",
		`{"current_password":"`+pw+`","new_password":"`+newPw+`"}`), http.StatusNoContent, "")
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/projects", ""), http.StatusOK, "")
	rec = e.as("admin", http.MethodGet, fmt.Sprintf("/api/v1/admin/users/%d", alice.ID), "")
	if decodeBody[AdminUserResponse](t, rec).MustChangePassword {
		t.Fatal("flag not cleared by the password change")
	}

	// Set by Edit and by a reset; cleared by Edit.
	path := fmt.Sprintf("/api/v1/admin/users/%d", alice.ID)
	rec = e.as("admin", http.MethodPatch, path, `{"must_change_password":true}`)
	if !decodeBody[AdminUserResponse](t, rec).MustChangePassword {
		t.Fatal("PATCH did not set the flag")
	}
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/projects", ""), http.StatusForbidden, CodePasswordChangeRequired)
	rec = e.as("admin", http.MethodPatch, path, `{"must_change_password":false}`)
	if decodeBody[AdminUserResponse](t, rec).MustChangePassword {
		t.Fatal("PATCH did not clear the flag")
	}
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/projects", ""), http.StatusOK, "")
	wantStatus(t, e.as("admin", http.MethodPost, path+"/password", `{"password":"`+pw+`","must_change_password":true}`), http.StatusNoContent, "")
	rec = e.as("admin", http.MethodGet, path, "")
	if !decodeBody[AdminUserResponse](t, rec).MustChangePassword {
		t.Fatal("reset did not set the flag")
	}

	// Only accounts with a password.
	if _, err := e.db.Writer().ExecContext(context.Background(), `UPDATE users SET password_hash = '' WHERE id = ?`, alice.ID); err != nil {
		t.Fatal(err)
	}
	rec = e.as("admin", http.MethodGet, path, "")
	if u := decodeBody[AdminUserResponse](t, rec); u.MustChangePassword || u.HasPassword {
		t.Fatalf("passwordless row: %+v", u)
	}
	wantStatus(t, e.as("admin", http.MethodPatch, path, `{"must_change_password":true}`), http.StatusBadRequest, CodeBadRequest)
}

func TestAdminEmailVerified(t *testing.T) {
	e := newAdminEnv(t)
	alice := e.createUser(t, `{"username":"alice","email":"alice@example.com","password":"`+testPassword+`"}`)
	bob := e.createUser(t, `{"username":"bob","password":"`+testPassword+`"}`)
	path := fmt.Sprintf("/api/v1/admin/users/%d", alice.ID)
	if !alice.EmailVerified {
		t.Fatal("admin-set email should start verified")
	}
	rec := e.as("admin", http.MethodPatch, path, `{"email_verified":false}`)
	wantStatus(t, rec, http.StatusOK, "")
	if decodeBody[AdminUserResponse](t, rec).EmailVerified {
		t.Fatal("still verified")
	}
	rec = e.as("admin", http.MethodPatch, path, `{"email_verified":true}`)
	if !decodeBody[AdminUserResponse](t, rec).EmailVerified {
		t.Fatal("not verified")
	}
	// A new email in the same request is set first (verified), then the flag applies.
	rec = e.as("admin", http.MethodPatch, path, `{"email":"a2@example.com","email_verified":false}`)
	if u := decodeBody[AdminUserResponse](t, rec); u.Email != "a2@example.com" || u.EmailVerified {
		t.Fatalf("email + unverify: %+v", u)
	}
	wantStatus(t, e.as("admin", http.MethodPatch, fmt.Sprintf("/api/v1/admin/users/%d", bob.ID), `{"email_verified":true}`),
		http.StatusBadRequest, CodeBadRequest)
}

func TestAdminDeletePreview(t *testing.T) {
	e := newAdminEnv(t)
	alice := e.createUser(t, `{"username":"alice","password":"`+testPassword+`"}`)
	e.login(t, "alice", testPassword)
	for _, n := range []string{"Ideas", "Ideas (alice)", "Solo"} {
		wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/projects", `{"name":"`+n+`"}`), http.StatusCreated, "")
	}
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/projects", `{"name":"ideas"}`), http.StatusCreated, "")

	rec := e.as("admin", http.MethodGet, fmt.Sprintf("/api/v1/admin/users/%d/delete-preview", alice.ID), "")
	wantStatus(t, rec, http.StatusOK, "")
	p := decodeBody[AdminDeletePreview](t, rec)
	if p.NewOwner == nil || p.NewOwner.Username != "admin" {
		t.Fatalf("new owner: %+v", p.NewOwner)
	}
	got := map[string]string{}
	for _, pr := range p.Projects {
		got[pr.Name] = pr.NewName
	}
	want := map[string]string{"Ideas": "Ideas (alice)", "Ideas (alice)": "Ideas (alice) (alice)", "Solo": "Solo"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("preview %v, want %v", got, want)
	}

	// The delete does what the preview said.
	wantStatus(t, e.as("admin", http.MethodDelete, fmt.Sprintf("/api/v1/admin/users/%d", alice.ID), ""), http.StatusOK, "")
	rec = e.as("admin", http.MethodGet, "/api/v1/admin/projects", "")
	var names []string
	for _, pr := range decodeBody[struct{ Items []ProjectResponse }](t, rec).Items {
		names = append(names, pr.Name)
	}
	for _, n := range want {
		if !slices.Contains(names, n) {
			t.Errorf("after delete %v lacks %q", names, n)
		}
	}

	// A user without projects; an unknown one.
	bob := e.createUser(t, `{"username":"bob","password":"`+testPassword+`"}`)
	rec = e.as("admin", http.MethodGet, fmt.Sprintf("/api/v1/admin/users/%d/delete-preview", bob.ID), "")
	if p := decodeBody[AdminDeletePreview](t, rec); p.NewOwner != nil || len(p.Projects) != 0 {
		t.Fatalf("empty preview: %+v", p)
	}
	wantStatus(t, e.as("admin", http.MethodGet, "/api/v1/admin/users/9999/delete-preview", ""), http.StatusNotFound, CodeNotFound)
}

func TestAdminUserDetail(t *testing.T) {
	e := newAdminEnv(t)
	alice := e.createUser(t, `{"username":"alice","password":"`+testPassword+`"}`)
	e.login(t, "alice", testPassword)
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/projects", `{"name":"Notes"}`), http.StatusCreated, "")
	rec := e.as("admin", http.MethodPost, "/api/v1/admin/groups", `{"name":"Ops"}`)
	group := decodeBody[GroupResponse](t, rec)
	wantStatus(t, e.as("admin", http.MethodPut, fmt.Sprintf("/api/v1/admin/groups/%d/members/%d", group.ID, alice.ID), ""), http.StatusNoContent, "")

	rec = e.as("admin", http.MethodGet, fmt.Sprintf("/api/v1/admin/users/%d/detail", alice.ID), "")
	wantStatus(t, rec, http.StatusOK, "")
	det := decodeBody[AdminUserDetail](t, rec)
	if len(det.Groups) != 1 || det.Groups[0].Name != "Ops" || det.Groups[0].Source != "" {
		t.Errorf("groups: %+v", det.Groups)
	}
	if len(det.Projects) != 1 || det.Projects[0].Name != "Notes" {
		t.Errorf("projects: %+v", det.Projects)
	}
	if det.Passkeys != 0 || det.Identities == nil || len(det.Identities) != 0 {
		t.Errorf("sign-in: %+v", det)
	}
	wantStatus(t, e.as("admin", http.MethodGet, "/api/v1/admin/users/9999/detail", ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("alice", http.MethodGet, fmt.Sprintf("/api/v1/admin/users/%d/detail", alice.ID), ""), http.StatusForbidden, CodeForbidden)
}

var inviteRe = regexp.MustCompile(`/invite#([A-Za-z0-9_-]+)`)

func TestAdminInvite(t *testing.T) {
	e, log := newAdminMailEnv(t, true)
	m := &mailEnv{authEnv: e.authEnv, log: log}
	alice := e.createUser(t, `{"username":"alice","email":"alice@example.com","password":"`+testPassword+`","must_change_password":true}`)
	bob := e.createUser(t, `{"username":"bob","password":"`+testPassword+`"}`)
	// An unverified address becomes verified by accepting.
	wantStatus(t, e.as("admin", http.MethodPatch, fmt.Sprintf("/api/v1/admin/users/%d", alice.ID), `{"email_verified":false}`), http.StatusOK, "")

	rec := e.as("admin", http.MethodGet, "/api/v1/admin/users", "")
	if !decodeBody[adminUserPage](t, rec).InviteAvailable {
		t.Fatal("invite_available false with mail on")
	}
	wantStatus(t, e.as("admin", http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%d/invite", bob.ID), ""), http.StatusBadRequest, CodeEmailMissing)
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/users/9999/invite", ""), http.StatusNotFound, CodeNotFound)

	// Two invites: the first link is revoked by the second.
	wantStatus(t, e.as("admin", http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%d/invite", alice.ID), ""), http.StatusNoContent, "")
	first := m.waitMail(t, 1, inviteRe)
	wantStatus(t, e.as("admin", http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%d/invite", alice.ID), ""), http.StatusNoContent, "")
	token := m.waitMail(t, 2, inviteRe)
	if !strings.Contains(log.String(), "24 hours") {
		t.Error("the mail should say the link lasts 24 hours")
	}

	accept := func(token, pw string) *httptest.ResponseRecorder {
		return e.do(http.MethodPost, "/api/v1/auth/invite", `{"token":"`+token+`","password":"`+pw+`"}`)
	}
	wantStatus(t, accept(first, "a fine new password"), http.StatusUnauthorized, CodeInvalidCode)
	wantStatus(t, accept(token, "short"), http.StatusBadRequest, CodeBadRequest)
	rec = accept(token, "a fine new password")
	wantStatus(t, rec, http.StatusOK, "")
	u := decodeBody[UserResponse](t, rec)
	if u.Username != "alice" || !u.EmailVerified || u.MustChangePassword || sessionCookie(t, rec) == nil {
		t.Fatalf("accepted: %+v", u)
	}
	wantStatus(t, accept(token, "a fine new password"), http.StatusUnauthorized, CodeInvalidCode)
	e.login(t, "alice", "a fine new password")

	// Disabled accounts get no invite.
	wantStatus(t, e.as("admin", http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%d/disable", alice.ID), ""), http.StatusOK, "")
	wantStatus(t, e.as("admin", http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%d/invite", alice.ID), ""), http.StatusConflict, CodeAccountDisabled)
}

func TestAdminInviteWithoutMail(t *testing.T) {
	e, _ := newAdminMailEnv(t, false)
	alice := e.createUser(t, `{"username":"alice","email":"alice@example.com","password":"`+testPassword+`"}`)
	rec := e.as("admin", http.MethodGet, "/api/v1/admin/users", "")
	if decodeBody[adminUserPage](t, rec).InviteAvailable {
		t.Fatal("invite_available true without mail")
	}
	wantStatus(t, e.as("admin", http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%d/invite", alice.ID), ""), http.StatusConflict, CodeMailUnavailable)
	wantStatus(t, e.do(http.MethodPost, "/api/v1/auth/invite", `{"token":"nope","password":"a fine new password"}`), http.StatusUnauthorized, CodeInvalidCode)
}
