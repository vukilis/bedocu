package attachments

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/vukilis/bedocu/internal/notes"
)

// TestReconcile: untracked files in _attachments/ get rows when an upload
// with that name would be valid; everything else stays without a row.
func TestReconcile(t *testing.T) {
	svc, ns, root, uid := newTestService(t, 1024)
	ctx := context.Background()
	cat, err := ns.CreateCategory(ctx, uid, "Pics")
	if err != nil {
		t.Fatal(err)
	}
	uploaded, err := svc.Upload(ctx, UploadInput{CategoryID: cat.ID, UserID: uid, Name: "a.png", Body: bytes.NewReader(pngHeader)})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, cat.Slug, notes.AttachmentsDir)
	png := append(append([]byte{}, pngHeader...), 1, 2, 3)
	files := map[string][]byte{
		"0b5e3c1e-58a4-4c55-9a27-0123456789ab-diagram.png": png, // indexed, uuid prefix dropped from the name
		"notes.txt":    []byte("plain text"),            // indexed
		"Bad Name.png": png,                             // not link-safe
		".hidden.png":  png,                             // dotfile: ignored, not counted
		"page.html":    []byte("<!doctype html><p>x"),   // type not allowed
		"empty.txt":    {},                              // empty
		"big.txt":      bytes.Repeat([]byte("a"), 2048), // over MaxBytes
	}
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}

	st, err := svc.Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Indexed != 2 || st.Skipped != 4 {
		t.Fatalf("stats = %+v", st)
	}
	row, f, err := svc.Open(ctx, cat.ID, "0b5e3c1e-58a4-4c55-9a27-0123456789ab-diagram.png")
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if row.Name != "diagram.png" || row.MimeType != "image/png" || row.SizeBytes != int64(len(png)) || row.UploadedBy != nil {
		t.Fatalf("row = %+v", row)
	}
	if row, f, err = svc.Open(ctx, cat.ID, "notes.txt"); err != nil || row.MimeType != "text/plain" {
		t.Fatalf("notes.txt: %+v %v", row, err)
	}
	_ = f.Close()
	if got, _, err := svc.Open(ctx, cat.ID, uploaded.StoredName); err != nil || got.ID != uploaded.ID {
		t.Fatalf("tracked upload changed: %+v %v", got, err)
	}

	if st, err = svc.Reconcile(ctx); err != nil || st.Indexed != 0 || st.Skipped != 4 {
		t.Fatalf("second run = %+v %v", st, err)
	}
}
