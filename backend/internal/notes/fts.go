package notes

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

// Full-text index (documents_fts, migration 00004). sqlc cannot parse FTS5
// virtual tables (rowid, MATCH on the table name, bm25(), snippet()), so the
// statements in this file and in search.go are hand-written; everything else
// stays in internal/db/queries.
//
// Invariant: documents_fts has a row (rowid = documents.id) for every active
// document whose file is present, holding foldText(title) and
// foldText(plainText(content)) (Markdown syntax blanked, see plaintext.go).
// Writers keep it in sync in the same transaction as the documents row (CreateDocument, UpdateDocument, ArchiveDocument, reconcile).
// Reconcile also repairs any drift at startup (syncFTS), and Search joins
// documents and filters archived/missing rows, so a stale row is never shown.

// Only SQLite has a full-text index so far (FTS5); the other engines answer
// an errors.ErrUnsupported error until theirs is written.
func ftsUnsupported(e db.Engine) error {
	return fmt.Errorf("notes: full-text search on %s: %w", e, errors.ErrUnsupported)
}

// Control characters used as snippet() markers; foldText removes them from
// indexed text so they can only come from snippet().
const (
	markEllipsis = "\x01"
	markOpen     = "\x02"
	markClose    = "\x03"
)

// textFolder folds Serbian đ/Đ to d/D (unicode61's remove_diacritics cannot:
// đ has no Unicode decomposition) and blanks the snippet marker characters.
// Every replacement maps one rune to one rune, so folded text has the same
// rune offsets as the original (restoreSnippet relies on it).
var textFolder = strings.NewReplacer("đ", "d", "Đ", "D", markEllipsis, " ", markOpen, " ", markClose, " ")

// foldText is what the index stores and what queries are matched against.
func foldText(s string) string {
	if !strings.ContainsAny(s, "đĐ\x01\x02\x03") {
		return s
	}
	return textFolder.Replace(s)
}

// FTSIndex writes (or replaces) the search entry of document id. Call it in
// the transaction that writes the document row, whenever an active
// document's title or content changes or it becomes active again (restore
// from the archive).
func FTSIndex(ctx context.Context, ex db.Runner, id int64, title, content string) error {
	switch e := ex.Engine(); e {
	case db.EnginePostgres:
		return ftsIndexPostgres(ctx, ex, id, title, content)
	case db.EngineMariaDB:
		return ftsIndexMariaDB(ctx, ex, id, title, content)
	case db.EngineSQLite:
	default:
		return ftsUnsupported(e)
	}
	if _, err := ex.ExecContext(ctx, `DELETE FROM documents_fts WHERE rowid = ?`, id); err != nil {
		return fmt.Errorf("fts delete %d: %w", id, err)
	}
	if _, err := ex.ExecContext(ctx, `INSERT INTO documents_fts (rowid, title, content) VALUES (?, ?, ?)`,
		id, foldText(title), foldText(plainText(content))); err != nil {
		return fmt.Errorf("fts insert %d: %w", id, err)
	}
	return nil
}

// FTSRemove deletes the search entry of document id (archive, permanent
// delete). Call it in the transaction that archives or deletes the row.
func FTSRemove(ctx context.Context, ex db.Runner, id int64) error {
	switch e := ex.Engine(); e {
	case db.EnginePostgres:
		return ftsRemovePostgres(ctx, ex, id)
	case db.EngineMariaDB:
		return ftsRemoveMariaDB(ctx, ex, id)
	case db.EngineSQLite:
	default:
		return ftsUnsupported(e)
	}
	if _, err := ex.ExecContext(ctx, `DELETE FROM documents_fts WHERE rowid = ?`, id); err != nil {
		return fmt.Errorf("fts delete %d: %w", id, err)
	}
	return nil
}

// ftsBatch is how many documents syncFTS indexes per transaction.
const ftsBatch = 256

// syncFTS repairs the index at startup: drops entries of documents that are
// gone, archived or missing, and indexes active documents that have no entry
// (all of them on the first start after migration 00004, files that came
// back, rows written by code that bypassed FTSIndex). Returns how many
// entries were added and removed. Caller holds mu.
func (s *Service) syncFTS(ctx context.Context) (added, removed int, err error) {
	switch e := s.db.Engine(); e {
	case db.EnginePostgres:
		return s.syncFTSPostgres(ctx)
	case db.EngineMariaDB:
		return s.syncFTSMariaDB(ctx)
	case db.EngineSQLite:
	default:
		return 0, 0, ftsUnsupported(e)
	}
	res, err := s.db.Writer().ExecContext(ctx, `DELETE FROM documents_fts WHERE rowid NOT IN (
		SELECT id FROM documents WHERE archived_at IS NULL AND missing_at IS NULL)`)
	if err != nil {
		return 0, 0, fmt.Errorf("fts prune: %w", err)
	}
	n, _ := res.RowsAffected()
	removed = int(n)

	list, err := s.unindexedDocs(ctx)
	if err != nil {
		return 0, removed, err
	}
	for start := 0; start < len(list); start += ftsBatch {
		batch := list[start:min(start+ftsBatch, len(list))]
		err := s.db.WithRawTx(ctx, func(tx *db.Tx, _ gen.Querier) error {
			for _, t := range batch {
				b, err := s.store.Read(t.path)
				if errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrUnsafePath) {
					continue // reconcile marks it missing on the next start
				}
				if err != nil {
					return fmt.Errorf("read %s: %w", t.path, err)
				}
				if err := FTSIndex(ctx, tx, t.id, t.title, string(b)); err != nil {
					return err
				}
				added++
			}
			return nil
		})
		if err != nil {
			return added, removed, fmt.Errorf("fts index: %w", err)
		}
	}
	return added, removed, nil
}

type unindexedDoc struct {
	id          int64
	title, path string
}

// unindexedDocs lists active, present documents without an index entry.
func (s *Service) unindexedDocs(ctx context.Context) ([]unindexedDoc, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT d.id, d.title, d.path FROM documents d
		WHERE d.archived_at IS NULL AND d.missing_at IS NULL
		  AND NOT EXISTS (SELECT 1 FROM documents_fts f WHERE f.rowid = d.id)
		ORDER BY d.id`)
	if err != nil {
		return nil, fmt.Errorf("fts list unindexed: %w", err)
	}
	defer rows.Close()
	var list []unindexedDoc
	for rows.Next() {
		var t unindexedDoc
		if err := rows.Scan(&t.id, &t.title, &t.path); err != nil {
			return nil, fmt.Errorf("fts list unindexed: %w", err)
		}
		list = append(list, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("fts list unindexed: %w", err)
	}
	return list, nil
}
