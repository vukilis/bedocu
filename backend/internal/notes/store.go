// Package notes is the filesystem document store: Markdown files under the
// notes root (notes/<project-slug>/<doc-slug>.md), their SQLite metadata,
// versions, and the startup reconcile that keeps the two in sync.
//
// Path safety has three layers: every name that reaches the disk is a slug
// ([a-z0-9-], see ValidSlug) or a fixed reserved name; every relative path is
// checked with SafeJoin (no "..", no absolute paths, no NUL, no symlink
// escape); and all I/O goes through an os.Root, which the kernel-level
// openat-based implementation keeps inside the notes root even if a symlink
// appears between the check and the use.
package notes

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
)

// Reserved names inside the notes root and project directories.
const (
	ArchiveDir     = ".archive"     // notes/.archive/<project-slug>/[<collection>/[<folder>/]]<doc-slug>.md
	AttachmentsDir = "_attachments" // notes/<project-slug>/_attachments/<uuid>-<name>
	// MaxFolderDepth is the deepest folder nesting inside a collection
	// (notes/<project>/<collection>/a/b/c/... has depth 3 at c).
	MaxFolderDepth = 8
	fileExt        = ".md"
	tmpPrefix      = ".tmp-" // in-flight atomic writes; dotfiles are ignored by reconcile
	fileMode       = 0o640
	dirMode        = 0o750
)

// ErrUnsafePath is returned for a path that is not a plain relative path
// inside the notes root.
var ErrUnsafePath = errors.New("notes: unsafe path")

