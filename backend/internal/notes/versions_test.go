package notes

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/locks"
)

func TestVersionHistory(t *testing.T) {
	e := newEnv(t)
	e.svc.opts.MaxVersionsPerDoc = 0 // keep all
	ctx := context.Background()
	cat, err := e.svc.CreateProject(ctx, e.user, "History")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: cat.ID}, Title: "Doc", Content: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 2; i <= 5; i++ {
		e.tick(time.Second)
		if doc, err = e.svc.UpdateDocument(ctx, e.user, doc.ID, doc.Version, UpdateInput{
			Title: "Doc", Content: fmt.Sprintf("v%d", i),
		}); err != nil {
			t.Fatal(err)
		}
	}

	// Paginate newest first, two per page.
	var got []int64
	cursor := ""
	for range 10 {
		rows, next, err := e.svc.ListVersions(ctx, doc.ID, cursor, 2)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			got = append(got, r.Version)
			if r.CreatedByUsername != "alice" || r.SizeBytes != 2 {
				t.Fatalf("row %+v", r)
			}
		}
		if next == "" {
			break
		}
		cursor = next
	}
	if fmt.Sprint(got) != "[5 4 3 2 1]" {
		t.Fatalf("versions %v", got)
	}
	if _, _, err := e.svc.ListVersions(ctx, doc.ID, "%%%", 2); err == nil {
		t.Fatal("bad cursor accepted")
	}

	rows, _, err := e.svc.ListVersions(ctx, doc.ID, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	oldest := rows[len(rows)-1]
	v, err := e.svc.GetVersion(ctx, doc.ID, oldest.ID)
	if err != nil || v.Content != "v1" {
		t.Fatalf("get version: %+v %v", v, err)
	}
	// A version id of another document is not found.
	if _, err := e.svc.GetVersion(ctx, doc.ID+1, oldest.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign version: %v", err)
	}

	// Restore with a stale version conflicts; with the current one it saves.
	var ce *ConflictError
	if _, err := e.svc.RestoreVersion(ctx, e.admin, doc.ID, oldest.ID, doc.Version-1); !errors.As(err, &ce) {
		t.Fatalf("stale restore: %v", err)
	}
	e.tick(time.Second)
	restored, err := e.svc.RestoreVersion(ctx, e.admin, doc.ID, oldest.ID, doc.Version)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Content != "v1" || restored.Version != doc.Version+1 || *restored.UpdatedBy != e.admin {
		t.Fatalf("restored %+v", restored)
	}
	if c, _ := e.file(t, restored.Path); c != "v1" {
		t.Fatalf("file %q", c)
	}
	if n := e.versions(t, doc.ID); n != 6 {
		t.Fatalf("restore should snapshot a version, have %d", n)
	}
}

// An explicit save of content that autosave stored without a snapshot
// records the missing version; repeating it adds nothing.
func TestExplicitSaveSnapshotsAutosavedContent(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	cat, err := e.svc.CreateProject(ctx, e.user, "Auto")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: cat.ID}, Title: "Doc", Content: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	e.tick(time.Second)
	in := UpdateInput{Title: "Doc", Content: "v2", Autosave: true}
	if doc, err = e.svc.UpdateDocument(ctx, e.user, doc.ID, doc.Version, in); err != nil {
		t.Fatal(err)
	}
	if n := e.versions(t, doc.ID); n != 1 {
		t.Fatalf("autosave within the interval snapshotted: %d", n)
	}
	in.Autosave = false
	for range 2 {
		got, err := e.svc.UpdateDocument(ctx, e.user, doc.ID, doc.Version, in)
		if err != nil {
			t.Fatal(err)
		}
		if got.Version != doc.Version {
			t.Fatalf("unchanged save bumped the version: %d", got.Version)
		}
		if n := e.versions(t, doc.ID); n != 2 {
			t.Fatalf("versions %d, want 2", n)
		}
	}
}

