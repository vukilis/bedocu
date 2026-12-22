package notes

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/db/gen"
)

func TestNoteTarget(t *testing.T) {
	tests := []struct {
		dir, target, abs, suffix string
		ok                       bool
	}{
		{"ideas", "plan.md", "ideas/plan.md", "", true},
		{"ideas/api", "../plan.md#goals", "ideas/plan.md", "#goals", true},
		{"ideas/api", "../../other/x/y.md", "other/x/y.md", "", true},
		{"ideas", "./api/v2/z.md?x=1", "ideas/api/v2/z.md", "?x=1", true},
		{"ideas", "../../etc/passwd.md", "", "", false},       // leaves the notes root
		{"ideas", "../plan.md", "", "", false},                // a file at the root is no note
		{"ideas", "/ideas/plan.md", "", "", false},            // absolute
		{"ideas", "https://x.org/a.md", "", "", false},        // URL
		{"ideas", "_attachments/a.md", "", "", false},         // attachment
		{"ideas", "Plan.md", "", "", false},                   // not a slug
		{"ideas", "plan.txt", "", "", false},                  // not a note
		{"ideas", "../.archive/ideas/plan.md", "", "", false}, // archive
	}
	for _, tt := range tests {
		abs, suffix, ok := noteTarget(tt.dir, tt.target)
		if abs != tt.abs || suffix != tt.suffix || ok != tt.ok {
			t.Errorf("noteTarget(%q, %q) = %q, %q, %v; want %q, %q, %v", tt.dir, tt.target, abs, suffix, ok, tt.abs, tt.suffix, tt.ok)
		}
	}
}

func TestRelLink(t *testing.T) {
	tests := []struct{ dir, p, want string }{
		{"ideas", "ideas/plan.md", "plan.md"},
		{"ideas/api", "ideas/plan.md", "../plan.md"},
		{"ideas", "ideas/api/v2/plan.md", "api/v2/plan.md"},
		{"ideas/api", "other/x/plan.md", "../../other/x/plan.md"},
		{"ideas/api", "ideas/apis/plan.md", "../apis/plan.md"},
	}
	for _, tt := range tests {
		if got := relLink(tt.dir, tt.p); got != tt.want {
			t.Errorf("relLink(%q, %q) = %q, want %q", tt.dir, tt.p, got, tt.want)
		}
		// The link resolves back to the path.
		if abs, _, ok := noteTarget(tt.dir, relLink(tt.dir, tt.p)); !ok || abs != tt.p {
			t.Errorf("noteTarget(%q, relLink) = %q, %v; want %q", tt.dir, abs, ok, tt.p)
		}
	}
}

func TestMentionNames(t *testing.T) {
	content := "Hi @Alice and @bob.\n" +
		"mail a@b.com, path x/@c, `@code` and [link](https://x/@d)\n" +
		"```\n@fenced\n```\n" +
		"(@đorđe) @ana_ @x\n"
	got := mentionNames(content)
	want := []string{"alice", "bob.", "bob", "đorđe", "ana_", "ana"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("mentionNames = %q, want %q", got, want)
	}
}

