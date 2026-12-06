package notes

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/vukilis/bedocu/internal/db/gen"
)

func TestRebaseAttachmentLinks(t *testing.T) {
	tests := []struct {
		name, in, from, to, want string
		names                    []string
	}{
		{
			name: "root to nested folder",
			in:   "![a](_attachments/1-a.png) and [b](_attachments/2-b.pdf)",
			from: "", to: "api/v2",
			want:  "![a](../../_attachments/1-a.png) and [b](../../_attachments/2-b.pdf)",
			names: []string{"1-a.png", "2-b.pdf"},
		},
		{
			name: "nested to root",
			in:   "![a](../../_attachments/1-a.png)\n",
			from: "api/v2", to: "",
			want:  "![a](_attachments/1-a.png)\n",
			names: []string{"1-a.png"},
		},
		{
			name: "same depth keeps text, still reports names",
			in:   "![a](../_attachments/1-a.png)",
			from: "api", to: "guides",
			want:  "![a](../_attachments/1-a.png)",
			names: []string{"1-a.png"},
		},
		{
			name: "angle brackets, title, fragment and ./ prefix",
			in:   `![a](<./_attachments/1-a.png> "t") [b](_attachments/2-b.pdf#page=2)`,
			from: "", to: "x",
			want:  `![a](<../_attachments/1-a.png> "t") [b](../_attachments/2-b.pdf#page=2)`,
			names: []string{"1-a.png", "2-b.pdf"},
		},
		{
			name: "reference definition",
			in:   "![a][img]\n\n[img]: ../_attachments/1-a.png \"t\"\n",
			from: "x", to: "",
			want:  "![a][img]\n\n[img]: _attachments/1-a.png \"t\"\n",
			names: []string{"1-a.png"},
		},
		{
			name: "fenced code is left alone",
			in:   "```md\n![a](_attachments/1-a.png)\n```\n![b](_attachments/2-b.png)\n",
			from: "", to: "x",
			want:  "```md\n![a](_attachments/1-a.png)\n```\n![b](../_attachments/2-b.png)\n",
			names: []string{"2-b.png"},
		},
		{
			name: "links outside the category or absolute are left alone",
			in:   "[a](../_attachments/1-a.png) [b](/_attachments/2.png) [c](https://x/_attachments/3.png) [d](_attachments/sub/4.png)",
			from: "", to: "x",
			want: "[a](../_attachments/1-a.png) [b](/_attachments/2.png) [c](https://x/_attachments/3.png) [d](_attachments/sub/4.png)",
		},
		{
			name: "duplicate links report the name once",
			in:   "![a](_attachments/1-a.png) ![a](_attachments/1-a.png)",
			from: "", to: "x",
			want:  "![a](../_attachments/1-a.png) ![a](../_attachments/1-a.png)",
			names: []string{"1-a.png"},
		},
		{
			name: "no attachments",
			in:   "plain [x](https://example.com)",
			from: "", to: "x",
			want: "plain [x](https://example.com)",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, names := RebaseAttachmentLinks(tt.in, tt.from, tt.to)
			if got != tt.want {
				t.Errorf("content\n got %q\nwant %q", got, tt.want)
			}
			if !slices.Equal(names, tt.names) {
				t.Errorf("names = %v, want %v", names, tt.names)
			}
		})
	}
}

func TestMoveDocumentRebasesAttachments(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	src, err := e.svc.CreateCategory(ctx, e.user, "Source")
	if err != nil {
		t.Fatal(err)
	}
	dst, err := e.svc.CreateCategory(ctx, e.user, "Target")
	if err != nil {
		t.Fatal(err)
	}
	// One attachment with a file and a row, one whose file is gone.
	path := filepath.Join(e.root, "source", AttachmentsDir)
	if err := os.MkdirAll(path, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "1-a.png"), []byte("png"), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.Write.CreateAttachment(ctx, gen.CreateAttachmentParams{
		CategoryID: src.ID, StoredName: "1-a.png", Name: "a.png", MimeType: "image/png", SizeBytes: 3, UploadedBy: &e.user, Now: 1,
	}); err != nil {
		t.Fatal(err)
	}
	body := "![a](_attachments/1-a.png) ![gone](_attachments/2-gone.png)"
	doc, err := e.svc.CreateDocument(ctx, e.user, CreateInput{CategoryID: src.ID, Title: "Doc", Content: body})
	if err != nil {
		t.Fatal(err)
	}

	// Folder move within the category: links gain "../", no copies.
	moved, err := e.svc.UpdateDocument(ctx, e.user, doc.ID, doc.Version, UpdateInput{CategoryID: src.ID, Folder: strPtr("api/v2"), Title: "Doc", Content: body})
	if err != nil {
		t.Fatal(err)
	}
	want := "![a](../../_attachments/1-a.png) ![gone](../../_attachments/2-gone.png)"
	if moved.Content != want {
		t.Fatalf("content = %q", moved.Content)
	}
	if c, _ := e.file(t, moved.Path); c != want {
		t.Fatalf("file = %q", c)
	}

	// Category move to the root: links lose "../", the existing file and its
	// row are copied, the missing one is skipped, the original stays.
	moved2, err := e.svc.UpdateDocument(ctx, e.user, doc.ID, moved.Version, UpdateInput{CategoryID: dst.ID, Folder: strPtr(""), Title: "Doc", Content: moved.Content})
	if err != nil {
		t.Fatal(err)
	}
	if moved2.Content != body {
		t.Fatalf("content = %q", moved2.Content)
	}
	if c, ok := e.file(t, "target/_attachments/1-a.png"); !ok || c != "png" {
		t.Fatalf("copied file = %q, %v", c, ok)
	}
	if e.exists(t, "target/_attachments/2-gone.png") {
		t.Fatal("missing attachment was created")
	}
	if !e.exists(t, "source/_attachments/1-a.png") {
		t.Fatal("original attachment removed")
	}
	row, err := e.d.Read.GetAttachmentByName(ctx, gen.GetAttachmentByNameParams{CategoryID: dst.ID, StoredName: "1-a.png"})
	if err != nil {
		t.Fatalf("copied row: %v", err)
	}
	if row.DocumentID == nil || *row.DocumentID != doc.ID || row.Name != "a.png" {
		t.Fatalf("copied row = %+v", row)
	}

	// Moving back reuses the existing files (no error, nothing overwritten).
	if _, err := e.svc.UpdateDocument(ctx, e.user, doc.ID, moved2.Version, UpdateInput{CategoryID: src.ID, Title: "Doc", Content: body}); err != nil {
		t.Fatal(err)
	}
}
