package notes

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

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
			name: "links outside the project or absolute are left alone",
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
	src, err := e.svc.CreateProject(ctx, e.user, "Source")
	if err != nil {
		t.Fatal(err)
	}
	dst, err := e.svc.CreateProject(ctx, e.user, "Target")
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
		ProjectID: src.ID, StoredName: "1-a.png", Name: "a.png", MimeType: "image/png", SizeBytes: 3, UploadedBy: &e.user, Now: 1,
	}); err != nil {
		t.Fatal(err)
	}
	body := "![a](_attachments/1-a.png) ![gone](_attachments/2-gone.png)"
	doc, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: src.ID}, Title: "Doc", Content: body})
	if err != nil {
		t.Fatal(err)
	}

	// Move into a folder of a collection (dir "api/v2"): links gain "../", no copies.
	moved, err := e.svc.UpdateDocument(ctx, e.user, doc.ID, doc.Version, UpdateInput{Location: atp(src.ID, e.coll(t, src, "api"), "v2"), Title: "Doc", Content: body})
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

	// Project move to the root: links lose "../", the existing file and its
	// row are copied, the missing one is skipped, the original stays.
	moved2, err := e.svc.UpdateDocument(ctx, e.user, doc.ID, moved.Version, UpdateInput{Location: atp(dst.ID, nil, ""), Title: "Doc", Content: moved.Content})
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
	row, err := e.d.Read.GetAttachmentByName(ctx, gen.GetAttachmentByNameParams{ProjectID: dst.ID, StoredName: "1-a.png"})
	if err != nil {
		t.Fatalf("copied row: %v", err)
	}
	if row.DocumentID == nil || *row.DocumentID != doc.ID || row.Name != "a.png" {
		t.Fatalf("copied row = %+v", row)
	}

	// Moving back reuses the existing files (no error, nothing overwritten).
	if _, err := e.svc.UpdateDocument(ctx, e.user, doc.ID, moved2.Version, UpdateInput{Location: atp(src.ID, nil, ""), Title: "Doc", Content: body}); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreVersionRebasesAttachments(t *testing.T) {
	e := newEnv(t)
	e.svc.opts.MaxVersionsPerDoc = 0 // keep all
	ctx := context.Background()
	src, err := e.svc.CreateProject(ctx, e.user, "Source")
	if err != nil {
		t.Fatal(err)
	}
	dst, err := e.svc.CreateProject(ctx, e.user, "Target")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(e.root, "source", AttachmentsDir)
	if err := os.MkdirAll(path, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "1-a.png"), []byte("png"), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.Write.CreateAttachment(ctx, gen.CreateAttachmentParams{
		ProjectID: src.ID, StoredName: "1-a.png", Name: "a.png", MimeType: "image/png", SizeBytes: 3, UploadedBy: &e.user, Now: 1,
	}); err != nil {
		t.Fatal(err)
	}

	// v1 links the attachment from the root of Source; v2 drops the link, so
	// the move to Target/api below copies nothing.
	body := "![a](_attachments/1-a.png)"
	doc, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: src.ID}, Title: "Doc", Content: body})
	if err != nil {
		t.Fatal(err)
	}
	rows, _, err := e.svc.ListVersions(ctx, doc.ID, "", 0)
	if err != nil || len(rows) != 1 {
		t.Fatalf("versions %v %v", rows, err)
	}
	v1 := rows[0].ID
	if v, _ := e.svc.GetVersion(ctx, doc.ID, v1); v.ProjectID == nil || *v.ProjectID != src.ID || v.Dir == nil || *v.Dir != "" {
		t.Fatalf("v1 location = %v %v", v.ProjectID, v.Dir)
	}
	e.tick(time.Second)
	doc, err = e.svc.UpdateDocument(ctx, e.user, doc.ID, doc.Version, UpdateInput{Title: "Doc", Content: "no links"})
	if err != nil {
		t.Fatal(err)
	}
	e.tick(time.Second)
	if doc, err = e.svc.MoveDocument(ctx, e.user, doc.ID, doc.Version, at(dst.ID, e.coll(t, dst, "api"), "")); err != nil {
		t.Fatal(err)
	}
	if e.exists(t, "target/_attachments/1-a.png") {
		t.Fatal("move copied an attachment the content doesn't link")
	}

	// Restoring v1 rebases its link to the folder and copies the file and row.
	e.tick(time.Second)
	restored, err := e.svc.RestoreVersion(ctx, e.user, doc.ID, v1, doc.Version)
	if err != nil {
		t.Fatal(err)
	}
	want := "![a](../_attachments/1-a.png)"
	if restored.Content != want {
		t.Fatalf("content = %q", restored.Content)
	}
	if c, ok := e.file(t, "target/_attachments/1-a.png"); !ok || c != "png" {
		t.Fatalf("copied file = %q, %v", c, ok)
	}
	if _, err := e.d.Read.GetAttachmentByName(ctx, gen.GetAttachmentByNameParams{ProjectID: dst.ID, StoredName: "1-a.png"}); err != nil {
		t.Fatalf("copied row: %v", err)
	}
	rows, _, _ = e.svc.ListVersions(ctx, doc.ID, "", 1)
	if v, _ := e.svc.GetVersion(ctx, doc.ID, rows[0].ID); v.Content != want || v.ProjectID == nil || *v.ProjectID != dst.ID || v.Dir == nil || *v.Dir != "api" {
		t.Fatalf("restore snapshot = %q %v %v", v.Content, v.ProjectID, v.Dir)
	}

	// A version from before migration 00009 (no location) is restored as written.
	if _, err := e.d.Writer().ExecContext(ctx, "UPDATE document_versions SET dir = NULL, project_id = NULL WHERE id = ?", v1); err != nil {
		t.Fatal(err)
	}
	e.tick(time.Second)
	legacy, err := e.svc.RestoreVersion(ctx, e.user, doc.ID, v1, restored.Version)
	if err != nil {
		t.Fatal(err)
	}
	if legacy.Content != body {
		t.Fatalf("legacy content = %q", legacy.Content)
	}

	// A deleted version project: the folder is still rebased, nothing copied.
	if _, err := e.d.Writer().ExecContext(ctx, "UPDATE document_versions SET dir = '', project_id = NULL WHERE id = ?", v1); err != nil {
		t.Fatal(err)
	}
	e.tick(time.Second)
	if _, err := e.svc.UpdateDocument(ctx, e.user, doc.ID, legacy.Version, UpdateInput{Title: "Doc", Content: "x"}); err != nil {
		t.Fatal(err)
	}
	again, err := e.svc.RestoreVersion(ctx, e.user, doc.ID, v1, legacy.Version+1)
	if err != nil {
		t.Fatal(err)
	}
	if again.Content != want {
		t.Fatalf("content = %q", again.Content)
	}
}
