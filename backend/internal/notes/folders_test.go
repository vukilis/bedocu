package notes

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/locks"
)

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
	cat, err := e.svc.CreateProject(ctx, e.user, "Backend")
	if err != nil {
		t.Fatal(err)
	}
	apiDocs := e.coll(t, cat, "api-docs")
	guides := e.coll(t, cat, "guides")

	// Create in a folder of a collection: input is slugified per segment.
	auth, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: at(cat.ID, apiDocs, " V 2 / "), Title: "Auth", Content: "a"})
	if err != nil {
		t.Fatal(err)
	}
	if auth.Folder != "v-2" || auth.Dir != "api-docs/v-2" || auth.Path != "backend/api-docs/v-2/auth.md" || !sameID(auth.CollectionID, apiDocs) {
		t.Fatalf("folder/dir/path = %q / %q / %q", auth.Folder, auth.Dir, auth.Path)
	}
	if c, ok := e.file(t, auth.Path); !ok || c != "a" {
		t.Fatalf("file = %q, %v", c, ok)
	}

	// The same title elsewhere keeps its slug; in the same folder it is suffixed.
	root, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: cat.ID}, Title: "Auth", Content: "r"})
	if err != nil {
		t.Fatal(err)
	}
	if root.Folder != "" || root.Dir != "" || root.CollectionID != nil || root.Path != "backend/auth.md" {
		t.Fatalf("root doc folder/path = %q / %q", root.Folder, root.Path)
	}
	dup, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: at(cat.ID, apiDocs, "v-2"), Title: "Auth", Content: "d"})
	if err != nil {
		t.Fatal(err)
	}
	if dup.Path != "backend/api-docs/v-2/auth-2.md" {
		t.Fatalf("dup path = %q", dup.Path)
	}

	// Invalid folder input is rejected before touching the disk; a folder
	// needs a collection.
	if _, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: at(cat.ID, apiDocs, "a/../b"), Title: "x"}); err == nil {
		t.Fatal("folder with .. accepted")
	}
	if _, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: at(cat.ID, nil, "x"), Title: "x"}); !errors.Is(err, ErrInvalidLocation) {
		t.Fatalf("folder without a collection: err = %v", err)
	}

	// Moving to another collection moves the file; the emptied folders are pruned.
	moved, err := e.svc.UpdateDocument(ctx, e.user, dup.ID, dup.Version, UpdateInput{Location: atp(cat.ID, guides, ""), Title: "Auth", Content: "d"})
	if err != nil {
		t.Fatal(err)
	}
	if moved.Folder != "" || moved.Dir != "guides" || moved.Path != "backend/guides/auth.md" || moved.Version != dup.Version+1 {
		t.Fatalf("moved = %q %q v%d", moved.Folder, moved.Path, moved.Version)
	}
	if e.exists(t, dup.Path) {
		t.Fatal("old file still there")
	}
	if !e.exists(t, "backend/api-docs/v-2") {
		t.Fatal("folder with another document was pruned")
	}

	// No location keeps it; a title-only change stays in the folder.
	renamed, err := e.svc.UpdateDocument(ctx, e.user, auth.ID, auth.Version, UpdateInput{Title: "Login", Content: "a"})
	if err != nil {
		t.Fatal(err)
	}
	if renamed.Path != "backend/api-docs/v-2/login.md" {
		t.Fatalf("renamed path = %q", renamed.Path)
	}
	// Moving the last document out to the project root prunes the folder,
	// not the collection directory.
	toRoot, err := e.svc.UpdateDocument(ctx, e.user, renamed.ID, renamed.Version, UpdateInput{Location: atp(cat.ID, nil, ""), Title: "Login", Content: "a"})
	if err != nil {
		t.Fatal(err)
	}
	if toRoot.Path != "backend/login.md" || toRoot.Folder != "" || toRoot.CollectionID != nil {
		t.Fatalf("toRoot = %q %q", toRoot.Folder, toRoot.Path)
	}
	if e.exists(t, "backend/api-docs/v-2") || !e.exists(t, "backend/api-docs") {
		t.Fatal("empty folder not pruned, or the collection directory was")
	}

	// No-op save with the same location keeps the version.
	same, err := e.svc.UpdateDocument(ctx, e.user, moved.ID, moved.Version, UpdateInput{Location: atp(cat.ID, guides, " / "), Title: "Auth", Content: "d"})
	if err != nil {
		t.Fatal(err)
	}
	if same.Version != moved.Version {
		t.Fatalf("no-op save bumped the version: %d → %d", moved.Version, same.Version)
	}

	// Archive keeps the dir in the archive path; the collection directory stays.
	if err := e.svc.ArchiveDocument(ctx, e.user, moved.ID); err != nil {
		t.Fatal(err)
	}
	if !e.exists(t, ".archive/backend/guides/auth.md") || !e.exists(t, "backend/guides") {
		t.Fatal("archive did not move the file into .archive/<project>/<collection>/ or removed the collection directory")
	}

	// Lists carry the location.
	rows, _, err := e.svc.ListDocuments(ctx, cat.ID, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("list = %d rows", len(rows))
	}
}

