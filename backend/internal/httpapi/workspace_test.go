package httpapi

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/locks"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/prefs"
	"github.com/vukilis/bedocu/internal/rbac"
	"github.com/vukilis/bedocu/internal/users"
	"github.com/vukilis/bedocu/internal/workspace"
)

// newWorkspaceEnv is a notesEnv whose router also has the workspace,
// preferences and client config.
func newWorkspaceEnv(t *testing.T) *notesEnv {
	t.Helper()
	e, _ := newWorkspaceEnvDir(t)
	return e
}

// newWorkspaceEnvDir is newWorkspaceEnv that also returns the branding
// directory; its router has the users service (account delete).
func newWorkspaceEnvDir(t *testing.T) (*notesEnv, string) {
	t.Helper()
	e := newNotesEnv(t)
	logger := slog.New(slog.DiscardHandler)
	cfg := config.Default()
	dir := filepath.Join(t.TempDir(), workspace.DirName)
	ws, err := workspace.Open(context.Background(), workspace.Config{
		DB: e.db, Dir: dir, MaxLogoBytes: 64 << 10, Defaults: cfg.Defaults,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ws.Close() })
	p := prefs.NewService(e.db, cfg.Defaults)
	p.SetWorkspace(ws.PrefsDefaults)
	store, err := notes.OpenStore(e.root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	ns := notes.NewService(e.db, store, notes.Options{MaxVersionsPerDoc: 10, Logger: logger})
	e.h = NewRouter(Deps{
		Logger: logger, DB: e.db, Auth: e.svc, Config: &cfg, Prefs: p, Workspace: ws, Notes: ns,
		RBAC: rbac.New(e.db), Roles: rbac.NewManager(e.db), Locks: locks.New(), Audit: e.audit,
		Users: users.NewService(users.Config{
			DB: e.db, Hasher: e.svc.Hasher(), Notes: ns, PasswordMinLength: 12, RemoveBrandLogo: ws.RemoveFile, Logger: logger,
		}),
	})
	return e, dir
}

func TestBrandingAndWorkspaceAPI(t *testing.T) {
	e := newWorkspaceEnv(t)

	// Public: no session needed.
	rec := e.do(http.MethodGet, "/api/v1/branding", "")
	wantStatus(t, rec, http.StatusOK, "")
	if rec.Header().Get("Cache-Control") != "no-cache" || rec.Header().Get("Content-Security-Policy") == "" {
		t.Fatalf("branding headers = %v", rec.Header())
	}
	if !strings.Contains(rec.Body.String(), `"logo_url":null`) {
		t.Fatalf("branding = %s", rec.Body)
	}
	b := decodeBody[BrandingResponse](t, rec)
	if b.Name != "bedocu" || b.ColorTheme != "neutral" || b.LogoURL != nil {
		t.Fatalf("branding = %+v", b)
	}
	wantStatus(t, e.do(http.MethodGet, "/api/v1/branding/logo", ""), http.StatusNotFound, CodeNotFound)

	tests := []struct {
		name, user, body string
		status           int
		code             string
	}{
		{"not an admin", "alice", `{"name":"Mine"}`, http.StatusForbidden, ""},
		{"empty patch", "admin", `{}`, http.StatusBadRequest, CodeBadRequest},
		{"bad theme", "admin", `{"color_theme":"neon"}`, http.StatusBadRequest, CodeInvalidValue},
		{"bad accent", "admin", `{"accentColor":"#ABC"}`, http.StatusBadRequest, CodeInvalidValue},
		{"name too long", "admin", `{"name":"` + strings.Repeat("x", 65) + `"}`, http.StatusBadRequest, CodeInvalidValue},
		{"ok", "admin", `{"name":" Acme ","description":"Our docs","color_theme":"ocean","accent_color":"#112233",` +
			`"accent_text_color":"#ffffff","toc_position":"left","start_view":"recent"}`, http.StatusOK, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wantStatus(t, e.as(tt.user, http.MethodPatch, "/api/v1/admin/workspace", tt.body), tt.status, tt.code)
		})
	}
	rec = e.as("admin", http.MethodPatch, "/api/v1/admin/workspace", `{"description":"Our docs!"}`)
	wantStatus(t, rec, http.StatusOK, "")
	want := WorkspaceResponse{
		Name: "Acme", Description: "Our docs!", ColorTheme: "ocean", AccentColor: "#112233",
		AccentTextColor: "#ffffff", TocPosition: "left", StartView: "recent",
	}
	if got := decodeBody[WorkspaceResponse](t, rec); got != want {
		t.Fatalf("workspace = %+v, want %+v", got, want)
	}
	b = decodeBody[BrandingResponse](t, e.do(http.MethodGet, "/api/v1/branding", ""))
	if b.Name != "Acme" || b.Description != "Our docs!" || b.AccentColor != "#112233" {
		t.Fatalf("branding after patch = %+v", b)
	}

	// /api/v1/config carries the workspace (per request) and the logo limit.
	rec = e.as("alice", http.MethodGet, "/api/v1/config", "")
	wantStatus(t, rec, http.StatusOK, "")
	cc := decodeBody[ClientConfig](t, rec)
	if cc.Workspace != want || cc.MaxLogoKB != config.Default().Uploads.MaxLogoKB {
		t.Fatalf("config = %+v", cc)
	}

	// Preferences: config < workspace < user; "" goes back to the workspace.
	p := decodePrefs(t, e.as("alice", http.MethodGet, "/api/v1/me/preferences", "").Body.Bytes())
	if p.ColorTheme != "ocean" || p.TocPosition != "left" || p.StartView != "recent" || p.AccentColor != "#112233" {
		t.Fatalf("alice prefs = %+v", p)
	}
	rec = e.as("alice", http.MethodPatch, "/api/v1/me/preferences", `{"color_theme":"rose","start_view":"search","notify_change":"off"}`)
	wantStatus(t, rec, http.StatusOK, "")
	if p = decodePrefs(t, rec.Body.Bytes()); p.ColorTheme != "rose" || p.StartView != "search" || p.NotifyChange != "off" {
		t.Fatalf("alice override = %+v", p)
	}
	rec = e.as("alice", http.MethodPatch, "/api/v1/me/preferences", `{"color_theme":""}`)
	if p = decodePrefs(t, rec.Body.Bytes()); p.ColorTheme != "ocean" || p.StartView != "search" {
		t.Fatalf("alice reset = %+v", p)
	}
	wantStatus(t, e.as("alice", http.MethodPatch, "/api/v1/me/preferences", `{"notify_mention":""}`), http.StatusBadRequest, CodeBadRequest)

	// Logo: admins upload, everyone (no session) loads it.
	upload := func(user string, img []byte) *httptest.ResponseRecorder {
		body, ct := multipartBody(t, "file", "logo.png", img)
		return e.as(user, http.MethodPost, "/api/v1/admin/workspace/logo", body, withHeader("Content-Type", ct))
	}
	if rec := upload("alice", testPNG(t, 8)); rec.Code != http.StatusForbidden {
		t.Fatalf("alice upload: %d", rec.Code)
	}
	wantStatus(t, upload("admin", []byte("plain text")), http.StatusUnsupportedMediaType, CodeUnsupportedType)
	wantStatus(t, upload("admin", bytes.Repeat([]byte{0x89}, 70<<10)), http.StatusRequestEntityTooLarge, CodeTooLarge)
	rec = upload("admin", testPNG(t, 300))
	wantStatus(t, rec, http.StatusOK, "")
	ws := decodeBody[WorkspaceResponse](t, rec)
	if ws.LogoURL == nil || !strings.HasPrefix(*ws.LogoURL, "/api/v1/branding/logo?v=") {
		t.Fatalf("after upload = %+v", ws)
	}
	if b = decodeBody[BrandingResponse](t, e.do(http.MethodGet, "/api/v1/branding", "")); b.LogoURL == nil || *b.LogoURL != *ws.LogoURL {
		t.Fatalf("branding logo = %+v", b)
	}
	rec = e.do(http.MethodGet, *ws.LogoURL, "")
	wantStatus(t, rec, http.StatusOK, "")
	h := rec.Header()
	if h.Get("Content-Type") != "image/png" || h.Get("X-Content-Type-Options") != "nosniff" ||
		h.Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("logo headers = %v", h)
	}
	img, err := png.Decode(bytes.NewReader(rec.Body.Bytes()))
	if err != nil || img.Bounds() != image.Rect(0, 0, 256, 256) {
		t.Fatalf("logo = %v, %v", img.Bounds(), err)
	}
	if rec := e.do(http.MethodGet, "/api/v1/branding/logo?v=old", ""); rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "public, no-cache" {
		t.Fatalf("stale version: %d %v", rec.Code, rec.Header())
	}

	// Delete: admins only, 204 even when there is none.
	if rec := e.as("alice", http.MethodDelete, "/api/v1/admin/workspace/logo", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("alice delete: %d", rec.Code)
	}
	wantStatus(t, e.as("admin", http.MethodDelete, "/api/v1/admin/workspace/logo", ""), http.StatusNoContent, "")
	wantStatus(t, e.as("admin", http.MethodDelete, "/api/v1/admin/workspace/logo", ""), http.StatusNoContent, "")
	wantStatus(t, e.do(http.MethodGet, *ws.LogoURL, ""), http.StatusNotFound, CodeNotFound)
	// Writes still need a session and the CSRF header.
	if rec := e.do(http.MethodPatch, "/api/v1/admin/workspace", `{"name":"x"}`); rec.Code == http.StatusOK {
		t.Fatalf("anonymous patch: %d", rec.Code)
	}

	var got []string
	for _, a := range e.auditEntries(t, "workspace") {
		s := a.Category + "/" + a.Action
		if a.Action == "workspace_update" {
			s += fmt.Sprintf(":%v=%v>%v", a.Meta["key"], a.Meta["old"], a.Meta["new"])
		}
		got = append(got, s)
	}
	wantAudit := "settings/workspace_update:name=bedocu>Acme,settings/workspace_update:description=" + workspace.DefaultDescription + ">Our docs," +
		"settings/workspace_update:color_theme=neutral>ocean,settings/workspace_update:accent_color=>#112233," +
		"settings/workspace_update:accent_text_color=>#ffffff,settings/workspace_update:toc_position=right>left," +
		"settings/workspace_update:start_view=home>recent,settings/workspace_update:description=Our docs>Our docs!," +
		"settings/workspace_logo_update,settings/workspace_logo_delete"
	if strings.Join(got, ",") != wantAudit {
		t.Fatalf("audit =\n%s\nwant\n%s", strings.Join(got, ","), wantAudit)
	}
}