// TestRestoreVersionAfterCollectionChanges: versions keep the project and
// dir they were written in when their collection is renamed or moved, and
// that is what a restore needs. Their links are relative to that origin, so
// the restore rebases them from there (note links heal through the path
// history), and an attachment only an old version links is copied from the
// project it was uploaded to. Rewriting the version's origin to the
// collection's new place would point such links at the wrong project.
func TestRestoreVersionAfterCollectionChanges(t *testing.T) {
	e := newEnv(t)
	e.svc.opts.MaxVersionsPerDoc = 0 // keep all
	ctx := context.Background()
	a := e.project(t, "Alpha")
	b := e.project(t, "Beta")
	e.attach(t, a, "u1-a.png")
	e.attach(t, a, "u2-b.png")
	c, err := e.svc.CreateCollection(ctx, e.user, a.ID, "Docs")
	if err != nil {
		t.Fatal(err)
	}
	e.doc(t, at(a.ID, nil, ""), "Home", "h")
	e.doc(t, at(a.ID, &c.ID, "sub"), "Sib", "s")
	v1Content := "![a](../../_attachments/u1-a.png) ![b](../../_attachments/u2-b.png) [home](../../home.md) [s](sib.md)"
	doc := e.doc(t, at(a.ID, &c.ID, "sub"), "Note", v1Content)
	rows, _, err := e.svc.ListVersions(ctx, doc.ID, "", 0)
	if err != nil || len(rows) != 1 {
		t.Fatalf("versions %v %v", rows, err)
	}
	v1 := rows[0].ID
	// The current content links only u1-a, so only that one moves along.
	edit := func() {
		t.Helper()
		e.tick(time.Second)
		if doc, err = e.svc.UpdateDocument(ctx, e.user, doc.ID, doc.Version, UpdateInput{Title: "Note", Content: "![a](../../_attachments/u1-a.png)"}); err != nil {
			t.Fatal(err)
		}
	}
	restore := func() Document {
		t.Helper()
		e.tick(time.Second)
		d, err := e.svc.RestoreVersion(ctx, e.user, doc.ID, v1, doc.Version)
		if err != nil {
			t.Fatal(err)
		}
		doc = d
		return d
	}
	edit()

	// Rename: same project, same depth; the links come back as written and
	// nothing is copied.
	if c, err = e.svc.RenameCollection(ctx, e.user, c.ID, "Guides"); err != nil || c.Slug != "guides" {
		t.Fatalf("rename: %+v, %v", c, err)
	}
	if got := restore(); got.Path != "alpha/guides/sub/note.md" || got.Content != v1Content {
		t.Fatalf("after rename: %q %q", got.Path, got.Content)
	}
	if e.exists(t, "beta/_attachments") {
		t.Fatal("restore after rename copied attachments")
	}
	edit()

	// Move to Beta: the move copies u1-a; the restore copies u2-b from Alpha
	// and leaves the copied u1-a alone; the home link points back to Alpha.
	always := func(int64) (locks.Lock, bool) { return locks.Lock{}, true }
	if _, err := e.svc.MoveCollection(ctx, e.user, c.ID, b.ID, always); err != nil {
		t.Fatal(err)
	}
	if doc, err = e.svc.GetDocument(ctx, doc.ID); err != nil {
		t.Fatal(err)
	}
	if !e.exists(t, "beta/_attachments/u1-a.png") || e.exists(t, "beta/_attachments/u2-b.png") {
		t.Fatal("move copied the wrong attachments")
	}
	want := "![a](../../_attachments/u1-a.png) ![b](../../_attachments/u2-b.png) [home](../../../alpha/home.md) [s](sib.md)"
	if got := restore(); got.Path != "beta/guides/sub/note.md" || got.Content != want {
		t.Fatalf("after move: %q %q", got.Path, got.Content)
	}
	for _, name := range []string{"u1-a.png", "u2-b.png"} {
		if !e.exists(t, "beta/_attachments/"+name) || !e.exists(t, "alpha/_attachments/"+name) {
			t.Fatalf("%s: not in both projects", name)
		}
		if _, err := e.d.Read.GetAttachmentByName(ctx, gen.GetAttachmentByNameParams{ProjectID: b.ID, StoredName: name}); err != nil {
			t.Fatalf("%s: no row in Beta: %v", name, err)
		}
	}
}