// refsEnv adds a second regular user (bob) and projects to newEnv.
func refsEnv(t *testing.T) (*env, int64) {
	t.Helper()
	e := newEnv(t)
	u, err := e.d.Write.CreateUser(context.Background(), gen.CreateUserParams{Username: "bob", PasswordHash: "x", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	return e, u.ID
}

func (e *env) links(t *testing.T, docID int64) []string {
	t.Helper()
	rows, err := e.d.Reader().QueryContext(context.Background(), `SELECT target_path FROM document_links WHERE source_id = ? ORDER BY target_path`, docID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func (e *env) notifications(t *testing.T, userID int64) int {
	t.Helper()
	var n int
	if err := e.d.Reader().QueryRowContext(context.Background(), `SELECT COUNT(*) FROM notifications WHERE user_id = ?`, userID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestLinksFollowMoves(t *testing.T) {
	ctx := context.Background()
	e, _ := refsEnv(t)
	ideas, err := e.svc.CreateProject(ctx, e.admin, "Ideas")
	if err != nil {
		t.Fatal(err)
	}
	other, err := e.svc.CreateProject(ctx, e.admin, "Other")
	if err != nil {
		t.Fatal(err)
	}
	target, err := e.svc.CreateDocument(ctx, e.admin, CreateInput{Location: at(ideas.ID, e.coll(t, ideas, "api"), "v1"), Title: "Plan", Content: "x"})
	if err != nil {
		t.Fatal(err)
	}
	src, err := e.svc.CreateDocument(ctx, e.admin, CreateInput{
		Location: Location{ProjectID: other.ID}, Title: "Src", Content: "See [plan](../ideas/api/v1/plan.md#top) and [self](src.md).\n```\n[code](../ideas/api/v1/plan.md)\n```\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := e.links(t, src.ID); !reflect.DeepEqual(got, []string{"ideas/api/v1/plan.md", "other/src.md"}) {
		t.Fatalf("links = %q", got)
	}
	back, err := e.svc.Backlinks(ctx, target.ID, e.admin, true)
	if err != nil || len(back) != 1 || back[0].ID != src.ID {
		t.Fatalf("backlinks = %+v, %v", back, err)
	}
	// A view-only user sees no backlinks from projects they can't read.
	if back, _ := e.svc.Backlinks(ctx, target.ID, e.user, false); len(back) != 0 {
		t.Fatalf("backlinks for alice = %+v", back)
	}

	// Rename the target: the linking file follows; code blocks don't.
	target, err = e.svc.UpdateDocument(ctx, e.admin, target.ID, target.Version, UpdateInput{Title: "Roadmap", Content: "x"})
	if err != nil {
		t.Fatal(err)
	}
	body, _ := e.file(t, "other/src.md")
	if want := "See [plan](../ideas/api/v1/roadmap.md#top) and [self](src.md).\n```\n[code](../ideas/api/v1/plan.md)\n```\n"; body != want {
		t.Fatalf("after rename:\n%s", body)
	}
	if back, _ := e.svc.Backlinks(ctx, target.ID, e.admin, true); len(back) != 1 {
		t.Fatalf("backlinks after rename = %+v", back)
	}
	// Not an edit: same version.
	if cur, _ := e.svc.GetDocument(ctx, src.ID); cur.Version != src.Version {
		t.Errorf("source version %d → %d", src.Version, cur.Version)
	}

	// Rename the folder and the project.
	if _, _, err := e.svc.RenameFolder(ctx, *e.collBySlug(t, ideas.ID, "api"), "v1", "V 2"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.RenameProject(ctx, ideas.ID, "Projects"); err != nil {
		t.Fatal(err)
	}
	body, _ = e.file(t, "other/src.md")
	if !strings.Contains(body, "[plan](../projects/api/v-2/roadmap.md#top)") {
		t.Fatalf("after folder + project rename:\n%s", body)
	}
	if got := e.links(t, src.ID); !reflect.DeepEqual(got, []string{"other/src.md", "projects/api/v-2/roadmap.md"}) {
		t.Fatalf("links = %q", got)
	}

	// Move the source into a folder: its own links are rebased.
	src, err = e.svc.GetDocument(ctx, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	moved, err := e.svc.MoveDocument(ctx, e.admin, src.ID, src.Version, at(other.ID, e.coll(t, other, "deep"), "er"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(moved.Content, "[plan](../../../projects/api/v-2/roadmap.md#top)") {
		t.Fatalf("moved content:\n%s", moved.Content)
	}
	body, _ = e.file(t, "other/deep/er/src.md")
	if !strings.Contains(body, "[self](src.md)") {
		t.Fatalf("self link after move:\n%s", body)
	}

	// A stale editor saves the old link: the save heals it.
	stale := "[old](../../../ideas/api/v1/plan.md)"
	saved, err := e.svc.UpdateDocument(ctx, e.admin, moved.ID, moved.Version, UpdateInput{Title: "Src", Content: stale})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Content != "[old](../../../projects/api/v-2/roadmap.md)" {
		t.Fatalf("healed = %q", saved.Content)
	}
}

func TestMentionNotifications(t *testing.T) {
	ctx := context.Background()
	e, bob := refsEnv(t)
	cat, err := e.svc.CreateProject(ctx, e.user, "Alice") // alice owns it; bob can't read it
	if err != nil {
		t.Fatal(err)
	}
	doc, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: cat.ID}, Title: "N", Content: "hi @admin @bob @alice"})
	if err != nil {
		t.Fatal(err)
	}
	if n := e.notifications(t, e.admin); n != 1 {
		t.Errorf("admin notifications = %d, want 1", n)
	}
	if n := e.notifications(t, bob); n != 0 {
		t.Errorf("bob (no read access) notifications = %d", n)
	}
	if n := e.notifications(t, e.user); n != 0 {
		t.Errorf("self mention notified: %d", n)
	}
	// Saving again does not stack another unread notification.
	doc, err = e.svc.UpdateDocument(ctx, e.user, doc.ID, doc.Version, UpdateInput{Title: "N", Content: "hi @admin again @bob"})
	if err != nil {
		t.Fatal(err)
	}
	if n := e.notifications(t, e.admin); n != 1 {
		t.Errorf("admin notifications after resave = %d", n)
	}
	// Removing the mention takes the unread notification with it.
	doc, err = e.svc.UpdateDocument(ctx, e.user, doc.ID, doc.Version, UpdateInput{Title: "N", Content: "hi @adm"})
	if err != nil {
		t.Fatal(err)
	}
	if n := e.notifications(t, e.admin); n != 0 {
		t.Errorf("admin notifications after removal = %d", n)
	}
	// Quiet saves (import) record the mention but notify nobody.
	if _, err := e.svc.UpdateDocument(ctx, e.user, doc.ID, doc.Version, UpdateInput{Title: "N", Content: "@admin", Quiet: true}); err != nil {
		t.Fatal(err)
	}
	if n := e.notifications(t, e.admin); n != 0 {
		t.Errorf("quiet save notified: %d", n)
	}
	var mentions int
	if err := e.d.Reader().QueryRowContext(context.Background(), `SELECT COUNT(*) FROM document_mentions WHERE document_id = ?`, doc.ID).Scan(&mentions); err != nil || mentions != 1 {
		t.Errorf("mentions = %d, %v", mentions, err)
	}
}

func TestReconcileIndexesRefs(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	if err := os.MkdirAll(filepath.Join(e.root, "docs"), 0o750); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"a.md": "[b](b.md) @alice", "b.md": "# B"} {
		if err := os.WriteFile(filepath.Join(e.root, "docs", name), []byte(body), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.svc.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	var a int64
	if err := e.d.Reader().QueryRowContext(context.Background(), `SELECT id FROM documents WHERE path = 'docs/a.md'`).Scan(&a); err != nil {
		t.Fatal(err)
	}
	if got := e.links(t, a); !reflect.DeepEqual(got, []string{"docs/b.md"}) {
		t.Errorf("links = %q", got)
	}
	if n := e.notifications(t, e.user); n != 0 {
		t.Errorf("reconcile notified: %d", n)
	}

	// The migration's backfill queue: pending rows are indexed and removed.
	for _, q := range []string{`DELETE FROM document_links`, `INSERT INTO document_refs_pending (document_id) SELECT id FROM documents`} {
		if _, err := e.d.Writer().ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	st, err := e.svc.Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.RefsIndexed != 2 {
		t.Errorf("RefsIndexed = %d, want 2", st.RefsIndexed)
	}
	if got := e.links(t, a); !reflect.DeepEqual(got, []string{"docs/b.md"}) {
		t.Errorf("links after backfill = %q", got)
	}
}

func TestCodeSpans(t *testing.T) {
	tests := []struct {
		line string
		want [][2]int
	}{
		{"no code", nil},
		{"a `b` c", [][2]int{{2, 5}}},
		{"``a ` b`` `c`", [][2]int{{0, 9}, {10, 13}}},
		{"open ` only", nil},
		{"``x` y", nil},                   // runs of different length never close
		{"`a` ``b`", [][2]int{{0, 3}}},    // the unclosed run stays text
		{"x ```y``` z", [][2]int{{2, 9}}}, // longer runs
	}
	for _, tt := range tests {
		if got := codeSpans(tt.line); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("codeSpans(%q) = %v, want %v", tt.line, got, tt.want)
		}
	}
}

func TestMapLinkTargetsSkipsCode(t *testing.T) {
	up := func(string) (string, bool) { return "new.md", true }
	tests := []struct{ name, in, want string }{
		{"plain link", "see [a](old.md)\n", "see [a](new.md)\n"},
		{"inline code", "see `[a](old.md)` here\n", "see `[a](old.md)` here\n"},
		{"double backticks", "``[a](old.md) ` x``\n", "``[a](old.md) ` x``\n"},
		{"code then link", "`x` [a](old.md)\n", "`x` [a](new.md)\n"},
		{"link then code", "[a](old.md) `[b](old.md)`\n", "[a](new.md) `[b](old.md)`\n"},
		{"unclosed backtick", "` [a](old.md)\n", "` [a](new.md)\n"},
		{"fenced", "```\n[a](old.md)\n```\n", "```\n[a](old.md)\n```\n"},
		{"ref def", "[a]: old.md\n", "[a]: new.md\n"},
		{"ref def in code", "`[a]: old.md`\n", "`[a]: old.md`\n"},
	}
	for _, tt := range tests {
		if got := mapLinkTargets(tt.in, up); got != tt.want {
			t.Errorf("%s: mapLinkTargets(%q) = %q, want %q", tt.name, tt.in, got, tt.want)
		}
	}
}
