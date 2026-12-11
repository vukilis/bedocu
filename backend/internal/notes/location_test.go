package notes

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/db/gen"
)

// coll creates collection slug in project p (row and directory) and returns its id.
func (e *env) coll(t testing.TB, p gen.Project, slug string) *int64 {
	t.Helper()
	c, err := e.svc.insertCollection(context.Background(), p, newCollection{name: CollectionNameFromSlug(slug), dedup: true, slug: slug})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(e.root, p.Slug, slug), 0o750); err != nil {
		t.Fatal(err)
	}
	return &c.ID
}

// collBySlug returns the id of collection slug in project projectID.
func (e *env) collBySlug(t testing.TB, projectID int64, slug string) *int64 {
	t.Helper()
	c, err := e.d.Read.GetCollectionBySlug(context.Background(), gen.GetCollectionBySlugParams{ProjectID: projectID, Slug: slug})
	if err != nil {
		t.Fatal(err)
	}
	return &c.ID
}

func at(projectID int64, collectionID *int64, folder string) Location {
	return Location{ProjectID: projectID, CollectionID: collectionID, Folder: folder}
}

func atp(projectID int64, collectionID *int64, folder string) *Location {
	l := at(projectID, collectionID, folder)
	return &l
}

// attach gives project p an attachment file and row named name.
func (e *env) attach(t *testing.T, p gen.Project, name string) {
	t.Helper()
	dir := filepath.Join(e.root, p.Slug, AttachmentsDir)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("png"), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.Write.CreateAttachment(context.Background(), gen.CreateAttachmentParams{
		ProjectID: p.ID, StoredName: name, Name: name, MimeType: "image/png", SizeBytes: 3, UploadedBy: &e.user, Now: 1,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestJoinDirAndPaths(t *testing.T) {
	tests := []struct {
		coll, folder, dir string
	}{
		{"", "", ""},
		{"api", "", "api"},
		{"api", "v2/x", "api/v2/x"},
	}
	for _, tt := range tests {
		if got := JoinDir(tt.coll, tt.folder); got != tt.dir {
			t.Errorf("JoinDir(%q, %q) = %q, want %q", tt.coll, tt.folder, got, tt.dir)
		}
	}
	// A collection plus MaxFolderDepth folders fits; one more does not.
	deep := "c/1/2/3/4/5/6/7/8"
	if rel, err := DocumentRel("p", deep, "x"); err != nil || rel != "p/"+deep+"/x.md" {
		t.Errorf("DocumentRel deep = %q, %v", rel, err)
	}
	if _, err := DocumentRel("p", deep+"/9", "x"); !errors.Is(err, ErrUnsafePath) {
		t.Errorf("DocumentRel too deep: err = %v", err)
	}
	if rel, err := ArchiveRel("p", "c/f", "x"); err != nil || rel != ".archive/p/c/f/x.md" {
		t.Errorf("ArchiveRel = %q, %v", rel, err)
	}
	if got := CollectionNameFromSlug("api-docs-2"); got != "Api docs 2" {
		t.Errorf("CollectionNameFromSlug = %q", got)
	}
}

// TestDocumentLocations: create, update and move at the project root, a
// collection root and in a folder; attachment links follow the depth.
func TestDocumentLocations(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	proj, err := e.svc.CreateProject(ctx, e.user, "Proj")
	if err != nil {
		t.Fatal(err)
	}
	other, err := e.svc.CreateProject(ctx, e.user, "Other")
	if err != nil {
		t.Fatal(err)
	}
	guide, foreign := e.coll(t, proj, "guide"), e.coll(t, other, "misc")
	e.attach(t, proj, "1-a.png")

	// The same title at the project root and at a collection root keeps its slug.
	for _, loc := range []Location{at(proj.ID, nil, ""), at(proj.ID, guide, "")} {
		d, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: loc, Title: "Plan", Content: "x"})
		if err != nil || d.Slug != "plan" {
			t.Fatalf("create at %+v: %q, %v", loc, d.Slug, err)
		}
	}

	// Invalid locations, on create and on move.
	invalid := []struct {
		name string
		loc  Location
		want error
	}{
		{"folder without collection", at(proj.ID, nil, "x"), ErrInvalidLocation},
		{"collection of another project", at(proj.ID, foreign, ""), ErrInvalidLocation},
		{"unknown collection", at(proj.ID, new(int64(999)), ""), ErrInvalidLocation},
		{"unknown project", at(999, nil, ""), ErrNotFound},
	}
	doc, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: at(proj.ID, nil, ""), Title: "Doc", Content: "![a](_attachments/1-a.png)"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range invalid {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: tt.loc, Title: "x"}); !errors.Is(err, tt.want) {
				t.Errorf("create: err = %v, want %v", err, tt.want)
			}
			if _, err := e.svc.MoveDocument(ctx, e.user, doc.ID, doc.Version, tt.loc); !errors.Is(err, tt.want) {
				t.Errorf("move: err = %v, want %v", err, tt.want)
			}
		})
	}

	// One note walks through every level; its attachment link follows.
	steps := []struct {
		name               string
		loc                Location
		dir, path, content string
	}{
		{"collection root", at(proj.ID, guide, ""), "guide", "proj/guide/doc.md", "![a](../_attachments/1-a.png)"},
		{"folder", at(proj.ID, guide, " A / B "), "guide/a/b", "proj/guide/a/b/doc.md", "![a](../../../_attachments/1-a.png)"},
		{"same depth, other folder", at(proj.ID, guide, "c/d"), "guide/c/d", "proj/guide/c/d/doc.md", "![a](../../../_attachments/1-a.png)"},
		{"project root", at(proj.ID, nil, ""), "", "proj/doc.md", "![a](_attachments/1-a.png)"},
		{"other project's collection", at(other.ID, foreign, "f"), "misc/f", "other/misc/f/doc.md", "![a](../../_attachments/1-a.png)"},
	}
	for _, st := range steps {
		moved, err := e.svc.MoveDocument(ctx, e.user, doc.ID, doc.Version, st.loc)
		if err != nil {
			t.Fatalf("%s: %v", st.name, err)
		}
		if moved.Dir != st.dir || moved.Path != st.path || moved.Content != st.content || !sameID(moved.CollectionID, st.loc.CollectionID) {
			t.Fatalf("%s: dir %q path %q content %q", st.name, moved.Dir, moved.Path, moved.Content)
		}
		if c, _ := e.file(t, st.path); c != st.content {
			t.Fatalf("%s: file = %q", st.name, c)
		}
		if e.exists(t, doc.Path) {
			t.Fatalf("%s: old file %s still there", st.name, doc.Path)
		}
		doc = moved
	}
	// The cross-project move copied the attachment; emptied folders are gone,
	// collection directories stay.
	if !e.exists(t, "other/_attachments/1-a.png") {
		t.Fatal("attachment not copied to the other project")
	}
	if e.exists(t, "proj/guide/a") || e.exists(t, "proj/guide/c") || !e.exists(t, "proj/guide") {
		t.Fatal("folders not pruned, or the collection directory was")
	}

	// An update with a location moves too; without one it stays.
	upd, err := e.svc.UpdateDocument(ctx, e.user, doc.ID, doc.Version, UpdateInput{Location: atp(proj.ID, guide, "z"), Title: "Doc 2", Content: doc.Content})
	if err != nil {
		t.Fatal(err)
	}
	if upd.Path != "proj/guide/z/doc-2.md" || upd.Content != "![a](../../_attachments/1-a.png)" {
		t.Fatalf("update with location = %q %q", upd.Path, upd.Content)
	}
	upd, err = e.svc.UpdateDocument(ctx, e.user, doc.ID, upd.Version, UpdateInput{Title: "Doc 2", Content: upd.Content + "!"})
	if err != nil || upd.Path != "proj/guide/z/doc-2.md" {
		t.Fatalf("update without location = %q, %v", upd.Path, err)
	}
}

