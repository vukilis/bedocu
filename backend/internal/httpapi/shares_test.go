package httpapi

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/attachments"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/emojis"
	"github.com/vukilis/bedocu/internal/insights"
	"github.com/vukilis/bedocu/internal/locks"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/prefs"
	"github.com/vukilis/bedocu/internal/rbac"
	"github.com/vukilis/bedocu/internal/shares"
)

type shareEnv struct {
	*notesEnv
	shares *shares.Service
	clock  *time.Time
}

// newShareEnv is newNotesEnv plus attachments, config and shares. spa marks
// SPA responses so tests can tell them apart from 404s.
func newShareEnv(t *testing.T, sharing bool, perMin int) *shareEnv {
	t.Helper()
	e := newNotesEnv(t)
	logger := slog.New(slog.DiscardHandler)
	store, err := notes.OpenStore(e.root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	ns := notes.NewService(e.db, store, notes.Options{MaxVersionsPerDoc: 10, Logger: logger})
	att, err := attachments.NewService(e.db, ns, attachments.Options{
		MaxBytes: 1 << 10, AllowedTypes: []string{"image/png", "text/plain"}, Logger: logger,
	})
	if err != nil {
		t.Fatal(err)
	}
	clock := time.Now()
	sh := shares.NewService(e.db, ns, shares.Options{Logger: logger, Now: func() time.Time { return clock }})
	cfg := config.Default()
	cfg.Server.BaseURL = "https://docs.example.com"
	cfg.Sharing.PublicLinks = sharing
	cfg.Sharing.PublicRateLimitPerMin = perMin
	em, err := emojis.Open(emojis.Config{DB: e.db, Dir: filepath.Join(t.TempDir(), "emojis"), MaxBytes: 64 << 10})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = em.Close() })
	spa := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("spa")) })
	e.h = NewRouter(Deps{
		Logger: logger, DB: e.db, Auth: e.svc, Notes: ns, RBAC: rbac.New(e.db), Attachments: att,
		Config: &cfg, Shares: sh, SPA: spa, Emojis: em, Audit: e.audit,
		Locks: locks.New(), Prefs: prefs.NewService(e.db, cfg.Defaults), Insights: insights.NewService(e.db, true),
	})
	return &shareEnv{notesEnv: e, shares: sh, clock: &clock}
}

func (e *shareEnv) anon(method, path string) *http.Response {
	rec := e.do(method, path, "")
	return rec.Result()
}

