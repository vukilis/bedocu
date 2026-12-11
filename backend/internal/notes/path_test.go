package notes

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSlugify(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"Hello World", "hello-world"},
		{"Čevapi i ćevapčići", "cevapi-i-cevapcici"},
		{"ŠUMA žaba", "suma-zaba"},
		{"Đorđe", "djordje"},
		{"Ђорђе Шљивић", "djordje-sljivic"},
		{"Crème brûlée", "creme-brulee"},
		{"  --a__b--  ", "a-b"},
		{"a  /  b", "a-b"},
		{"../../etc/passwd", "etc-passwd"},
		{".archive", "archive"},
		{"_attachments", "attachments"},
		{"a\x00b", "a-b"},
		{"v1.2.3", "v1-2-3"},
		{"", "fallback"},
		{"!!!", "fallback"},
		{"日本語", "fallback"},
		{"日本語 notes", "notes"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got := Slugify(tt.in, "fallback")
			if got != tt.want {
				t.Fatalf("Slugify(%q) = %q, want %q", tt.in, got, tt.want)
			}
			if !ValidSlug(got) {
				t.Fatalf("Slugify(%q) = %q is not a valid slug", tt.in, got)
			}
		})
	}

	t.Run("max length", func(t *testing.T) {
		got := Slugify(strings.Repeat("abc ", 100), "x")
		if len(got) > MaxSlugLen || !ValidSlug(got) {
			t.Fatalf("len %d, %q", len(got), got)
		}
		got = Slugify(strings.Repeat("đ", 100), "x")
		if len(got) > MaxSlugLen || !ValidSlug(got) {
			t.Fatalf("len %d, %q", len(got), got)
		}
	})
}

func TestValidSlug(t *testing.T) {
	for _, s := range []string{"a", "a-b", "abc-123", "x-2"} {
		if !ValidSlug(s) {
			t.Errorf("ValidSlug(%q) = false", s)
		}
	}
	for _, s := range []string{"", "-a", "a-", "a--b", "A", "a_b", "a.b", ".archive", "_attachments", "..", "a/b", "a\x00", "č", strings.Repeat("a", MaxSlugLen+9)} {
		if ValidSlug(s) {
			t.Errorf("ValidSlug(%q) = true", s)
		}
	}
}

func TestWithSuffixAndMatches(t *testing.T) {
	if got := withSuffix("ideas", 1); got != "ideas" {
		t.Fatal(got)
	}
	if got := withSuffix("ideas", 3); got != "ideas-3" {
		t.Fatal(got)
	}
	long := strings.Repeat("a", MaxSlugLen)
	if got := withSuffix(long, 12); len(got) > MaxSlugLen+8 || !strings.HasSuffix(got, "-12") || !ValidSlug(got) {
		t.Fatal(got)
	}
	for _, tt := range []struct {
		cur, base string
		want      bool
	}{
		{"notes", "notes", true}, {"notes-2", "notes", true}, {"notes-10", "notes", true},
		{"notes-02", "notes", false}, {"notes-x", "notes", false}, {"notes-", "notes", false}, {"note", "notes", false},
	} {
		if got := slugMatches(tt.cur, tt.base); got != tt.want {
			t.Errorf("slugMatches(%q, %q) = %v", tt.cur, tt.base, got)
		}
	}
}

func TestSafeJoin(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "cat"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "evil")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "cat"), filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name  string
		elems []string
		ok    bool
	}{
		{"plain file", []string{"cat", "doc.md"}, true},
		{"new nested", []string{"new", "dir", "doc.md"}, true},
		{"slash path", []string{"cat/doc.md"}, true},
		{"archive", []string{".archive", "cat", "doc.md"}, true},
		{"internal symlink", []string{"alias", "doc.md"}, true},
		{"dotdot", []string{"..", "x"}, false},
		{"dotdot nested", []string{"cat", "..", "..", "x"}, false},
		{"dotdot in one elem", []string{"cat/../../x"}, false},
		{"absolute", []string{"/etc/passwd"}, false},
		{"absolute later elem", []string{"cat", "/etc/passwd"}, false},
		{"nul", []string{"cat", "a\x00b.md"}, false},
		{"empty", []string{""}, false},
		{"root itself", []string{"."}, false},
		{"symlink escape", []string{"evil", "x.md"}, false},
		{"symlink escape dir", []string{"evil"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := SafeJoin(root, tt.elems...)
			if tt.ok {
				if err != nil {
					t.Fatalf("err = %v", err)
				}
				if !strings.HasPrefix(got, root+string(filepath.Separator)) {
					t.Fatalf("got %q outside %q", got, root)
				}
				return
			}
			if !errors.Is(err, ErrUnsafePath) {
				t.Fatalf("got %q, err = %v; want ErrUnsafePath", got, err)
			}
		})
	}
}

