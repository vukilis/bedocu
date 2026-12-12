package httpapi

import (
	"bytes"
	"fmt"
	"log/slog"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/attachments"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/rbac"
)

// newEditorEnv is newNotesEnv plus attachments and config (Phase 5 routes).
func newEditorEnv(t *testing.T) *notesEnv {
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
	cfg := config.Default()
	cfg.Server.BaseURL = "https://docs.example.com"
	e.h = NewRouter(Deps{Logger: logger, DB: e.db, Auth: e.svc, Notes: ns, RBAC: rbac.New(e.db), Attachments: att, Config: &cfg, Audit: e.audit})
	return e
}

func TestVersionsAPI(t *testing.T) {
	e := newEditorEnv(t)
	cat := e.createProject(t, "alice", "Specs")
	doc := e.createDocument(t, "alice", cat.ID, "Spec", "one")
	base := fmt.Sprintf("/api/v1/documents/%d", doc.ID)
	rec := e.as("alice", http.MethodPut, base, `{"title":"Spec","content":"two"}`, withHeader("If-Match", "1"))
	wantStatus(t, rec, http.StatusOK, "")

	rec = e.as("alice", http.MethodGet, base+"/versions?limit=1", "")
	wantStatus(t, rec, http.StatusOK, "")
	page := decodeBody[VersionPage](t, rec)
	if len(page.Items) != 1 || page.Items[0].Version != 2 || page.NextCursor == nil ||
		page.Items[0].CreatedBy == nil || page.Items[0].CreatedBy.Username != "alice" {
		t.Fatalf("page 1: %+v", page)
	}
	rec = e.as("alice", http.MethodGet, base+"/versions?limit=1&cursor="+*page.NextCursor, "")
	page = decodeBody[VersionPage](t, rec)
	if len(page.Items) != 1 || page.Items[0].Version != 1 || page.NextCursor != nil {
		t.Fatalf("page 2: %+v", page)
	}
	first := page.Items[0].ID
	vpath := base + "/versions/" + strconv.FormatInt(first, 10)

	rec = e.as("alice", http.MethodGet, vpath, "")
	wantStatus(t, rec, http.StatusOK, "")
	if v := decodeBody[VersionResponse](t, rec); v.Content != "one" {
		t.Fatalf("version: %+v", v)
	}

	// Hidden from bob: 404 everywhere; read-only grant can list but not restore.
	wantStatus(t, e.as("bob", http.MethodGet, base+"/versions", ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("bob", http.MethodGet, vpath, ""), http.StatusNotFound, CodeNotFound)
	e.grant(t, "bob", cat.ID, false)
	wantStatus(t, e.as("bob", http.MethodGet, vpath, ""), http.StatusOK, "")
	wantStatus(t, e.as("bob", http.MethodPost, vpath+"/restore", "", withHeader("If-Match", "2")), http.StatusForbidden, CodeForbidden)

	// Restore: If-Match required, stale → 409 with current, fresh → saved.
	wantStatus(t, e.as("alice", http.MethodPost, vpath+"/restore", ""), http.StatusPreconditionRequired, CodePreconditionRequired)
	rec = e.as("alice", http.MethodPost, vpath+"/restore", "", withHeader("If-Match", "1"))
	wantStatus(t, rec, http.StatusConflict, CodeVersionConflict)
	if c := decodeBody[VersionConflictBody](t, rec); c.Current.Version != 2 {
		t.Fatalf("conflict body: %+v", c)
	}
	rec = e.as("alice", http.MethodPost, vpath+"/restore", "", withHeader("If-Match", "2"))
	wantStatus(t, rec, http.StatusOK, "")
	if d := decodeBody[DocumentResponse](t, rec); d.Content != "one" || d.Version != 3 {
		t.Fatalf("restored: %+v", d)
	}
	wantStatus(t, e.as("alice", http.MethodGet, base+"/versions/999999", ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("alice", http.MethodGet, base+"/versions/abc", ""), http.StatusNotFound, CodeNotFound)
}

func multipartBody(t *testing.T, field, filename string, content []byte) (string, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile(field, filename)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(content)
	_ = mw.Close()
	return buf.String(), mw.FormDataContentType()
}

func TestAttachmentsAPI(t *testing.T) {
	e := newEditorEnv(t)
	cat := e.createProject(t, "alice", "Pics")
	doc := e.createDocument(t, "alice", cat.ID, "Gallery", "")
	other := e.createProject(t, "alice", "Other")
	otherDoc := e.createDocument(t, "alice", other.ID, "Else", "")
	png := append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), make([]byte, 50)...)
	up := fmt.Sprintf("/api/v1/projects/%d/attachments", cat.ID)

	body, ct := multipartBody(t, "file", "shot.png", png)
	rec := e.as("alice", http.MethodPost, up+"?document_id="+strconv.FormatInt(doc.ID, 10), body, withHeader("Content-Type", ct))
	wantStatus(t, rec, http.StatusCreated, "")
	a := decodeBody[AttachmentResponse](t, rec)
	if a.MimeType != "image/png" || a.DocumentID == nil || *a.DocumentID != doc.ID ||
		!strings.HasPrefix(a.Path, "_attachments/") || !strings.HasSuffix(a.Path, "-shot.png") ||
		!e.exists("pics/"+a.Path) {
		t.Fatalf("upload: %+v", a)
	}

	rec = e.as("alice", http.MethodGet, a.URL, "")
	wantStatus(t, rec, http.StatusOK, "")
	h := rec.Header()
	if !bytes.Equal(rec.Body.Bytes(), png) || h.Get("Content-Type") != "image/png" ||
		h.Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(h.Get("Content-Disposition"), "inline") {
		t.Fatalf("serve image: %v", h)
	}

	// Non-images are downloads.
	body, ct = multipartBody(t, "file", "readme.txt", []byte("hello"))
	rec = e.as("alice", http.MethodPost, up, body, withHeader("Content-Type", ct))
	wantStatus(t, rec, http.StatusCreated, "")
	txt := decodeBody[AttachmentResponse](t, rec)
	rec = e.as("alice", http.MethodGet, txt.URL, "")
	if !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("text disposition: %v", rec.Header())
	}

	// Errors.
	body, ct = multipartBody(t, "file", "x.html", []byte("<html><script>1</script>"))
	wantStatus(t, e.as("alice", http.MethodPost, up, body, withHeader("Content-Type", ct)), http.StatusUnsupportedMediaType, CodeUnsupportedType)
	body, ct = multipartBody(t, "file", "big.txt", bytes.Repeat([]byte("a"), 2<<10))
	wantStatus(t, e.as("alice", http.MethodPost, up, body, withHeader("Content-Type", ct)), http.StatusRequestEntityTooLarge, CodeTooLarge)
	body, ct = multipartBody(t, "other", "x.txt", []byte("hi"))
	wantStatus(t, e.as("alice", http.MethodPost, up, body, withHeader("Content-Type", ct)), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("alice", http.MethodPost, up, `{}`), http.StatusBadRequest, CodeBadRequest)
	// document_id of another project.
	body, ct = multipartBody(t, "file", "a.txt", []byte("hi"))
	wantStatus(t, e.as("alice", http.MethodPost, up+"?document_id="+strconv.FormatInt(otherDoc.ID, 10), body, withHeader("Content-Type", ct)), http.StatusNotFound, CodeNotFound)

	// Access: bob sees nothing; a read grant can view but not upload.
	wantStatus(t, e.as("bob", http.MethodGet, a.URL, ""), http.StatusNotFound, CodeNotFound)
	body, ct = multipartBody(t, "file", "a.txt", []byte("hi"))
	wantStatus(t, e.as("bob", http.MethodPost, up, body, withHeader("Content-Type", ct)), http.StatusNotFound, CodeNotFound)
	e.grant(t, "bob", cat.ID, false)
	wantStatus(t, e.as("bob", http.MethodGet, a.URL, ""), http.StatusOK, "")
	wantStatus(t, e.as("bob", http.MethodPost, up, body, withHeader("Content-Type", ct)), http.StatusForbidden, CodeForbidden)
	// The stored name is only valid in its own project.
	wantStatus(t, e.as("alice", http.MethodGet, fmt.Sprintf("/api/v1/projects/%d/attachments/%s", other.ID, a.StoredName), ""), http.StatusNotFound, CodeNotFound)
}

func TestClientConfigAPI(t *testing.T) {
	e := newEditorEnv(t)
	rec := e.as("bob", http.MethodGet, "/api/v1/config", "")
	wantStatus(t, rec, http.StatusOK, "")
	c := decodeBody[ClientConfig](t, rec)
	if c.BaseURL != "https://docs.example.com" || c.MaxUploadMB == 0 || len(c.AllowedUploadTypes) == 0 ||
		c.MaxAvatarKB == 0 || c.PasswordMinLength == 0 {
		t.Fatalf("config: %+v", c)
	}
	wantStatus(t, e.do(http.MethodGet, "/api/v1/config", ""), http.StatusUnauthorized, CodeUnauthorized)
}