// SafeJoin joins elems onto root and returns the absolute result only if it
// stays inside root: each element must be relative and NUL-free, the joined
// path must be local (no ".." escape, not empty) and, after resolving
// symlinks of its longest existing prefix, still inside the resolved root.
func SafeJoin(root string, elems ...string) (string, error) {
	for _, e := range elems {
		if strings.IndexByte(e, 0) >= 0 || filepath.IsAbs(e) || strings.HasPrefix(e, "/") || strings.HasPrefix(e, `\`) {
			return "", fmt.Errorf("%w: %q", ErrUnsafePath, e)
		}
	}
	rel := filepath.Join(elems...)
	if rel == "" || rel == "." || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("%w: %q", ErrUnsafePath, rel)
	}
	full := filepath.Join(root, rel)

	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("notes: resolve root: %w", err)
	}
	for p := full; ; {
		real, err := filepath.EvalSymlinks(p)
		if err == nil {
			if !within(realRoot, real) {
				return "", fmt.Errorf("%w: %q escapes the notes root", ErrUnsafePath, rel)
			}
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("notes: resolve %q: %w", rel, err)
		}
		parent := filepath.Dir(p)
		if parent == p || !within(root, parent) {
			break
		}
		p = parent
	}
	return full, nil
}

func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && (rel == "." || filepath.IsLocal(rel))
}

// ProjectRel is the directory of a project, relative to the notes root.
func ProjectRel(catSlug string) (string, error) {
	if !ValidSlug(catSlug) {
		return "", fmt.Errorf("%w: project slug %q", ErrUnsafePath, catSlug)
	}
	return catSlug, nil
}

// ValidFolder reports whether folder is a folder path as stored in
// documents.folder: "" (the collection root) or 1..MaxFolderDepth valid
// slugs joined by "/".
func ValidFolder(folder string) bool { return validSlugPath(folder, MaxFolderDepth) }

// ValidDir reports whether dir is a directory relative to a project:
// "" (the project root) or a collection slug followed by a folder path
// ([<collection>/][<folder>], see JoinDir).
func ValidDir(dir string) bool { return validSlugPath(dir, MaxFolderDepth+1) }

func validSlugPath(p string, maxDepth int) bool {
	if p == "" {
		return true
	}
	parts := strings.Split(p, "/")
	if len(parts) > maxDepth {
		return false
	}
	for _, s := range parts {
		if !ValidSlug(s) {
			return false
		}
	}
	return true
}

// JoinDir is the directory relative to the project of a document in folder
// of the collection with slug collSlug ("" = the project root, where folder
// must be "").
func JoinDir(collSlug, folder string) string {
	switch {
	case collSlug == "":
		return folder
	case folder == "":
		return collSlug
	}
	return collSlug + "/" + folder
}

// DirRel is a directory inside a project (dir as in ValidDir), relative to
// the notes root (the project directory itself for dir "").
func DirRel(projectSlug, dir string) (string, error) {
	if !ValidSlug(projectSlug) || !ValidDir(dir) {
		return "", fmt.Errorf("%w: %q/%q", ErrUnsafePath, projectSlug, dir)
	}
	if dir == "" {
		return projectSlug, nil
	}
	return projectSlug + "/" + dir, nil
}

// DocumentRel is the path of an active document, relative to the notes root:
// <project>/[<dir>/]<doc>.md, dir as in ValidDir.
func DocumentRel(projectSlug, dir, docSlug string) (string, error) {
	d, err := DirRel(projectSlug, dir)
	if err != nil || !ValidSlug(docSlug) {
		return "", fmt.Errorf("%w: %q/%q/%q", ErrUnsafePath, projectSlug, dir, docSlug)
	}
	return d + "/" + docSlug + fileExt, nil
}

// ArchiveRel is the path of an archived document, relative to the notes root.
// The directory is kept so a restore can put the file back where it was.
func ArchiveRel(projectSlug, dir, docSlug string) (string, error) {
	rel, err := DocumentRel(projectSlug, dir, docSlug)
	if err != nil {
		return "", err
	}
	return ArchiveDir + "/" + rel, nil
}

// Store does all file I/O below the notes root. Paths are slash-separated
// and relative to the root.
type Store struct {
	dir  string
	root *os.Root
}

// OpenStore creates dir if needed and opens it as the notes root.
func OpenStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return nil, fmt.Errorf("notes: create root: %w", err)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("notes: root path: %w", err)
	}
	r, err := os.OpenRoot(abs)
	if err != nil {
		return nil, fmt.Errorf("notes: open root: %w", err)
	}
	return &Store{dir: abs, root: r}, nil
}

// Close releases the root handle.
func (s *Store) Close() error { return s.root.Close() }

// Dir returns the absolute notes root.
func (s *Store) Dir() string { return s.dir }

func (s *Store) check(rel string) (string, error) {
	if _, err := SafeJoin(s.dir, filepath.FromSlash(rel)); err != nil {
		return "", err
	}
	return filepath.FromSlash(rel), nil
}

// Read returns the content of rel.
func (s *Store) Read(rel string) ([]byte, error) {
	p, err := s.check(rel)
	if err != nil {
		return nil, err
	}
	return s.root.ReadFile(p)
}

// Stat returns file info of rel without following a final symlink.
func (s *Store) Stat(rel string) (fs.FileInfo, error) {
	p, err := s.check(rel)
	if err != nil {
		return nil, err
	}
	return s.root.Lstat(p)
}

// Exists reports whether anything (file, dir, symlink) exists at rel.
func (s *Store) Exists(rel string) (bool, error) {
	_, err := s.Stat(rel)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	default:
		return false, err
	}
}

// ReadDir lists a directory ("." for the root).
func (s *Store) ReadDir(rel string) ([]fs.DirEntry, error) {
	p := "."
	if rel != "." {
		var err error
		if p, err = s.check(rel); err != nil {
			return nil, err
		}
	}
	f, err := s.root.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.ReadDir(-1)
}

// MkdirAll creates directory rel and its parents.
func (s *Store) MkdirAll(rel string) error {
	p, err := s.check(rel)
	if err != nil {
		return err
	}
	return s.root.MkdirAll(p, dirMode)
}

// WriteAtomic replaces rel with data: write a temp file in the same
// directory, fsync it, rename it over rel, fsync the directory. Readers see
// either the old or the new content, never a torn file. It returns the stat
// of the written file.
func (s *Store) WriteAtomic(rel string, data []byte) (fs.FileInfo, error) {
	p, err := s.check(rel)
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(p)
	if err := s.root.MkdirAll(dir, dirMode); err != nil {
		return nil, fmt.Errorf("notes: mkdir %s: %w", dir, err)
	}
	var rnd [8]byte
	_, _ = rand.Read(rnd[:])
	tmp := filepath.Join(dir, tmpPrefix+hex.EncodeToString(rnd[:])+fileExt)

	f, err := s.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode)
	if err != nil {
		return nil, fmt.Errorf("notes: create temp file: %w", err)
	}
	_, werr := f.Write(data)
	if werr == nil {
		werr = f.Sync()
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = s.root.Rename(tmp, p)
	}
	if werr != nil {
		_ = s.root.Remove(tmp)
		return nil, fmt.Errorf("notes: write %s: %w", rel, werr)
	}
	if err := s.syncDir(dir); err != nil {
		return nil, err
	}
	return s.root.Lstat(p)
}

// Rename moves from to to (files or directories), creating to's parent, and
// fsyncs both parent directories. It fails if to already exists.
func (s *Store) Rename(from, to string) error {
	pf, err := s.check(from)
	if err != nil {
		return err
	}
	pt, err := s.check(to)
	if err != nil {
		return err
	}
	if _, err := s.root.Lstat(pt); err == nil {
		return fmt.Errorf("notes: rename %s: %w", to, fs.ErrExist)
	}
	if err := s.root.MkdirAll(filepath.Dir(pt), dirMode); err != nil {
		return fmt.Errorf("notes: mkdir %s: %w", path.Dir(to), err)
	}
	if err := s.root.Rename(pf, pt); err != nil {
		return fmt.Errorf("notes: rename %s → %s: %w", from, to, err)
	}
	if err := s.syncDir(filepath.Dir(pt)); err != nil {
		return err
	}
	if filepath.Dir(pf) != filepath.Dir(pt) {
		return s.syncDir(filepath.Dir(pf))
	}
	return nil
}

// Remove deletes a file or an empty directory. A missing rel is not an error.
func (s *Store) Remove(rel string) error {
	p, err := s.check(rel)
	if err != nil {
		return err
	}
	if err := s.root.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return s.syncDir(filepath.Dir(p))
}

// isNotEmpty reports whether err is "directory not empty" from Remove.
func isNotEmpty(err error) bool {
	return errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, syscall.EEXIST)
}

// syncDir fsyncs a directory so a rename/create/remove in it is durable.
func (s *Store) syncDir(dir string) error {
	d, err := s.root.Open(dir)
	if err != nil {
		return fmt.Errorf("notes: open dir %s: %w", dir, err)
	}
	defer d.Close()
	if err := d.Sync(); err != nil && !errors.Is(err, syscall.EINVAL) { // some filesystems can't fsync dirs
		return fmt.Errorf("notes: sync dir %s: %w", dir, err)
	}
	return nil
}
