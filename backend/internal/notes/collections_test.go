package notes

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/locks"
)

func (e *env) project(t *testing.T, name string) gen.Project {
	t.Helper()
	p, err := e.svc.CreateProject(context.Background(), e.user, name)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (e *env) doc(t *testing.T, loc Location, title, content string) Document {
	t.Helper()
	d, err := e.svc.CreateDocument(context.Background(), e.user, CreateInput{Location: loc, Title: title, Content: content})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func (e *env) mustFile(t *testing.T, rel string) string {
	t.Helper()
	c, ok := e.file(t, rel)
	if !ok {
		t.Fatalf("file %s is missing", rel)
	}
	return c
}

func TestCreateCollection(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	p := e.project(t, "Backend")
	if _, err := e.svc.CreateCollection(ctx, e.user, p.ID, "API"); err != nil {
		t.Fatal(err)
	}
	// An untracked directory takes the slug too.
	if err := os.MkdirAll(filepath.Join(e.root, p.Slug, "guides"), 0o750); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name     string
		input    string
		wantSlug string
		wantErr  error
		invalid  bool
	}{
		{name: "new", input: " Reference ", wantSlug: "reference"},
		{name: "name taken, case-insensitive", input: "api", wantErr: ErrCollectionNameTaken},
		{name: "slug taken by another name", input: "API!", wantSlug: "api-2"},
		{name: "slug taken by a directory", input: "Guides", wantSlug: "guides-2"},
		{name: "empty", input: "  ", invalid: true},
		{name: "too long", input: strings.Repeat("x", MaxCollectionNameLen+1), invalid: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := e.svc.CreateCollection(ctx, e.user, p.ID, tt.input)
			var inv *InvalidError
			switch {
			case tt.invalid:
				if !errors.As(err, &inv) {
					t.Fatalf("err = %v, want InvalidError", err)
				}
				return
			case tt.wantErr != nil:
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				return
			case err != nil:
				t.Fatal(err)
			}
			if c.Slug != tt.wantSlug || c.Name != strings.TrimSpace(tt.input) {
				t.Fatalf("slug/name = %q / %q, want %q", c.Slug, c.Name, tt.wantSlug)
			}
			if !e.exists(t, p.Slug+"/"+c.Slug) {
				t.Fatal("collection directory not created")
			}
		})
	}

	if _, err := e.svc.CreateCollection(ctx, e.user, 9999, "X"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown project: err = %v", err)
	}
	cs, err := e.svc.ListCollections(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range cs {
		names = append(names, c.Name)
	}
	if got := strings.Join(names, ","); got != "API,Reference,API!,Guides" {
		t.Fatalf("list = %s", got)
	}
}

func TestRenameCollection(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	p := e.project(t, "Backend")
	c, err := e.svc.CreateCollection(ctx, e.user, p.ID, "API")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.CreateCollection(ctx, e.user, p.ID, "Guides"); err != nil {
		t.Fatal(err)
	}
	root := e.doc(t, at(p.ID, &c.ID, ""), "Overview", "o")
	deep := e.doc(t, at(p.ID, &c.ID, "v2"), "Auth", "[up](../overview.md)")
	old := e.doc(t, at(p.ID, &c.ID, ""), "Old", "x")
	if err := e.svc.ArchiveDocument(ctx, e.user, old.ID); err != nil {
		t.Fatal(err)
	}
	index := e.doc(t, at(p.ID, nil, ""), "Index", "[auth](api/v2/auth.md)")

	// Name rules.
	if _, err := e.svc.RenameCollection(ctx, e.user, c.ID, "guides"); !errors.Is(err, ErrCollectionNameTaken) {
		t.Fatalf("taken: err = %v", err)
	}
	if _, err := e.svc.RenameCollection(ctx, e.user, 9999, "X"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown: err = %v", err)
	}
	// Same slug: only the name changes.
	same, err := e.svc.RenameCollection(ctx, e.user, c.ID, "Api")
	if err != nil || same.Slug != "api" || same.Name != "Api" {
		t.Fatalf("same slug: %+v, %v", same, err)
	}

	got, err := e.svc.RenameCollection(ctx, e.user, c.ID, "Reference")
	if err != nil {
		t.Fatal(err)
	}
	if got.Slug != "reference" || got.Name != "Reference" {
		t.Fatalf("renamed = %+v", got)
	}
	if e.exists(t, "backend/api") || e.exists(t, ".archive/backend/api") {
		t.Fatal("old directories still there")
	}

	for _, tt := range []struct {
		id      int64
		path    string
		version int64
	}{
		{root.ID, "backend/reference/overview.md", root.Version},
		{deep.ID, "backend/reference/v2/auth.md", deep.Version},
	} {
		d, err := e.svc.GetDocument(ctx, tt.id)
		if err != nil {
			t.Fatal(err)
		}
		if d.Path != tt.path || d.Version != tt.version || d.Missing {
			t.Fatalf("doc %d: path %q v%d missing %v", tt.id, d.Path, d.Version, d.Missing)
		}
	}
	if e.mustFile(t, "backend/reference/v2/auth.md") != "[up](../overview.md)" {
		t.Fatal("link inside the collection changed")
	}
	arch, err := e.svc.ArchivedDocumentMeta(ctx, old.ID)
	if err != nil {
		t.Fatal(err)
	}
	if arch.Path != ".archive/backend/reference/old.md" || !e.exists(t, arch.Path) {
		t.Fatalf("archived path = %q", arch.Path)
	}
	if _, err := e.svc.RestoreDocument(ctx, e.user, old.ID); err != nil {
		t.Fatal(err)
	}
	if !e.exists(t, "backend/reference/old.md") {
		t.Fatal("restore did not land in the renamed collection")
	}

	// The old path still resolves; the backlink followed and the linking
	// note's file was rewritten.
	if id, _, err := e.svc.ResolvePath(ctx, "backend", "api/v2", "auth"); err != nil || id != deep.ID {
		t.Fatalf("resolve old path = %d, %v", id, err)
	}
	bl, err := e.svc.Backlinks(ctx, deep.ID, e.user, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(bl) != 1 || bl[0].ID != index.ID {
		t.Fatalf("backlinks = %+v", bl)
	}
	if c := e.mustFile(t, index.Path); c != "[auth](reference/v2/auth.md)" {
		t.Fatalf("index content = %q", c)
	}
	if d, err := e.svc.GetDocument(ctx, index.ID); err != nil || d.Version != index.Version {
		t.Fatalf("index version bumped: %v", err)
	}
}

func TestMoveCollection(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	a := e.project(t, "Alpha")
	b := e.project(t, "Beta")
	e.attach(t, a, "u1-img.png")
	c, err := e.svc.CreateCollection(ctx, e.user, a.ID, "Docs")
	if err != nil {
		t.Fatal(err)
	}
	// Beta has the slug "docs" under another name: the move suffixes it.
	if _, err := e.svc.CreateCollection(ctx, e.user, b.ID, "Docs!"); err != nil {
		t.Fatal(err)
	}
	home := e.doc(t, at(a.ID, nil, ""), "Home", "[n](docs/sub/note.md)")
	noteContent := "![i](../../_attachments/u1-img.png) [home](../../home.md) [s](sib.md)"
	note := e.doc(t, at(a.ID, &c.ID, "sub"), "Note", noteContent)
	sib := e.doc(t, at(a.ID, &c.ID, "sub"), "Sib", "s")
	gone := e.doc(t, at(a.ID, &c.ID, ""), "Gone", "g")
	if err := e.svc.ArchiveDocument(ctx, e.user, gone.ID); err != nil {
		t.Fatal(err)
	}

	// Locked by another user: refused, nothing changes.
	held := locks.Lock{Token: "t", UserID: e.admin, Username: "admin"}
	_, err = e.svc.MoveCollection(ctx, e.user, c.ID, b.ID, func(id int64) (locks.Lock, bool) { return held, id != sib.ID })
	var le *LockedError
	if !errors.As(err, &le) || le.DocumentID != sib.ID || le.Lock.Username != "admin" {
		t.Fatalf("locked: err = %v", err)
	}
	if !e.exists(t, "alpha/docs/sub/sib.md") || e.exists(t, "beta/_attachments/u1-img.png") {
		t.Fatal("refused move changed files")
	}

	// A name the target already has is refused.
	if _, err := e.svc.CreateCollection(ctx, e.user, b.ID, "Other"); err != nil {
		t.Fatal(err)
	}
	other, err := e.svc.CreateCollection(ctx, e.user, a.ID, "other")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.MoveCollection(ctx, e.user, other.ID, b.ID, nil); !errors.Is(err, ErrCollectionNameTaken) {
		t.Fatalf("name taken: err = %v", err)
	}

	always := func(int64) (locks.Lock, bool) { return locks.Lock{}, true }
	got, err := e.svc.MoveCollection(ctx, e.user, c.ID, b.ID, always)
	if err != nil {
		t.Fatal(err)
	}
	if got.ProjectID != b.ID || got.Slug != "docs-2" {
		t.Fatalf("moved = %+v", got)
	}
	if e.exists(t, "alpha/docs") || e.exists(t, ".archive/alpha/docs") {
		t.Fatal("old directories still there")
	}

	moved, err := e.svc.GetDocument(ctx, note.ID)
	if err != nil {
		t.Fatal(err)
	}
	if moved.ProjectID != b.ID || moved.Path != "beta/docs-2/sub/note.md" || moved.Version != note.Version+1 {
		t.Fatalf("note: project %d path %q v%d", moved.ProjectID, moved.Path, moved.Version)
	}
	want := "![i](../../_attachments/u1-img.png) [home](../../../alpha/home.md) [s](sib.md)"
	if moved.Content != want {
		t.Fatalf("note content = %q", moved.Content)
	}
	if moved.ContentHash != hashContent([]byte(want)) {
		t.Fatal("content hash not updated")
	}
	if !e.exists(t, "beta/_attachments/u1-img.png") || !e.exists(t, "alpha/_attachments/u1-img.png") {
		t.Fatal("attachment not copied (or original removed)")
	}
	if _, err := e.d.Read.GetAttachmentByName(ctx, gen.GetAttachmentByNameParams{ProjectID: b.ID, StoredName: "u1-img.png"}); err != nil {
		t.Fatalf("attachment row in target: %v", err)
	}
	arch, err := e.svc.ArchivedDocumentMeta(ctx, gone.ID)
	if err != nil {
		t.Fatal(err)
	}
	if arch.ProjectID != b.ID || arch.Path != ".archive/beta/docs-2/gone.md" || arch.Version != gone.Version {
		t.Fatalf("archived: project %d path %q v%d", arch.ProjectID, arch.Path, arch.Version)
	}
	if c := e.mustFile(t, home.Path); c != "[n](../beta/docs-2/sub/note.md)" {
		t.Fatalf("home content = %q", c)
	}
	bl, err := e.svc.Backlinks(ctx, note.ID, e.user, true)
	if err != nil || len(bl) != 1 || bl[0].ID != home.ID {
		t.Fatalf("backlinks = %+v, %v", bl, err)
	}
	if id, _, err := e.svc.ResolvePath(ctx, "alpha", "docs/sub", "note"); err != nil || id != note.ID {
		t.Fatalf("resolve old path = %d, %v", id, err)
	}

	// Moving to its own project is a no-op.
	if same, err := e.svc.MoveCollection(ctx, e.user, c.ID, b.ID, nil); err != nil || same.Slug != "docs-2" {
		t.Fatalf("same project: %+v, %v", same, err)
	}
}

func TestDeleteCollection(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	p := e.project(t, "Backend")
	mk := func(name string) gen.Collection {
		c, err := e.svc.CreateCollection(ctx, e.user, p.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	empty := mk("Empty")
	if err := os.MkdirAll(filepath.Join(e.root, "backend", "empty", "a", "b"), 0o750); err != nil {
		t.Fatal(err)
	}
	active := mk("Active")
	e.doc(t, at(p.ID, &active.ID, "f"), "N", "n")
	archived := mk("Archived")
	d := e.doc(t, at(p.ID, &archived.ID, ""), "N", "n")
	if err := e.svc.ArchiveDocument(ctx, e.user, d.ID); err != nil {
		t.Fatal(err)
	}
	untracked := mk("Untracked")
	writeFile(t, filepath.Join(e.root, "backend", "untracked", "x.txt"), "x")

	tests := []struct {
		name    string
		id      int64
		wantErr error
	}{
		{"empty with empty folders", empty.ID, nil},
		{"active note", active.ID, ErrCollectionNotEmpty},
		{"archived note counts", archived.ID, ErrCollectionNotEmpty},
		{"untracked file", untracked.ID, ErrCollectionNotEmpty},
		{"unknown", 9999, ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := e.svc.DeleteCollection(ctx, e.user, tt.id); !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
		})
	}
	if e.exists(t, "backend/empty") {
		t.Fatal("empty collection dir still there")
	}
	if _, err := e.svc.CollectionMeta(ctx, empty.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("row still there: %v", err)
	}
	if _, err := e.svc.CollectionMeta(ctx, archived.ID); err != nil {
		t.Fatalf("non-empty collection deleted: %v", err)
	}
}