func TestDeleteProjectRemovesEmptyFolders(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	cat, err := e.svc.CreateProject(ctx, e.user, "Tmp")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(e.root, "tmp", "a", "b"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DeleteProject(ctx, cat.ID); err != nil {
		t.Fatalf("delete with empty folders: %v", err)
	}
	if e.exists(t, "tmp") {
		t.Fatal("project dir still there")
	}

	// An untracked file in a folder keeps the project.
	cat2, err := e.svc.CreateProject(ctx, e.user, "Keep")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(e.root, "keep", "a", "notes.txt"), "x")
	if err := e.svc.DeleteProject(ctx, cat2.ID); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("delete with untracked file: err = %v, want ErrNotEmpty", err)
	}
}

func TestReconcileFolders(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	cat, err := e.svc.CreateProject(ctx, e.user, "Docs")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(e.root, "docs", "api", "auth.md"), "# Auth")
	writeFile(t, filepath.Join(e.root, "docs", "api", "v2", "errors.md"), "# Errors")
	writeFile(t, filepath.Join(e.root, "docs", "Ručne Beleške", "Moja Ideja.md"), "idea")
	writeFile(t, filepath.Join(e.root, "docs", "api", "_attachments", "x.md"), "ignored")
	writeFile(t, filepath.Join(e.root, "docs", "api", ".git", "x.md"), "ignored")
	// A collection plus 8 folder levels is the deepest a note may live.
	writeFile(t, filepath.Join(e.root, "docs", "a", "b", "c", "d", "e", "f", "g", "h", "i", "deep.md"), "depth 8: indexed")
	writeFile(t, filepath.Join(e.root, "docs", "a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "deeper.md"), "depth 9: skipped")
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "secret.md"), "secret")
	if err := os.Symlink(outside, filepath.Join(e.root, "docs", "api", "linked")); err != nil {
		t.Fatal(err)
	}

	st, err := e.svc.Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// "Ručne Beleške" is a collection directory: renamed like a project (Renamed), not a folder.
	want := ReconcileStats{CollectionsCreated: 3, Indexed: 4, Renamed: 2, Skipped: 2}
	if st != want {
		t.Fatalf("stats = %+v, want %+v", st, want)
	}
	rows, _, err := e.svc.ListDocuments(ctx, cat.ID, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{} // title → dir
	for _, r := range rows {
		got[r.Title] = r.Dir
	}
	wantDirs := map[string]string{
		"Auth": "api", "Errors": "api/v2", "Moja Ideja": "rucne-beleske", "deep": "a/b/c/d/e/f/g/h/i",
	}
	for title, dir := range wantDirs {
		if f, ok := got[title]; !ok || f != dir {
			t.Errorf("%q: dir = %q (found %v), want %q", title, f, ok, dir)
		}
	}
	if !e.exists(t, "docs/rucne-beleske/moja-ideja.md") {
		t.Error("non-slug folder/file not renamed")
	}
	// First-level directories became collections.
	colls, err := e.d.Read.ListProjectCollections(ctx, cat.ID)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, c := range colls {
		names[c.Slug] = c.Name
	}
	if len(names) != 3 || names["api"] != "Api" || names["rucne-beleske"] != "Ručne Beleške" || names["a"] != "A" {
		t.Errorf("collections = %v", names)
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
	cat, err := e.svc.CreateProject(ctx, e.user, "Docs")
	if err != nil {
		t.Fatal(err)
	}
	api, web := e.coll(t, cat, "api"), e.coll(t, cat, "web")
	mk := func(coll *int64, folder, title string) Document {
		t.Helper()
		d, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: at(cat.ID, coll, folder), Title: title, Content: title})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	a := mk(api, "v2", "Auth")
	b := mk(api, "v2/internal", "Keys")
	c := mk(api, "", "Intro")
	other := mk(api, "v2-old", "Legacy") // shares the "v2" prefix, not the folder
	elsewhere := mk(web, "v2", "Web")    // same folder in another collection
	gone := mk(api, "v2", "Gone")
	if err := e.svc.ArchiveDocument(ctx, e.user, gone.ID); err != nil {
		t.Fatal(err)
	}
	mk(api, "guides", "Start")

	tests := []struct {
		name, folder, newName string
		coll                  int64
		want                  error // nil: success
		wantInvalid           bool
	}{
		{name: "root", folder: "", newName: "x", wantInvalid: true},
		{name: "slash in name", folder: "v2", newName: "a/b", wantInvalid: true},
		{name: "empty name", folder: "v2", newName: " / ", wantInvalid: true},
		{name: "unknown folder", folder: "nope", newName: "x", want: ErrNotFound},
		{name: "unknown collection", folder: "v2", newName: "x", coll: 999, want: ErrNotFound},
		{name: "onto sibling with documents", folder: "v2", newName: "Guides", want: ErrFolderTaken},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			coll := *api
			if tt.coll != 0 {
				coll = tt.coll
			}
			_, _, err := e.svc.RenameFolder(ctx, coll, tt.folder, tt.newName)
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
	if _, _, err := e.svc.RenameFolder(ctx, *api, "v2", "stray"); !errors.Is(err, ErrFolderTaken) {
		t.Fatalf("onto stray dir: err = %v", err)
	}

	// Renaming "v2" moves it and its sub-folder; siblings and the other
	// collection stay.
	got, n, err := e.svc.RenameFolder(ctx, *api, "v2", " Version 3 ")
	if err != nil {
		t.Fatal(err)
	}
	if got != "version-3" || n != 2 {
		t.Fatalf("RenameFolder = %q, %d", got, n)
	}
	for _, w := range []struct {
		doc          Document
		folder, path string
		bumped       bool
	}{
		{a, "version-3", "docs/api/version-3/auth.md", true},
		{b, "version-3/internal", "docs/api/version-3/internal/keys.md", true},
		{c, "", "docs/api/intro.md", false},
		{other, "v2-old", "docs/api/v2-old/legacy.md", false},
		{elsewhere, "v2", "docs/web/v2/web.md", false},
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
	if restored.Folder != "v2" || restored.Path != "docs/api/v2/gone.md" || restored.Missing || !sameID(restored.CollectionID, api) {
		t.Fatalf("restored = %q %q missing=%v", restored.Folder, restored.Path, restored.Missing)
	}
	if err := e.svc.ArchiveDocument(ctx, e.user, gone.ID); err != nil {
		t.Fatal(err)
	}

	// Same name again: no-op.
	if got, n, err := e.svc.RenameFolder(ctx, *api, "version-3", "Version 3"); err != nil || got != "version-3" || n != 0 {
		t.Fatalf("no-op rename = %q, %d, %v", got, n, err)
	}

	// A top-level folder renames its whole subtree.
	if got, n, err = e.svc.RenameFolder(ctx, *api, "version-3", "reference"); err != nil || got != "reference" || n != 2 {
		t.Fatalf("top-level rename = %q, %d, %v", got, n, err)
	}
	if d, _ := e.svc.GetDocument(ctx, b.ID); d.Path != "docs/api/reference/internal/keys.md" || d.Missing {
		t.Fatalf("deep doc after top-level rename: %q missing=%v", d.Path, d.Missing)
	}
}

func TestMoveFolder(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	alpha, beta := e.project(t, "Alpha"), e.project(t, "Beta")
	e.attach(t, alpha, "u1-img.png")
	api, web, docs := e.coll(t, alpha, "api"), e.coll(t, alpha, "web"), e.coll(t, beta, "docs")

	authContent := "![i](../../_attachments/u1-img.png) [k](internal/keys.md) [h](../../home.md)"
	auth := e.doc(t, at(alpha.ID, api, "v2"), "Auth", authContent)
	keys := e.doc(t, at(alpha.ID, api, "v2/internal"), "Keys", "[a](../auth.md)")
	home := e.doc(t, at(alpha.ID, nil, ""), "Home", "[a](api/v2/auth.md)")
	start := e.doc(t, at(alpha.ID, api, "guides"), "Start", "s")
	e.doc(t, at(alpha.ID, web, "v2"), "Web", "w")
	gone := e.doc(t, at(alpha.ID, api, "v2"), "Gone", "g")
	if err := e.svc.ArchiveDocument(ctx, e.user, gone.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(e.root, "alpha", "api", "stray", "v2"), 0o750); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name, folder, parent string
		coll, target         int64
		want                 error
	}{
		{name: "empty folder", folder: " / ", want: ErrInvalidLocation},
		{name: "same place", folder: "v2", want: ErrInvalidLocation},
		{name: "into itself", folder: "v2", parent: "v2", want: ErrInvalidLocation},
		{name: "into a sub-folder", folder: "v2", parent: "v2/internal", want: ErrInvalidLocation},
		{name: "too deep", folder: "v2", parent: "a/b/c/d/e/f/g", want: ErrInvalidLocation},
		{name: "unknown folder", folder: "nope", parent: "x", want: ErrNotFound},
		{name: "unknown source", folder: "v2", coll: 999, want: ErrNotFound},
		{name: "unknown target", folder: "v2", target: 999, want: ErrNotFound},
		{name: "target holds documents", folder: "v2", target: *web, want: ErrFolderTaken},
		{name: "target exists on disk", folder: "v2", parent: "stray", want: ErrFolderTaken},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			coll, target := *api, *api
			if tt.coll != 0 {
				coll = tt.coll
			}
			if tt.target != 0 {
				target = tt.target
			}
			_, err := e.svc.MoveFolder(ctx, e.user, coll, tt.folder, target, tt.parent, nil)
			if !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if errors.Is(tt.want, ErrInvalidLocation) {
				var le *LocationError
				if !errors.As(err, &le) {
					t.Fatalf("err = %T, want *LocationError", err)
				}
			}
		})
	}

	// Another user's edit lock refuses the move; nothing changes.
	held := locks.Lock{Token: "t", UserID: e.admin, Username: "admin"}
	_, err := e.svc.MoveFolder(ctx, e.user, *api, "v2", *api, "guides", func(id int64) (locks.Lock, bool) { return held, id != keys.ID })
	var lerr *LockedError
	if !errors.As(err, &lerr) || lerr.DocumentID != keys.ID {
		t.Fatalf("locked: err = %v", err)
	}
	if !e.exists(t, "alpha/api/v2/internal/keys.md") || e.exists(t, "alpha/api/guides/v2") {
		t.Fatal("refused move changed files")
	}

	check := func(d Document, projectID int64, coll *int64, folder, path, content string, version int64) {
		t.Helper()
		got, err := e.svc.GetDocument(ctx, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.ProjectID != projectID || !sameID(got.CollectionID, coll) || got.Folder != folder || got.Path != path ||
			got.Content != content || got.Version != version || got.Missing || got.ContentHash != hashContent([]byte(content)) {
			t.Fatalf("%s: project %d coll %v folder %q path %q v%d missing %v content %q",
				d.Title, got.ProjectID, got.CollectionID, got.Folder, got.Path, got.Version, got.Missing, got.Content)
		}
	}

	// 1. Inside the collection, one level deeper: attachment and note links
	// gain a "../", links into the folder follow.
	res, err := e.svc.MoveFolder(ctx, e.user, *api, "v2", *api, "Guides", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res != (FolderMove{Folder: "guides/v2", CollectionID: *api, ProjectID: alpha.ID, Moved: 2}) {
		t.Fatalf("move 1 = %+v", res)
	}
	check(auth, alpha.ID, api, "guides/v2", "alpha/api/guides/v2/auth.md",
		"![i](../../../_attachments/u1-img.png) [k](internal/keys.md) [h](../../../home.md)", auth.Version+1)
	check(keys, alpha.ID, api, "guides/v2/internal", "alpha/api/guides/v2/internal/keys.md", "[a](../auth.md)", keys.Version+1)
	check(start, alpha.ID, api, "guides", "alpha/api/guides/start.md", "s", start.Version)
	if c := e.mustFile(t, home.Path); c != "[a](api/guides/v2/auth.md)" {
		t.Fatalf("home = %q", c)
	}
	if e.exists(t, "alpha/api/v2") {
		t.Fatal("old directory still there")
	}
	arch, err := e.svc.ArchivedDocumentMeta(ctx, gone.ID)
	if err != nil {
		t.Fatal(err)
	}
	if arch.Folder != "v2" || !sameID(arch.CollectionID, api) || arch.Path != ".archive/alpha/api/v2/gone.md" {
		t.Fatalf("archived note moved: %q %q", arch.Folder, arch.Path)
	}

	// 2. To another collection of the same project, same depth.
	if res, err = e.svc.MoveFolder(ctx, e.user, *api, "guides/v2", *web, "old", nil); err != nil {
		t.Fatal(err)
	}
	if res.Folder != "old/v2" || res.CollectionID != *web || res.Moved != 2 {
		t.Fatalf("move 2 = %+v", res)
	}
	check(keys, alpha.ID, web, "old/v2/internal", "alpha/web/old/v2/internal/keys.md", "[a](../auth.md)", keys.Version+2)
	if !e.exists(t, "alpha/api/guides/start.md") || e.exists(t, "alpha/api/guides/v2") {
		t.Fatal("source collection after move 2")
	}

	// 3. To another project, one level up: the linked attachment is copied.
	if res, err = e.svc.MoveFolder(ctx, e.user, *web, "old/v2", *docs, "", nil); err != nil {
		t.Fatal(err)
	}
	if res != (FolderMove{Folder: "v2", CollectionID: *docs, ProjectID: beta.ID, Moved: 2}) {
		t.Fatalf("move 3 = %+v", res)
	}
	check(auth, beta.ID, docs, "v2", "beta/docs/v2/auth.md",
		"![i](../../_attachments/u1-img.png) [k](internal/keys.md) [h](../../../alpha/home.md)", auth.Version+3)
	check(keys, beta.ID, docs, "v2/internal", "beta/docs/v2/internal/keys.md", "[a](../auth.md)", keys.Version+3)
	if c := e.mustFile(t, home.Path); c != "[a](../beta/docs/v2/auth.md)" {
		t.Fatalf("home = %q", c)
	}
	if !e.exists(t, "beta/_attachments/u1-img.png") || !e.exists(t, "alpha/_attachments/u1-img.png") {
		t.Fatal("attachment not copied (or original removed)")
	}
	if _, err := e.d.Read.GetAttachmentByName(ctx, gen.GetAttachmentByNameParams{ProjectID: beta.ID, StoredName: "u1-img.png"}); err != nil {
		t.Fatalf("attachment row in target: %v", err)
	}
	if e.exists(t, "alpha/web/old") || !e.exists(t, "alpha/web") {
		t.Fatal("emptied source folders not pruned (or collection dir removed)")
	}
	bl, err := e.svc.Backlinks(ctx, auth.ID, e.user, true)
	if err != nil || len(bl) != 2 {
		t.Fatalf("backlinks = %+v, %v", bl, err)
	}
}
