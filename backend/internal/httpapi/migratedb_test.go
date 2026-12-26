package httpapi

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/attachments"
	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/branding"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/dbcopy"
	"github.com/vukilis/bedocu/internal/db/dbtest"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/emojis"
	"github.com/vukilis/bedocu/internal/insights"
	"github.com/vukilis/bedocu/internal/locks"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/notify"
	"github.com/vukilis/bedocu/internal/prefs"
	"github.com/vukilis/bedocu/internal/rbac"
	"github.com/vukilis/bedocu/internal/shares"
	"github.com/vukilis/bedocu/internal/ssoproviders"
	"github.com/vukilis/bedocu/internal/users"
)

// fullEnv is the whole router (every service) over database d and
// dir/notes, dir/data: what `bedocu serve` wires.
type fullEnv struct {
	*notesEnv
	notesSvc *notes.Service
	atts     *attachments.Service
}

// newFullEnv builds the router over d. With seed, the users admin, alice and
// bob are created; either way they are logged in (testPassword).
func newFullEnv(t *testing.T, dir string, d *db.DB, seed bool) *fullEnv {
	t.Helper()
	ctx := context.Background()
	logger := slog.New(slog.DiscardHandler)
	opts := auth.DefaultOptions()
	opts.BaseURL = testOrigin
	opts.LoginMaxAttempts = 50
	hasher := auth.NewHasher(auth.Argon2Params{Memory: 64, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32})
	svc := auth.NewService(auth.ServiceConfig{DB: d, Options: opts, Hasher: hasher, Logger: logger})
	root := filepath.Join(dir, "notes")
	store, err := notes.OpenStore(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	ns := notes.NewService(d, store, notes.Options{MaxVersionsPerDoc: 10, Logger: logger})
	atts, err := attachments.NewService(d, ns, attachments.Options{MaxBytes: 1 << 20, AllowedTypes: []string{"image/png", "text/plain"}, Logger: logger})
	if err != nil {
		t.Fatal(err)
	}
	avatars, err := users.OpenAvatarStore(filepath.Join(dir, "data", "avatars"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = avatars.Close() })
	em, err := emojis.Open(emojis.Config{DB: d, Dir: filepath.Join(dir, "data", "emojis"), MaxBytes: 64 << 10})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = em.Close() })
	br, err := branding.Open(ctx, branding.Config{DB: d, Dir: filepath.Join(dir, "data", branding.DirName), Logger: logger})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = br.Close() })
	auditLog := audit.New(d, audit.Options{Logger: logger, FlushInterval: time.Hour})
	t.Cleanup(func() { _ = auditLog.Close(context.Background()) })
	cfg := config.Default()
	cfg.Server.BaseURL = "https://docs.example.com"
	cfg.Sharing.PublicLinks = true
	cfg.Sharing.PublicRateLimitPerMin = 1000
	defaults := cfg.Defaults
	defaults.ViewerInsights = true

	ps := prefs.NewService(d, defaults)
	ssoSvc, err := ssoproviders.New(ssoproviders.Config{DB: d, SecretKey: ssoTestKey, BaseURL: cfg.Server.BaseURL, Logger: logger})
	if err != nil {
		t.Fatal(err)
	}
	h := NewRouter(Deps{
		Logger: logger, DB: d, Config: &cfg, Auth: svc, Notes: ns, RBAC: rbac.New(d), Attachments: atts,
		Prefs: ps,
		Users: users.NewService(users.Config{
			DB: d, Hasher: hasher, Notes: ns, PasswordMinLength: 12, Avatars: avatars, MaxAvatarBytes: 64 << 10, Logger: logger,
		}),
		Roles: rbac.NewManager(d), Audit: auditLog, Locks: locks.New(),
		Shares:   shares.NewService(d, ns, shares.Options{Logger: logger}),
		Insights: insights.NewService(d, true),
		Notify:   notify.NewService(d, logger),
		Emojis:   em,
		Branding: br,
		SSO:      ssoSvc,
	})
	e := &fullEnv{
		notesEnv: &notesEnv{
			authEnv: &authEnv{h: h, db: d, svc: svc},
			root:    root, cookies: map[string]string{}, ids: map[string]int64{}, audit: auditLog,
		},
		notesSvc: ns, atts: atts,
	}
	for _, u := range []struct {
		name string
		role int64
	}{{"admin", 1}, {"alice", 2}, {"bob", 2}} {
		if seed {
			hash, err := hasher.Hash(testPassword)
			if err != nil {
				t.Fatal(err)
			}
			row, err := d.Write.CreateUser(ctx, gen.CreateUserParams{Username: u.name, PasswordHash: hash, Now: 1})
			if err != nil {
				t.Fatal(err)
			}
			if err := d.Write.AddUserRole(ctx, gen.AddUserRoleParams{UserID: row.ID, RoleID: u.role}); err != nil {
				t.Fatal(err)
			}
		}
		row, err := d.Read.GetUserByUsername(ctx, u.name)
		if err != nil {
			t.Fatal(err)
		}
		e.ids[u.name] = row.ID
		rec := e.do(http.MethodPost, "/api/v1/auth/login", `{"username":`+jsonString(u.name)+`,"password":`+jsonString(testPassword)+`}`)
		c := sessionCookie(t, rec)
		if rec.Code != http.StatusOK || c == nil {
			t.Fatalf("login %s: %d %s", u.name, rec.Code, rec.Body.String())
		}
		e.cookies[u.name] = c.Value
	}
	return e
}

