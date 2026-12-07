package notes

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/vukilis/bedocu/internal/db/gen"
)

// Attachment files live at notes/<category-slug>/_attachments/<stored-name>.
// Uploads are first streamed to notes/.uploads/ (a dot directory, ignored by
// reconcile) without any lock, then renamed into the category directory
// under the service's read lock, so a concurrent category rename (write
// lock) never leaves a file behind in the old directory.

// UploadsDir holds staged (in-flight) uploads below the notes root.
const UploadsDir = ".uploads"

// ErrTooLarge is returned when a staged upload exceeds its size limit.
var ErrTooLarge = errors.New("notes: file too large")

// AttachmentRel returns <catSlug>/_attachments/<storedName>. storedName must
// be a single safe path element.
func AttachmentRel(catSlug, storedName string) (string, error) {
	if !ValidSlug(catSlug) || storedName == "" || storedName != filepath.Base(storedName) ||
		storedName[0] == '.' || filepath.ToSlash(storedName) != storedName {
		return "", fmt.Errorf("%w: attachment %q/%q", ErrUnsafePath, catSlug, storedName)
	}
	return catSlug + "/" + AttachmentsDir + "/" + storedName, nil
}

// StageUpload streams r into a new temp file under .uploads/ and returns its
// relative path and size. More than maxBytes bytes yields ErrTooLarge (the
// temp file is removed). The caller commits or removes the staged file.
func (s *Store) StageUpload(r io.Reader, maxBytes int64) (rel string, size int64, err error) {
	if err := s.root.MkdirAll(UploadsDir, dirMode); err != nil {
		return "", 0, fmt.Errorf("notes: mkdir %s: %w", UploadsDir, err)
	}
	var rnd [12]byte
	_, _ = rand.Read(rnd[:])
	rel = UploadsDir + "/" + hex.EncodeToString(rnd[:])
	f, err := s.root.OpenFile(filepath.FromSlash(rel), os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode)
	if err != nil {
		return "", 0, fmt.Errorf("notes: create staged upload: %w", err)
	}
	size, werr := io.Copy(f, io.LimitReader(r, maxBytes+1))
	if werr == nil && size > maxBytes {
		werr = ErrTooLarge
	}
	if werr == nil {
		werr = f.Sync()
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = s.root.Remove(filepath.FromSlash(rel))
		if errors.Is(werr, ErrTooLarge) {
			return "", 0, werr
		}
		return "", 0, fmt.Errorf("notes: write staged upload: %w", werr)
	}
	return rel, size, nil
}

// CleanStagedUploads removes leftovers in .uploads/ (from a crash mid-upload).
// Call it on startup, before serving.
func (s *Store) CleanStagedUploads() error {
	entries, err := s.ReadDir(UploadsDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := s.Remove(UploadsDir + "/" + e.Name()); err != nil {
			return err
		}
	}
	return nil
}

// CopyFile copies from to to (temp file + fsync + rename) and reports whether
// it created to. An existing to is left alone (false, nil).
func (s *Store) CopyFile(from, to string) (bool, error) {
	pf, err := s.check(from)
	if err != nil {
		return false, err
	}
	pt, err := s.check(to)
	if err != nil {
		return false, err
	}
	if _, err := s.root.Lstat(pt); err == nil {
		return false, nil
	}
	src, err := s.root.Open(pf)
	if err != nil {
		return false, fmt.Errorf("notes: copy %s: %w", from, err)
	}
	defer src.Close()
	dir := filepath.Dir(pt)
	if err := s.root.MkdirAll(dir, dirMode); err != nil {
		return false, fmt.Errorf("notes: mkdir %s: %w", dir, err)
	}
	var rnd [8]byte
	_, _ = rand.Read(rnd[:])
	tmp := filepath.Join(dir, tmpPrefix+hex.EncodeToString(rnd[:]))
	dst, err := s.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode)
	if err != nil {
		return false, fmt.Errorf("notes: create temp file: %w", err)
	}
	_, werr := io.Copy(dst, src)
	if werr == nil {
		werr = dst.Sync()
	}
	if cerr := dst.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		if _, err := s.root.Lstat(pt); err == nil { // appeared meanwhile
			_ = s.root.Remove(tmp)
			return false, nil
		}
		werr = s.root.Rename(tmp, pt)
	}
	if werr != nil {
		_ = s.root.Remove(tmp)
		return false, fmt.Errorf("notes: copy %s → %s: %w", from, to, werr)
	}
	return true, s.syncDir(dir)
}

