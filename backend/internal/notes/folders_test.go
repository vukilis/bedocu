package notes

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func strPtr(s string) *string { return &s }

func (e *env) exists(t *testing.T, rel string) bool {
	t.Helper()
	_, err := os.Lstat(filepath.Join(e.root, filepath.FromSlash(rel)))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return err == nil
}

func TestDocumentFolders(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	cat, err := e.svc.CreateCategory(ctx, e.user, "Backend")
	if err != nil {
		t.Fatal(err)
	}

	// Create in a folder: input is slugified per segment.
	auth, err := e.svc.CreateDocument(ctx, e.user, CreateInput{CategoryID: cat.ID, Folder: " API docs / v2 ", Title: "Auth", Content: "a"})
	if err != nil {
		t.Fatal(err)
	}
	if auth.Folder != "api-docs/v2" || auth.Path != "backend/api-docs/v2/auth.md" {
		t.Fatalf("folder/path = %q / %q", auth.Folder, auth.Path)
	}
	if c, ok := e.file(t, auth.Path); !ok || c != "a" {
		t.Fatalf("file = %q, %v", c, ok)
	}

	// The same title in another folder keeps its slug; in the same folder it is suffixed.
	root, err := e.svc.CreateDocument(ctx, e.user, CreateInput{CategoryID: cat.ID, Title: "Auth", Content: "r"})
	if err != nil {
		t.Fatal(err)
	}
	if root.Folder != "" || root.Path != "backend/auth.md" {
		t.Fatalf("root doc folder/path = %q / %q", root.Folder, root.Path)
	}
	dup, err := e.svc.CreateDocument(ctx, e.user, CreateInput{CategoryID: cat.ID, Folder: "api-docs/v2", Title: "Auth", Content: "d"})
	if err != nil {
		t.Fatal(err)
	}
	if dup.Path != "backend/api-docs/v2/auth-2.md" {
		t.Fatalf("dup path = %q", dup.Path)
	}

	// Invalid folder input is rejected before touching the disk.
	if _, err := e.svc.CreateDocument(ctx, e.user, CreateInput{CategoryID: cat.ID, Folder: "a/../b", Title: "x"}); err == nil {
		t.Fatal("folder with .. accepted")
	}

	// Moving to another folder moves the file; the emptied folders are pruned.
	moved, err := e.svc.UpdateDocument(ctx, e.user, dup.ID, dup.Version, UpdateInput{CategoryID: cat.ID, Folder: strPtr("guides"), Title: "Auth", Content: "d"})
	if err != nil {
		t.Fatal(err)
	}
	if moved.Folder != "guides" || moved.Path != "backend/guides/auth.md" || moved.Version != dup.Version+1 {
		t.Fatalf("moved = %q %q v%d", moved.Folder, moved.Path, moved.Version)
	}
	if e.exists(t, dup.Path) {
		t.Fatal("old file still there")
	}
	if !e.exists(t, "backend/api-docs/v2") {
		t.Fatal("folder with another document was pruned")
	}

	// Folder nil keeps the folder; a title-only change stays in the folder.
	renamed, err := e.svc.UpdateDocument(ctx, e.user, auth.ID, auth.Version, UpdateInput{CategoryID: cat.ID, Title: "Login", Content: "a"})
	if err != nil {
		t.Fatal(err)
	}
	if renamed.Path != "backend/api-docs/v2/login.md" {
		t.Fatalf("renamed path = %q", renamed.Path)
	}
	// Moving the last document out to the root prunes api-docs/v2 and api-docs.
	toRoot, err := e.svc.UpdateDocument(ctx, e.user, renamed.ID, renamed.Version, UpdateInput{CategoryID: cat.ID, Folder: strPtr(""), Title: "Login", Content: "a"})
	if err != nil {
		t.Fatal(err)
	}
	if toRoot.Path != "backend/login.md" || toRoot.Folder != "" {
		t.Fatalf("toRoot = %q %q", toRoot.Folder, toRoot.Path)
	}
	if e.exists(t, "backend/api-docs") {
		t.Fatal("empty folders not pruned")
	}
	if !e.exists(t, "backend") {
		t.Fatal("category directory was pruned")
	}

	// No-op save with the same folder keeps the version.
	same, err := e.svc.UpdateDocument(ctx, e.user, moved.ID, moved.Version, UpdateInput{CategoryID: cat.ID, Folder: strPtr("Guides"), Title: "Auth", Content: "d"})
	if err != nil {
		t.Fatal(err)
	}
	if same.Version != moved.Version {
		t.Fatalf("no-op save bumped the version: %d → %d", moved.Version, same.Version)
	}

	// Archive keeps the folder in the archive path and prunes the active folder.
	if err := e.svc.ArchiveDocument(ctx, e.user, moved.ID); err != nil {
		t.Fatal(err)
	}
	if !e.exists(t, ".archive/backend/guides/auth.md") || e.exists(t, "backend/guides") {
		t.Fatal("archive did not move the file into .archive/<cat>/<folder>/ or left the empty folder")
	}

	// Lists carry the folder.
	rows, _, err := e.svc.ListDocuments(ctx, cat.ID, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("list = %d rows", len(rows))
	}
}

