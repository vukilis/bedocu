package notes

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/events"
)

// The archive: ArchiveDocument (service.go) moves a document to
// notes/.archive/<project>/[<collection>/[<folder>/]]<doc>.md; this file lists, restores and
// permanently deletes archived documents.

// ArchiveFilter selects a page of the archive list.
type ArchiveFilter struct {
	UserID    int64
	IsAdmin   bool
	ProjectID int64  // 0 = every readable project
	Cursor    string // "" = first page
	Limit     int    // 1..MaxPageSize (other values: MaxPageSize)
}

// ListArchived returns one page of the archived documents in the user's
// readable projects, newest archived first, and the next cursor ("" = last
// page). Permission filtering happens inside the SQL query.
func (s *Service) ListArchived(ctx context.Context, f ArchiveFilter) ([]gen.ListArchivedDocumentsRow, string, error) {
	limit := f.Limit
	if limit <= 0 || limit > MaxPageSize {
		limit = MaxPageSize
	}
	p := gen.ListArchivedDocumentsParams{
		UserID: f.UserID, IsAdmin: boolInt(f.IsAdmin), ProjectID: f.ProjectID, Lim: int64(limit) + 1,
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
// project for rbac.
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

// RestoreDocument moves an archived document back to its stored location
// (notes/<project>/[<collection>/[<folder>/]]<slug>.md, with the current
// slugs) and clears archived_at. If its slug was
// taken in the meantime it gets a suffix (-2, -3, ...). A file that is gone
// from the archive restores the row only (the document reads as missing). The
// caller has checked write access to the project.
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
	p, err := documentPlace(ctx, s.db.Read, row)
	if err != nil {
		return Document{}, fmt.Errorf("restore document: %w", err)
	}
	slug, err := s.allocDocSlug(ctx, p, row.Slug, "")
	if err != nil {
		return Document{}, fmt.Errorf("restore document: %w", err)
	}
	dest, err := DocumentRel(p.project.Slug, p.dir, slug)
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
		err = s.db.WithRawTx(ctx, func(tx *db.Tx, q gen.Querier) error {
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
	s.publish(events.Event{
		Type: events.DocumentRestored, ActorID: userID, ProjectID: row.ProjectID, CollectionID: idOf(row.CollectionID),
		DocumentID: id, Meta: map[string]any{"title": row.Title},
	})
	return s.loadDocument(ctx, s.db.Write, id)
}

// PurgeDocument permanently deletes an archived document: its row (with its
// versions) and its file under notes/.archive/. Active documents are
// ErrNotFound: they must be archived first. Attachments stay (other documents
// may link to them) and lose their document link. It returns the deleted row
// for the audit log. The caller has checked write access to the project.
//
// Everything else that belongs to a document and must go with it (search
// index rows, share links, ...) is deleted inside the transaction below.
func (s *Service) PurgeDocument(ctx context.Context, id int64) (gen.GetDocumentRow, error) {
	return s.purgeDocument(ctx, id, false)
}

// purgeDocument is PurgeDocument; expired marks an archive retention delete
// (events meta).
func (s *Service) purgeDocument(ctx context.Context, id int64, expired bool) (gen.GetDocumentRow, error) {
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
	err = s.db.WithRawTx(ctx, func(tx *db.Tx, q gen.Querier) error {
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
	meta := map[string]any{"title": row.Title}
	actor := int64(0)
	if expired {
		meta["expired"] = true
	} else {
		actor = actorID(ctx, 0)
	}
	// The row is gone for good: announce it whatever happens to the file.
	s.publish(events.Event{
		Type: events.DocumentDeleted, ActorID: actor, ProjectID: row.ProjectID, CollectionID: idOf(row.CollectionID),
		DocumentID: id, Meta: meta,
	})
	// The row is gone; a file left behind under .archive/ is harmless
	// (reconcile skips dot directories), so only log a failed removal.
	if err := s.store.Remove(row.Path); err != nil {
		s.logger.ErrorContext(ctx, "purge document: remove file", "path", row.Path, "err", err)
		return row, nil
	}
	s.pruneEmptyFolders(ctx, row.Path)
	return row, nil
}

// purgeExpiredChunk bounds how many expired documents one query lists.
const purgeExpiredChunk = 100

// PurgeExpired permanently deletes every archived document archived before
// cutoff (PurgeDocument each) and calls onPurged with each deleted row, for
// the audit log. One failed document is logged and skipped; the next run
// tries it again.
func (s *Service) PurgeExpired(ctx context.Context, cutoff time.Time, onPurged func(gen.GetDocumentRow)) (int, error) {
	total := 0
	failed := map[int64]bool{}
	for {
		ids, err := s.db.Read.ListExpiredArchivedDocuments(ctx, gen.ListExpiredArchivedDocumentsParams{
			Before: cutoff.UnixMilli(), Lim: int64(purgeExpiredChunk + len(failed)),
		})
		if err != nil {
			return total, fmt.Errorf("purge expired archive: %w", err)
		}
		progressed := false
		for _, id := range ids {
			if failed[id] {
				continue
			}
			if err := ctx.Err(); err != nil {
				return total, err
			}
			row, err := s.purgeDocument(ctx, id, true)
			switch {
			case err == nil:
				total++
				progressed = true
				if onPurged != nil {
					onPurged(row)
				}
			case errors.Is(err, ErrNotFound): // restored or deleted meanwhile
				progressed = true
			default:
				failed[id] = true
				s.logger.ErrorContext(ctx, "purge expired archive", "document_id", id, "err", err)
			}
		}
		if !progressed || len(ids) < purgeExpiredChunk+len(failed) {
			return total, nil
		}
	}
}

// RunArchiveRetention deletes archived documents older than retention right
// away and then every interval until ctx is done.
func (s *Service) RunArchiveRetention(ctx context.Context, retention, interval time.Duration, onPurged func(gen.GetDocumentRow)) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		n, err := s.PurgeExpired(ctx, s.now().Add(-retention), onPurged)
		if err != nil && ctx.Err() == nil {
			s.logger.ErrorContext(ctx, "archive retention", "err", err)
		}
		if n > 0 {
			s.logger.InfoContext(ctx, "archive retention: deleted expired documents", "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