// put saves a document (explicit save, so a version is recorded) and
// returns the new version.
func (e *fullEnv) put(t *testing.T, user string, id, version int64, body string) int64 {
	t.Helper()
	rec := e.as(user, http.MethodPut, fmt.Sprintf("/api/v1/documents/%d", id), body, withHeader("If-Match", strconv.FormatInt(version, 10)))
	wantStatus(t, rec, http.StatusOK, "")
	return decodeBody[DocumentResponse](t, rec).Version
}

// migrateFixture is what seedForMigration created.
type migrateFixture struct {
	project, coll, team  int64
	rootDoc, collDoc     DocumentResponse
	oldPath, shareToken  string
	attachment           string
	rootVersions, emojis int
}

// seedForMigration fills an instance through the API with a row in every
// table: users, roles and bindings (with a collection override), a project
// with a collection and a folder, notes with versions and an old path, an
// attachment, a share link, mentions, follows, views, notifications,
// templates, a custom emoji, preferences with shortcuts, an archived note,
// auth tokens, a linked identity, an email sign-up code, a passkey, TOTP
// with recovery codes, an SSO provider, an OAuth app and the audit log.
func seedForMigration(t *testing.T, e *fullEnv) migrateFixture {
	t.Helper()
	var f migrateFixture
	rec := e.as("admin", http.MethodPost, "/api/v1/admin/roles", `{"name":"team","description":"Doc team"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	f.team = decodeBody[RoleResponse](t, rec).ID
	wantStatus(t, e.as("admin", http.MethodPut, fmt.Sprintf("/api/v1/admin/users/%d/roles", e.ids["bob"]),
		fmt.Sprintf(`{"role_ids":[2,%d]}`, f.team)), http.StatusOK, "")

	p := e.createProject(t, "alice", "Handbook")
	f.project = p.ID
	rec = e.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/collections", p.ID), `{"name":"Guides"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	f.coll = decodeBody[CollectionResponse](t, rec).ID
	wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("/api/v1/projects/%d/permissions/%d", p.ID, f.team), `{"access":"read"}`), http.StatusOK, "")
	wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("/api/v1/collections/%d/permissions/%d", f.coll, f.team), `{"access":"write"}`), http.StatusOK, "")
	// A group with a member, a project entry and a collection entry (v5.1.0).
	rec = e.as("admin", http.MethodPost, "/api/v1/admin/groups", `{"name":"Editors"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	group := decodeBody[GroupResponse](t, rec).ID
	wantStatus(t, e.as("admin", http.MethodPut, fmt.Sprintf("/api/v1/admin/groups/%d/members/%d", group, e.ids["bob"]), ""), http.StatusNoContent, "")
	wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("/api/v1/projects/%d/permissions/groups/%d", p.ID, group), `{"access":"view"}`), http.StatusOK, "")
	wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("/api/v1/collections/%d/permissions/groups/%d", f.coll, group), `{"access":"read"}`), http.StatusOK, "")

	png := testPNG(t, 8)
	body, ct := multipartBody(t, "file", "diagram.png", png)
	rec = e.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/attachments", p.ID), body, withHeader("Content-Type", ct))
	wantStatus(t, rec, http.StatusCreated, "")
	f.attachment = decodeBody[AttachmentResponse](t, rec).StoredName

	f.rootDoc = e.createDocument(t, "alice", p.ID, "Plan", "# Plan\n\nThe zebra migration, @bob.\n")
	rec = e.as("alice", http.MethodPost, "/api/v1/documents", fmt.Sprintf(`{"project_id":%d,"collection_id":%d,"folder":"api/v2","title":"Endpoints","type":"install","content":%s}`,
		p.ID, f.coll, jsonString("# Endpoints\n\n![d](../../../_attachments/"+f.attachment+")\n\nThe okapi [plan](../../../plan.md) #api.\n")))
	wantStatus(t, rec, http.StatusCreated, "")
	f.collDoc = decodeBody[DocumentResponse](t, rec)

	// Bob follows and reads the plan; alice renames it (old path, versions,
	// a change notification).
	wantStatus(t, e.as("bob", http.MethodPut, fmt.Sprintf("/api/v1/documents/%d/subscription", f.rootDoc.ID), ""), http.StatusOK, "")
	wantStatus(t, e.as("bob", http.MethodPost, fmt.Sprintf("/api/v1/documents/%d/views", f.rootDoc.ID), ""), http.StatusNoContent, "")
	f.oldPath = "handbook/plan"
	v := e.put(t, "alice", f.rootDoc.ID, f.rootDoc.Version, `{"title":"Master plan","content":"# Plan\n\nThe zebra migration, @bob.\n\nUpdated."}`)
	e.put(t, "alice", f.rootDoc.ID, v, `{"title":"Master plan","content":"# Plan\n\nThe zebra migration, @bob.\n\nUpdated twice."}`)
	vp := decodeBody[VersionPage](t, e.as("alice", http.MethodGet, fmt.Sprintf("/api/v1/documents/%d/versions", f.rootDoc.ID), ""))
	f.rootVersions = len(vp.Items)
	if f.rootVersions < 2 {
		t.Fatalf("versions = %d", f.rootVersions)
	}

	rec = e.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/documents/%d/shares", f.collDoc.ID), `{}`)
	wantStatus(t, rec, http.StatusCreated, "")
	f.shareToken = decodeBody[ShareResponse](t, rec).Token

	archived := e.createDocument(t, "alice", p.ID, "Old notes", "obsolete")
	wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("/api/v1/documents/%d", archived.ID), ""), http.StatusNoContent, "")

	e.createTemplate(t, "admin", `{"name":"Meeting","type":"install","content":"# {{title}}"}`)
	e.createTemplate(t, "alice", fmt.Sprintf(`{"project_id":%d,"name":"Runbook","content":"steps"}`, p.ID))
	body, ct = multipartBody(t, "file", "e.png", png)
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/emojis?name=party", body, withHeader("Content-Type", ct)), http.StatusCreated, "")
	f.emojis = 1
	wantStatus(t, e.as("alice", http.MethodPatch, "/api/v1/me/preferences",
		`{"theme":"dark","viewer_insights":true,"shortcuts":{"bold":"Mod+Alt+1","h1":""},"color_theme":"forest","accent_color":"#112233","notify_change":"off","brand_name":"Alice docs"}`), http.StatusOK, "")
	body, ct = multipartBody(t, "file", "logo.png", png)
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/me/logo", body, withHeader("Content-Type", ct)), http.StatusOK, "")

	// A pending magic link (auth_tokens, with a browser hash).
	if _, err := e.svc.IssueLink(context.Background(), e.ids["alice"], "alice@example.com", auth.BrowserHash("browser"), 15*time.Minute); err != nil {
		t.Fatal(err)
	}
	// A linked SSO identity and a pending email sign-up code.
	if err := e.svc.LinkIdentity(context.Background(), e.ids["alice"], "sso:1", "sso-sub-1", "alice@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.IssueSignupCode(context.Background(), "newcomer@example.com", 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	// A passkey (bytes, booleans, a NULL last use).
	if err := e.db.Write.CreatePasskey(context.Background(), gen.CreatePasskeyParams{
		UserID: e.ids["alice"], Name: "Laptop", CredentialID: []byte{1, 2, 3, 0xff}, PublicKey: []byte{0xa5, 0x01, 0x02},
		AttestationType: "none", Aaguid: make([]byte, 16), SignCount: 3, Transports: "internal,hybrid",
		BackupEligible: true, BackupState: false, Now: 1_700_000_000_000,
	}); err != nil {
		t.Fatal(err)
	}
	// TOTP of bob (v5.1.0): an enabled secret and recovery codes (bytes,
	// one used, one with a NULL used_at). The test router has no TOTP
	// service, so bob's sign-in stays one step.
	enabledAt := int64(1_700_000_000_000)
	if err := e.db.Write.CreateUserTOTP(context.Background(), gen.CreateUserTOTPParams{UserID: e.ids["bob"], Secret: "v1:sealed", Now: enabledAt}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Write.EnableUserTOTP(context.Background(), gen.EnableUserTOTPParams{UserID: e.ids["bob"], Now: &enabledAt, Step: 56_666_666}); err != nil {
		t.Fatal(err)
	}
	// Embed providers switched by hand.
	embedAdmin := e.ids["admin"]
	for _, p := range []gen.SetEmbedProviderParams{
		{Provider: "youtube", Enabled: true, UpdatedBy: &embedAdmin, Now: 1_700_000_000_000},
		{Provider: "figma", Enabled: false, Now: 1_700_000_000_001},
	} {
		if err := e.db.Write.SetEmbedProvider(context.Background(), p); err != nil {
			t.Fatal(err)
		}
	}
	// An API key (bytes, a NULL and a set timestamp).
	if _, err := e.db.Write.CreateAPIKey(context.Background(), gen.CreateAPIKeyParams{
		UserID: e.ids["alice"], Name: "CI", Prefix: "abcd1234", KeyHash: []byte{0x00, 0xff, 0x10},
		Scopes: "documents:read me:write", ExpiresAt: &enabledAt, Now: 1_700_000_000_000,
	}); err != nil {
		t.Fatal(err)
	}
	// An OAuth app with a grant, a code and a token (bytes, NULLs).
	oauthApp, err := e.db.Write.CreateOAuthApp(context.Background(), gen.CreateOAuthAppParams{
		Name: "Notes app", ClientID: "bdc_1", ClientSecretHash: []byte{0x00, 0xfe}, RedirectUris: "https://app.example.com/cb\nhttp://localhost:3000/cb",
		Now: enabledAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	grant, err := e.db.Write.CreateOAuthGrant(context.Background(), gen.CreateOAuthGrantParams{
		AppID: oauthApp, UserID: e.ids["bob"], Scopes: "documents:read", Now: enabledAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.db.Write.CreateOAuthCode(context.Background(), gen.CreateOAuthCodeParams{
		CodeHash: []byte{0x03, 0xff}, GrantID: grant, Scopes: "documents:read", RedirectUri: "https://app.example.com/cb",
		CodeChallenge: "challenge", Now: enabledAt, ExpiresAt: enabledAt + 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.db.Write.CreateOAuthToken(context.Background(), gen.CreateOAuthTokenParams{
		GrantID: grant, Kind: "refresh", TokenHash: []byte{0x04, 0x00}, CodeHash: []byte{0x03, 0xff}, Scopes: "documents:read",
		Now: enabledAt, ExpiresAt: enabledAt + 1,
	}); err != nil {
		t.Fatal(err)
	}
	// Webhooks: one limited to a project, an instance-wide one that is off
	// (NULL user), a delivery and the notification about it (NULL document).
	alice := e.ids["alice"]
	hookID, err := e.db.Write.CreateWebhook(context.Background(), gen.CreateWebhookParams{
		UserID: &alice, Name: "Chat", Url: "https://hooks.example.com/in", Secret: "v1:sealed", EventTypes: "document.created",
		ProjectID: &f.project, ProjectLimited: true, Enabled: true, CreatedBy: &alice, Now: enabledAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Write.CreateWebhook(context.Background(), gen.CreateWebhookParams{
		Name: "All", Url: "https://hooks.example.com/all", Secret: "v1:sealed", EventTypes: "document.created", Now: enabledAt,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Write.CreateWebhookDelivery(context.Background(), gen.CreateWebhookDeliveryParams{
		WebhookID: hookID, EventType: "ping", Payload: `{"type":"ping"}`, LastError: "interrupted", Now: enabledAt,
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.db.Write.CreateWebhookNotification(context.Background(), gen.CreateWebhookNotificationParams{UserID: alice, WebhookID: &hookID, Now: enabledAt}); err != nil {
		t.Fatal(err)
	}
	for _, h := range [][]byte{{0x01, 0xff}, {0x02, 0x00}} {
		if err := e.db.Write.CreateTOTPRecoveryCode(context.Background(), gen.CreateTOTPRecoveryCodeParams{UserID: e.ids["bob"], CodeHash: h, Now: enabledAt}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.db.Write.UseTOTPRecoveryCode(context.Background(), gen.UseTOTPRecoveryCodeParams{UserID: e.ids["bob"], CodeHash: []byte{0x01, 0xff}, Now: &enabledAt}); err != nil {
		t.Fatal(err)
	}
	// Blacklists (v5.1.0): a regex rule (boolean) and an open flag (NULL
	// resolved_at) on the plan.
	adminID := e.ids["admin"]
	ruleID, err := e.db.Write.CreateBlacklistRule(context.Background(), gen.CreateBlacklistRuleParams{
		Kind: "content", Pattern: "zeb+ra", IsRegex: true, Action: "flag", Note: "test", CreatedBy: &adminID, Now: enabledAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Write.CreateBlacklistFlag(context.Background(), gen.CreateBlacklistFlagParams{
		RuleID: &ruleID, UserID: &adminID, MatchText: "zebra", Now: enabledAt, DocumentID: f.rootDoc.ID,
	}); err != nil {
		t.Fatal(err)
	}
	// A GUI SSO provider (sealed secret, booleans).
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/auth/providers", `{"name":"GitHub","template":"github",
		"client_id":"gh","client_secret":"s3cret","auth_url":"https://github.com/login/oauth/authorize",
		"token_url":"https://github.com/login/oauth/access_token","userinfo_url":"https://api.github.com/user",
		"scopes":"read:user user:email","field_subject":"id","field_username":"login","field_email":"email",
		"field_display_name":"name","trust_email":false,"enabled":true}`), http.StatusCreated, "")

	if err := e.audit.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	return f
}

// TestMigrateDBCopy copies a populated SQLite instance into the
// BEDOCU_TEST_DB server (bedocu migrate-db) and checks that every row came
// over unchanged and that the copy works through the services.
func TestMigrateDBCopy(t *testing.T) {
	if !dbtest.Engine().Server() {
		t.Skip("needs BEDOCU_TEST_DB (postgres or mariadb)")
	}
	ctx := context.Background()
	dir := t.TempDir()
	src, err := db.Open(ctx, db.Options{Engine: db.EngineSQLite, Path: filepath.Join(dir, "data", db.FileName)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = src.Close() })
	se := newFullEnv(t, dir, src, true)
	f := seedForMigration(t, se)

	tables, err := dbcopy.Tables(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	// Every table holds rows, so the copy is exercised everywhere.
	for _, table := range tables {
		if table == "document_refs_pending" { // drained by the saves
			continue
		}
		if len(dumpTable(t, src.Reader(), table, nil)) == 0 {
			t.Errorf("source table %s is empty; seed it", table)
		}
	}

	dst := dbtest.Open(t)
	res, err := dbcopy.Copy(ctx, src, dst)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("copied: %+v", res.Tables)
	if got := len(res.Tables); got != len(tables) {
		t.Fatalf("copied %d tables, want %d", got, len(tables))
	}
	for _, table := range tables {
		cols := sourceColumns(t, src, table)
		want := dumpTable(t, src.Reader(), table, cols)
		got := dumpTable(t, dst.Reader(), table, cols)
		if !slices.Equal(got, want) {
			t.Errorf("%s differs:\n got %v\nwant %v", table, got, want)
		}
	}

	// A second copy into the now full database is refused and changes nothing.
	if _, err := dbcopy.Copy(ctx, src, dst); err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Fatalf("second copy: %v", err)
	}

	// The copy through the services.
	de := newFullEnv(t, dir, dst, false)
	st, err := de.notesSvc.Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.SearchIndexed != 2 || st.Indexed != 0 || st.MarkedMissing != 0 {
		t.Fatalf("reconcile = %+v", st)
	}
	for word, title := range map[string]string{"zebra": "Master plan", "okapi": "Endpoints"} {
		page := decodeBody[SearchPage](t, de.as("alice", http.MethodGet, "/api/v1/search?q="+word, ""))
		if len(page.Items) != 1 || page.Items[0].Title != title {
			t.Fatalf("search %q = %+v", word, page.Items)
		}
	}
	rec := de.as("alice", http.MethodGet, "/api/v1/documents/resolve?path="+f.oldPath, "")
	wantStatus(t, rec, http.StatusOK, "")
	if got := decodeBody[ResolvedDocumentResponse](t, rec).ID; got != f.rootDoc.ID {
		t.Fatalf("old path → %d, want %d", got, f.rootDoc.ID)
	}
	rec = de.do(http.MethodGet, "/api/v1/public/shares/"+f.shareToken, "")
	wantStatus(t, rec, http.StatusOK, "")
	if p := decodeBody[PublicDocumentResponse](t, rec); p.Title != "Endpoints" {
		t.Fatalf("public share = %+v", p)
	}
	wantStatus(t, de.do(http.MethodGet, "/api/v1/public/shares/"+f.shareToken+"/attachments/"+f.attachment, ""), http.StatusOK, "")
	vp := decodeBody[VersionPage](t, de.as("alice", http.MethodGet, fmt.Sprintf("/api/v1/documents/%d/versions", f.rootDoc.ID), ""))
	if len(vp.Items) != f.rootVersions {
		t.Fatalf("versions = %d, want %d", len(vp.Items), f.rootVersions)
	}

	// Permissions: bob reads the root (project binding) and writes the
	// collection (override), but can't write the root.
	wantStatus(t, de.as("bob", http.MethodGet, fmt.Sprintf("/api/v1/documents/%d", f.rootDoc.ID), ""), http.StatusOK, "")
	rec = de.as("bob", http.MethodGet, fmt.Sprintf("/api/v1/documents/%d", f.collDoc.ID), "")
	wantStatus(t, rec, http.StatusOK, "")
	coll := decodeBody[DocumentResponse](t, rec)
	if !coll.CanWrite || coll.Type != "install" || coll.Dir != "guides/api/v2" {
		t.Fatalf("bob's collection doc = %+v", coll.DocumentSummary)
	}
	de.put(t, "bob", coll.ID, coll.Version, `{"title":"Endpoints","content":"edited by bob"}`)
	wantStatus(t, de.as("bob", http.MethodPost, "/api/v1/documents",
		fmt.Sprintf(`{"project_id":%d,"title":"Nope","content":""}`, f.project)), http.StatusForbidden, CodeForbidden)

	// Bob's notifications (mention, change) and alice's preferences.
	if n := decodeBody[NotificationPage](t, de.as("bob", http.MethodGet, "/api/v1/me/notifications", "")); len(n.Items) == 0 {
		t.Fatal("bob has no notifications after the copy")
	}
	rec = de.as("alice", http.MethodGet, "/api/v1/me/preferences", "")
	wantStatus(t, rec, http.StatusOK, "")
	if b := rec.Body.String(); !strings.Contains(b, `"Mod+Alt+1"`) || !strings.Contains(b, `"dark"`) ||
		!strings.Contains(b, `"color_theme":"forest"`) || !strings.Contains(b, `"accent_color":"#112233"`) {
		t.Fatalf("alice's preferences = %s", b)
	}
	if p := decodePrefs(t, rec.Body.Bytes()); p.BrandName != "Alice docs" || p.BrandLogoURL == nil {
		t.Fatalf("alice's branding = %+v", p)
	} else {
		wantStatus(t, de.as("alice", http.MethodGet, *p.BrandLogoURL, ""), http.StatusOK, "")
	}
	if l := decodeBody[TemplateList](t, de.as("alice", http.MethodGet, fmt.Sprintf("/api/v1/templates?project_id=%d&workspace=1", f.project), "")); len(l.Items) != 2 {
		t.Fatalf("templates = %+v", l.Items)
	}
	wantStatus(t, de.as("alice", http.MethodGet, "/api/v1/emojis/party", ""), http.StatusOK, "")

	// New rows get fresh ids (identity sequences moved past the copied ones).
	np := de.createProject(t, "alice", "Second")
	if np.ID <= f.project {
		t.Fatalf("new project id %d <= %d", np.ID, f.project)
	}
	nd := de.createDocument(t, "alice", np.ID, "Fresh", "new")
	if nd.ID <= f.collDoc.ID {
		t.Fatalf("new document id %d <= %d", nd.ID, f.collDoc.ID)
	}
	wantStatus(t, de.as("admin", http.MethodPost, "/api/v1/admin/roles", `{"name":"another"}`), http.StatusCreated, "")
}

// sourceColumns lists a SQLite table's columns (generated ones left out).
func sourceColumns(t *testing.T, d *db.DB, table string) []string {
	t.Helper()
	rows, err := d.Reader().QueryContext(context.Background(), `SELECT name FROM pragma_table_xinfo(?) WHERE hidden = 0 ORDER BY cid`, table)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			t.Fatal(err)
		}
		cols = append(cols, c)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return cols
}

// dumpTable returns every row of table (cols, nil = *) as a normalized
// string (booleans as 0/1, bytes as text), sorted, so dumps of different
// engines compare equal.
func dumpTable(t *testing.T, r db.Runner, table string, cols []string) []string {
	t.Helper()
	sel := "*"
	if cols != nil {
		q := `"`
		if r.Engine() == db.EngineMariaDB {
			q = "`" // quoted, so a reserved word as a column name works
		}
		quoted := make([]string, len(cols))
		for i, c := range cols {
			quoted[i] = q + c + q
		}
		sel = strings.Join(quoted, ", ")
	}
	rows, err := r.QueryContext(context.Background(), "SELECT "+sel+" FROM "+table)
	if err != nil {
		t.Fatalf("dump %s: %v", table, err)
	}
	defer rows.Close()
	names, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	vals := make([]any, len(names))
	ptrs := make([]any, len(names))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	var out []string
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		parts := make([]string, len(vals))
		for i, v := range vals {
			parts[i] = names[i] + "=" + normalizeValue(v)
		}
		out = append(out, strings.Join(parts, " "))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

// normalizeValue prints a value the same way for every engine: MariaDB's
// text protocol returns numbers as []byte, Postgres booleans as bool.
func normalizeValue(v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case bool:
		if x {
			return `"1"`
		}
		return `"0"`
	case []byte:
		return strconv.Quote(string(x))
	case string:
		return strconv.Quote(x)
	}
	return strconv.Quote(fmt.Sprint(v))
}