func TestDeleteCategoryRemovesEmptyFolders(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	cat, err := e.svc.CreateCategory(ctx, e.user, "Tmp")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(e.root, "tmp", "a", "b"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DeleteCategory(ctx, cat.ID); err != nil {
		t.Fatalf("delete with empty folders: %v", err)
	}
	if e.exists(t, "tmp") {
		t.Fatal("category dir still there")
	}

	// An untracked file in a folder keeps the category.
	cat2, err := e.svc.CreateCategory(ctx, e.user, "Keep")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(e.root, "keep", "a", "notes.txt"), "x")
	if err := e.svc.DeleteCategory(ctx, cat2.ID); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("delete with untracked file: err = %v, want ErrNotEmpty", err)
	}
}

func TestReconcileFolders(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	cat, err := e.svc.CreateCategory(ctx, e.user, "Docs")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(e.root, "docs", "api", "auth.md"), "# Auth")
	writeFile(t, filepath.Join(e.root, "docs", "api", "v2", "errors.md"), "# Errors")
	writeFile(t, filepath.Join(e.root, "docs", "Ručne Beleške", "Moja Ideja.md"), "idea")
	writeFile(t, filepath.Join(e.root, "docs", "api", "_attachments", "x.md"), "ignored")
	writeFile(t, filepath.Join(e.root, "docs", "api", ".git", "x.md"), "ignored")
	writeFile(t, filepath.Join(e.root, "docs", "a", "b", "c", "d", "e", "f", "g", "h", "deep.md"), "depth 8: indexed")
	writeFile(t, filepath.Join(e.root, "docs", "a", "b", "c", "d", "e", "f", "g", "h", "i", "deeper.md"), "depth 9: skipped")
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "secret.md"), "secret")
	if err := os.Symlink(outside, filepath.Join(e.root, "docs", "api", "linked")); err != nil {
		t.Fatal(err)
	}

	st, err := e.svc.Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := ReconcileStats{Indexed: 4, FoldersRenamed: 1, Renamed: 1, Skipped: 2}
	if st != want {
		t.Fatalf("stats = %+v, want %+v", st, want)
	}
	rows, _, err := e.svc.ListDocuments(ctx, cat.ID, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{} // title → folder
	for _, r := range rows {
		got[r.Title] = r.Folder
	}
	wantFolders := map[string]string{
		"Auth": "api", "Errors": "api/v2", "Moja Ideja": "rucne-beleske", "deep": "a/b/c/d/e/f/g/h",
	}
	for title, folder := range wantFolders {
		if f, ok := got[title]; !ok || f != folder {
			t.Errorf("%q: folder = %q (found %v), want %q", title, f, ok, folder)
		}
	}
	if !e.exists(t, "docs/rucne-beleske/moja-ideja.md") {
		t.Error("non-slug folder/file not renamed")
	}

	// Idempotent.
	st, err = e.svc.Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Indexed != 0 || st.Renamed != 0 || st.FoldersRenamed != 0 || st.Unchanged != 4 {
		t.Fatalf("second run = %+v", st)
	}
}

