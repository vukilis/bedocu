package notes

import (
	"context"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"

	"github.com/vukilis/bedocu/internal/db/gen"
)

// Version history: snapshots are written by snapshotVersion (CreateDocument,
// UpdateDocument); this file reads and restores them.

// Cursor of ListVersions: base64url("<created_at>:<id>") of the last row.
func encodeVersionCursor(createdAt, id int64) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(createdAt, 10) + ":" + strconv.FormatInt(id, 10)))
}

func decodeVersionCursor(c string) (createdAt, id int64, err error) {
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return 0, 0, invalid("invalid cursor")
	}
	atStr, idStr, ok := strings.Cut(string(b), ":")
	createdAt, err1 := strconv.ParseInt(atStr, 10, 64)
	id, err2 := strconv.ParseInt(idStr, 10, 64)
	if !ok || err1 != nil || err2 != nil || id <= 0 {
		return 0, 0, invalid("invalid cursor")
	}
	return createdAt, id, nil
}

// ListVersions returns one page of a document's versions, newest first, and
// the cursor of the next page ("" = last page). The caller has checked read
// access to the document.
func (s *Service) ListVersions(ctx context.Context, docID int64, cursor string, limit int) ([]gen.ListDocumentVersionsRow, string, error) {
	if limit <= 0 || limit > MaxPageSize {
		limit = MaxPageSize
	}
	p := gen.ListDocumentVersionsParams{DocumentID: docID, Lim: int64(limit) + 1}
	if cursor != "" {
		at, id, err := decodeVersionCursor(cursor)
		if err != nil {
			return nil, "", err
		}
		p.BeforeAt, p.BeforeID = at, id
	}
	rows, err := s.db.Read.ListDocumentVersions(ctx, p)
	if err != nil {
		return nil, "", fmt.Errorf("list versions: %w", err)
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[limit-1]
		next = encodeVersionCursor(last.CreatedAt, last.ID)
	}
	return rows, next, nil
}

// GetVersion returns one version (with content) of document docID.
func (s *Service) GetVersion(ctx context.Context, docID, versionID int64) (gen.GetDocumentVersionRow, error) {
	v, err := s.db.Read.GetDocumentVersion(ctx, gen.GetDocumentVersionParams{ID: versionID, DocumentID: docID})
	if err != nil {
		return v, notFound(err)
	}
	return v, nil
}

// RestoreVersion saves the title and content of version versionID as the
// document's new current state (an explicit save, so it snapshots a new
// version). The category and folder stay; a version written in another
// folder or category has its attachment links rebased (and the linked files
// copied) as on a move, see UpdateDocument. Versions from before migration
// 00009 don't know their location and are restored as written.
// expectedVersion works as in UpdateDocument (*ConflictError when stale). The
// caller has checked write access.
func (s *Service) RestoreVersion(ctx context.Context, userID, docID, versionID, expectedVersion int64) (Document, error) {
	v, err := s.GetVersion(ctx, docID, versionID)
	if err != nil {
		return Document{}, err
	}
	meta, err := s.DocumentMeta(ctx, docID)
	if err != nil {
		return Document{}, err
	}
	in := UpdateInput{CategoryID: meta.CategoryID, Title: v.Title, Content: v.Content}
	if v.Folder != nil {
		in.From = &Location{CategoryID: meta.CategoryID, Folder: *v.Folder}
		if v.CategoryID != nil { // NULL: that category was deleted
			in.From.CategoryID = *v.CategoryID
		}
	}
	return s.UpdateDocument(ctx, userID, docID, expectedVersion, in)
}