// TestArchiveRestoreInFolder: archive keeps the collection and folder;
// restore puts the note back there, with a suffix when the slug was taken.
func TestArchiveRestoreInFolder(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	proj, err := e.svc.CreateProject(ctx, e.user, "Proj")
	if err != nil {
		t.Fatal(err)
	}
	guide := e.coll(t, proj, "guide")
	doc, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: at(proj.ID, guide, "a/b"), Title: "Note", Content: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.ArchiveDocument(ctx, e.user, doc.ID); err != nil {
		t.Fatal(err)
	}
	if !e.exists(t, ".archive/proj/guide/a/b/note.md") || e.exists(t, "proj/guide/a") || !e.exists(t, "proj/guide") {
		t.Fatal("archive path wrong, folder not pruned, or the collection directory was")
	}
	rows, _, err := e.svc.ListArchived(ctx, ArchiveFilter{UserID: e.user})
	if err != nil || len(rows) != 1 || rows[0].Dir != "guide/a/b" || rows[0].CollectionName != "Guide" || !sameID(rows[0].CollectionID, guide) {
		t.Fatalf("archive list = %+v, %v", rows, err)
	}

	// The slug was taken meanwhile: restore suffixes it.
	if _, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: at(proj.ID, guide, "a/b"), Title: "Note", Content: "y"}); err != nil {
		t.Fatal(err)
	}
	restored, err := e.svc.RestoreDocument(ctx, e.user, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Path != "proj/guide/a/b/note-2.md" || restored.Folder != "a/b" || !sameID(restored.CollectionID, guide) || restored.Content != "x" {
		t.Fatalf("restored = %q %q %q", restored.Path, restored.Folder, restored.Content)
	}
	if e.exists(t, ".archive/proj/guide") {
		t.Fatal("emptied archive folders left behind")
	}
}