func TestSharesAPI(t *testing.T) {
	e := newShareEnv(t, true, 1000)
	cat := e.createProject(t, "alice", "Docs")
	doc := e.createDocument(t, "alice", cat.ID, "Guide", "# Guide\nHello")
	base := fmt.Sprintf("/api/v1/documents/%d/shares", doc.ID)

	// Permissions: hidden → 404, read-only → 403, writer/owner/admin → ok.
	wantStatus(t, e.as("bob", http.MethodPost, base, `{}`), http.StatusNotFound, CodeNotFound)
	e.grant(t, "bob", cat.ID, false)
	wantStatus(t, e.as("bob", http.MethodPost, base, `{}`), http.StatusForbidden, CodeForbidden)
	wantStatus(t, e.as("bob", http.MethodGet, base, ""), http.StatusForbidden, CodeForbidden)
	wantStatus(t, e.as("alice", http.MethodPost, base, `{"expires_in_days":3}`), http.StatusBadRequest, CodeBadRequest)

	rec := e.as("alice", http.MethodPost, base, `{"expires_in_days":7}`)
	wantStatus(t, rec, http.StatusCreated, "")
	s := decodeBody[ShareResponse](t, rec)
	if len(s.Token) != 43 || s.URL != "https://docs.example.com/s/"+s.Token || s.ExpiresAt == nil ||
		s.CreatedBy == nil || s.CreatedBy.Username != "alice" {
		t.Fatalf("share = %+v", s)
	}
	// One live link per document.
	wantStatus(t, e.as("admin", http.MethodPost, base, `{}`), http.StatusConflict, CodeShareExists)
	rec = e.as("alice", http.MethodGet, base, "")
	wantStatus(t, rec, http.StatusOK, "")
	if l := decodeBody[struct{ Items []ShareResponse }](t, rec); len(l.Items) != 1 || l.Items[0].Token != s.Token {
		t.Fatalf("list = %+v", l)
	}

	// Public: no session, noindex + no-referrer.
	pub := "/api/v1/public/shares/" + s.Token
	res := e.anon(http.MethodGet, pub)
	if res.StatusCode != http.StatusOK || res.Header.Get("X-Robots-Tag") == "" || res.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("public: %d %v", res.StatusCode, res.Header)
	}
	rec = e.do(http.MethodGet, pub, "")
	if p := decodeBody[PublicDocumentResponse](t, rec); p.Title != "Guide" || p.Content != "# Guide\nHello" {
		t.Fatalf("public doc = %+v", p)
	}
	page := e.do(http.MethodGet, "/s/"+s.Token, "")
	if page.Code != http.StatusOK || page.Body.String() != "spa" || page.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("/s/ page: %d %q %v", page.Code, page.Body.String(), page.Header())
	}
	for _, bad := range []string{"nope", strings.Repeat("A", 43), s.Token + "x"} {
		wantStatus(t, e.do(http.MethodGet, "/api/v1/public/shares/"+bad, ""), http.StatusNotFound, CodeNotFound)
	}
	// Other public paths are a JSON 404, not the session-protected API's 401.
	wantStatus(t, e.do(http.MethodGet, "/api/v1/public/whatever", ""), http.StatusNotFound, CodeNotFound)

	// Edits show up through the link.
	wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("/api/v1/documents/%d", doc.ID),
		`{"title":"Guide v2","content":"new"}`, withHeader("If-Match", "1")), http.StatusOK, "")
	if p := decodeBody[PublicDocumentResponse](t, e.do(http.MethodGet, pub, "")); p.Title != "Guide v2" || p.Content != "new" {
		t.Fatalf("after edit = %+v", p)
	}

	// Admin list + revoke by a writer (bob gets can_write now).
	rec = e.as("admin", http.MethodGet, "/api/v1/admin/shares", "")
	wantStatus(t, rec, http.StatusOK, "")
	al := decodeBody[struct{ Items []AdminShareResponse }](t, rec)
	if len(al.Items) != 1 || al.Items[0].DocumentTitle != "Guide v2" || al.Items[0].ProjectName != "Docs" {
		t.Fatalf("admin list = %+v", al)
	}
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/admin/shares", ""), http.StatusForbidden, "")
	e.grant(t, "bob", cat.ID, true)
	wrong := fmt.Sprintf("/api/v1/documents/%d/shares/%d", e.createDocument(t, "alice", cat.ID, "Other", "").ID, s.ID)
	wantStatus(t, e.as("bob", http.MethodDelete, wrong, ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("bob", http.MethodDelete, fmt.Sprintf("%s/%d", base, s.ID), ""), http.StatusNoContent, "")
	wantStatus(t, e.do(http.MethodGet, pub, ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("bob", http.MethodDelete, fmt.Sprintf("%s/%d", base, s.ID), ""), http.StatusNotFound, CodeNotFound)

	// A new link after revoke; admin revoke; archive revokes (restore would not bring it back).
	s2 := decodeBody[ShareResponse](t, e.as("alice", http.MethodPost, base, `{}`))
	if s2.ExpiresAt != nil || s2.Token == s.Token {
		t.Fatalf("s2 = %+v", s2)
	}
	wantStatus(t, e.as("admin", http.MethodDelete, fmt.Sprintf("/api/v1/admin/shares/%d", s2.ID), ""), http.StatusNoContent, "")
	wantStatus(t, e.do(http.MethodGet, "/api/v1/public/shares/"+s2.Token, ""), http.StatusNotFound, "")
	s3 := decodeBody[ShareResponse](t, e.as("alice", http.MethodPost, base, `{}`))
	wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("/api/v1/documents/%d", doc.ID), ""), http.StatusNoContent, "")
	wantStatus(t, e.do(http.MethodGet, "/api/v1/public/shares/"+s3.Token, ""), http.StatusNotFound, "")
	var revoked *int64
	if err := e.db.Reader().QueryRowContext(context.Background(), "SELECT revoked_at FROM document_shares WHERE id = ?", s3.ID).Scan(&revoked); err != nil || revoked == nil {
		t.Fatalf("archive did not revoke: %v %v", revoked, err)
	}
	// Restore keeps it revoked; permanent delete removes the rows.
	wantStatus(t, e.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/archive/%d/restore", doc.ID), ""), http.StatusOK, "")
	wantStatus(t, e.do(http.MethodGet, "/api/v1/public/shares/"+s3.Token, ""), http.StatusNotFound, "")
	wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("/api/v1/documents/%d", doc.ID), ""), http.StatusNoContent, "")
	wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("/api/v1/archive/%d", doc.ID), ""), http.StatusNoContent, "")
	var left int
	if err := e.db.Reader().QueryRowContext(context.Background(), "SELECT COUNT(*) FROM document_shares WHERE document_id = ?", doc.ID).Scan(&left); err != nil || left != 0 {
		t.Fatalf("shares after purge: %d %v", left, err)
	}
}

