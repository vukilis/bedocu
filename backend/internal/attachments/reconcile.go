package attachments

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"

	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/notes"
)

// ReconcileStats counts what Reconcile did.
type ReconcileStats struct {
	Indexed int // files that got a row
	Skipped int // files left without a row (bad name, type or size); logged
}

// Reconcile records files in notes/<category>/_attachments/ that have no
// row, e.g. after a backup was unzipped into notes/ or a category folder was
// copied in by hand, so documents' relative links to them resolve again. It
// runs at startup after notes.Service.Reconcile (which creates the category
// rows) and before the server listens, so it takes no locks. The same rules
// as Import apply: the stored name must stay usable in a link, and the
// sniffed type and the size must be allowed. Existing rows are left alone,
// and so are rows whose file is gone (Open answers ErrNotFound for them).
func (s *Service) Reconcile(ctx context.Context) (ReconcileStats, error) {
	var st ReconcileStats
	cats, err := s.db.Read.ListCategories(ctx)
	if err != nil {
		return st, fmt.Errorf("attachments: reconcile: list categories: %w", err)
	}
	for _, cat := range cats {
		if err := s.reconcileCategory(ctx, cat, &st); err != nil {
			return st, err
		}
	}
	return st, nil
}

func (s *Service) reconcileCategory(ctx context.Context, cat gen.Category, st *ReconcileStats) error {
	store := s.notes.Store()
	dir := cat.Slug + "/" + notes.AttachmentsDir
	entries, err := store.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("attachments: reconcile: read %s: %w", dir, err)
	}
	names, err := s.db.Read.ListCategoryAttachmentNames(ctx, cat.ID)
	if err != nil {
		return fmt.Errorf("attachments: reconcile: list %s: %w", dir, err)
	}
	known := make(map[string]bool, len(names))
	for _, n := range names {
		known[n] = true
	}
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() || name[0] == '.' || known[name] {
			continue // directories, symlinks, dotfiles, tracked files
		}
		skip := func(reason string) {
			s.logger.WarnContext(ctx, "reconcile: attachment not indexed", "path", dir+"/"+name, "reason", reason)
			st.Skipped++
		}
		if !validStoredName(name) {
			skip("file name must use only letters, digits, '.', '_' and '-'")
			continue
		}
		row, reason, err := s.indexFile(ctx, cat, dir+"/"+name, name)
		if err != nil {
			return err
		}
		if reason != "" {
			skip(reason)
			continue
		}
		s.logger.InfoContext(ctx, "reconcile: attachment indexed", "path", dir+"/"+name, "mime", row.MimeType)
		st.Indexed++
	}
	return nil
}

// indexFile sniffs and size-checks one untracked file and inserts its row.
// A non-empty reason means the file was not indexed.
func (s *Service) indexFile(ctx context.Context, cat gen.Category, rel, name string) (gen.Attachment, string, error) {
	f, err := s.notes.Store().Open(rel)
	if err != nil {
		return gen.Attachment{}, "", fmt.Errorf("attachments: reconcile: open %s: %w", rel, err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return gen.Attachment{}, "", fmt.Errorf("attachments: reconcile: stat %s: %w", rel, err)
	}
	switch {
	case fi.Size() == 0:
		return gen.Attachment{}, "empty file", nil
	case fi.Size() > s.opts.MaxBytes:
		return gen.Attachment{}, fmt.Sprintf("larger than the upload limit (%d MB)", s.opts.MaxBytes>>20), nil
	}
	head := make([]byte, sniffLen)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return gen.Attachment{}, "", fmt.Errorf("attachments: reconcile: read %s: %w", rel, err)
	}
	mimeType := sniff(head[:n])
	if !slices.Contains(s.opts.AllowedTypes, mimeType) {
		return gen.Attachment{}, "type " + mimeType + " is not allowed", nil
	}
	row, err := s.db.Write.CreateAttachment(ctx, gen.CreateAttachmentParams{
		CategoryID: cat.ID, StoredName: name, Name: importedDisplayName(name),
		MimeType: mimeType, SizeBytes: fi.Size(), Now: fi.ModTime().UnixMilli(),
	})
	if err != nil {
		return row, "", fmt.Errorf("attachments: reconcile: insert %s: %w", rel, err)
	}
	return row, "", nil
}
