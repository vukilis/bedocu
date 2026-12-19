// Package diskusage measures how much disk the instance uses (v6.0.0, admin
// dashboard and Admin → Projects): notes, attachments and the archive per
// project, the database and the rest of the data directory. The result is
// computed by walking the directories and kept in memory for a short time,
// so repeated dashboard loads don't rescan the disk.
package diskusage

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/notes"
)

// DefaultTTL is how long a measurement is reused.
const DefaultTTL = 60 * time.Second

// Project is the disk use of one project directory (by slug).
type Project struct {
	Notes       int64 // notes/<slug> without _attachments
	Attachments int64 // notes/<slug>/_attachments
	Archive     int64 // notes/.archive/<slug>
}

// Total is the project's size on disk.
func (p Project) Total() int64 { return p.Notes + p.Attachments + p.Archive }

// Usage is one measurement in bytes. The parts don't overlap: Notes is
// notes/ without .archive and the projects' _attachments, Data is data/
// without the database files (SQLite's bedocu.db, -wal, -shm and the
// postgres/ and mariadb/ server directories compose keeps there).
type Usage struct {
	Notes       int64
	Attachments int64
	Archive     int64
	Database    int64
	Data        int64
	// Projects maps a project's directory slug to its share of Notes,
	// Attachments and Archive.
	Projects   map[string]Project
	MeasuredAt time.Time
}

// Options configure a Service.
type Options struct {
	NotesDir string
	DataDir  string
	// SQLitePath is the SQLite database file (its -wal is added); ignored
	// for the server engines, which are asked for their size (a leftover
	// bedocu.db then counts as data).
	SQLitePath string
	DB         *db.DB
	TTL        time.Duration // 0 = DefaultTTL
	Now        func() time.Time
}

// Service measures and caches disk usage. Safe for concurrent use: one
// caller measures while the others wait for its result.
type Service struct {
	o Options

	mu     sync.Mutex
	cached *Usage
}

// New returns a Service.
func New(o Options) *Service {
	if o.TTL <= 0 {
		o.TTL = DefaultTTL
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Service{o: o}
}

// Get returns the cached measurement, measuring again when it is older than
// the TTL.
func (s *Service) Get(ctx context.Context) (Usage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cached != nil && s.o.Now().Sub(s.cached.MeasuredAt) < s.o.TTL {
		return *s.cached, nil
	}
	u, err := s.measure(ctx)
	if err != nil {
		return Usage{}, err
	}
	s.cached = &u
	return u, nil
}

func (s *Service) measure(ctx context.Context) (Usage, error) {
	u := Usage{Projects: map[string]Project{}, MeasuredAt: s.o.Now()}
	if s.o.NotesDir != "" {
		if err := s.walkNotes(ctx, &u); err != nil {
			return Usage{}, err
		}
	}
	dbSize, err := s.databaseSize(ctx)
	if err != nil {
		return Usage{}, err
	}
	u.Database = dbSize
	if s.o.DataDir != "" {
		skip := map[string]bool{"postgres": true, "mariadb": true}
		sqlite := s.o.DB == nil || s.o.DB.Engine() == db.EngineSQLite
		if sqlite && s.o.SQLitePath != "" && filepath.Dir(filepath.Clean(s.o.SQLitePath)) == filepath.Clean(s.o.DataDir) {
			base := filepath.Base(s.o.SQLitePath)
			for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
				skip[base+suffix] = true
			}
		}
		n, err := dirSize(ctx, s.o.DataDir, skip)
		if err != nil {
			return Usage{}, err
		}
		u.Data = n
	}
	return u, nil
}

// walkNotes sizes notes/: top-level directories are projects (their
// _attachments counted apart), .archive/<slug> is each project's archive;
// anything else (workspace templates, upload staging, loose files) counts
// as notes.
func (s *Service) walkNotes(ctx context.Context, u *Usage) error {
	entries, err := os.ReadDir(s.o.NotesDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("diskusage: read %s: %w", s.o.NotesDir, err)
	}
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		path := filepath.Join(s.o.NotesDir, e.Name())
		switch {
		case e.Name() == notes.ArchiveDir && e.IsDir():
			if err := s.walkArchive(ctx, u, path); err != nil {
				return err
			}
		case e.Type()&fs.ModeSymlink != 0:
			// never followed
		case e.IsDir():
			p := u.Projects[e.Name()]
			att, err := dirSize(ctx, filepath.Join(path, notes.AttachmentsDir), nil)
			if err != nil {
				return err
			}
			all, err := dirSize(ctx, path, map[string]bool{notes.AttachmentsDir: true})
			if err != nil {
				return err
			}
			p.Notes, p.Attachments = all, att
			u.Projects[e.Name()] = p
			u.Notes += all
			u.Attachments += att
		default:
			u.Notes += fileSize(e)
		}
	}
	return nil
}

func (s *Service) walkArchive(ctx context.Context, u *Usage, root string) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil // unreadable: counted as empty
	}
	for _, e := range entries {
		switch {
		case e.Type()&fs.ModeSymlink != 0:
		case e.IsDir():
			n, err := dirSize(ctx, filepath.Join(root, e.Name()), nil)
			if err != nil {
				return err
			}
			p := u.Projects[e.Name()]
			p.Archive = n
			u.Projects[e.Name()] = p
			u.Archive += n
		default:
			u.Archive += fileSize(e)
		}
	}
	return nil
}

// dirSize adds up the regular files below root. skip names entries directly
// in root to leave out. Unreadable directories and a missing root count as
// empty; symlinks are not followed.
func dirSize(ctx context.Context, root string, skip map[string]bool) (int64, error) {
	var total int64
	root = filepath.Clean(root)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == root || d == nil || d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path != root && len(skip) > 0 && filepath.Dir(path) == root && skip[d.Name()] {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			total += fileSize(d)
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("diskusage: walk %s: %w", root, err)
	}
	return total, nil
}

func fileSize(d fs.DirEntry) int64 {
	if !d.Type().IsRegular() {
		return 0
	}
	info, err := d.Info()
	if err != nil {
		return 0
	}
	return info.Size()
}

// databaseSize: the SQLite file plus its WAL, or the server's own figure.
func (s *Service) databaseSize(ctx context.Context) (int64, error) {
	var q string
	if s.o.DB != nil {
		switch s.o.DB.Engine() {
		case db.EnginePostgres:
			q = "SELECT pg_database_size(current_database())"
		case db.EngineMariaDB:
			q = "SELECT CAST(COALESCE(SUM(data_length + index_length), 0) AS SIGNED) FROM information_schema.tables WHERE table_schema = DATABASE()"
		}
	}
	if q == "" { // SQLite: the file and its write-ahead log
		var n int64
		if s.o.SQLitePath != "" {
			for _, p := range []string{s.o.SQLitePath, s.o.SQLitePath + "-wal"} {
				if info, err := os.Stat(p); err == nil {
					n += info.Size()
				}
			}
		}
		return n, nil
	}
	var n int64
	if err := s.o.DB.Reader().QueryRowContext(ctx, q).Scan(&n); err != nil {
		return 0, fmt.Errorf("diskusage: database size: %w", err)
	}
	return n, nil
}
