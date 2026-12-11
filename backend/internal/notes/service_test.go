package notes

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

type env struct {
	svc   *Service
	d     *db.DB
	root  string
	admin int64
	user  int64
	clock *time.Time
}

func newEnv(t testing.TB) *env {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	d, err := db.Open(ctx, filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	root := filepath.Join(dir, "notes")
	st, err := OpenStore(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	mk := func(name string, admin bool) int64 {
		u, err := d.Write.CreateUser(ctx, gen.CreateUserParams{Username: name, PasswordHash: "x", Now: 1})
		if err != nil {
			t.Fatal(err)
		}
		role := int64(2)
		if admin {
			role = 1
		}
		if err := d.Write.AddUserRole(ctx, gen.AddUserRoleParams{UserID: u.ID, RoleID: role}); err != nil {
			t.Fatal(err)
		}
		return u.ID
	}
	clock := time.UnixMilli(1_700_000_000_000)
	e := &env{d: d, root: root, admin: mk("admin", true), user: mk("alice", false), clock: &clock}
	e.svc = NewService(d, st, Options{
		VersionInterval: 10 * time.Minute, MaxVersionsPerDoc: 3,
		Logger: slog.New(slog.DiscardHandler), Now: func() time.Time { return *e.clock },
	})
	return e
}

func (e *env) tick(d time.Duration) { *e.clock = e.clock.Add(d) }

func (e *env) file(t *testing.T, rel string) (string, bool) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(e.root, filepath.FromSlash(rel)))
	if errors.Is(err, os.ErrNotExist) {
		return "", false
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(b), true
}

func (e *env) versions(t *testing.T, docID int64) int {
	t.Helper()
	var n int
	if err := e.d.ReadDB.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM document_versions WHERE document_id = ?", docID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestProjectLifecycle(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	c, err := e.svc.CreateProject(ctx, e.user, "  Moje Beleške ")
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "Moje Beleške" || c.Slug != "moje-beleske" || c.OwnerID != e.user {
		t.Fatalf("project = %+v", c)
	}
	if fi, err := os.Stat(filepath.Join(e.root, "moje-beleske")); err != nil || !fi.IsDir() {
		t.Fatalf("dir: %v", err)
	}

	// Name unique per owner, case-insensitively; another owner may reuse it.
	if _, err := e.svc.CreateProject(ctx, e.user, "moje beleške"); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("dup name err = %v", err)
	}
	c2, err := e.svc.CreateProject(ctx, e.admin, "Moje Beleške")
	if err != nil {
		t.Fatal(err)
	}
	if c2.Slug != "moje-beleske-2" {
		t.Fatalf("slug collision: %q", c2.Slug)
	}
	// A stray directory on disk also takes the slug.
	if err := os.Mkdir(filepath.Join(e.root, "stray"), 0o750); err != nil {
		t.Fatal(err)
	}
	c3, err := e.svc.CreateProject(ctx, e.user, "Stray")
	if err != nil || c3.Slug != "stray-2" {
		t.Fatalf("stray: %+v %v", c3, err)
	}

	for _, bad := range []string{"", "   ", "a\nb", string(make([]rune, MaxProjectNameLen+1))} {
		var inv *InvalidError
		if _, err := e.svc.CreateProject(ctx, e.user, bad); !errors.As(err, &inv) {
			t.Errorf("name %q err = %v", bad, err)
		}
	}

	// Rename moves the directory and rewrites document paths (active + archived).
	d1, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: c.ID}, Title: "First", Content: "one"})
	if err != nil {
		t.Fatal(err)
	}
	d2, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: c.ID}, Title: "Second", Content: "two"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.ArchiveDocument(ctx, e.user, d2.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.RenameProject(ctx, c.ID, "Moje Beleške 2"); !errors.Is(err, ErrNameTaken) && err != nil {
		t.Fatal(err)
	}
	rc, err := e.svc.RenameProject(ctx, c.ID, "Projects")
	if err != nil {
		t.Fatal(err)
	}
	if rc.Slug != "projects" || rc.Name != "Projects" {
		t.Fatalf("renamed = %+v", rc)
	}
	if _, ok := e.file(t, "projects/first.md"); !ok {
		t.Fatal("active doc not moved")
	}
	if _, ok := e.file(t, ".archive/projects/second.md"); !ok {
		t.Fatal("archived doc not moved")
	}
	if _, err := os.Stat(filepath.Join(e.root, "moje-beleske")); !os.IsNotExist(err) {
		t.Fatal("old dir still exists")
	}
	got, err := e.svc.GetDocument(ctx, d1.ID)
	if err != nil || got.Path != "projects/first.md" || got.Content != "one" || got.Missing {
		t.Fatalf("doc after rename: %+v %v", got, err)
	}
	// Same base slug: only the name changes.
	rc, err = e.svc.RenameProject(ctx, c.ID, "PROJECTS!")
	if err != nil || rc.Slug != "projects" {
		t.Fatalf("rename same slug: %+v %v", rc, err)
	}

	// Delete: blocked while any document (incl. archived) exists.
	if err := e.svc.DeleteProject(ctx, c.ID); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("delete non-empty err = %v", err)
	}
	if err := e.svc.DeleteProject(ctx, c3.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.root, "stray-2")); !os.IsNotExist(err) {
		t.Fatal("dir not removed")
	}
	if err := e.svc.DeleteProject(ctx, c3.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice err = %v", err)
	}
	// Untracked files keep the project.
	if err := os.WriteFile(filepath.Join(e.root, c2.Slug, "notes.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DeleteProject(ctx, c2.ID); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("delete with untracked file err = %v", err)
	}
}

