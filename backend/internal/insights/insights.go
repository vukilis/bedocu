// Package insights records who reads a note and lists it for the note's
// writers (viewer insights, decided 2026-12-08; table document_views).
//
// A view is recorded when a user opens a note's read view. Opens within
// ViewGap of the user's previous one only move last_viewed_at. Each user
// opts in or out with the viewer_insights preference (server default
// defaults.viewer_insights): opted out, their views are not recorded, their
// past views are left out of every list, and they see no insights.
//
// Presence (presence.go) tracks, in memory, who has a note's read view open
// right now, so the insights can mark them online. Who may
// see a note's insights (write access) is decided by the caller through rbac.
package insights

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

// ViewGap is the minimum time between two counted views of one note by one
// user. It is a literal in RecordDocumentView (queries/views.sql) too.
const ViewGap = 30 * time.Minute

// MaxPageSize caps a viewer list page.
const MaxPageSize = 100

// ErrInvalid is returned for a malformed cursor.
var ErrInvalid = errors.New("insights: invalid input")

// Service reads and writes document_views.
type Service struct {
	db        *db.DB
	defaultOn bool
	now       func() time.Time
	presence  presence
}

// NewService returns a Service; defaultOn is the server default of the
// viewer_insights preference (config Defaults.ViewerInsights).
func NewService(d *db.DB, defaultOn bool) *Service {
	return &Service{db: d, defaultOn: defaultOn, now: time.Now}
}

// Record counts a view of documentID by userID. The caller checks that the
// user has read access and has viewer insights on.
func (s *Service) Record(ctx context.Context, documentID, userID int64) error {
	err := s.db.Write.RecordDocumentView(ctx, gen.RecordDocumentViewParams{
		DocumentID: documentID, UserID: userID, Now: s.now().UnixMilli(),
	})
	if err != nil {
		return fmt.Errorf("insights: record view of %d by %d: %w", documentID, userID, err)
	}
	return nil
}

// Totals are a note's view counts over the users who share their views.
type Totals struct {
	Viewers int64 // distinct users
	Views   int64 // counted views
}

// Totals returns documentID's view counts.
func (s *Service) Totals(ctx context.Context, documentID int64) (Totals, error) {
	r, err := s.db.Read.DocumentViewTotals(ctx, gen.DocumentViewTotalsParams{DocumentID: documentID, DefaultOn: s.on()})
	if err != nil {
		return Totals{}, fmt.Errorf("insights: totals of %d: %w", documentID, err)
	}
	return Totals{Viewers: r.Viewers, Views: r.Views}, nil
}

// Viewers returns one page of documentID's viewers, last view first, and the
// next cursor ("" = last page).
func (s *Service) Viewers(ctx context.Context, documentID int64, cursor string, limit int) ([]gen.ListDocumentViewersRow, string, error) {
	if limit <= 0 || limit > MaxPageSize {
		limit = MaxPageSize
	}
	p := gen.ListDocumentViewersParams{DocumentID: documentID, DefaultOn: s.on(), Lim: int64(limit) + 1}
	if cursor != "" {
		at, uid, err := decodeCursor(cursor)
		if err != nil {
			return nil, "", err
		}
		p.BeforeAt, p.BeforeUser = at, uid
	}
	rows, err := s.db.Read.ListDocumentViewers(ctx, p)
	if err != nil {
		return nil, "", fmt.Errorf("insights: viewers of %d: %w", documentID, err)
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[limit-1]
		next = encodeCursor(last.LastViewedAt, last.UserID)
	}
	return rows, next, nil
}

func (s *Service) on() int64 {
	if s.defaultOn {
		return 1
	}
	return 0
}

// Cursor: base64url("<last_viewed_at>:<user_id>").
func encodeCursor(at, uid int64) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(at, 10) + ":" + strconv.FormatInt(uid, 10)))
}

func decodeCursor(c string) (at, uid int64, err error) {
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return 0, 0, ErrInvalid
	}
	atStr, idStr, ok := strings.Cut(string(b), ":")
	at, err1 := strconv.ParseInt(atStr, 10, 64)
	uid, err2 := strconv.ParseInt(idStr, 10, 64)
	if !ok || err1 != nil || err2 != nil || uid <= 0 {
		return 0, 0, ErrInvalid
	}
	return at, uid, nil
}
