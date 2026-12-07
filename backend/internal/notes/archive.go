package notes

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/vukilis/bedocu/internal/db/gen"
)

// The archive: ArchiveDocument (service.go) moves a document to
// notes/.archive/<cat>/[<folder>/]<doc>.md; this file lists, restores and
// permanently deletes archived documents.

// ArchiveFilter selects a page of the archive list.
type ArchiveFilter struct {
	UserID     int64
	IsAdmin    bool
	CategoryID int64  // 0 = every readable category
	Cursor     string // "" = first page
	Limit      int    // 1..MaxPageSize (other values: MaxPageSize)
}

// ListArchived returns one page of the archived documents in the user's
// readable categories, newest archived first, and the next cursor ("" = last
// page). Permission filtering happens inside the SQL query.
func (s *Service) ListArchived(ctx context.Context, f ArchiveFilter) ([]gen.ListArchivedDocumentsRow, string, error) {
	limit := f.Limit
	if limit <= 0 || limit > MaxPageSize {
		limit = MaxPageSize
	}
	p := gen.ListArchivedDocumentsParams{
		UserID: f.UserID, IsAdmin: boolInt(f.IsAdmin), CategoryID: f.CategoryID, Lim: int64(limit) + 1,
	}
	if f.Cursor != "" {
		at, id, err := decodeVersionCursor(f.Cursor)
		if err != nil {
			return nil, "", err
		}
		p.BeforeAt, p.BeforeID = at, id
	}
	rows, err := s.db.Read.ListArchivedDocuments(ctx, p)
	if err != nil {
		return nil, "", fmt.Errorf("list archived documents: %w", err)
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[limit-1]
		next = encodeVersionCursor(last.ArchivedAt, last.ID)
	}
	return rows, next, nil
}

// ArchivedDocumentMeta returns the metadata of an archived document
// (ErrNotFound for missing or active ones). Handlers use it to find the
// category for rbac.
func (s *Service) ArchivedDocumentMeta(ctx context.Context, id int64) (gen.GetDocumentRow, error) {
	row, err := s.db.Read.GetDocument(ctx, id)
	if err != nil {
		return row, notFound(err)
	}
	if row.ArchivedAt == nil {
		return row, ErrNotFound
	}
	return row, nil
}

// RestoreDocument moves an archived document back to
// notes/<cat>/[<folder>/]<slug>.md and clears archived_at. If its slug was
// taken in the meantime it gets a suffix (-2, -3, ...). A file that is gone
// from the archive restores the row only (the document reads as missing). The
// caller has checked write access to the category.
func (s *Service) RestoreDocument(ctx context.Context, userID, id int64) (Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	row, err := s.db.Read.GetDocument(ctx, id)
	if err != nil {
		return Document{}, notFound(err)
	}
	if row.ArchivedAt == nil {
		return Document{}, ErrNotFound
	}
	cat, err := s.db.Read.GetCategory(ctx, row.CategoryID)
	if err != nil {
		return Document{}, fmt.Errorf("restore document: %w", err)
	}
	slug, err := s.allocDocSlug(ctx, cat.ID, cat.Slug, row.Folder, row.Slug, "")
	if err != nil {
		return Document{}, fmt.Errorf("restore document: %w", err)
	}
	dest, err := DocumentRel(cat.Slug, row.Folder, slug)
	if err != nil {
		return Document{}, err
	}

	ex, err := s.store.Exists(row.Path)
	if err != nil {
		return Document{}, err
	}
	if ex {
		if err := s.store.Rename(row.Path, dest); err != nil {
			return Document{}, fmt.Errorf("restore document: %w", err)
		}
	}
	// The restored text goes back into the search index (same transaction).
	// Public links stay revoked: archiving ended them for good.
	var content string
	if ex {
		var missing bool
		if content, missing, err = s.readContent(dest); err == nil && missing {
			ex = false
		}
	}
	if err == nil {
		err = s.db.WithRawTx(ctx, func(tx *sql.Tx, q *gen.Queries) error {
			n, err := q.RestoreArchivedDocument(ctx, gen.RestoreArchivedDocumentParams{
				Slug: slug, Path: dest, Now: s.now().UnixMilli(), UserID: &userID, ID: id,
			})
			if err == nil && n != 1 {
				err = errStaleRow
			}
			if err != nil || !ex {
				return err
			}
			return FTSIndex(ctx, tx, id, row.Title, content)
		})
	}
	if err != nil {
		if ex {
			if rerr := s.store.Rename(dest, row.Path); rerr != nil {
				s.logger.ErrorContext(ctx, "restore document: undo move failed", "from", dest, "to", row.Path, "err", rerr)
			}
		}
		return Document{}, fmt.Errorf("restore document: %w", err)
	}
	if ex {
		s.pruneEmptyFolders(ctx, row.Path)
	}
	return s.loadDocument(ctx, s.db.Write, id)
}

// PurgeDocument permanently deletes an archived document: its row (with its
// versions) and its file under notes/.archive/. Active documents are
// ErrNotFound: they must be archived first. Attachments stay (other documents
// may link to them) and lose their document link. It returns the deleted row
// for the audit log. The caller has checked write access to the category.
//
// Everything else that belongs to a document and must go with it (search
// index rows, share links, ...) is deleted inside the transaction below.
func (s *Service) PurgeDocument(ctx context.Context, id int64) (gen.GetDocumentRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	row, err := s.db.Read.GetDocument(ctx, id)
	if err != nil {
		return row, notFound(err)
	}
	if row.ArchivedAt == nil {
		return row, ErrNotFound
	}
	// document_shares rows go with the row (ON DELETE CASCADE); archived
	// documents have no search entry, FTSRemove only guards against drift.
	err = s.db.WithRawTx(ctx, func(tx *sql.Tx, q *gen.Queries) error {
		n, err := q.DeleteArchivedDocument(ctx, id)
		if err == nil && n != 1 {
			err = errStaleRow
		}
		if err != nil {
			return err
		}
		return FTSRemove(ctx, tx, id)
	})
	if err != nil {
		return row, fmt.Errorf("purge document: %w", err)
	}
	// The row is gone; a file left behind under .archive/ is harmless
	// (reconcile skips dot directories), so only log a failed removal.
	if err := s.store.Remove(row.Path); err != nil {
		s.logger.ErrorContext(ctx, "purge document: remove file", "path", row.Path, "err", err)
		return row, nil
	}
	s.pruneEmptyFolders(ctx, row.Path)
	return row, nil
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