// copyLinkedAttachments copies the attachments a moving document links to
// from category from to category to (files whose source is gone are
// skipped). It returns the stored names now present in to, and the relative
// paths it created, for rollback.
func (s *Service) copyLinkedAttachments(ctx context.Context, from, to gen.Category, names []string) (present, created []string, err error) {
	for _, name := range names {
		src, err := AttachmentRel(from.Slug, name)
		if err != nil {
			continue // not a stored name we could have written
		}
		dst, err := AttachmentRel(to.Slug, name)
		if err != nil {
			continue
		}
		ok, err := s.store.CopyFile(src, dst)
		if errors.Is(err, fs.ErrNotExist) {
			s.logger.WarnContext(ctx, "move document: linked attachment is missing", "path", src)
			continue
		}
		if err != nil {
			s.removeFiles(ctx, created)
			return nil, nil, err
		}
		if ok {
			created = append(created, dst)
		}
		present = append(present, name)
	}
	return present, created, nil
}

func (s *Service) removeFiles(ctx context.Context, rels []string) {
	for _, rel := range rels {
		if err := s.store.Remove(rel); err != nil {
			s.logger.ErrorContext(ctx, "remove file", "path", rel, "err", err)
		}
	}
}

// Open opens rel for reading. The caller closes the file.
func (s *Store) Open(rel string) (*os.File, error) {
	p, err := s.check(rel)
	if err != nil {
		return nil, err
	}
	return s.root.Open(p)
}

// CommitAttachment moves the staged upload to
// <category-slug>/_attachments/<storedName> and then calls insert (which
// records the DB row) while holding the read lock. If insert fails the file
// is removed again. A missing category is ErrNotFound.
func (s *Service) CommitAttachment(ctx context.Context, categoryID int64, staged, storedName string, insert func(cat gen.Category) error) error {
	s.mu.RLock()
	defer s.mu.RUnlock()

	cat, err := s.db.Read.GetCategory(ctx, categoryID)
	if err != nil {
		return notFound(err)
	}
	rel, err := AttachmentRel(cat.Slug, storedName)
	if err != nil {
		return err
	}
	if err := s.store.Rename(staged, rel); err != nil {
		return fmt.Errorf("commit attachment: %w", err)
	}
	if err := insert(cat); err != nil {
		if rerr := s.store.Remove(rel); rerr != nil {
			s.logger.ErrorContext(ctx, "commit attachment: remove orphan file", "path", rel, "err", rerr)
		}
		return err
	}
	return nil
}

// OpenAttachment opens notes/<category-slug>/_attachments/<storedName>.
// A missing category or file is ErrNotFound.
func (s *Service) OpenAttachment(ctx context.Context, categoryID int64, storedName string) (*os.File, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	cat, err := s.db.Read.GetCategory(ctx, categoryID)
	if err != nil {
		return nil, notFound(err)
	}
	rel, err := AttachmentRel(cat.Slug, storedName)
	if err != nil {
		return nil, ErrNotFound
	}
	f, err := s.store.Open(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("open attachment: %w", err)
	}
	return f, nil
}

// RemoveAttachment calls remove (which deletes the DB row) and then deletes
// notes/<category-slug>/_attachments/<storedName>, while holding the read
// lock (a category rename takes the write lock, so the slug can't change
// underneath). If remove fails the file stays. A file that is already gone is
// not an error; a failed file removal is only logged, since the row is gone.
func (s *Service) RemoveAttachment(ctx context.Context, categoryID int64, storedName string, remove func() error) error {
	s.mu.RLock()
	defer s.mu.RUnlock()

	cat, err := s.db.Read.GetCategory(ctx, categoryID)
	if err != nil {
		return notFound(err)
	}
	rel, err := AttachmentRel(cat.Slug, storedName)
	if err != nil {
		return err
	}
	if err := remove(); err != nil {
		return err
	}
	if err := s.store.Remove(rel); err != nil {
		s.logger.ErrorContext(ctx, "remove attachment file", "path", rel, "err", err)
	}
	return nil
}