func TestDocumentLifecycle(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	cat, _ := e.svc.CreateProject(ctx, e.user, "Ideas")
	other, _ := e.svc.CreateProject(ctx, e.user, "Other")

	d, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: cat.ID}, Title: "Plan B", Content: "# Plan\n"})
	if err != nil {
		t.Fatal(err)
	}
	if d.Path != "ideas/plan-b.md" || d.Version != 1 || d.Content != "# Plan\n" || d.CreatedByUsername != "alice" {
		t.Fatalf("created = %+v", d)
	}
	if c, ok := e.file(t, "ideas/plan-b.md"); !ok || c != "# Plan\n" {
		t.Fatalf("file = %q %v", c, ok)
	}
	if e.versions(t, d.ID) != 1 {
		t.Fatal("no initial version")
	}

	// Same title again → suffixed slug; empty title → "Untitled".
	d2, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: cat.ID}, Title: "plan b", Content: ""})
	if err != nil || d2.Slug != "plan-b-2" {
		t.Fatalf("dup title: %+v %v", d2, err)
	}
	d3, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: cat.ID}, Title: " ", Content: "x"})
	if err != nil || d3.Title != "Untitled" || d3.Slug != "untitled" {
		t.Fatalf("untitled: %+v %v", d3, err)
	}

	// Content update.
	e.tick(time.Minute)
	u, err := e.svc.UpdateDocument(ctx, e.user, d.ID, 1, UpdateInput{Title: "Plan B", Content: "v2"})
	if err != nil {
		t.Fatal(err)
	}
	if u.Version != 2 || u.Content != "v2" || u.UpdatedAt != e.clock.UnixMilli() {
		t.Fatalf("updated = %+v", u)
	}
	if e.versions(t, d.ID) != 2 {
		t.Fatal("explicit save did not snapshot")
	}

	// Stale version → conflict carrying the current document.
	_, err = e.svc.UpdateDocument(ctx, e.user, d.ID, 1, UpdateInput{Title: "Plan B", Content: "mine"})
	var ce *ConflictError
	if !errors.As(err, &ce) || ce.Current.Version != 2 || ce.Current.Content != "v2" {
		t.Fatalf("conflict err = %v", err)
	}

	// No-op save keeps the version.
	if u, err = e.svc.UpdateDocument(ctx, e.user, d.ID, 2, UpdateInput{Title: "Plan B", Content: "v2"}); err != nil || u.Version != 2 {
		t.Fatalf("noop: %+v %v", u, err)
	}

	// Title change renames the file; title that keeps the base slug doesn't.
	u, err = e.svc.UpdateDocument(ctx, e.user, d.ID, 2, UpdateInput{Title: "Plan C", Content: "v2"})
	if err != nil || u.Path != "ideas/plan-c.md" || u.Version != 3 {
		t.Fatalf("title change: %+v %v", u, err)
	}
	if _, ok := e.file(t, "ideas/plan-b.md"); ok {
		t.Fatal("old file left behind")
	}
	if e.versions(t, d.ID) != 2 {
		t.Fatal("title-only change created a version")
	}
	u2, err := e.svc.UpdateDocument(ctx, e.user, d2.ID, 1, UpdateInput{Title: "Plan B!", Content: "y"})
	if err != nil || u2.Slug != "plan-b-2" {
		t.Fatalf("keep suffixed slug: %+v %v", u2, err)
	}

	// Move to another project.
	u, err = e.svc.UpdateDocument(ctx, e.user, d.ID, 3, UpdateInput{Location: atp(other.ID, nil, ""), Title: "Plan C", Content: "moved"})
	if err != nil || u.Path != "other/plan-c.md" || u.ProjectID != other.ID {
		t.Fatalf("move: %+v %v", u, err)
	}
	if _, ok := e.file(t, "ideas/plan-c.md"); ok {
		t.Fatal("file not moved")
	}

	// Autosave: a version only when the newest one is older than the interval.
	before := e.versions(t, d.ID)
	e.tick(time.Minute)
	if u, err = e.svc.UpdateDocument(ctx, e.user, d.ID, u.Version, UpdateInput{Title: "Plan C", Content: "auto1", Autosave: true}); err != nil {
		t.Fatal(err)
	}
	if e.versions(t, d.ID) != before {
		t.Fatal("autosave within interval created a version")
	}
	e.tick(11 * time.Minute)
	if u, err = e.svc.UpdateDocument(ctx, e.user, d.ID, u.Version, UpdateInput{Title: "Plan C", Content: "auto2", Autosave: true}); err != nil {
		t.Fatal(err)
	}
	if n := e.versions(t, d.ID); n != min(before+1, 3) {
		t.Fatalf("versions = %d (pruned to max 3)", n)
	}
	for i := range 5 {
		e.tick(time.Second)
		if u, err = e.svc.UpdateDocument(ctx, e.user, d.ID, u.Version, UpdateInput{Title: "Plan C", Content: "v" + string(rune('a'+i))}); err != nil {
			t.Fatal(err)
		}
	}
	if n := e.versions(t, d.ID); n != 3 {
		t.Fatalf("versions = %d, want pruned to 3", n)
	}

	// Invalid input.
	var inv *InvalidError
	if _, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: cat.ID}, Title: "x", Content: "\xff"}); !errors.As(err, &inv) {
		t.Fatalf("invalid utf8 err = %v", err)
	}
	if _, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: 999}, Title: "x"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing project err = %v", err)
	}

	// Archive: file moves to .archive, row is hidden afterwards.
	if err := e.svc.ArchiveDocument(ctx, e.user, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.file(t, ".archive/other/plan-c.md"); !ok {
		t.Fatal("archived file missing")
	}
	if _, ok := e.file(t, "other/plan-c.md"); ok {
		t.Fatal("active file left behind")
	}
	if _, err := e.svc.GetDocument(ctx, d.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get archived err = %v", err)
	}
	if err := e.svc.ArchiveDocument(ctx, e.user, d.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("archive twice err = %v", err)
	}
	// A second archived doc with the same slug gets a suffix in the archive.
	d4, _ := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: other.ID}, Title: "Plan C", Content: "again"})
	if d4.Slug != "plan-c" {
		t.Fatalf("slug of archived doc not freed: %q", d4.Slug)
	}
	if err := e.svc.ArchiveDocument(ctx, e.user, d4.ID); err != nil {
		t.Fatal(err)
	}
	if c, ok := e.file(t, ".archive/other/plan-c-2.md"); !ok || c != "again" {
		t.Fatalf("second archive = %q %v", c, ok)
	}
}