func TestRecentDocuments(t *testing.T) {
	e := newWorkspaceEnv(t)
	a := e.createProject(t, "alice", "Alpha")
	b := e.createProject(t, "bob", "Bravo")
	a1 := e.createDocument(t, "alice", a.ID, "A one", "x")
	b1 := e.createDocument(t, "bob", b.ID, "B one", "x")
	a2 := e.createDocument(t, "alice", a.ID, "A two", "x")
	a3 := e.createDocument(t, "alice", a.ID, "A three", "x")
	wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("/api/v1/documents/%d", a3.ID), ""), http.StatusNoContent, "")

	ids := func(user, query string) string {
		t.Helper()
		rec := e.as(user, http.MethodGet, "/api/v1/documents/recent"+query, "")
		wantStatus(t, rec, http.StatusOK, "")
		var out []string
		for _, it := range decodeBody[RecentList](t, rec).Items {
			out = append(out, fmt.Sprint(it.ID))
		}
		return strings.Join(out, ",")
	}
	id := func(ds ...DocumentResponse) string {
		var out []string
		for _, d := range ds {
			out = append(out, fmt.Sprint(d.ID))
		}
		return strings.Join(out, ",")
	}
	tests := []struct {
		name, user, query, want string
	}{
		{"own projects, newest first, archived left out", "alice", "", id(a2, a1)},
		{"limit", "alice", "?limit=1", id(a2)},
		{"admin sees every project", "admin", "", id(a2, b1, a1)},
		{"project filter", "admin", fmt.Sprintf("?project_id=%d", b.ID), id(b1)},
		{"other user's private project hidden", "bob", "", id(b1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ids(tt.user, tt.query); got != tt.want {
				t.Fatalf("got %s, want %s", got, tt.want)
			}
		})
	}
	wantStatus(t, e.as("alice", http.MethodGet, fmt.Sprintf("/api/v1/documents/recent?project_id=%d", b.ID), ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/documents/recent?limit=0", ""), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/documents/recent?project_id=x", ""), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.do(http.MethodGet, "/api/v1/documents/recent", ""), http.StatusUnauthorized, "")

	// A view binding is enough (titles only).
	e.grantView(t, "alice", b.ID)
	if got := ids("alice", ""); got != id(a2, b1, a1) {
		t.Fatalf("with view access: %s", got)
	}
	rec := e.as("alice", http.MethodGet, fmt.Sprintf("/api/v1/documents/recent?project_id=%d", b.ID), "")
	wantStatus(t, rec, http.StatusOK, "")
	it := decodeBody[RecentList](t, rec).Items[0]
	if it.ProjectName != "Bravo" || it.Title != "B one" || it.Type != "documentation" || it.UpdatedBy == nil ||
		it.UpdatedBy.Username != "bob" || it.CollectionID != nil || it.Dir != "" || it.Slug != "b-one" {
		t.Fatalf("row = %+v", it)
	}
	if !strings.Contains(rec.Body.String(), `"collection_name":""`) || strings.Contains(rec.Body.String(), "snippet") {
		t.Fatalf("body = %s", rec.Body)
	}
}

