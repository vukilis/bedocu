package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/attachments"
	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db/dbtest"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/prefs"
	"github.com/vukilis/bedocu/internal/rbac"
	"github.com/vukilis/bedocu/internal/users"
)

type accountEnv struct {
	*notesEnv
	audit    *audit.Service
	notesSvc *notes.Service
	atts     *attachments.Service
}

// newAccountEnv: the full router (auth, notes, attachments, users with
// avatars, prefs, audit log) with admin, alice and bob logged in.
func newAccountEnv(t *testing.T) *accountEnv {
	t.Helper()
	return newAccountEnvAt(t, t.TempDir())
}

// newAccountEnvAt is newAccountEnv over dir (test.db and notes/ inside it),
// which may already hold files, e.g. an unzipped backup.
func newAccountEnvAt(t *testing.T, dir string) *accountEnv {
	t.Helper()
	ctx := context.Background()
	d := dbtest.Open(t)
	logger := slog.New(slog.DiscardHandler)
	opts := auth.DefaultOptions()
	opts.BaseURL = testOrigin
	opts.LoginMaxAttempts = 20
	hasher := auth.NewHasher(auth.Argon2Params{Memory: 64, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32})
	svc := auth.NewService(auth.ServiceConfig{DB: d, Options: opts, Hasher: hasher, Logger: logger})
	root := filepath.Join(dir, "notes")
	store, err := notes.OpenStore(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	ns := notes.NewService(d, store, notes.Options{Logger: logger})
	atts, err := attachments.NewService(d, ns, attachments.Options{MaxBytes: 1 << 20, AllowedTypes: []string{"image/png", "text/plain"}, Logger: logger})
	if err != nil {
		t.Fatal(err)
	}
	avatars, err := users.OpenAvatarStore(filepath.Join(dir, "data", "avatars"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = avatars.Close() })
	auditLog := audit.New(d, audit.Options{Logger: logger, FlushInterval: time.Hour})
	t.Cleanup(func() { _ = auditLog.Close(context.Background()) })

	h := NewRouter(Deps{
		Logger: logger, DB: d, Auth: svc, Notes: ns, RBAC: rbac.New(d), Attachments: atts,
		Prefs: prefs.NewService(d, config.Default().Defaults),
		Users: users.NewService(users.Config{
			DB: d, Hasher: hasher, Notes: ns, PasswordMinLength: 12, Avatars: avatars, MaxAvatarBytes: 64 << 10, Logger: logger,
		}),
		Roles: rbac.NewManager(d),
		Audit: auditLog,
	})
	e := &accountEnv{
		notesEnv: &notesEnv{
			authEnv: &authEnv{h: h, db: d, svc: svc},
			root:    root, cookies: map[string]string{}, ids: map[string]int64{},
		},
		audit: auditLog, notesSvc: ns, atts: atts,
	}
	hash, err := hasher.Hash(testPassword)
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []struct {
		name string
		role int64
	}{{"admin", 1}, {"alice", 2}, {"bob", 2}} {
		row, err := d.Write.CreateUser(ctx, gen.CreateUserParams{Username: u.name, PasswordHash: hash, Now: 1})
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Write.AddUserRole(ctx, gen.AddUserRoleParams{UserID: row.ID, RoleID: u.role}); err != nil {
			t.Fatal(err)
		}
		e.ids[u.name] = row.ID
		e.cookies[u.name] = e.login(t, u.name, testPassword)
	}
	return e
}

func (e *accountEnv) login(t *testing.T, name, password string) string {
	t.Helper()
	rec := e.do(http.MethodPost, "/api/v1/auth/login", `{"username":`+jsonString(name)+`,"password":`+jsonString(password)+`}`)
	c := sessionCookie(t, rec)
	if rec.Code != http.StatusOK || c == nil {
		t.Fatalf("login %s: %d %s", name, rec.Code, rec.Body.String())
	}
	return c.Value
}

// logs flushes the audit writer and returns the user's log via the API.
func (e *accountEnv) logs(t *testing.T, user, query string) []LogEntryResponse {
	t.Helper()
	if err := e.audit.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/me/logs"
	if user == "admin" && strings.Contains(query, "admin=1") {
		path = "/api/v1/admin/logs"
	}
	rec := e.as(user, http.MethodGet, path+"?"+query, "")
	wantStatus(t, rec, http.StatusOK, "")
	return decodeBody[struct {
		Items []LogEntryResponse `json:"items"`
	}](t, rec).Items
}

func actions(list []LogEntryResponse) []string {
	out := make([]string, len(list))
	for i, l := range list {
		out[i] = l.Category + "/" + l.Action
	}
	return out
}

func TestProfileAPI(t *testing.T) {
	e := newAccountEnv(t)
	rec := e.as("alice", http.MethodPatch, "/api/v1/me", `{"display_name":"Alice A.","email":"alice@example.com"}`)
	wantStatus(t, rec, http.StatusOK, "")
	me := decodeBody[UserResponse](t, rec)
	if me.DisplayName != "Alice A." || me.Email != "alice@example.com" || me.Username != "alice" || me.AvatarURL != nil {
		t.Fatalf("me = %+v", me)
	}
	wantStatus(t, e.as("alice", http.MethodPatch, "/api/v1/me", `{"username":"bob"}`), http.StatusConflict, CodeUsernameTaken)
	wantStatus(t, e.as("alice", http.MethodPatch, "/api/v1/me", `{"email":"nope"}`), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("alice", http.MethodPatch, "/api/v1/me", `{"username":"alice-2"}`), http.StatusOK, "")

	// The session lives on; /me shows the new name.
	me = decodeBody[UserResponse](t, e.as("alice", http.MethodGet, "/api/v1/me", ""))
	if me.Username != "alice-2" {
		t.Fatalf("username after rename = %q", me.Username)
	}
	got := actions(e.logs(t, "alice", "category=settings"))
	if !slices.Equal(got, []string{"settings/username_change", "settings/profile_update"}) {
		t.Fatalf("settings log = %v", got)
	}
}

func TestChangePasswordAPI(t *testing.T) {
	e := newAccountEnv(t)
	other := e.login(t, "alice", testPassword) // a second session of alice
	const newPw = "a brand new password"

	body := func(cur, next string) string {
		return `{"current_password":` + jsonString(cur) + `,"new_password":` + jsonString(next) + `}`
	}
	wantStatus(t, e.as("alice", http.MethodPut, "/api/v1/me/password", body("wrong password!!", newPw)), http.StatusBadRequest, CodeWrongPassword)
	wantStatus(t, e.as("alice", http.MethodPut, "/api/v1/me/password", body(testPassword, "short")), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("alice", http.MethodPut, "/api/v1/me/password", body(testPassword, newPw)), http.StatusNoContent, "")

	// The current session survives, the other one is revoked.
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/me", ""), http.StatusOK, "")
	wantStatus(t, e.do(http.MethodGet, "/api/v1/me", "", withCookie(other)), http.StatusUnauthorized, "")
	e.login(t, "alice", newPw)

	got := actions(e.logs(t, "alice", "category=settings"))
	if !slices.Equal(got, []string{"settings/password_change"}) {
		t.Fatalf("settings log = %v", got)
	}
	auths := e.logs(t, "alice", "category=auth&level=warn")
	if len(auths) != 1 || auths[0].Action != "password_check_failed" {
		t.Fatalf("auth warn log = %v", actions(auths))
	}
}

func TestMySessionsAPI(t *testing.T) {
	e := newAccountEnv(t)
	other := e.login(t, "alice", testPassword)
	type list struct {
		Items []SessionResponse `json:"items"`
	}
	sessions := decodeBody[list](t, e.as("alice", http.MethodGet, "/api/v1/me/sessions", "")).Items
	if len(sessions) != 2 {
		t.Fatalf("%d sessions, want 2", len(sessions))
	}
	var cur, oth SessionResponse
	for _, s := range sessions {
		if s.Current {
			cur = s
		} else {
			oth = s
		}
	}
	if cur.ID == 0 || oth.ID == 0 {
		t.Fatalf("current flag: %+v", sessions)
	}
	// Bob can't revoke alice's session.
	wantStatus(t, e.as("bob", http.MethodDelete, fmt.Sprintf("/api/v1/me/sessions/%d", oth.ID), ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("/api/v1/me/sessions/%d", cur.ID), ""), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("/api/v1/me/sessions/%d", oth.ID), ""), http.StatusNoContent, "")
	wantStatus(t, e.do(http.MethodGet, "/api/v1/me", "", withCookie(other)), http.StatusUnauthorized, "")

	e.login(t, "alice", testPassword)
	e.login(t, "alice", testPassword)
	rec := e.as("alice", http.MethodDelete, "/api/v1/me/sessions", "")
	wantStatus(t, rec, http.StatusOK, "")
	if n := decodeBody[map[string]int64](t, rec)["revoked"]; n != 2 {
		t.Fatalf("revoked %d, want 2", n)
	}
	sessions = decodeBody[list](t, e.as("alice", http.MethodGet, "/api/v1/me/sessions", "")).Items
	if len(sessions) != 1 || !sessions[0].Current {
		t.Fatalf("after revoke others: %+v", sessions)
	}
	got := actions(e.logs(t, "alice", "category=session"))
	if !slices.Equal(got, []string{"session/revoke_others", "session/revoke"}) {
		t.Fatalf("session log = %v", got)
	}
}