func TestRenameFolder(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	cat, err := e.svc.CreateCategory(ctx, e.user, "Docs")
	if err != nil {
		t.Fatal(err)
	}
	mk := func(folder, title string) Document {
		t.Helper()
		d, err := e.svc.CreateDocument(ctx, e.user, CreateInput{CategoryID: cat.ID, Folder: folder, Title: title, Content: title})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	a := mk("api/v2", "Auth")
	b := mk("api/v2/internal", "Keys")
	c := mk("api", "Intro")
	other := mk("api-old", "Legacy") // shares the "api" prefix, not the folder
	gone := mk("api/v2", "Gone")
	if err := e.svc.ArchiveDocument(ctx, e.user, gone.ID); err != nil {
		t.Fatal(err)
	}
	mk("guides", "Start")

	tests := []struct {
		name, folder, newName string
		want                  error // nil: success
		wantInvalid           bool
	}{
		{name: "root", folder: "", newName: "x", wantInvalid: true},
		{name: "slash in name", folder: "api", newName: "a/b", wantInvalid: true},
		{name: "empty name", folder: "api", newName: " / ", wantInvalid: true},
		{name: "unknown folder", folder: "nope", newName: "x", want: ErrNotFound},
		{name: "onto sibling with documents", folder: "api", newName: "Guides", want: ErrFolderTaken},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := e.svc.RenameFolder(ctx, cat.ID, tt.folder, tt.newName)
			var inv *InvalidError
			switch {
			case tt.wantInvalid && !errors.As(err, &inv):
				t.Fatalf("err = %v, want InvalidError", err)
			case !tt.wantInvalid && !errors.Is(err, tt.want):
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
		})
	}

	// An untracked directory on disk blocks the target too.
	if err := os.MkdirAll(filepath.Join(e.root, "docs", "api", "stray"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.RenameFolder(ctx, cat.ID, "api/v2", "stray"); !errors.Is(err, ErrFolderTaken) {
		t.Fatalf("onto stray dir: err = %v", err)
	}

	// Renaming "api/v2" moves it and its sub-folder; siblings stay.
	got, n, err := e.svc.RenameFolder(ctx, cat.ID, "api/v2", " Version 3 ")
	if err != nil {
		t.Fatal(err)
	}
	if got != "api/version-3" || n != 2 {
		t.Fatalf("RenameFolder = %q, %d", got, n)
	}
	for _, w := range []struct {
		doc          Document
		folder, path string
		bumped       bool
	}{
		{a, "api/version-3", "docs/api/version-3/auth.md", true},
		{b, "api/version-3/internal", "docs/api/version-3/internal/keys.md", true},
		{c, "api", "docs/api/intro.md", false},
		{other, "api-old", "docs/api-old/legacy.md", false},
	} {
		d, err := e.svc.GetDocument(ctx, w.doc.ID)
		if err != nil {
			t.Fatal(err)
		}
		wantV := w.doc.Version
		if w.bumped {
			wantV++
		}
		if d.Folder != w.folder || d.Path != w.path || d.Version != wantV || d.Missing || d.Content != w.doc.Title {
			t.Errorf("%s: folder %q path %q v%d missing %v content %q", w.doc.Title, d.Folder, d.Path, d.Version, d.Missing, d.Content)
		}
	}
	if e.exists(t, "docs/api/v2") {
		t.Fatal("old directory still there")
	}
	// The archived note keeps its folder; restore recreates it.
	restored, err := e.svc.RestoreDocument(ctx, e.user, gone.ID)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Folder != "api/v2" || restored.Path != "docs/api/v2/gone.md" || restored.Missing {
		t.Fatalf("restored = %q %q missing=%v", restored.Folder, restored.Path, restored.Missing)
	}
	if err := e.svc.ArchiveDocument(ctx, e.user, gone.ID); err != nil {
		t.Fatal(err)
	}

	// Same name again: no-op.
	if got, n, err := e.svc.RenameFolder(ctx, cat.ID, "api/version-3", "Version 3"); err != nil || got != "api/version-3" || n != 0 {
		t.Fatalf("no-op rename = %q, %d, %v", got, n, err)
	}

	// A top-level folder renames its whole subtree.
	if got, n, err = e.svc.RenameFolder(ctx, cat.ID, "api", "reference"); err != nil || got != "reference" || n != 3 {
		t.Fatalf("top-level rename = %q, %d, %v", got, n, err)
	}
	if d, _ := e.svc.GetDocument(ctx, b.ID); d.Path != "docs/reference/version-3/internal/keys.md" || d.Missing {
		t.Fatalf("deep doc after top-level rename: %q missing=%v", d.Path, d.Missing)
	}
}