func TestListDocumentsPagination(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	cat, _ := e.svc.CreateProject(ctx, e.user, "Pages")
	titles := []string{"delta", "Alpha", "charlie", "bravo", "alpha", "Echo"}
	for _, ti := range titles {
		if _, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: cat.ID}, Title: ti}); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	cursor := ""
	pages := 0
	for {
		rows, next, err := e.svc.ListDocuments(ctx, cat.ID, cursor, 4)
		if err != nil {
			t.Fatal(err)
		}
		pages++
		for _, r := range rows {
			got = append(got, r.Title)
		}
		if next == "" {
			break
		}
		cursor = next
	}
	want := []string{"Alpha", "alpha", "bravo", "charlie", "delta", "Echo"}
	if pages != 2 || len(got) != len(want) {
		t.Fatalf("pages=%d got=%v", pages, got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order = %v, want %v", got, want)
		}
	}
	if _, _, err := e.svc.ListDocuments(ctx, cat.ID, "!!", 10); err == nil {
		t.Fatal("bad cursor accepted")
	}
}

func TestDocumentSizeLimit(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.svc.opts.MaxContentBytes = 16
	cat, err := e.svc.CreateProject(ctx, e.user, "Limits")
	if err != nil {
		t.Fatal(err)
	}
	var inv *InvalidError
	if _, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: cat.ID}, Title: "big", Content: strings.Repeat("x", 17)}); !errors.As(err, &inv) {
		t.Fatalf("create over limit: err = %v, want InvalidError", err)
	}
	doc, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: cat.ID}, Title: "ok", Content: strings.Repeat("x", 16)})
	if err != nil {
		t.Fatalf("create at limit: %v", err)
	}
	if _, err := e.svc.UpdateDocument(ctx, e.user, doc.ID, doc.Version, UpdateInput{Title: "ok", Content: strings.Repeat("y", 17)}); !errors.As(err, &inv) {
		t.Fatalf("update over limit: err = %v, want InvalidError", err)
	}
	if got := NewService(e.d, e.svc.store, Options{}).MaxContentBytes(); got != DefaultMaxContentBytes {
		t.Errorf("default limit = %d, want %d", got, DefaultMaxContentBytes)
	}
}

