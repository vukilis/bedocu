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
	"github.com/vukilis/bedocu/internal/users"
)

func blacklistRules(t *testing.T, e *notesEnv) map[string]BlacklistRuleResponse {
	t.Helper()
	rec := e.as("admin", http.MethodGet, "/api/v1/admin/blacklist/rules", "")
	wantStatus(t, rec, http.StatusOK, "")
	out := map[string]BlacklistRuleResponse{}
	for _, r := range decodeBody[struct{ Items []BlacklistRuleResponse }](t, rec).Items {
		out[r.Pattern] = r
	}
	return out
}

// Rule hits are counted when a rule rejects or flags (content) and written
// in batches.
func TestBlacklistContentHits(t *testing.T) {
	e, bl := newBlacklistEnv(t)
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/blacklist/rules", `{"kind":"content","pattern":"casino"}`), http.StatusCreated, "")
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/blacklist/rules", `{"kind":"content","pattern":"poker","action":"flag"}`), http.StatusCreated, "")
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/blacklist/rules", `{"kind":"content","pattern":"unused"}`), http.StatusCreated, "")
	p := e.createProject(t, "alice", "Docs")
	for range 2 {
		wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/documents", fmt.Sprintf(`{"project_id":%d,"title":"casino","content":""}`, p.ID)),
			http.StatusUnprocessableEntity, CodeContentBlocked)
	}
	e.createDocument(t, "alice", p.ID, "Night", "poker night")
	if err := bl.FlushHits(context.Background()); err != nil {
		t.Fatal(err)
	}
	rules := blacklistRules(t, e)
	for pattern, want := range map[string]int64{"casino": 2, "poker": 1, "unused": 0} {
		r := rules[pattern]
		if r.HitCount != want || (want > 0) != (r.LastHitAt != nil) {
			t.Errorf("%s hits = %d at %v, want %d", pattern, r.HitCount, r.LastHitAt, want)
		}
	}
	// Close writes what is still queued and is idempotent.
	bl.RecordHit(rules["unused"].ID)
	if err := bl.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := bl.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := blacklistRules(t, e)["unused"]; r.HitCount != 1 {
		t.Errorf("unused after close = %d", r.HitCount)
	}
}

func TestBlacklistSignupHits(t *testing.T) {
	e := newAuthEnv(t, false)
	cfg := config.Default()
	cfg.Auth.Signup = true
	bl, err := blacklist.New(context.Background(), e.db, nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := bl.Create(context.Background(), blacklist.Input{Kind: "username", Pattern: "evil"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	us := users.NewService(users.Config{DB: e.db, Hasher: e.svc.Hasher(), PasswordMinLength: 12})
	e.h = NewRouter(Deps{Logger: slog.New(slog.DiscardHandler), DB: e.db, Auth: e.svc, Config: &cfg, Users: us, Blacklist: bl})
	go bl.RunHits(t.Context())
	wantStatus(t, e.do(http.MethodPost, "/api/v1/auth/signup", `{"username":"evil","password":"a-long-password-1"}`), http.StatusForbidden, CodeSignupBlocked)
	if err := bl.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	rules, err := bl.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 1 || rules[0].ID != r.ID || rules[0].HitCount != 1 {
		t.Errorf("rules = %+v", rules)
	}
}

func TestBlacklistTestEndpoint(t *testing.T) {
	e, _ := newBlacklistEnv(t)
	const path = "/api/v1/admin/blacklist/test"
	for _, tc := range []struct {
		body  string
		match bool
		text  string
	}{
		{`{"kind":"email","pattern":"spam.io","input":"x@mail.spam.io"}`, true, "x@mail.spam.io"},
		{`{"kind":"email","pattern":"spam.io","input":"x@notspam.io"}`, false, ""},
		{`{"kind":"username","pattern":"^bot\\d+","is_regex":true,"input":"bot42x"}`, true, "bot42"},
		{`{"kind":"ip","pattern":"10.0.0.0/8","input":"10.1.2.3"}`, true, "10.1.2.3"},
		{`{"kind":"ip","pattern":"10.0.0.0/8","input":"192.0.2.1"}`, false, ""},
		{`{"kind":"content","pattern":"Casino","input":"go to the CASINO now"}`, true, "CASINO"},
	} {
		rec := e.as("admin", http.MethodPost, path, tc.body)
		wantStatus(t, rec, http.StatusOK, "")
		if got := decodeBody[BlacklistTestResponse](t, rec); got.Match != tc.match || got.Text != tc.text {
			t.Errorf("%s = %+v", tc.body, got)
		}
	}
	wantStatus(t, e.as("admin", http.MethodPost, path, `{"kind":"username","pattern":"(x","is_regex":true,"input":"x"}`), http.StatusBadRequest, CodeInvalidPattern)
	wantStatus(t, e.as("admin", http.MethodPost, path, `{"kind":"ip","pattern":"10.0.0.0/8","input":"nope"}`), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("alice", http.MethodPost, path, `{"kind":"content","pattern":"x","input":"x"}`), http.StatusForbidden, "")
	if n := len(blacklistRules(t, e)); n != 0 {
		t.Errorf("test saved %d rules", n)
	}
}

func TestBlacklistExportImport(t *testing.T) {
	e, _ := newBlacklistEnv(t)
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/blacklist/rules", `{"kind":"content","pattern":"casino","action":"flag","note":"spam"}`), http.StatusCreated, "")
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/blacklist/rules", `{"kind":"ip","pattern":"10.0.0.0/8"}`), http.StatusCreated, "")
	rec := e.as("admin", http.MethodGet, "/api/v1/admin/blacklist/export", "")
	wantStatus(t, rec, http.StatusOK, "")
	if !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Errorf("Content-Disposition = %q", rec.Header().Get("Content-Disposition"))
	}
	exp := decodeBody[BlacklistExport](t, rec)
	if exp.Version != 1 || len(exp.Rules) != 2 || exp.Rules[0] != (BlacklistExportRule{Kind: "content", Pattern: "casino", Action: "flag", Note: "spam"}) {
		t.Fatalf("export = %+v", exp)
	}
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/admin/blacklist/export", ""), http.StatusForbidden, "")

	// Import into the same instance: both exist; plus a new one, a
	// duplicate inside the file and two invalid ones.
	body := `{"version":1,"rules":[
		{"kind":"content","pattern":" casino ","action":"reject"},
		{"kind":"ip","pattern":"10.0.0.0/8"},
		{"kind":"username","pattern":"^bot","is_regex":true},
		{"kind":"username","pattern":"^bot","is_regex":true},
		{"kind":"ip","pattern":"nope"},
		{"kind":"other","pattern":"x"}]}`
	rec = e.as("admin", http.MethodPost, "/api/v1/admin/blacklist/import", body)
	wantStatus(t, rec, http.StatusOK, "")
	res := decodeBody[blacklist.ImportResult](t, rec)
	if res.Created != 1 || res.Skipped != 3 || len(res.Issues) != 2 || res.Issues[0].Index != 4 || res.Issues[1].Index != 5 {
		t.Fatalf("import = %+v", res)
	}
	rules := blacklistRules(t, e)
	if len(rules) != 3 || !rules["^bot"].IsRegex || rules["^bot"].Action != "block" {
		t.Errorf("rules = %+v", rules)
	}
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/blacklist/import", `{"version":2,"rules":[]}`), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/admin/blacklist/import", `{"version":1,"rules":[]}`), http.StatusForbidden, "")
	if n := e.auditCount(t, "admin", "blacklist_import"); n != 1 {
		t.Errorf("blacklist_import entries = %d", n)
	}
}
