package attachments

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/notes"
)

// pngHeader is enough for http.DetectContentType to say image/png.
var pngHeader = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")

func newTestService(t *testing.T, maxBytes int64) (*Service, *notes.Service, string, int64) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	d, err := db.Open(ctx, filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	root := filepath.Join(dir, "notes")
	st, err := notes.OpenStore(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	u, err := d.Write.CreateUser(ctx, gen.CreateUserParams{Username: "alice", PasswordHash: "x", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.DiscardHandler)
	ns := notes.NewService(d, st, notes.Options{Logger: logger})

	// A leftover staged upload is removed on start.
	if err := os.MkdirAll(filepath.Join(root, notes.UploadsDir), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, notes.UploadsDir, "stale"), []byte("x"), 0o640); err != nil {
		t.Fatal(err)
	}
	svc, err := NewService(d, ns, Options{
		MaxBytes: maxBytes, AllowedTypes: []string{"image/png", "text/plain"}, Logger: logger,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, notes.UploadsDir, "stale")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale upload not cleaned: %v", err)
	}
	return svc, ns, root, u.ID
}

func TestUploadAndOpen(t *testing.T) {
	svc, ns, root, uid := newTestService(t, 1024)
	ctx := context.Background()
	cat, err := ns.CreateCategory(ctx, uid, "Pics")
	if err != nil {
		t.Fatal(err)
	}
	body := append(append([]byte{}, pngHeader...), bytes.Repeat([]byte{0}, 100)...)

	row, err := svc.Upload(ctx, UploadInput{
		CategoryID: cat.ID, UserID: uid, Name: `C:\tmp\My Screen Shot.HTML`, Body: bytes.NewReader(body),
	})
	if err != nil {
		t.Fatal(err)
	}
	if row.MimeType != "image/png" || row.SizeBytes != int64(len(body)) || row.Name != "My Screen Shot.HTML" {
		t.Fatalf("row %+v", row)
	}
	// The extension follows the sniffed type, never the claimed name.
	if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}-my-screen-shot\.png$`).MatchString(row.StoredName) {
		t.Fatalf("stored name %q", row.StoredName)
	}
	onDisk, err := os.ReadFile(filepath.Join(root, cat.Slug, notes.AttachmentsDir, row.StoredName))
	if err != nil || !bytes.Equal(onDisk, body) {
		t.Fatalf("file on disk: %v", err)
	}

	got, f, err := svc.Open(ctx, cat.ID, row.StoredName)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(f)
	_ = f.Close()
	if got.ID != row.ID || !bytes.Equal(b, body) {
		t.Fatal("open returned other content")
	}
	if _, _, err := svc.Open(ctx, cat.ID, "nope.png"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if _, _, err := svc.Open(ctx, cat.ID+1, row.StoredName); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other category: %v", err)
	}

	// A category with attachments cannot be deleted.
	if err := ns.DeleteCategory(ctx, cat.ID); !errors.Is(err, notes.ErrNotEmpty) {
		t.Fatalf("delete category with attachment: %v", err)
	}
}

func TestUploadRejects(t *testing.T) {
	svc, ns, root, uid := newTestService(t, 64)
	ctx := context.Background()
	cat, err := ns.CreateCategory(ctx, uid, "Docs")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		body []byte
		want error
	}{
		{"empty", nil, ErrEmpty},
		{"html is not allowed", []byte("<!DOCTYPE html><script>alert(1)</script>"), ErrTypeNotAllowed},
		{"svg is not an image", []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"/>`), ErrTypeNotAllowed},
		{"too large", []byte(strings.Repeat("a", 65)), ErrTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := svc.Upload(ctx, UploadInput{CategoryID: cat.ID, UserID: uid, Name: "x", Body: bytes.NewReader(tt.body)})
			if !errors.Is(err, tt.want) {
				t.Fatalf("err %v, want %v", err, tt.want)
			}
		})
	}
	// Exactly at the limit is fine; text keeps a .txt extension.
	row, err := svc.Upload(ctx, UploadInput{CategoryID: cat.ID, UserID: uid, Name: "notes", Body: strings.NewReader(strings.Repeat("a", 64))})
	if err != nil || !strings.HasSuffix(row.StoredName, "-notes.txt") {
		t.Fatalf("at limit: %+v %v", row, err)
	}
	if _, err := svc.Upload(ctx, UploadInput{CategoryID: cat.ID + 99, UserID: uid, Name: "x", Body: strings.NewReader("hello")}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown category: %v", err)
	}
	// Nothing staged is left behind.
	entries, _ := os.ReadDir(filepath.Join(root, notes.UploadsDir))
	if len(entries) != 0 {
		t.Fatalf("staged files left: %d", len(entries))
	}
}

func TestStoredSuffix(t *testing.T) {
	tests := []struct{ name, mime, want string }{
		{"Photo.JPEG", "image/jpeg", "photo.jpg"},
		{"Ćevapi plan.pdf", "application/pdf", "cevapi-plan.pdf"},
		{"archive.tar.gz", "application/x-gzip", "archive-tar.gz"},
		{"...", "text/plain", "file.txt"},
		{"noext", "application/octet-stream", "noext"},
	}
	for _, tt := range tests {
		if got := storedSuffix(tt.name, tt.mime); got != tt.want {
			t.Errorf("storedSuffix(%q, %q) = %q, want %q", tt.name, tt.mime, got, tt.want)
		}
	}
	if got := displayName("a/b/\x00evil\n.png"); got != "evil.png" {
		t.Errorf("displayName = %q", got)
	}
}
