package diskusage

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/dbtest"
)

func write(t *testing.T, path string, n int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("x", n)), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestMeasure(t *testing.T) {
	root := t.TempDir()
	notesDir, dataDir := filepath.Join(root, "notes"), filepath.Join(root, "data")
	write(t, filepath.Join(notesDir, "docs", "a.md"), 10)
	write(t, filepath.Join(notesDir, "docs", "guides", "api", "b.md"), 20)
	write(t, filepath.Join(notesDir, "docs", "_attachments", "x-img.png"), 300)
	write(t, filepath.Join(notesDir, "docs", "_templates", "t.md"), 4)
	write(t, filepath.Join(notesDir, "empty", ".keep"), 0)
	write(t, filepath.Join(notesDir, ".archive", "docs", "old.md"), 50)
	write(t, filepath.Join(notesDir, ".archive", "gone", "older.md"), 7)
	write(t, filepath.Join(notesDir, "_templates", "w.md"), 5)
	write(t, filepath.Join(dataDir, "bedocu.db"), 1000)
	write(t, filepath.Join(dataDir, "bedocu.db-wal"), 100)
	write(t, filepath.Join(dataDir, "bedocu.db-shm"), 32)
	write(t, filepath.Join(dataDir, "avatars", "a.png"), 40)
	write(t, filepath.Join(dataDir, "postgres", "base", "1"), 9999)
	if err := os.Symlink(filepath.Join(dataDir, "bedocu.db"), filepath.Join(notesDir, "docs", "link.md")); err != nil {
		t.Fatal(err)
	}

	s := New(Options{NotesDir: notesDir, DataDir: dataDir, SQLitePath: filepath.Join(dataDir, "bedocu.db")})
	u, err := s.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		got, want int64
	}{
		{"notes", u.Notes, 10 + 20 + 4 + 0 + 5},
		{"attachments", u.Attachments, 300},
		{"archive", u.Archive, 57},
		{"database (file + wal)", u.Database, 1100},
		{"data without the database", u.Data, 40},
		{"docs notes", u.Projects["docs"].Notes, 34},
		{"docs attachments", u.Projects["docs"].Attachments, 300},
		{"docs archive", u.Projects["docs"].Archive, 50},
		{"docs total", u.Projects["docs"].Total(), 384},
		{"archive of a project without a directory", u.Projects["gone"].Archive, 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Fatalf("%s = %d, want %d", tc.name, tc.got, tc.want)
			}
		})
	}
}

func TestCache(t *testing.T) {
	root := t.TempDir()
	now := time.Unix(1000, 0)
	s := New(Options{NotesDir: root, Now: func() time.Time { return now }})
	ctx := context.Background()
	write(t, filepath.Join(root, "p", "a.md"), 10)
	if u, _ := s.Get(ctx); u.Notes != 10 {
		t.Fatalf("first = %d", u.Notes)
	}
	write(t, filepath.Join(root, "p", "b.md"), 5)
	now = now.Add(DefaultTTL - time.Second)
	if u, _ := s.Get(ctx); u.Notes != 10 {
		t.Fatalf("within TTL = %d, want the cached 10", u.Notes)
	}
	now = now.Add(2 * time.Second)
	if u, _ := s.Get(ctx); u.Notes != 15 {
		t.Fatalf("after TTL = %d, want 15", u.Notes)
	}
}

func TestMissingDirs(t *testing.T) {
	root := t.TempDir()
	s := New(Options{NotesDir: filepath.Join(root, "nope"), DataDir: filepath.Join(root, "nada")})
	u, err := s.Get(context.Background())
	if err != nil || u.Notes != 0 || u.Data != 0 || len(u.Projects) != 0 {
		t.Fatalf("usage = %+v, %v", u, err)
	}
}

// TestDatabaseSize asks the engine under test (SQLite here, the server with
// BEDOCU_TEST_DB) for a positive size.
func TestDatabaseSize(t *testing.T) {
	o := dbtest.Options(t)
	d, err := db.Open(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	u, err := New(Options{DB: d, SQLitePath: o.Path}).Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if u.Database <= 0 {
		t.Fatalf("database size = %d, want > 0", u.Database)
	}
}
