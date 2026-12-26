package httpapi

// Benchmarks for the hot endpoints (document save, document and project
// lists) and a load test with many editors autosaving at once. They use the
// real stack (SQLite in a temp dir, files on disk, audit log), configured
// like production (version_interval 10 min).
//
//	go test ./internal/httpapi -run '^$' -bench . -benchmem
//	BEDOCU_LOAD_SAVES=200 go test ./internal/httpapi -run TestLoadConcurrentAutosave -v

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/apikeys"
	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db/dbtest"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/oauthapps"
	"github.com/vukilis/bedocu/internal/rbac"
)

type perfEnv struct {
	*notesEnv
	users []string
}

// newPerfEnv builds the router with n editors ("u0".."u<n-1>", role user), logged in.
func newPerfEnv(tb testing.TB, n int) *perfEnv {
	tb.Helper()
	ctx := context.Background()
	dir := tb.TempDir()
	d := dbtest.Open(tb)
	logger := slog.New(slog.DiscardHandler)
	opts := auth.DefaultOptions()
	opts.BaseURL = testOrigin
	opts.LoginMaxAttempts = 10 * n
	hasher := auth.NewHasher(auth.Argon2Params{Memory: 64, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32})
	svc := auth.NewService(auth.ServiceConfig{DB: d, Options: opts, Hasher: hasher, Logger: logger})
	root := filepath.Join(dir, "notes")
	store, err := notes.OpenStore(root)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = store.Close() })
	ns := notes.NewService(d, store, notes.Options{
		VersionInterval: 10 * time.Minute, MaxVersionsPerDoc: 50, MaxContentBytes: 5 << 20, Logger: logger,
	})
	auditLog := audit.New(d, audit.Options{Logger: logger})
	tb.Cleanup(func() { _ = auditLog.Close(context.Background()) })

	e := &perfEnv{notesEnv: &notesEnv{
		authEnv: &authEnv{
			h:  NewRouter(Deps{Logger: logger, DB: d, Auth: svc, Notes: ns, RBAC: rbac.New(d), Audit: auditLog}),
			db: d, svc: svc,
		},
		root: root, cookies: map[string]string{}, ids: map[string]int64{},
	}}
	hash, err := hasher.Hash(testPassword)
	if err != nil {
		tb.Fatal(err)
	}
	for i := range n {
		name := "u" + strconv.Itoa(i)
		row, err := d.Write.CreateUser(ctx, gen.CreateUserParams{Username: name, PasswordHash: hash, Now: 1})
		if err != nil {
			tb.Fatal(err)
		}
		if err := d.Write.AddUserRole(ctx, gen.AddUserRoleParams{UserID: row.ID, RoleID: 2}); err != nil {
			tb.Fatal(err)
		}
		rec := e.do(http.MethodPost, "/api/v1/auth/login", `{"username":"`+name+`","password":"`+testPassword+`"}`)
		c := sessionCookie(tb, rec)
		if c == nil {
			tb.Fatalf("login %s: %d %s", name, rec.Code, rec.Body.String())
		}
		e.cookies[name], e.ids[name] = c.Value, row.ID
		e.users = append(e.users, name)
	}
	return e
}

func (e *perfEnv) project(tb testing.TB, user, name string) ProjectResponse {
	tb.Helper()
	rec := e.as(user, http.MethodPost, "/api/v1/projects", `{"name":`+jsonString(name)+`}`)
	wantStatus(tb, rec, http.StatusCreated, "")
	return decodeBody[ProjectResponse](tb, rec)
}

func (e *perfEnv) document(tb testing.TB, user string, catID int64, title, content string) DocumentResponse {
	tb.Helper()
	rec := e.as(user, http.MethodPost, "/api/v1/documents",
		fmt.Sprintf(`{"project_id":%d,"title":%s,"content":%s}`, catID, jsonString(title), jsonString(content)))
	wantStatus(tb, rec, http.StatusCreated, "")
	return decodeBody[DocumentResponse](tb, rec)
}