func testPNG(t *testing.T, size int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	img.Set(0, 0, color.NRGBA{R: 1, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestAvatarAPI(t *testing.T) {
	e := newAccountEnv(t)
	body, ct := multipartBody(t, "file", "me.png", testPNG(t, 300))
	rec := e.as("alice", http.MethodPost, "/api/v1/me/avatar", body, withHeader("Content-Type", ct))
	wantStatus(t, rec, http.StatusOK, "")
	me := decodeBody[UserResponse](t, rec)
	if me.AvatarURL == nil || !strings.HasPrefix(*me.AvatarURL, fmt.Sprintf("/api/v1/users/%d/avatar?v=", e.ids["alice"])) {
		t.Fatalf("avatar_url = %v", me.AvatarURL)
	}
	if got := decodeBody[UserResponse](t, e.as("alice", http.MethodGet, "/api/v1/me", "")).AvatarURL; got == nil || *got != *me.AvatarURL {
		t.Fatalf("/me avatar_url = %v, want %s", got, *me.AvatarURL)
	}

	rec = e.as("alice", http.MethodGet, *me.AvatarURL, "")
	wantStatus(t, rec, http.StatusOK, "")
	if ct := rec.Header().Get("Content-Type"); ct != "image/png" && ct != "image/jpeg" {
		t.Errorf("content type %q", ct)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("headers %v", rec.Header())
	}
	cfg, _, err := image.DecodeConfig(rec.Body)
	if err != nil || cfg.Width != 256 {
		t.Fatalf("served avatar: %v %dx%d", err, cfg.Width, cfg.Height)
	}
	// Admins may look; other users only when both can read some project.
	wantStatus(t, e.as("admin", http.MethodGet, *me.AvatarURL, ""), http.StatusOK, "")
	wantStatus(t, e.as("bob", http.MethodGet, *me.AvatarURL, ""), http.StatusNotFound, CodeNotFound)
	docs := e.createProject(t, "alice", "Docs")
	e.grantView(t, "bob", docs.ID) // titles only: still hidden
	wantStatus(t, e.as("bob", http.MethodGet, *me.AvatarURL, ""), http.StatusNotFound, CodeNotFound)
	e.grant(t, "bob", docs.ID, false)
	wantStatus(t, e.as("bob", http.MethodGet, *me.AvatarURL, ""), http.StatusOK, "")
	rec = e.as("bob", http.MethodGet, fmt.Sprintf("/api/v1/projects/%d/members", docs.ID), "")
	wantStatus(t, rec, http.StatusOK, "")
	for _, m := range decodeBody[ProjectMembersResponse](t, rec).Items {
		switch {
		case m.Username == "alice" && (m.AvatarURL == nil || *m.AvatarURL != *me.AvatarURL):
			t.Errorf("alice's member avatar_url = %v, want %s", m.AvatarURL, *me.AvatarURL)
		case m.Username != "alice" && m.AvatarURL != nil:
			t.Errorf("%s has avatar_url %s", m.Username, *m.AvatarURL)
		}
	}
	// A disabled user is no member any more, and neither is their avatar visible.
	setState := func(action string) {
		t.Helper()
		wantStatus(t, e.as("admin", http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%d/%s", e.ids["alice"], action), ""), http.StatusOK, "")
	}
	setState("disable")
	wantStatus(t, e.as("bob", http.MethodGet, *me.AvatarURL, ""), http.StatusNotFound, CodeNotFound)
	setState("enable")
	e.cookies["alice"] = e.login(t, "alice", testPassword)

	// Bad uploads.
	body, ct = multipartBody(t, "file", "x.txt", []byte("not an image at all"))
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/me/avatar", body, withHeader("Content-Type", ct)), http.StatusUnsupportedMediaType, CodeUnsupportedType)
	body, ct = multipartBody(t, "file", "big.png", bytes.Repeat([]byte{0x89}, 70<<10))
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/me/avatar", body, withHeader("Content-Type", ct)), http.StatusRequestEntityTooLarge, CodeTooLarge)
	body, ct = multipartBody(t, "other", "me.png", testPNG(t, 10))
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/me/avatar", body, withHeader("Content-Type", ct)), http.StatusBadRequest, CodeBadRequest)

	rec = e.as("alice", http.MethodDelete, "/api/v1/me/avatar", "")
	wantStatus(t, rec, http.StatusOK, "")
	if decodeBody[UserResponse](t, rec).AvatarURL != nil {
		t.Fatal("avatar_url after delete")
	}
	wantStatus(t, e.as("alice", http.MethodGet, *me.AvatarURL, ""), http.StatusNotFound, CodeNotFound)
	got := actions(e.logs(t, "alice", "category=settings"))
	if !slices.Equal(got, []string{"settings/avatar_remove", "settings/avatar_update"}) {
		t.Fatalf("settings log = %v", got)
	}
}

func TestDeleteAccountAPI(t *testing.T) {
	e := newAccountEnv(t)
	cat := e.createProject(t, "alice", "Alice notes")
	pw := `{"password":` + jsonString(testPassword) + `}`

	wantStatus(t, e.as("alice", http.MethodDelete, "/api/v1/me", `{"password":"wrong password"}`), http.StatusBadRequest, CodeWrongPassword)
	wantStatus(t, e.as("admin", http.MethodDelete, "/api/v1/me", pw), http.StatusConflict, CodeLastAdmin)
	rec := e.as("alice", http.MethodDelete, "/api/v1/me", pw)
	wantStatus(t, rec, http.StatusNoContent, "")
	if c := sessionCookie(t, rec); c == nil || c.MaxAge >= 0 {
		t.Errorf("session cookie not cleared: %+v", c)
	}
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/me", ""), http.StatusUnauthorized, "")
	rec = e.do(http.MethodPost, "/api/v1/auth/login", `{"username":"alice","password":`+jsonString(testPassword)+`}`)
	wantStatus(t, rec, http.StatusUnauthorized, CodeInvalidCredentials)

	// The project now belongs to the admin.
	rows, err := e.db.Read.GetProject(context.Background(), cat.ID)
	if err != nil || rows.OwnerID != e.ids["admin"] {
		t.Fatalf("owner after delete: %d (%v)", rows.OwnerID, err)
	}
	// The deletion is logged without a user, with the username in meta.
	all := e.logs(t, "admin", "admin=1&category=settings")
	if len(all) != 1 || all[0].Action != "account_delete" || all[0].User != nil {
		t.Fatalf("admin log = %+v", all)
	}
}

func TestBackupAPI(t *testing.T) {
	e := newAccountEnv(t)
	aliceCat := e.createProject(t, "alice", "Alice")
	bobCat := e.createProject(t, "bob", "Bob private")
	shared := e.createProject(t, "bob", "Bob shared")
	e.grant(t, "alice", shared.ID, false)
	e.createDocument(t, "alice", aliceCat.ID, "Plan", "# Plan")
	e.createDocument(t, "bob", bobCat.ID, "Secret", "secret")
	e.createDocument(t, "bob", shared.ID, "Shared doc", "shared")
	archived := e.createDocument(t, "alice", aliceCat.ID, "Old", "old")
	wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("/api/v1/documents/%d", archived.ID), ""), http.StatusNoContent, "")
	body, ct := multipartBody(t, "file", "pic.png", testPNG(t, 8))
	wantStatus(t, e.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/attachments", aliceCat.ID), body, withHeader("Content-Type", ct)), http.StatusCreated, "")

	rec := e.as("alice", http.MethodGet, "/api/v1/me/backup", "")
	wantStatus(t, rec, http.StatusOK, "")
	if rec.Header().Get("Content-Type") != "application/zip" || !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment;") {
		t.Fatalf("headers %v", rec.Header())
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	contents := map[string]string{}
	for _, f := range zr.File {
		names = append(names, f.Name)
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		_ = rc.Close()
		contents[f.Name] = string(b)
	}
	var att string
	for _, n := range names {
		if strings.HasPrefix(n, aliceCat.Slug+"/_attachments/") && strings.HasSuffix(n, ".png") {
			att = n
		}
	}
	want := []string{aliceCat.Slug + "/plan.md", shared.Slug + "/shared-doc.md"}
	for _, w := range want {
		if !slices.Contains(names, w) {
			t.Errorf("missing %s in %v", w, names)
		}
	}
	if att == "" {
		t.Errorf("attachment missing in %v", names)
	}
	if len(names) != 4 || names[3] != notes.ManifestName {
		t.Errorf("zip has %v, want exactly the 2 readable documents, 1 attachment and the manifest", names)
	}
	var man struct {
		Projects  map[string]string `json:"projects"`
		Documents map[string]string `json:"documents"`
	}
	if err := json.Unmarshal([]byte(contents[notes.ManifestName]), &man); err != nil {
		t.Fatal(err)
	}
	if man.Projects[aliceCat.Slug] != "Alice" || man.Documents[shared.Slug+"/shared-doc.md"] != "Shared doc" {
		t.Errorf("manifest = %+v", man)
	}
	if contents[aliceCat.Slug+"/plan.md"] != "# Plan" {
		t.Errorf("plan.md = %q", contents[aliceCat.Slug+"/plan.md"])
	}
	logs := e.logs(t, "alice", "category=document")
	if len(logs) == 0 || logs[0].Action != "backup_download" {
		t.Fatalf("document log = %v", actions(logs))
	}
}

func TestLogsAPI(t *testing.T) {
	e := newAccountEnv(t)
	// A failed login is attributed to the account it targeted.
	wantStatus(t, e.do(http.MethodPost, "/api/v1/auth/login", `{"username":"alice","password":"wrong password"}`), http.StatusUnauthorized, "")
	cat := e.createProject(t, "alice", "Notes")
	doc := e.createDocument(t, "alice", cat.ID, "Doc", "x")
	wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("/api/v1/documents/%d?autosave=1", doc.ID),
		`{"title":"Doc","content":"y"}`, withHeader("If-Match", "1")), http.StatusOK, "")
	wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("/api/v1/documents/%d", doc.ID),
		`{"title":"Doc 2","content":"z"}`, withHeader("If-Match", "2")), http.StatusOK, "")

	got := actions(e.logs(t, "alice", ""))
	want := []string{"document/update", "document/create", "project/create", "auth/login_failed", "auth/login"}
	if !slices.Equal(got, want) {
		t.Fatalf("alice log = %v, want %v (the plain autosave must not be logged)", got, want)
	}
	// Filters and validation.
	if got := actions(e.logs(t, "alice", "level=warn")); !slices.Equal(got, []string{"auth/login_failed"}) {
		t.Errorf("warn = %v", got)
	}
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/me/logs?level=fatal", ""), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/me/logs?from=abc", ""), http.StatusBadRequest, CodeBadRequest)
	// Paging.
	rec := e.as("alice", http.MethodGet, "/api/v1/me/logs?limit=2", "")
	page := decodeBody[struct {
		Items      []LogEntryResponse `json:"items"`
		NextCursor *string            `json:"next_cursor"`
	}](t, rec)
	if len(page.Items) != 2 || page.NextCursor == nil {
		t.Fatalf("page 1: %d items, cursor %v", len(page.Items), page.NextCursor)
	}
	rec = e.as("alice", http.MethodGet, "/api/v1/me/logs?limit=10&cursor="+*page.NextCursor, "")
	if n := len(decodeBody[struct {
		Items []LogEntryResponse `json:"items"`
	}](t, rec).Items); n != 3 {
		t.Fatalf("page 2: %d items, want 3", n)
	}

	// Users only see their own log; the admin view needs admin and can filter by user.
	for _, l := range e.logs(t, "bob", "") {
		if l.User == nil || l.User.Username != "bob" {
			t.Fatalf("bob sees %+v", l)
		}
	}
	wantStatus(t, e.as("bob", http.MethodGet, "/api/v1/admin/logs", ""), http.StatusForbidden, "")
	adminView := e.logs(t, "admin", fmt.Sprintf("admin=1&user_id=%d", e.ids["alice"]))
	if !slices.Equal(actions(adminView), want) {
		t.Fatalf("admin view of alice = %v", actions(adminView))
	}
	if n := len(e.logs(t, "admin", "admin=1&category=auth")); n < 4 {
		t.Fatalf("admin auth view: %d entries", n)
	}
}

func TestAdminActionsAreLogged(t *testing.T) {
	e := newAccountEnv(t)
	rec := e.as("admin", http.MethodPost, "/api/v1/admin/users", `{"username":"carol","password":"`+testPassword+`"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	carol := decodeBody[AdminUserResponse](t, rec)
	wantStatus(t, e.as("admin", http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%d/disable", carol.ID), ""), http.StatusOK, "")
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/roles", `{"name":"editors"}`), http.StatusCreated, "")
	wantStatus(t, e.as("admin", http.MethodDelete, fmt.Sprintf("/api/v1/admin/users/%d", carol.ID), ""), http.StatusOK, "")
	got := actions(e.logs(t, "admin", "category=admin"))
	want := []string{"admin/user_delete", "admin/role_create", "admin/user_disable", "admin/user_create"}
	if !slices.Equal(got, want) {
		t.Fatalf("admin log = %v, want %v", got, want)
	}
}
