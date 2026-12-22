package notes

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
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

// maxLinkMarkers caps the link markers of one version page.
const maxLinkMarkers = 200

// LinkMarker is a links_rewrite audit entry of a note: its links were
// rewritten because something it links to was renamed or moved (no version
// was made). Version history shows it between the versions.
type LinkMarker struct {
	At         int64
	UserID     *int64
	Username   string
	Reason     string // LinkReasonRename | LinkReasonMove
	TargetType string // document | folder | collection | project
	Name       string
	From, To   string // notes/-relative paths
}

// LinkMarkers returns the link markers that fall on the version page rows
// (from ListVersions with cursor; next is its next cursor), newest first:
// those after the previous page's last version and, unless this is the last
// page, not older than this page's last version. Markers older than the
// audit log retention are gone with the log.
func (s *Service) LinkMarkers(ctx context.Context, docID int64, cursor, next string, rows []gen.ListDocumentVersionsRow) ([]LinkMarker, error) {
	lo, hi := int64(0), int64(math.MaxInt64)
	if cursor != "" {
		at, _, err := decodeVersionCursor(cursor)
		if err != nil {
			return nil, err
		}
		hi = at
	}
	if next != "" && len(rows) > 0 {
		lo = rows[len(rows)-1].CreatedAt
	}
	ms, err := s.db.Read.ListDocumentLinkRewrites(ctx, gen.ListDocumentLinkRewritesParams{
		TargetID: strconv.FormatInt(docID, 10), FromAt: lo, ToAt: hi, Lim: maxLinkMarkers,
	})
	if err != nil {
		return nil, fmt.Errorf("link markers: %w", err)
	}
	out := make([]LinkMarker, 0, len(ms))
	for _, m := range ms {
		var meta struct {
			Reason     string `json:"reason"`
			TargetType string `json:"target_type"`
			Name       string `json:"name"`
			From       string `json:"from"`
			To         string `json:"to"`
		}
		if err := json.Unmarshal([]byte(m.MetaJson), &meta); err != nil {
			continue
		}
		out = append(out, LinkMarker{
			At: m.CreatedAt, UserID: m.UserID, Username: m.Username,
			Reason: meta.Reason, TargetType: meta.TargetType, Name: meta.Name, From: meta.From, To: meta.To,
		})
	}
	return out, nil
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
// version). The location stays; a version written in another directory
// (collection or folder) or project has its links rebased (and the linked
// attachments copied) as on a move, see UpdateDocument. Versions from before migration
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
	in := UpdateInput{Title: v.Title, Content: v.Content, versionID: versionID}
	if v.Dir != nil {
		in.From = &Origin{ProjectID: meta.ProjectID, Dir: *v.Dir}
		if v.ProjectID != nil { // NULL: that project was deleted
			in.From.ProjectID = *v.ProjectID
		}
	}
	return s.UpdateDocument(ctx, userID, docID, expectedVersion, in)
}

// ptr returns a pointer to a copy of v.
func ptr[T any](v T) *T { return &v }