// sampleNote is ~4 KB of typical Markdown.
var sampleNote = strings.Repeat("## Section\n\nSome *documentation* text with a [link](https://example.com) and `code`.\n\n"+
	"```go\nfunc main() { fmt.Println(\"hello\") }\n```\n\n- item one\n- item two\n\n", 20)

// saveBody is an autosave request body: the note plus a line that changes.
func saveBody(catID int64, title string, i int) string {
	return fmt.Sprintf(`{"project_id":%d,"title":%s,"content":%s}`, catID, jsonString(title),
		jsonString(sampleNote+"\nEdit "+strconv.Itoa(i)+"\n"))
}

// autosave sends one autosave and returns the new version.
func (e *perfEnv) autosave(user string, docID, version, catID int64, title string, i int) (int64, int, string) {
	rec := e.as(user, http.MethodPut, fmt.Sprintf("/api/v1/documents/%d?autosave=1", docID), saveBody(catID, title, i),
		withHeader("If-Match", strconv.FormatInt(version, 10)))
	if rec.Code != http.StatusOK {
		return version, rec.Code, rec.Body.String()
	}
	v, err := strconv.ParseInt(strings.Trim(rec.Header().Get("ETag"), `"`), 10, 64)
	if err != nil {
		return version, rec.Code, "bad ETag " + rec.Header().Get("ETag")
	}
	return v, rec.Code, ""
}

func BenchmarkDocumentSave(b *testing.B) {
	e := newPerfEnv(b, 1)
	cat := e.project(b, "u0", "Bench").ID
	doc := e.document(b, "u0", cat, "Bench note", sampleNote)
	version := doc.Version
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; b.Loop(); i++ {
		v, code, msg := e.autosave("u0", doc.ID, version, cat, "Bench note", i)
		if code != http.StatusOK {
			b.Fatalf("save %d: %d %s", i, code, msg)
		}
		version = v
	}
}

func BenchmarkDocumentList(b *testing.B) {
	e := newPerfEnv(b, 1)
	cat := e.project(b, "u0", "Bench").ID
	for i := range 200 {
		e.document(b, "u0", cat, "Note "+strconv.Itoa(i), "# Note\n")
	}
	path := fmt.Sprintf("/api/v1/projects/%d/documents?limit=100", cat)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if rec := e.as("u0", http.MethodGet, path, ""); rec.Code != http.StatusOK {
			b.Fatalf("list: %d %s", rec.Code, rec.Body.String())
		}
	}
}

func BenchmarkProjectList(b *testing.B) {
	e := newPerfEnv(b, 1)
	for i := range 50 {
		e.project(b, "u0", "Project "+strconv.Itoa(i))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if rec := e.as("u0", http.MethodGet, "/api/v1/projects", ""); rec.Code != http.StatusOK {
			b.Fatalf("list: %d %s", rec.Code, rec.Body.String())
		}
	}
}