func TestMoveDocument(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	cat, _ := e.svc.CreateProject(ctx, e.user, "Ideas")
	other, _ := e.svc.CreateProject(ctx, e.user, "Other")
	d, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: cat.ID}, Title: "Plan", Content: "# Plan\n"})
	if err != nil {
		t.Fatal(err)
	}

	// Into a folder: title and content stay, no new version snapshot.
	e.tick(time.Second)
	m, err := e.svc.MoveDocument(ctx, e.user, d.ID, 1, at(cat.ID, e.coll(t, cat, "api-docs"), "V 2"))
	if err != nil {
		t.Fatal(err)
	}
	if m.Folder != "v-2" || m.Dir != "api-docs/v-2" || m.Path != "ideas/api-docs/v-2/plan.md" || m.Title != "Plan" || m.Content != "# Plan\n" || m.Version != 2 {
		t.Fatalf("moved = %+v", m)
	}
	if c, ok := e.file(t, "ideas/api-docs/v-2/plan.md"); !ok || c != "# Plan\n" {
		t.Fatalf("file = %q %v", c, ok)
	}
	if _, ok := e.file(t, "ideas/plan.md"); ok {
		t.Fatal("old file kept")
	}
	if e.versions(t, d.ID) != 1 {
		t.Fatal("move recorded a version")
	}

	// Stale version → conflict; nothing moves.
	var ce *ConflictError
	if _, err := e.svc.MoveDocument(ctx, e.user, d.ID, 1, at(other.ID, nil, "")); !errors.As(err, &ce) || ce.Current.Version != 2 {
		t.Fatalf("stale move err = %v", err)
	}

	// To another project's root; the emptied folders are removed, the
	// collection directory stays.
	m, err = e.svc.MoveDocument(ctx, e.user, d.ID, 2, at(other.ID, nil, ""))
	if err != nil {
		t.Fatal(err)
	}
	if m.ProjectID != other.ID || m.Folder != "" || m.Path != "other/plan.md" || m.Version != 3 {
		t.Fatalf("moved = %+v", m)
	}
	if _, err := os.Stat(filepath.Join(e.root, "ideas", "api-docs", "v-2")); !os.IsNotExist(err) {
		t.Fatalf("empty folder kept: %v", err)
	}
	if _, err := os.Stat(filepath.Join(e.root, "ideas", "api-docs")); err != nil {
		t.Fatalf("collection directory removed: %v", err)
	}

	// Bad folder input.
	if _, err := e.svc.MoveDocument(ctx, e.user, d.ID, 3, at(other.ID, e.coll(t, other, "c"), "a/b/c/d/e/f/g/h/i")); !errors.As(err, new(*InvalidError)) {
		t.Fatalf("deep folder err = %v", err)
	}
}
