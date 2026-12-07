package notes

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestReconcile(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	cat, _ := e.svc.CreateCategory(ctx, e.user, "Ideas")
	tracked, _ := e.svc.CreateDocument(ctx, e.user, CreateInput{CategoryID: cat.ID, Title: "Tracked", Content: "same"})
	gone, _ := e.svc.CreateDocument(ctx, e.user, CreateInput{CategoryID: cat.ID, Title: "Gone", Content: "bye"})

	// Hand-made content.
	writeFile(t, filepath.Join(e.root, "ideas", "hand-made.md"), "intro\n\n```\n# not this\n```\n# Hand Made Title #\nbody")
	writeFile(t, filepath.Join(e.root, "ideas", "Meeting Notes.md"), "no heading")
	writeFile(t, filepath.Join(e.root, "ideas", "readme.txt"), "ignored")
	writeFile(t, filepath.Join(e.root, "ideas", ".hidden.md"), "ignored")
	writeFile(t, filepath.Join(e.root, "ideas", AttachmentsDir, "x.md"), "ignored")
	writeFile(t, filepath.Join(e.root, "Projekti Đ", "plan.md"), "# Plan")
	writeFile(t, filepath.Join(e.root, ArchiveDir, "old", "x.md"), "ignored")
	writeFile(t, filepath.Join(e.root, "_private", "x.md"), "ignored")
	writeFile(t, filepath.Join(e.root, "loose.md"), "ignored")
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "secret.md"), "secret")
	if err := os.Symlink(outside, filepath.Join(e.root, "linked")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.md"), filepath.Join(e.root, "ideas", "link.md")); err != nil {
		t.Fatal(err)
	}
	// Edited outside the app, and deleted.
	trackedPath := filepath.Join(e.root, "ideas", "tracked.md")
	writeFile(t, trackedPath, "edited outside")
	if err := os.Remove(filepath.Join(e.root, "ideas", "gone.md")); err != nil {
		t.Fatal(err)
	}

	st, err := e.svc.Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// SearchRemoved: the missing file's index entry is dropped.
	want := ReconcileStats{CategoriesCreated: 1, Indexed: 3, ChangedOnDisk: 1, MarkedMissing: 1, Renamed: 2, Skipped: 2, SearchRemoved: 1}
	if st != want {
		t.Fatalf("stats = %+v, want %+v", st, want)
	}

	// Hand-made file indexed with the title from its first H1 outside code.
	rows, _, err := e.svc.ListDocuments(ctx, cat.ID, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	titles := map[string]string{}
	for _, r := range rows {
		titles[r.Slug] = r.Title
	}
	if titles["hand-made"] != "Hand Made Title" || titles["meeting-notes"] != "Meeting Notes" || len(rows) != 4 {
		t.Fatalf("indexed = %v", titles)
	}
	if _, ok := e.file(t, "ideas/meeting-notes.md"); !ok {
		t.Fatal("file not renamed to its slug")
	}

	// Directory → category owned by the first admin, renamed to its slug.
	cats, err := e.d.Read.ListCategories(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, c := range cats {
		if c.Slug == "projekti-dj" {
			found = true
			if c.OwnerID != e.admin || c.Name != "Projekti Đ" {
				t.Fatalf("reconciled category = %+v", c)
			}
		}
	}
	if !found {
		t.Fatalf("category not created: %+v", cats)
	}

	// Outside edit: new content visible, version bumped.
	d, err := e.svc.GetDocument(ctx, tracked.ID)
	if err != nil || d.Content != "edited outside" || d.Version != 2 {
		t.Fatalf("tracked = %+v %v", d, err)
	}
	g, err := e.svc.GetDocument(ctx, gone.ID)
	if err != nil || !g.Missing || g.MissingAt == nil {
		t.Fatalf("gone = %+v %v", g, err)
	}

	// Idempotent: a second run changes nothing and reads no file.
	st, err = e.svc.Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.CategoriesCreated+st.Indexed+st.ChangedOnDisk+st.MarkedMissing+st.Renamed+st.Reappeared != 0 || st.Unchanged != 4 {
		t.Fatalf("second run = %+v", st)
	}

	// The missing file comes back; a touched-but-identical file only refreshes its stat.
	writeFile(t, filepath.Join(e.root, "ideas", "gone.md"), "bye")
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(trackedPath, future, future); err != nil {
		t.Fatal(err)
	}
	st, err = e.svc.Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Reappeared != 1 || st.ChangedOnDisk != 0 {
		t.Fatalf("third run = %+v", st)
	}
	g, _ = e.svc.GetDocument(ctx, gone.ID)
	if g.Missing || g.MissingAt != nil || g.Content != "bye" {
		t.Fatalf("gone after return = %+v", g)
	}
	if d, _ = e.svc.GetDocument(ctx, tracked.ID); d.Version != 2 {
		t.Fatalf("touch bumped version: %d", d.Version)
	}
}

func TestReconcileWithoutAdmin(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	if _, err := e.d.WriteDB.ExecContext(ctx, "DELETE FROM user_roles WHERE role_id = 1"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(e.root, "orphans", "a.md"), "a")
	st, err := e.svc.Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Skipped != 1 || st.CategoriesCreated != 0 {
		t.Fatalf("stats = %+v", st)
	}
}

func TestTitleFromContent(t *testing.T) {
	tests := map[string]string{
		"# Title":                  "Title",
		"  #   Spaced   ##":        "Spaced",
		"#NoSpace\n# Real":         "Real",
		"## H2\n# H1":              "H1",
		"~~~\n# code\n~~~\n# Real": "Real",
		"no heading":               "",
		"#\n# Empty first":         "Empty first",
	}
	for in, want := range tests {
		if got := titleFromContent([]byte(in)); got != want {
			t.Errorf("titleFromContent(%q) = %q, want %q", in, got, want)
		}
	}
}