func TestShareExpiry(t *testing.T) {
	e := newShareEnv(t, true, 1000)
	cat := e.createProject(t, "alice", "Docs")
	doc := e.createDocument(t, "alice", cat.ID, "Guide", "x")
	s := decodeBody[ShareResponse](t, e.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/documents/%d/shares", doc.ID), `{"expires_in_days":1}`))
	pub := "/api/v1/public/shares/" + s.Token
	wantStatus(t, e.do(http.MethodGet, pub, ""), http.StatusOK, "")

	*e.clock = e.clock.Add(25 * time.Hour)
	wantStatus(t, e.do(http.MethodGet, pub, ""), http.StatusNotFound, CodeNotFound)
	// Expired links are no longer live: a new one can be made.
	wantStatus(t, e.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/documents/%d/shares", doc.ID), `{}`), http.StatusCreated, "")
	ended, err := e.shares.ExpireDue(context.Background())
	if err != nil || len(ended) != 1 || ended[0].ID != s.ID {
		t.Fatalf("expire = %+v %v", ended, err)
	}
	if again, _ := e.shares.ExpireDue(context.Background()); len(again) != 0 {
		t.Fatalf("expired twice: %+v", again)
	}
}

func TestPublicShareAttachments(t *testing.T) {
	e := newShareEnv(t, true, 1000)
	cat := e.createProject(t, "alice", "Pics")
	png := append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), make([]byte, 50)...)
	up := func(name string) AttachmentResponse {
		body, ct := multipartBody(t, "file", name, png)
		rec := e.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/attachments", cat.ID), body, withHeader("Content-Type", ct))
		wantStatus(t, rec, http.StatusCreated, "")
		return decodeBody[AttachmentResponse](t, rec)
	}
	linked, unlinked, fenced := up("a.png"), up("b.png"), up("c.png")
	content := "![a](../" + linked.Path + ")\n\n```\n![c](../" + fenced.Path + ")\n```\n"
	rec := e.as("alice", http.MethodPost, "/api/v1/documents",
		fmt.Sprintf(`{%s,"title":"Gallery","content":%s}`, e.locationJSON(t, cat.ID, "sub"), jsonString(content)))
	wantStatus(t, rec, http.StatusCreated, "")
	doc := decodeBody[DocumentResponse](t, rec)
	s := decodeBody[ShareResponse](t, e.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/documents/%d/shares", doc.ID), `{}`))

	att := "/api/v1/public/shares/" + s.Token + "/attachments/"
	rec = e.do(http.MethodGet, att+linked.StoredName, "")
	wantStatus(t, rec, http.StatusOK, "")
	if h := rec.Header(); h.Get("Content-Type") != "image/png" || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("headers: %v", h)
	}
	for _, name := range []string{unlinked.StoredName, fenced.StoredName, "nope.png", "%2e%2e%2fx"} {
		wantStatus(t, e.do(http.MethodGet, att+name, ""), http.StatusNotFound, CodeNotFound)
	}
}