func TestPathBuildersRejectReserved(t *testing.T) {
	bad := [][3]string{ // project, folder, document
		{ArchiveDir, "", "x"}, {AttachmentsDir, "", "x"}, {"..", "", "x"}, {"cat", "", "../x"},
		{"cat", "", ""}, {"", "", "doc"}, {"cat", "", "a/b"}, {"Cat", "", "doc"}, {"cat", "", "a\x00"},
		{"cat", "..", "doc"}, {"cat", "a/../b", "doc"}, {"cat", "/abs", "doc"}, {"cat", "a/", "doc"},
		{"cat", "a//b", "doc"}, {"cat", AttachmentsDir, "doc"}, {"cat", ArchiveDir, "doc"}, {"cat", "A", "doc"},
		{"cat", "a\\b", "doc"}, {"cat", "a/b/c/d/e/f/g/h/i/j", "doc"}, // a collection plus more than MaxFolderDepth folders
	}
	for _, b := range bad {
		if _, err := DocumentRel(b[0], b[1], b[2]); !errors.Is(err, ErrUnsafePath) {
			t.Errorf("DocumentRel(%q, %q, %q) err = %v", b[0], b[1], b[2], err)
		}
		if _, err := ArchiveRel(b[0], b[1], b[2]); !errors.Is(err, ErrUnsafePath) {
			t.Errorf("ArchiveRel(%q, %q, %q) err = %v", b[0], b[1], b[2], err)
		}
	}
	if _, err := ProjectRel(ArchiveDir); !errors.Is(err, ErrUnsafePath) {
		t.Error("ProjectRel(.archive) accepted")
	}
	good := []struct{ cat, folder, doc, active, archive string }{
		{"ideas", "", "todo-2", "ideas/todo-2.md", ".archive/ideas/todo-2.md"},
		{"ideas", "api", "todo", "ideas/api/todo.md", ".archive/ideas/api/todo.md"},
		{"ideas", "api/v2", "todo", "ideas/api/v2/todo.md", ".archive/ideas/api/v2/todo.md"},
		{"ideas", "a/b/c/d/e/f/g/h", "x", "ideas/a/b/c/d/e/f/g/h/x.md", ".archive/ideas/a/b/c/d/e/f/g/h/x.md"},
	}
	for _, g := range good {
		if got, err := DocumentRel(g.cat, g.folder, g.doc); err != nil || got != g.active {
			t.Errorf("DocumentRel(%q, %q, %q) = %q, %v; want %q", g.cat, g.folder, g.doc, got, err, g.active)
		}
		if got, err := ArchiveRel(g.cat, g.folder, g.doc); err != nil || got != g.archive {
			t.Errorf("ArchiveRel(%q, %q, %q) = %q, %v; want %q", g.cat, g.folder, g.doc, got, err, g.archive)
		}
	}
}

func TestCleanFolder(t *testing.T) {
	tests := []struct {
		in, want string
		wantErr  bool
	}{
		{in: "", want: ""},
		{in: "  /  ", want: ""},
		{in: "API docs", want: "api-docs"},
		{in: "API docs / v2", want: "api-docs/v2"},
		{in: "/a//b/./c/", want: "a/b/c"},
		{in: `win\\path`, want: "win/path"},
		{in: "Ručne beleške/Đački", want: "rucne-beleske/djacki"},
		{in: "_attachments", want: "attachments"},
		{in: ".archive", want: "archive"},
		{in: "!!!", want: "folder"},
		{in: "a/b/c/d/e/f/g/h", want: "a/b/c/d/e/f/g/h"},
		{in: "a/b/c/d/e/f/g/h/i", wantErr: true},
		{in: "a/../b", wantErr: true},
		{in: "..", wantErr: true},
		{in: "a\x00b", wantErr: true},
		{in: "a\nb", wantErr: true},
	}
	for _, tt := range tests {
		got, err := CleanFolder(tt.in)
		if tt.wantErr {
			var inv *InvalidError
			if !errors.As(err, &inv) {
				t.Errorf("CleanFolder(%q) = %q, %v; want InvalidError", tt.in, got, err)
			}
			continue
		}
		if err != nil || got != tt.want {
			t.Errorf("CleanFolder(%q) = %q, %v; want %q", tt.in, got, err, tt.want)
		}
		if !ValidFolder(got) {
			t.Errorf("CleanFolder(%q) = %q is not a ValidFolder", tt.in, got)
		}
	}
}

func TestStore(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	s, err := OpenStore(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	if _, err := s.WriteAtomic("cat/doc.md", []byte("one")); err != nil {
		t.Fatal(err)
	}
	fi, err := s.WriteAtomic("cat/doc.md", []byte("two!"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() != 4 {
		t.Fatalf("size = %d", fi.Size())
	}
	b, err := s.Read("cat/doc.md")
	if err != nil || string(b) != "two!" {
		t.Fatalf("read = %q, %v", b, err)
	}
	entries, err := s.ReadDir("cat")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("temp files left behind: %v", entries)
	}

	if err := s.Rename("cat/doc.md", ".archive/cat/doc.md"); err != nil {
		t.Fatal(err)
	}
	if ex, _ := s.Exists("cat/doc.md"); ex {
		t.Fatal("source still exists after rename")
	}
	if _, err := s.WriteAtomic("cat/doc.md", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := s.Rename("cat/doc.md", ".archive/cat/doc.md"); err == nil {
		t.Fatal("rename over an existing file succeeded")
	}

	// Escapes are refused, also through a symlink planted inside the root.
	if err := os.WriteFile(filepath.Join(outside, "secret.md"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "evil")); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"evil/secret.md", "../x.md", "/etc/passwd"} {
		if _, err := s.Read(rel); err == nil {
			t.Errorf("Read(%q) succeeded", rel)
		}
		if _, err := s.WriteAtomic(rel, []byte("x")); err == nil {
			t.Errorf("WriteAtomic(%q) succeeded", rel)
		}
	}
}
