package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// unzipInto extracts a backup zip into dir like `unzip` would (every entry,
// dotfiles included), refusing entries that escape dir.
func unzipInto(t *testing.T, data []byte, dir string) {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range zr.File {
		dst := filepath.Join(dir, filepath.FromSlash(f.Name))
		if !strings.HasPrefix(dst, dir+string(filepath.Separator)) {
			t.Fatalf("zip entry escapes: %q", f.Name)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			t.Fatal(err)
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

var attachmentLink = regexp.MustCompile(`\]\(([^)]*_attachments/[^)]+)\)`)

// TestBackupRestoreRoundTrip: a backup unzipped into the notes/ directory of
// a fresh instance comes back through the startup reconcile: categories,
// folders, titles and content, attachments (whose relative links still
// resolve) and the search index.
func TestBackupRestoreRoundTrip(t *testing.T) {
	ctx := context.Background()
	src := newAccountEnv(t)
	cat := src.createCategory(t, "alice", "Alice Docs")
	png := testPNG(t, 8)
	body, ct := multipartBody(t, "file", "diagram.png", png)
	rec := src.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/categories/%d/attachments", cat.ID), body, withHeader("Content-Type", ct))
	wantStatus(t, rec, http.StatusCreated, "")
	att := decodeBody[AttachmentResponse](t, rec)

	want := map[string]string{ // folder|title → content
		"|Project Plan":    "# Project Plan\n\nThe zebra migration starts on Monday.\n",
		"api/v2|Endpoints": "# Endpoints\n\n![diagram](../../_attachments/" + att.StoredName + ")\n\nSee the quokka section.\n",
	}
	for key, content := range want {
		folder, title, _ := strings.Cut(key, "|")
		rec := src.as("alice", http.MethodPost, "/api/v1/documents", fmt.Sprintf(`{"category_id":%d,"folder":%s,"title":%s,"content":%s}`,
			cat.ID, jsonString(folder), jsonString(title), jsonString(content)))
		wantStatus(t, rec, http.StatusCreated, "")
	}
	rec = src.as("alice", http.MethodGet, "/api/v1/me/backup", "")
	wantStatus(t, rec, http.StatusOK, "")
	backup := rec.Body.Bytes()

	// A fresh instance whose notes/ is the unzipped backup. Startup order:
	// admin bootstrap, notes reconcile, attachments reconcile.
	dir := t.TempDir()
	unzipInto(t, backup, filepath.Join(dir, "notes"))
	dst := newAccountEnvAt(t, dir)
	nst, err := dst.notesSvc.Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if nst.Indexed != 2 || nst.CategoriesCreated != 1 || nst.Skipped != 0 {
		t.Fatalf("notes reconcile = %+v", nst)
	}
	ast, err := dst.atts.Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if ast.Indexed != 1 || ast.Skipped != 0 {
		t.Fatalf("attachments reconcile = %+v", ast)
	}

	// Categories found on disk belong to the first admin; nobody else sees them.
	cats := dst.categoriesOf(t, "admin")
	if len(cats) != 1 || cats[0].Slug != cat.Slug {
		t.Fatalf("restored categories = %+v", cats)
	}
	if others := dst.categoriesOf(t, "alice"); len(others) != 0 {
		t.Fatalf("alice sees %+v in the fresh instance", others)
	}
	restored := cats[0]

	docs := dst.documentsOf(t, "admin", restored.ID)
	var got []string
	for _, d := range docs {
		key := d.Folder + "|" + d.Title
		got = append(got, key)
		doc := decodeBody[DocumentResponse](t, dst.as("admin", http.MethodGet, fmt.Sprintf("/api/v1/documents/%d", d.ID), ""))
		if doc.Content != want[key] {
			t.Fatalf("%s content = %q, want %q", key, doc.Content, want[key])
		}
		// Every relative attachment link resolves to a servable attachment.
		for _, m := range attachmentLink.FindAllStringSubmatch(doc.Content, -1) {
			rel := path.Join(d.Folder, m[1])
			stored, ok := strings.CutPrefix(rel, "_attachments/")
			if !ok {
				t.Fatalf("link %q from %q resolves to %q", m[1], d.Folder, rel)
			}
			rec := dst.as("admin", http.MethodGet, fmt.Sprintf("/api/v1/categories/%d/attachments/%s", restored.ID, stored), "")
			wantStatus(t, rec, http.StatusOK, "")
			if !bytes.Equal(rec.Body.Bytes(), png) || rec.Header().Get("Content-Type") != "image/png" {
				t.Fatalf("attachment %s: %d bytes, %q", stored, rec.Body.Len(), rec.Header().Get("Content-Type"))
			}
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"api/v2|Endpoints", "|Project Plan"}) {
		t.Fatalf("restored documents = %v", got)
	}

	// The search index was rebuilt from the files.
	for word, title := range map[string]string{"zebra": "Project Plan", "quokka": "Endpoints"} {
		page := decodeBody[SearchPage](t, dst.as("admin", http.MethodGet, "/api/v1/search?q="+word, ""))
		if len(page.Items) != 1 || page.Items[0].Title != title {
			t.Fatalf("search %q = %+v", word, page.Items)
		}
	}

	// A second startup changes nothing.
	if nst, err = dst.notesSvc.Reconcile(ctx); err != nil || nst.Indexed != 0 || nst.CategoriesCreated != 0 {
		t.Fatalf("second notes reconcile = %+v, %v", nst, err)
	}
	if ast, err = dst.atts.Reconcile(ctx); err != nil || ast.Indexed != 0 {
		t.Fatalf("second attachments reconcile = %+v, %v", ast, err)
	}
}
