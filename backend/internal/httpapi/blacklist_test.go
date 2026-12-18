package httpapi

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/blacklist"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/locks"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/notify"
	"github.com/vukilis/bedocu/internal/prefs"
	"github.com/vukilis/bedocu/internal/rbac"
	"github.com/vukilis/bedocu/internal/ssoproviders"
	"github.com/vukilis/bedocu/internal/users"
)

// newBlacklistEnv is a notes env whose notes service checks the content
// blacklist, with the blacklist admin API and notifications.
func newBlacklistEnv(t *testing.T) (*notesEnv, *blacklist.Service) {
	t.Helper()
	e := newNotesEnv(t)
	logger := slog.New(slog.DiscardHandler)
	bl, err := blacklist.New(context.Background(), e.db, nil)
	if err != nil {
		t.Fatal(err)
	}
	store, err := notes.OpenStore(e.root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	e.h = NewRouter(Deps{
		Logger: logger, DB: e.db, Auth: e.svc, RBAC: rbac.New(e.db), Roles: rbac.NewManager(e.db), Locks: locks.New(),
		Notes:     notes.NewService(e.db, store, notes.Options{MaxVersionsPerDoc: 10, Logger: logger, Content: bl}),
		Notify:    notify.NewService(e.db, logger),
		Prefs:     prefs.NewService(e.db, config.Default().Defaults),
		Audit:     e.audit,
		Blacklist: bl,
	})
	return e, bl
}

func (e *notesEnv) auditCount(t *testing.T, category, action string) int {
	t.Helper()
	if err := e.audit.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := e.db.Reader().QueryRowContext(context.Background(),
		"SELECT COUNT(*) FROM audit_logs WHERE category = ? AND action = ?", category, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestBlacklistRulesAPI(t *testing.T) {
	e, _ := newBlacklistEnv(t)
	// Admin only.
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/admin/blacklist/rules", ""), http.StatusForbidden, "")
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/admin/blacklist/rules", `{"kind":"content","pattern":"x"}`), http.StatusForbidden, "")
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/admin/blacklist/flags", ""), http.StatusForbidden, "")

	rec := e.as("admin", http.MethodPost, "/api/v1/admin/blacklist/rules", `{"kind":"content","pattern":"casino","note":"spam"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	r := decodeBody[BlacklistRuleResponse](t, rec)
	if r.Kind != "content" || r.Action != "reject" || r.Note != "spam" || r.IsRegex || r.CreatedBy == nil || r.CreatedBy.Username != "admin" || r.CreatedAt == 0 {
		t.Fatalf("rule = %+v", r)
	}
	rec = e.as("admin", http.MethodPost, "/api/v1/admin/blacklist/rules", `{"kind":"email","pattern":"spam.io"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	if got := decodeBody[BlacklistRuleResponse](t, rec); got.Action != "block" {
		t.Errorf("email rule action = %q", got.Action)
	}
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/blacklist/rules", `{"kind":"username","pattern":"(x","is_regex":true}`), http.StatusBadRequest, CodeInvalidPattern)
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/blacklist/rules", `{"kind":"ip","pattern":"nope"}`), http.StatusBadRequest, CodeInvalidPattern)
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/blacklist/rules", `{"kind":"ip","pattern":"10.0.0.0/8","action":"flag"}`), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/blacklist/rules", `{"kind":"other","pattern":"x"}`), http.StatusBadRequest, CodeBadRequest)

	// List: by kind (content before email).
	rec = e.as("admin", http.MethodGet, "/api/v1/admin/blacklist/rules", "")
	wantStatus(t, rec, http.StatusOK, "")
	list := decodeBody[struct {
		Items []BlacklistRuleResponse `json:"items"`
	}](t, rec).Items
	if len(list) != 2 || list[0].Kind != "content" || list[1].Kind != "email" {
		t.Fatalf("list = %+v", list)
	}

	// Patch: absent fields keep; the kind can't change.
	rec = e.as("admin", http.MethodPatch, fmt.Sprintf("/api/v1/admin/blacklist/rules/%d", r.ID), `{"action":"flag"}`)
	wantStatus(t, rec, http.StatusOK, "")
	if got := decodeBody[BlacklistRuleResponse](t, rec); got.Action != "flag" || got.Pattern != "casino" || got.Note != "spam" {
		t.Fatalf("patched = %+v", got)
	}
	wantStatus(t, e.as("admin", http.MethodPatch, fmt.Sprintf("/api/v1/admin/blacklist/rules/%d", r.ID), `{"kind":"email"}`), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("admin", http.MethodPatch, fmt.Sprintf("/api/v1/admin/blacklist/rules/%d", r.ID), `{"pattern":"[","is_regex":true}`), http.StatusBadRequest, CodeInvalidPattern)
	wantStatus(t, e.as("admin", http.MethodPatch, "/api/v1/admin/blacklist/rules/999", `{}`), http.StatusNotFound, CodeNotFound)

	wantStatus(t, e.as("admin", http.MethodDelete, fmt.Sprintf("/api/v1/admin/blacklist/rules/%d", r.ID), ""), http.StatusNoContent, "")
	wantStatus(t, e.as("admin", http.MethodDelete, fmt.Sprintf("/api/v1/admin/blacklist/rules/%d", r.ID), ""), http.StatusNotFound, CodeNotFound)

	for action, want := range map[string]int{"blacklist_rule_create": 2, "blacklist_rule_update": 1, "blacklist_rule_delete": 1} {
		if n := e.auditCount(t, "admin", action); n != want {
			t.Errorf("audit %s = %d, want %d", action, n, want)
		}
	}
}

func TestContentBlacklist(t *testing.T) {
	e, _ := newBlacklistEnv(t)
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/blacklist/rules", `{"kind":"content","pattern":"casino","action":"reject"}`), http.StatusCreated, "")
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/blacklist/rules", `{"kind":"content","pattern":"secret\\s*=\\s*\\w+","is_regex":true,"action":"flag"}`), http.StatusCreated, "")
	p := e.createProject(t, "alice", "Docs")

	// Reject on create (title or content), for admins too.
	for _, body := range []string{
		fmt.Sprintf(`{"project_id":%d,"title":"Best Casino","content":"x"}`, p.ID),
		fmt.Sprintf(`{"project_id":%d,"title":"Plan","content":"go to the CASINO"}`, p.ID),
	} {
		rec := e.as("alice", http.MethodPost, "/api/v1/documents", body)
		wantStatus(t, rec, http.StatusUnprocessableEntity, CodeContentBlocked)
		if !strings.Contains(strings.ToLower(rec.Body.String()), "casino") {
			t.Errorf("message doesn't name the match: %s", rec.Body)
		}
	}
	ap := e.createProject(t, "admin", "Admin docs")
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/documents", fmt.Sprintf(`{"project_id":%d,"title":"casino","content":""}`, ap.ID)),
		http.StatusUnprocessableEntity, CodeContentBlocked)

	// Reject on save.
	doc := e.createDocument(t, "alice", p.ID, "Plan", "clean")
	wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("/api/v1/documents/%d", doc.ID), `{"title":"Plan","content":"casino"}`,
		withHeader("If-Match", fmt.Sprint(doc.Version))), http.StatusUnprocessableEntity, CodeContentBlocked)
	if n := e.auditCount(t, "document", "content_blocked"); n != 4 {
		t.Errorf("content_blocked audit = %d, want 4", n)
	}

	// Flag: the save goes through, one open flag per note and rule, admins notified.
	rec := e.as("alice", http.MethodPut, fmt.Sprintf("/api/v1/documents/%d", doc.ID), `{"title":"Plan","content":"secret = hunter2"}`,
		withHeader("If-Match", fmt.Sprint(doc.Version)))
	wantStatus(t, rec, http.StatusOK, "")
	saved := decodeBody[DocumentResponse](t, rec)
	rec = e.as("alice", http.MethodPut, fmt.Sprintf("/api/v1/documents/%d", doc.ID), `{"title":"Plan","content":"secret = hunter3"}`,
		withHeader("If-Match", fmt.Sprint(saved.Version)))
	wantStatus(t, rec, http.StatusOK, "")

	rec = e.as("admin", http.MethodGet, "/api/v1/admin/blacklist/flags", "")
	wantStatus(t, rec, http.StatusOK, "")
	page := decodeBody[BlacklistFlagPage](t, rec)
	if len(page.Items) != 1 || page.NextCursor != nil {
		t.Fatalf("flags = %+v", page)
	}
	f := page.Items[0]
	if f.Document.ID != doc.ID || f.Document.Title != "Plan" || f.Document.ProjectName != "Docs" || f.Document.Archived ||
		f.Rule == nil || !f.Rule.IsRegex || f.User == nil || f.User.Username != "alice" || f.Match != "secret = hunter2" || f.ResolvedAt != nil {
		t.Fatalf("flag = %+v", f)
	}
	if n := e.auditCount(t, "document", "content_flagged"); n != 1 {
		t.Errorf("content_flagged audit = %d, want 1", n)
	}
	rec = e.as("admin", http.MethodGet, "/api/v1/me/notifications", "")
	wantStatus(t, rec, http.StatusOK, "")
	ns := decodeBody[NotificationPage](t, rec)
	if len(ns.Items) != 1 || ns.Items[0].Kind != "flagged" || ns.Items[0].Document.ID != doc.ID {
		t.Fatalf("admin notifications = %+v", ns)
	}
	rec = e.as("alice", http.MethodGet, "/api/v1/me/notifications", "")
	if n := decodeBody[NotificationPage](t, rec); len(n.Items) != 0 {
		t.Errorf("alice notified: %+v", n)
	}

	// Resolve: gone from the open list, listed as resolved; a new save flags again.
	wantStatus(t, e.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/admin/blacklist/flags/%d/resolve", f.ID), ""), http.StatusForbidden, "")
	wantStatus(t, e.as("admin", http.MethodPost, fmt.Sprintf("/api/v1/admin/blacklist/flags/%d/resolve", f.ID), ""), http.StatusNoContent, "")
	wantStatus(t, e.as("admin", http.MethodPost, fmt.Sprintf("/api/v1/admin/blacklist/flags/%d/resolve", f.ID), ""), http.StatusNoContent, "")
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/blacklist/flags/999/resolve", ""), http.StatusNotFound, CodeNotFound)
	if p := decodeBody[BlacklistFlagPage](t, e.as("admin", http.MethodGet, "/api/v1/admin/blacklist/flags?status=open", "")); len(p.Items) != 0 {
		t.Errorf("open after resolve = %+v", p)
	}
	res := decodeBody[BlacklistFlagPage](t, e.as("admin", http.MethodGet, "/api/v1/admin/blacklist/flags?status=resolved", ""))
	if len(res.Items) != 1 || res.Items[0].ResolvedAt == nil || res.Items[0].ResolvedBy == nil || res.Items[0].ResolvedBy.Username != "admin" {
		t.Fatalf("resolved = %+v", res)
	}
	wantStatus(t, e.as("admin", http.MethodGet, "/api/v1/admin/blacklist/flags?status=bogus", ""), http.StatusBadRequest, CodeBadRequest)
	if n := e.auditCount(t, "admin", "blacklist_flag_resolve"); n != 1 {
		t.Errorf("resolve audit = %d, want 1", n)
	}
	e.createDocument(t, "alice", p.ID, "Other", "SECRET=abc")
	if p := decodeBody[BlacklistFlagPage](t, e.as("admin", http.MethodGet, "/api/v1/admin/blacklist/flags", "")); len(p.Items) != 1 || p.Items[0].Document.Title != "Other" {
		t.Errorf("open after new flag = %+v", p)
	}

	// Unchanged text is not judged again: a type-only save of text saved
	// before a reject rule existed passes; changed text is rejected.
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/blacklist/rules", `{"kind":"content","pattern":"hunter3"}`), http.StatusCreated, "")
	cur := decodeBody[DocumentResponse](t, e.as("alice", http.MethodGet, fmt.Sprintf("/api/v1/documents/%d", doc.ID), ""))
	rec = e.as("alice", http.MethodPut, fmt.Sprintf("/api/v1/documents/%d", doc.ID), `{"title":"Plan","content":"secret = hunter3","type":"install"}`,
		withHeader("If-Match", fmt.Sprint(cur.Version)))
	wantStatus(t, rec, http.StatusOK, "")
	cur = decodeBody[DocumentResponse](t, rec)
	wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("/api/v1/documents/%d", doc.ID), `{"title":"Plan","content":"secret = hunter3!"}`,
		withHeader("If-Match", fmt.Sprint(cur.Version))), http.StatusUnprocessableEntity, CodeContentBlocked)
}