func TestPublicSharingDisabled(t *testing.T) {
	e := newShareEnv(t, false, 1000)
	cat := e.createProject(t, "alice", "Docs")
	doc := e.createDocument(t, "alice", cat.ID, "Guide", "x")
	s, err := e.shares.Create(context.Background(), e.ids["alice"], doc.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, e.do(http.MethodGet, "/api/v1/public/shares/"+s.Token, ""), http.StatusNotFound, CodeNotFound)
	if rec := e.do(http.MethodGet, "/s/"+s.Token, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("/s/ with sharing off: %d %q", rec.Code, rec.Body.String())
	}
	wantStatus(t, e.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/documents/%d/shares", doc.ID), `{}`), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("admin", http.MethodGet, "/api/v1/admin/shares", ""), http.StatusNotFound, CodeNotFound)
}

func TestPublicRateLimit(t *testing.T) {
	e := newShareEnv(t, true, 3)
	var codes []int
	for range 5 {
		codes = append(codes, e.do(http.MethodGet, "/api/v1/public/shares/x", "", withRemote("203.0.113.9:1234")).Code)
	}
	if !slices.Equal(codes, []int{404, 404, 404, 429, 429}) {
		t.Fatalf("codes = %v", codes)
	}
	if c := e.do(http.MethodGet, "/api/v1/public/shares/x", "", withRemote("203.0.113.10:1234")).Code; c != http.StatusNotFound {
		t.Fatalf("other IP limited: %d", c)
	}
}

func TestSearchAPI(t *testing.T) {
	e := newNotesEnv(t)
	cat := e.createProject(t, "alice", "Beleške")
	other := e.createProject(t, "alice", "Other")
	d1 := e.createDocument(t, "alice", cat.ID, "Između nas", "Đorđe piše dokumentaciju.")
	d2 := e.createDocument(t, "alice", other.ID, "Drugo", "dokumentacija za API")

	search := func(user, q string) SearchPage {
		t.Helper()
		rec := e.as(user, http.MethodGet, "/api/v1/search?"+q, "")
		wantStatus(t, rec, http.StatusOK, "")
		return decodeBody[SearchPage](t, rec)
	}
	ids := func(p SearchPage) []int64 {
		out := []int64{}
		for _, h := range p.Items {
			out = append(out, h.ID)
		}
		return out
	}
	if got := ids(search("alice", "q=dokument")); len(got) != 2 {
		t.Fatalf("alice all: %v", got)
	}
	if got := ids(search("alice", fmt.Sprintf("q=dokument&project=%d", other.ID))); !slices.Equal(got, []int64{d2.ID}) {
		t.Fatalf("project filter: %v", got)
	}
	p := search("alice", "q=dorde")
	if !slices.Equal(ids(p), []int64{d1.ID}) || p.Items[0].ProjectName != "Beleške" || p.Items[0].Title != "Između nas" {
		t.Fatalf("dorde: %+v", p)
	}
	if got := ids(search("alice", "q=")); len(got) != 0 {
		t.Fatalf("empty: %v", got)
	}

	// Hidden projects never match, even when asked for by id.
	if got := ids(search("bob", "q=dokument")); len(got) != 0 {
		t.Fatalf("bob sees: %v", got)
	}
	if got := ids(search("bob", fmt.Sprintf("q=dokument&project=%d", cat.ID))); len(got) != 0 {
		t.Fatalf("bob project: %v", got)
	}
	e.grant(t, "bob", cat.ID, false)
	if got := ids(search("bob", "q=dokument")); !slices.Equal(got, []int64{d1.ID}) {
		t.Fatalf("bob granted: %v", got)
	}
	if got := ids(search("admin", "q=dokument")); len(got) != 2 {
		t.Fatalf("admin: %v", got)
	}

	// Pagination and bad input.
	p = search("alice", "q=dokument&limit=1")
	if len(p.Items) != 1 || p.NextCursor == nil {
		t.Fatalf("page 1: %+v", p)
	}
	if p2 := search("alice", "q=dokument&limit=1&cursor="+*p.NextCursor); len(p2.Items) != 1 || p2.NextCursor != nil || p2.Items[0].ID == p.Items[0].ID {
		t.Fatalf("page 2: %+v", p2)
	}
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/search?q=x&cursor=%21", ""), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/search?q=x&limit=0", ""), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/search?q=x&project=abc", ""), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.do(http.MethodGet, "/api/v1/search?q=x", ""), http.StatusUnauthorized, "")
}