// TestRestoreVersionAcrossLevels: a version written at one level is restored
// at another with its attachment links rebased by depth.
func TestRestoreVersionAcrossLevels(t *testing.T) {
	e := newEnv(t)
	e.svc.opts.MaxVersionsPerDoc = 0
	ctx := context.Background()
	proj, err := e.svc.CreateProject(ctx, e.user, "Proj")
	if err != nil {
		t.Fatal(err)
	}
	guide := e.coll(t, proj, "guide")
	e.attach(t, proj, "1-a.png")
	doc, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: at(proj.ID, nil, ""), Title: "Doc", Content: "![a](_attachments/1-a.png)"})
	if err != nil {
		t.Fatal(err)
	}
	vs, _, err := e.svc.ListVersions(ctx, doc.ID, "", 0)
	if err != nil || len(vs) != 1 {
		t.Fatalf("versions = %v, %v", vs, err)
	}
	rootVersion := vs[0].ID

	// Edit in a folder: that version records dir "guide/f".
	e.tick(time.Second)
	if doc, err = e.svc.UpdateDocument(ctx, e.user, doc.ID, doc.Version, UpdateInput{
		Location: atp(proj.ID, guide, "f"), Title: "Doc", Content: "![b](../../_attachments/1-a.png) folder",
	}); err != nil {
		t.Fatal(err)
	}
	vs, _, _ = e.svc.ListVersions(ctx, doc.ID, "", 1)
	folderVersion := vs[0].ID
	if v, _ := e.svc.GetVersion(ctx, doc.ID, folderVersion); v.Dir == nil || *v.Dir != "guide/f" {
		t.Fatalf("folder version dir = %v", v.Dir)
	}

	steps := []struct {
		name    string
		version int64
		move    *Location // before the restore
		want    string
	}{
		{"root version into a folder", rootVersion, nil, "![a](../../_attachments/1-a.png)"},
		{"folder version at a collection root", folderVersion, atp(proj.ID, guide, ""), "![b](../_attachments/1-a.png) folder"},
		{"folder version at the project root", folderVersion, atp(proj.ID, nil, ""), "![b](_attachments/1-a.png) folder"},
	}
	for _, st := range steps {
		e.tick(time.Second)
		if st.move != nil {
			if doc, err = e.svc.MoveDocument(ctx, e.user, doc.ID, doc.Version, *st.move); err != nil {
				t.Fatalf("%s: move: %v", st.name, err)
			}
		}
		e.tick(time.Second)
		if doc, err = e.svc.RestoreVersion(ctx, e.user, doc.ID, st.version, doc.Version); err != nil {
			t.Fatalf("%s: %v", st.name, err)
		}
		if doc.Content != st.want {
			t.Fatalf("%s: content = %q, want %q", st.name, doc.Content, st.want)
		}
	}
}