func TestContentBlacklistImport(t *testing.T) {
	e, _ := newBlacklistEnv(t)
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/blacklist/rules", `{"kind":"content","pattern":"casino"}`), http.StatusCreated, "")
	z := makeZip(t, map[string]string{
		"Docs/ok.md":  "# Fine\nclean",
		"Docs/bad.md": "# Bad\nvisit the casino",
	})
	rec := e.as("alice", http.MethodPost, "/api/v1/me/backup/import", string(z), withHeader("Content-Type", "application/zip"))
	wantStatus(t, rec, http.StatusOK, "")
	got := decodeBody[ImportResponse](t, rec)
	if got.DocumentsCreated != 1 || got.Failed != 1 || len(got.Issues) != 1 || got.Issues[0].Path != "Docs/bad.md" ||
		!strings.Contains(got.Issues[0].Reason, "casino") {
		t.Fatalf("import = %+v", got)
	}
}

func TestSignupBlacklist(t *testing.T) {
	e := newAuthEnv(t, false)
	cfg := config.Default()
	cfg.Auth.Signup = true
	bl, err := blacklist.New(context.Background(), e.db, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []blacklist.Input{
		{Kind: "username", Pattern: "evil"},
		{Kind: "username", Pattern: "^bot", IsRegex: true},
	} {
		if _, err := bl.Create(context.Background(), in, 0); err != nil {
			t.Fatal(err)
		}
	}
	us := users.NewService(users.Config{DB: e.db, Hasher: e.svc.Hasher(), PasswordMinLength: 12})
	e.h = NewRouter(Deps{Logger: slog.New(slog.DiscardHandler), DB: e.db, Auth: e.svc, Config: &cfg, Users: us, Blacklist: bl})
	for name, want := range map[string]int{"EVIL": http.StatusForbidden, "bot42": http.StatusForbidden, "robot": http.StatusOK} {
		rec := e.do(http.MethodPost, "/api/v1/auth/signup", `{"username":"`+name+`","password":"a-long-password-1"}`)
		if rec.Code != want {
			t.Errorf("signup %s = %d, want %d: %s", name, rec.Code, want, rec.Body)
		}
		if want == http.StatusForbidden && errorCode(t, rec) != CodeSignupBlocked {
			t.Errorf("signup %s code = %s", name, rec.Body)
		}
	}
	// The test client's address (192.0.2.1 from httptest) in a blocked range.
	if _, err := bl.Create(context.Background(), blacklist.Input{Kind: "ip", Pattern: "192.0.2.0/24"}, 0); err != nil {
		t.Fatal(err)
	}
	if rec := e.do(http.MethodPost, "/api/v1/auth/signup", `{"username":"clean","password":"a-long-password-1"}`); rec.Code != http.StatusForbidden {
		t.Errorf("signup from a blocked range = %d %s", rec.Code, rec.Body)
	}
	var n int
	if err := e.db.Reader().QueryRowContext(context.Background(), "SELECT COUNT(*) FROM users WHERE username IN ('EVIL', 'bot42', 'clean')").Scan(&n); err != nil || n != 0 {
		t.Errorf("blocked accounts created: %d %v", n, err)
	}
}

func TestEmailSignupBlacklist(t *testing.T) {
	var bl *blacklist.Service
	e := newMailEnvWith(t, func(c *config.Config, d *Deps) {
		c.Auth.Signup = true
		var err error
		if bl, err = blacklist.New(context.Background(), d.DB, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := bl.Create(context.Background(), blacklist.Input{Kind: "email", Pattern: "spam.io"}, 0); err != nil {
			t.Fatal(err)
		}
		d.Blacklist = bl
	})
	// Blocked: still 204, no mail, no account.
	noMailFor(t, e, "who@mail.spam.io", 1)
	var n int
	if err := e.db.Reader().QueryRowContext(context.Background(), "SELECT COUNT(*) FROM email_signups").Scan(&n); err != nil || n != 0 {
		t.Errorf("sign-up codes stored: %d %v", n, err)
	}
	// Allowed address: a code arrives; a rule added before verifying stops the account.
	if rec := e.do(http.MethodPost, "/api/v1/auth/email-code", `{"email":"fine@example.org"}`); rec.Code != http.StatusNoContent {
		t.Fatal(rec.Code)
	}
	code := e.waitMail(t, 2, codeRe)
	if _, err := bl.Create(context.Background(), blacklist.Input{Kind: "email", Pattern: "fine@example.org"}, 0); err != nil {
		t.Fatal(err)
	}
	if rec := e.do(http.MethodPost, "/api/v1/auth/email-code/verify", `{"email":"fine@example.org","code":"`+code+`"}`); rec.Code != http.StatusUnauthorized {
		t.Errorf("verify = %d %s", rec.Code, rec.Body)
	}
	if err := e.db.Reader().QueryRowContext(context.Background(), "SELECT COUNT(*) FROM users WHERE email = 'fine@example.org'").Scan(&n); err != nil || n != 0 {
		t.Errorf("blocked account created: %d %v", n, err)
	}
}

func TestSSOSignupBlacklist(t *testing.T) {
	op := newFakeOAuth2(t)
	env := &ssoEnv{op: op}
	e := newMailEnvWith(t, func(c *config.Config, d *Deps) {
		c.Auth.Methods = []string{config.MethodPassword}
		c.Auth.Signup = true
		svc, err := ssoproviders.New(ssoproviders.Config{
			DB: d.DB, SecretKey: ssoTestKey, BaseURL: "https://docs.example.com", Logger: slog.New(slog.DiscardHandler),
			HTTPClient: op.srv.Client(), GitHubEmailsURL: op.srv.URL + "/emails",
		})
		if err != nil {
			t.Fatal(err)
		}
		bl, err := blacklist.New(context.Background(), d.DB, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := bl.Create(context.Background(), blacklist.Input{Kind: "email", Pattern: "@blocked.example"}, 0); err != nil {
			t.Fatal(err)
		}
		d.SSO, d.Blacklist = svc, bl
		env.sso, env.us = svc, d.Users
	})
	env.mailEnv = e
	env.admin = withCookie(newSession(e.do(http.MethodPost, "/api/v1/auth/login", `{"username":"admin","password":"`+testPassword+`"}`)))
	p := env.create(t, env.providerBody("Corp", "custom", map[string]any{"trust_email": true}))

	if res := env.flow(t, p.ID, "", oauthUser{info: map[string]any{"id": 7, "login": "x", "email": "x@blocked.example"}}); res.status != "error" || res.err != CodeSignupBlocked || res.session != "" {
		t.Errorf("blocked = %+v", res)
	}
	if _, ok := env.identityUser(t, p.ID, "7"); ok {
		t.Error("blocked sign-up linked an identity")
	}
	if res := env.flow(t, p.ID, "", oauthUser{info: map[string]any{"id": 8, "login": "y", "email": "y@fine.example"}}); res.status != "ok" {
		t.Errorf("allowed = %+v", res)
	}
}