// Guests on the public share page count in the writers' presence answer
// (guests), never in the online users; leaving, a revoked link and a bad
// token behave.
func TestPublicSharePresence(t *testing.T) {
	e := newShareEnv(t, true, 1000)
	cat := e.createProject(t, "alice", "Docs")
	doc := e.createDocument(t, "alice", cat.ID, "Guide", "# Guide")
	e.grant(t, "bob", cat.ID, false)
	sh := decodeBody[ShareResponse](t, e.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/documents/%d/shares", doc.ID), `{}`))
	pub := "/api/v1/public/shares/" + sh.Token + "/presence"
	presence := fmt.Sprintf("/api/v1/documents/%d/presence", doc.ID)
	beat := func(user string) PresenceResponse {
		t.Helper()
		rec := e.as(user, http.MethodPut, presence, `{"token":"`+strings.Repeat(user[:1], 20)+`"}`)
		wantStatus(t, rec, http.StatusOK, "")
		return decodeBody[PresenceResponse](t, rec)
	}
	g1, g2 := strings.Repeat("g", 20), strings.Repeat("h", 20)

	wantStatus(t, e.do(http.MethodPut, pub, `{"token":"`+g1+`"}`), http.StatusNoContent, "")
	wantStatus(t, e.do(http.MethodPut, pub, `{"token":"`+g1+`"}`), http.StatusNoContent, "") // same guest
	wantStatus(t, e.do(http.MethodPut, pub, `{"token":"`+g2+`"}`), http.StatusNoContent, "")
	wantStatus(t, e.do(http.MethodPut, pub, `{"token":"x"}`), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.do(http.MethodPut, "/api/v1/public/shares/nope/presence", `{"token":"`+g1+`"}`), http.StatusNotFound, CodeNotFound)
	// CSRF: a cross-site page can't add guests.
	wantStatus(t, e.do(http.MethodPut, pub, `{"token":"`+g1+`"}`, withHeader("Origin", "https://evil.example")), http.StatusForbidden, "")

	if got := beat("alice"); got.Guests != 2 || len(got.Online) != 0 {
		t.Fatalf("writer sees %+v, want 2 guests and no users", got)
	}
	if got := beat("bob"); got.Guests != 0 {
		t.Fatalf("reader sees guests: %+v", got)
	}

	wantStatus(t, e.do(http.MethodDelete, pub, "", withHeader(PresenceTokenHeader, g1)), http.StatusNoContent, "")
	if got := beat("alice"); got.Guests != 1 {
		t.Fatalf("after a guest left: %d guests", got.Guests)
	}

	// A revoked link takes no more heartbeats.
	wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("/api/v1/documents/%d/shares/%d", doc.ID, sh.ID), ""), http.StatusNoContent, "")
	wantStatus(t, e.do(http.MethodPut, pub, `{"token":"`+g2+`"}`), http.StatusNotFound, CodeNotFound)
}