func TestPersonalBranding(t *testing.T) {
	e, dir := newWorkspaceEnvDir(t)
	getPrefs := func(user string) prefs.Preferences {
		t.Helper()
		rec := e.as(user, http.MethodGet, "/api/v1/me/preferences", "")
		wantStatus(t, rec, http.StatusOK, "")
		return decodePrefs(t, rec.Body.Bytes())
	}
	patch := func(user, body string) prefs.Preferences {
		t.Helper()
		rec := e.as(user, http.MethodPatch, "/api/v1/me/preferences", body)
		wantStatus(t, rec, http.StatusOK, "")
		return decodePrefs(t, rec.Body.Bytes())
	}
	files := func() int {
		t.Helper()
		m, err := filepath.Glob(filepath.Join(dir, "*.png"))
		if err != nil {
			t.Fatal(err)
		}
		return len(m)
	}
	upload := func(user string, img []byte) *httptest.ResponseRecorder {
		body, ct := multipartBody(t, "file", "logo.png", img)
		return e.as(user, http.MethodPost, "/api/v1/me/logo", body, withHeader("Content-Type", ct))
	}

	// Config default, then the workspace's branding.
	rec := e.as("alice", http.MethodGet, "/api/v1/me/preferences", "")
	if !strings.Contains(rec.Body.String(), `"brand_name":"bedocu","brand_description":"`+prefs.DefaultBrandDescription+`","brand_logo_url":null`) {
		t.Fatalf("default prefs = %s", rec.Body)
	}
	wantStatus(t, e.as("admin", http.MethodPatch, "/api/v1/admin/workspace", `{"name":"Acme","description":"Docs"}`), http.StatusOK, "")
	body, ct := multipartBody(t, "file", "logo.png", testPNG(t, 8))
	rec = e.as("admin", http.MethodPost, "/api/v1/admin/workspace/logo", body, withHeader("Content-Type", ct))
	wantStatus(t, rec, http.StatusOK, "")
	wsLogo := *decodeBody[WorkspaceResponse](t, rec).LogoURL
	if p := getPrefs("alice"); p.BrandName != "Acme" || p.BrandDescription != prefs.DefaultBrandDescription || p.BrandLogoURL == nil || *p.BrandLogoURL != wsLogo {
		t.Fatalf("workspace branding = %+v", p)
	}

	// The user's own values win; "" goes back to the workspace.
	for _, body := range []string{
		`{"brand_name":"` + strings.Repeat("x", 65) + `"}`,
		`{"brand_name":"a\nb"}`,
		`{"brand_description":"` + strings.Repeat("x", 281) + `"}`,
		`{"brand_logo":"x.png"}`,
	} {
		wantStatus(t, e.as("alice", http.MethodPatch, "/api/v1/me/preferences", body), http.StatusBadRequest, CodeBadRequest)
	}
	if p := patch("alice", `{"brand_name":"  Mine  ","brandDescription":"Hello"}`); p.BrandName != "Mine" || p.BrandDescription != "Hello" {
		t.Fatalf("own branding = %+v", p)
	}
	if p := getPrefs("bob"); p.BrandName != "Acme" {
		t.Fatalf("bob sees alice's branding: %+v", p)
	}
	if p := patch("alice", `{"brand_name":"","brand_description":"   "}`); p.BrandName != "Acme" || p.BrandDescription != prefs.DefaultBrandDescription {
		t.Fatalf("reset = %+v", p)
	}
	patch("alice", `{"brand_name":"Mine"}`)

	// Personal logo: upload, serve (owner only), replace, delete.
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/me/logo", ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, upload("alice", []byte("plain text")), http.StatusUnsupportedMediaType, CodeUnsupportedType)
	wantStatus(t, upload("alice", bytes.Repeat([]byte{0x89}, 70<<10)), http.StatusRequestEntityTooLarge, CodeTooLarge)
	rec = upload("alice", testPNG(t, 300))
	wantStatus(t, rec, http.StatusOK, "")
	p := decodePrefs(t, rec.Body.Bytes())
	if p.BrandLogoURL == nil || !strings.HasPrefix(*p.BrandLogoURL, "/api/v1/me/logo?v=") || p.BrandName != "Mine" {
		t.Fatalf("after upload = %+v", p)
	}
	first := *p.BrandLogoURL
	if files() != 2 {
		t.Fatalf("files = %d, want 2", files())
	}
	rec = e.as("alice", http.MethodGet, first, "")
	wantStatus(t, rec, http.StatusOK, "")
	if h := rec.Header(); h.Get("Content-Type") != "image/png" || h.Get("X-Content-Type-Options") != "nosniff" ||
		h.Get("Cache-Control") != "private, max-age=31536000, immutable" {
		t.Fatalf("logo headers = %v", h)
	}
	if img, err := png.Decode(bytes.NewReader(rec.Body.Bytes())); err != nil || img.Bounds() != image.Rect(0, 0, 256, 256) {
		t.Fatalf("logo = %v", err)
	}
	if rec := e.as("alice", http.MethodGet, "/api/v1/me/logo?v=old", ""); rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("stale version: %d %v", rec.Code, rec.Header())
	}
	wantStatus(t, e.as("bob", http.MethodGet, first, ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("admin", http.MethodGet, first, ""), http.StatusNotFound, CodeNotFound)
	if rec := e.do(http.MethodGet, first, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", rec.Code)
	}
	if p := getPrefs("bob"); p.BrandLogoURL == nil || *p.BrandLogoURL != wsLogo {
		t.Fatalf("bob logo = %+v", p.BrandLogoURL)
	}
	rec = upload("alice", testPNG(t, 16))
	wantStatus(t, rec, http.StatusOK, "")
	if p := decodePrefs(t, rec.Body.Bytes()); p.BrandLogoURL == nil || *p.BrandLogoURL == first {
		t.Fatalf("replace = %+v", p.BrandLogoURL)
	}
	if files() != 2 {
		t.Fatalf("after replace files = %d, want 2", files())
	}
	wantStatus(t, e.as("alice", http.MethodDelete, "/api/v1/me/logo", ""), http.StatusNoContent, "")
	wantStatus(t, e.as("alice", http.MethodDelete, "/api/v1/me/logo", ""), http.StatusNoContent, "")
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/me/logo", ""), http.StatusNotFound, CodeNotFound)
	if p := getPrefs("alice"); p.BrandLogoURL == nil || *p.BrandLogoURL != wsLogo || p.BrandName != "Mine" {
		t.Fatalf("after delete = %+v", p)
	}
	if files() != 1 {
		t.Fatalf("after delete files = %d, want 1", files())
	}

	// Deleting the account removes the file.
	wantStatus(t, upload("bob", testPNG(t, 8)), http.StatusOK, "")
	if files() != 2 {
		t.Fatalf("bob upload files = %d", files())
	}
	wantStatus(t, e.as("admin", http.MethodDelete, fmt.Sprintf("/api/v1/admin/users/%d", e.ids["bob"]), ""), http.StatusOK, "")
	if files() != 1 {
		t.Fatalf("after account delete files = %d, want 1", files())
	}

	var got []string
	for _, a := range e.auditEntries(t, "user") {
		if !strings.HasPrefix(a.Action, "brand_") {
			continue
		}
		s := a.Category + "/" + a.Action
		if a.Action == "brand_update" {
			s += fmt.Sprintf(":%v=%v>%v", a.Meta["key"], a.Meta["old"], a.Meta["new"])
		}
		got = append(got, s)
	}
	wantAudit := "settings/brand_update:brand_name=Acme>Mine,settings/brand_update:brand_description=" + prefs.DefaultBrandDescription + ">Hello," +
		"settings/brand_update:brand_name=Mine>Acme,settings/brand_update:brand_description=Hello>" + prefs.DefaultBrandDescription + "," +
		"settings/brand_update:brand_name=Acme>Mine,settings/brand_logo_update,settings/brand_logo_update," +
		"settings/brand_logo_delete,settings/brand_logo_update"
	if strings.Join(got, ",") != wantAudit {
		t.Fatalf("audit =\n%s\nwant\n%s", strings.Join(got, ","), wantAudit)
	}
}