// BenchmarkAuthenticate compares what identifying the user costs per
// request: the session cookie, an API key and an OAuth access token.
func BenchmarkAuthenticate(b *testing.B) {
	e := newPerfEnv(b, 1)
	ctx := context.Background()
	user := e.ids["u0"]
	scopes := auth.ParseScopes([]string{"documents:write", "me:read"})

	keys := apikeys.New(e.db, slog.New(slog.DiscardHandler), nil)
	_, key, err := keys.Create(ctx, user, "Bench", scopes, nil)
	if err != nil {
		b.Fatal(err)
	}

	const callback, verifier = "https://app.example.com/cb", "dBjftJeZ4CVP-mBnY1zRkP2oL9qXw3sT5uV7yA0bCdE"
	apps, err := oauthapps.Open(ctx, oauthapps.Config{
		DB: e.db, LogoDir: filepath.Join(b.TempDir(), "logos"), Logger: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = apps.Close() })
	app, _, err := apps.Create(ctx, user, "Bench", []string{callback})
	if err != nil {
		b.Fatal(err)
	}
	req, err := apps.ParseAuthRequest(ctx, url.Values{
		"response_type": {"code"}, "client_id": {app.ClientID}, "redirect_uri": {callback}, "scope": {scopes.String()},
		"code_challenge": {pkceChallenge(verifier)}, "code_challenge_method": {"S256"},
	}.Encode(), validScope)
	if err != nil {
		b.Fatal(err)
	}
	location, _, err := apps.Approve(ctx, req, user, testOrigin, false)
	if err != nil {
		b.Fatal(err)
	}
	back, err := url.Parse(location)
	if err != nil {
		b.Fatal(err)
	}
	tokens, err := apps.Exchange(ctx, app, back.Query().Get("code"), callback, verifier)
	if err != nil {
		b.Fatal(err)
	}

	for name, authenticate := range map[string]func() error{
		"session": func() error { _, err := e.svc.Authenticate(ctx, e.cookies["u0"]); return err },
		"api_key": func() error { _, _, err := keys.Authenticate(ctx, key, "192.0.2.1"); return err },
		"oauth":   func() error { _, _, err := apps.Authenticate(ctx, tokens.Access); return err },
	} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if err := authenticate(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// TestLoadConcurrentAutosave: 50 editors autosave their own notes at the
// same time, each with one request in flight (like the client). Every save
// must succeed (no SQLITE_BUSY, no lost version) and the files on disk must
// hold the last save. Latencies are logged; BEDOCU_LOAD_SAVES sets the
// number of saves per editor (default 20).
func TestLoadConcurrentAutosave(t *testing.T) {
	if testing.Short() {
		t.Skip("load test skipped in -short mode")
	}
	const editors = 50
	saves := 20
	if v, err := strconv.Atoi(os.Getenv("BEDOCU_LOAD_SAVES")); err == nil && v > 0 {
		saves = v
	}
	e := newPerfEnv(t, editors)
	type note struct {
		cat ProjectResponse
		doc DocumentResponse
	}
	docs := make([]note, editors)
	for i, u := range e.users {
		cat := e.project(t, u, "Load "+u)
		docs[i] = note{cat, e.document(t, u, cat.ID, "Note of "+u, sampleNote)}
	}

	latencies := make([][]time.Duration, editors)
	errs := make(chan string, editors)
	start := time.Now()
	var wg sync.WaitGroup
	for i, u := range e.users {
		wg.Go(func() {
			n := docs[i]
			version := n.doc.Version
			for s := range saves {
				t0 := time.Now()
				v, code, msg := e.autosave(u, n.doc.ID, version, n.cat.ID, n.doc.Title, s)
				latencies[i] = append(latencies[i], time.Since(t0))
				if code != http.StatusOK {
					errs <- fmt.Sprintf("%s save %d: %d %s", u, s, code, msg)
					return
				}
				version = v
			}
		})
	}
	wg.Wait()
	elapsed := time.Since(start)
	close(errs)
	for msg := range errs {
		t.Error(msg)
	}
	if t.Failed() {
		return
	}

	for i, n := range docs {
		rel, err := notes.DocumentRel(n.cat.Slug, n.doc.Dir, n.doc.Slug)
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(e.root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		if want := sampleNote + "\nEdit " + strconv.Itoa(saves-1) + "\n"; string(b) != want {
			t.Fatalf("%s: file does not hold the last save", e.users[i])
		}
		got := decodeBody[DocumentResponse](t, e.as(e.users[i], http.MethodGet, fmt.Sprintf("/api/v1/documents/%d", n.doc.ID), ""))
		if got.Version != n.doc.Version+int64(saves) {
			t.Fatalf("%s: version %d, want %d", e.users[i], got.Version, n.doc.Version+int64(saves))
		}
	}

	all := slices.Concat(latencies...)
	slices.Sort(all)
	pct := func(p float64) time.Duration { return all[min(len(all)-1, int(p*float64(len(all))))] }
	t.Logf("%d editors × %d autosaves = %d saves in %s (%.0f saves/s); latency p50 %s, p95 %s, p99 %s, max %s",
		editors, saves, len(all), elapsed.Round(time.Millisecond), float64(len(all))/elapsed.Seconds(),
		pct(0.50).Round(time.Microsecond), pct(0.95).Round(time.Microsecond), pct(0.99).Round(time.Microsecond),
		all[len(all)-1].Round(time.Microsecond))
}
