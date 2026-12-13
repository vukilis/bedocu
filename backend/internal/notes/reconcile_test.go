package notes

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/db/gen"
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

	cat, _ := e.svc.CreateProject(ctx, e.user, "Ideas")
	tracked, _ := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: cat.ID}, Title: "Tracked", Content: "same"})
	gone, _ := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: cat.ID}, Title: "Gone", Content: "bye"})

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
	want := ReconcileStats{ProjectsCreated: 1, Indexed: 3, ChangedOnDisk: 1, MarkedMissing: 1, Renamed: 2, Skipped: 2, SearchRemoved: 1}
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

	// Directory → project owned by the first admin, renamed to its slug.
	cats, err := e.d.Read.ListProjects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, c := range cats {
		if c.Slug == "projekti-dj" {
			found = true
			if c.OwnerID != e.admin || c.Name != "Projekti Đ" {
				t.Fatalf("reconciled project = %+v", c)
			}
		}
	}
	if !found {
		t.Fatalf("project not created: %+v", cats)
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
	if st.ProjectsCreated+st.Indexed+st.ChangedOnDisk+st.MarkedMissing+st.Renamed+st.Reappeared != 0 || st.Unchanged != 4 {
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
	if _, err := e.d.Writer().ExecContext(ctx, "DELETE FROM user_roles WHERE role_id = 1"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(e.root, "orphans", "a.md"), "a")
	st, err := e.svc.Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Skipped != 1 || st.ProjectsCreated != 0 {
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

func TestReconcileHierarchy(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	proj, err := e.svc.CreateProject(ctx, e.user, "Docs")
	if err != nil {
		t.Fatal(err)
	}
	// A collection row whose directory is missing (stays), and whose name a
	// directory found on disk then has to avoid.
	if _, err := e.d.Write.CreateCollection(ctx, gen.CreateCollectionParams{
		ProjectID: proj.ID, Name: "Notes", Slug: "other", Now: 1,
	}); err != nil {
		t.Fatal(err)
	}
	// A note in an app-made collection whose row lost its collection_id.
	coll, err := e.d.Write.CreateCollection(ctx, gen.CreateCollectionParams{
		ProjectID: proj.ID, Name: "Specs", Slug: "specs", Position: 1, Now: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	broken, err := e.svc.CreateDocument(ctx, e.user, CreateInput{
		Location: Location{ProjectID: proj.ID, CollectionID: &coll.ID}, Title: "Broken", Content: "x",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.Writer().ExecContext(ctx, "UPDATE documents SET collection_id = NULL WHERE id = ?", broken.ID); err != nil {
		t.Fatal(err)
	}

	deep := filepath.Join(e.root, "docs", "deep")
	for i := 1; i <= MaxFolderDepth; i++ {
		deep = filepath.Join(deep, "f"+strconv.Itoa(i))
	}
	writeFile(t, filepath.Join(deep, "ok.md"), "ok")
	writeFile(t, filepath.Join(deep, "f9", "too-deep.md"), "skipped")

	writeFile(t, filepath.Join(e.root, "docs", "root.md"), "# Root")
	writeFile(t, filepath.Join(e.root, "docs", "guides", "intro.md"), "# Intro")
	writeFile(t, filepath.Join(e.root, "docs", "guides", "Set Up", "linux", "install.md"), "# Install")
	writeFile(t, filepath.Join(e.root, "docs", "Ručne Beleške", "a.md"), "a")
	writeFile(t, filepath.Join(e.root, "docs", "notes", "n.md"), "n")
	writeFile(t, filepath.Join(e.root, "docs", AttachmentsDir, "x.md"), "ignored")
	writeFile(t, filepath.Join(e.root, "docs", "_private", "x.md"), "ignored")
	writeFile(t, filepath.Join(e.root, "docs", ".hidden", "x.md"), "ignored")
	writeFile(t, filepath.Join(e.root, "Handbook", "Chapter One", "page.md"), "# Page")
	for _, d := range []string{"empty", filepath.Join("only-folders", "sub", "subsub")} {
		if err := os.MkdirAll(filepath.Join(e.root, "docs", d), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(e.root, "docs", "linked")); err != nil {
		t.Fatal(err)
	}

	st, err := e.svc.Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := ReconcileStats{
		ProjectsCreated: 1, CollectionsCreated: 7, LocationsFixed: 1, Indexed: 7,
		Renamed: 3, FoldersRenamed: 1, Skipped: 2, Unchanged: 1,
	}
	if st != want {
		t.Fatalf("stats = %+v, want %+v", st, want)
	}

	// Collections: slug → name, per project slug.
	rows, err := e.d.Reader().QueryContext(ctx,
		"SELECT p.slug, c.slug, c.name FROM collections c JOIN projects p ON p.id = c.project_id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	colls := map[string]string{}
	for rows.Next() {
		var p, c, n string
		if err := rows.Scan(&p, &c, &n); err != nil {
			t.Fatal(err)
		}
		colls[p+"/"+c] = n
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	wantColls := map[string]string{
		"docs/other":           "Notes",
		"docs/specs":           "Specs",
		"docs/deep":            "Deep",
		"docs/guides":          "Guides",
		"docs/rucne-beleske":   "Ručne Beleške",
		"docs/notes":           "Notes (2)",
		"docs/empty":           "Empty",
		"docs/only-folders":    "Only folders",
		"handbook/chapter-one": "Chapter One",
	}
	if len(colls) != len(wantColls) {
		t.Fatalf("collections = %v", colls)
	}
	for k, v := range wantColls {
		if colls[k] != v {
			t.Errorf("collection %s = %q, want %q (all: %v)", k, colls[k], v, colls)
		}
	}

	// Documents: path → collection slug ("" = project root) and folder.
	tests := []struct {
		path, coll, folder string
	}{
		{"docs/root.md", "", ""},
		{"docs/guides/intro.md", "guides", ""},
		{"docs/guides/set-up/linux/install.md", "guides", "set-up/linux"},
		{"docs/rucne-beleske/a.md", "rucne-beleske", ""},
		{"docs/notes/n.md", "notes", ""},
		{"docs/specs/broken.md", "specs", ""},
		{"docs/deep/f1/f2/f3/f4/f5/f6/f7/f8/ok.md", "deep", "f1/f2/f3/f4/f5/f6/f7/f8"},
		{"handbook/chapter-one/page.md", "chapter-one", ""},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			var coll, folder string
			err := e.d.Reader().QueryRowContext(ctx, `
				SELECT COALESCE(c.slug, ''), d.folder FROM documents d
				LEFT JOIN collections c ON c.id = d.collection_id
				WHERE d.path = ?`, tt.path).Scan(&coll, &folder)
			if err != nil {
				t.Fatal(err)
			}
			if coll != tt.coll || folder != tt.folder {
				t.Fatalf("collection, folder = %q, %q; want %q, %q", coll, folder, tt.coll, tt.folder)
			}
		})
	}
	var n int
	if err := e.d.Reader().QueryRowContext(ctx, "SELECT COUNT(*) FROM documents WHERE path LIKE '%too-deep%'").Scan(&n); err != nil || n != 0 {
		t.Fatalf("too-deep indexed: %d %v", n, err)
	}
	if d, err := e.svc.GetDocument(ctx, broken.ID); err != nil || d.Version != 2 {
		t.Fatalf("repaired doc = %+v %v", d, err)
	}

	// A rerun is a no-op.
	st, err = e.svc.Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want = ReconcileStats{Skipped: 2, Unchanged: 8}
	if st != want {
		t.Fatalf("second run = %+v, want %+v", st, want)
	}
}
