// Package notify reads and maintains a user's in-app notifications (table
// notifications, migration 00011; decided 2026-12-08). They are created by
// internal/notes in the transaction that saves a note (an @mention, see
// notes/refs.go, kind "mention") or a change to a note the user subscribed to
// (notes/subscriptions.go, kind "change"; migration 00013), and by
// internal/webhooks when it switches a webhook off (kind "webhook_disabled",
// no note). A notification about a note is listed only while the note is active and
// its user can still read the note's project.
package notify

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"time"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

const (
	// MaxPageSize caps a notification list page.
	MaxPageSize = 100
	// Retention is how long a notification is kept, read or not.
	Retention = 90 * 24 * time.Hour
	// RetentionInterval is how often old notifications are deleted.
	RetentionInterval = 24 * time.Hour
)

// ErrInvalid is returned for a malformed cursor.
var ErrInvalid = errors.New("notify: invalid input")

// ErrNotFound is returned for a notification the user does not have.
var ErrNotFound = errors.New("notify: not found")

// Counts are what the bell shows: unread notifications, and how many of them
// arrived since the user last opened the panel (unseen).
type Counts struct {
	Unread int64
	Unseen int64
}

// Service reads and updates notifications.
type Service struct {
	db     *db.DB
	logger *slog.Logger
	now    func() time.Time
}

// NewService returns a Service; a nil logger means slog.Default().
func NewService(d *db.DB, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{db: d, logger: logger, now: time.Now}
}

// List returns one page of userID's notifications, newest first, and the next
// cursor ("" = last page). The cursor is the id of the last item.
//
// from and to (unix ms, to exclusive) narrow it to notifications that arrived
// then; to = 0 means no range.
func (s *Service) List(ctx context.Context, userID int64, isAdmin bool, cursor string, limit int, from, to int64) ([]gen.ListNotificationsRow, string, error) {
	if to == 0 {
		from, to = 0, math.MaxInt64
	}
	if limit <= 0 || limit > MaxPageSize {
		limit = MaxPageSize
	}
	var before int64
	if cursor != "" {
		n, err := strconv.ParseInt(cursor, 10, 64)
		if err != nil || n <= 0 {
			return nil, "", ErrInvalid
		}
		before = n
	}
	rows, err := s.db.Read.ListNotifications(ctx, gen.ListNotificationsParams{
		UserID: userID, IsAdmin: boolInt(isAdmin), BeforeID: before, FromMs: from, ToMs: to, Lim: int64(limit) + 1,
	})
	if err != nil {
		return nil, "", fmt.Errorf("notify: list: %w", err)
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		next = strconv.FormatInt(rows[limit-1].ID, 10)
	}
	return rows, next, nil
}

// Unread counts userID's unread and unseen notifications.
func (s *Service) Unread(ctx context.Context, userID int64, isAdmin bool) (Counts, error) {
	r, err := s.db.Read.CountUnreadNotifications(ctx, gen.CountUnreadNotificationsParams{UserID: userID, IsAdmin: boolInt(isAdmin)})
	if err != nil {
		return Counts{}, fmt.Errorf("notify: unread: %w", err)
	}
	return Counts{Unread: r.Unread, Unseen: r.Unseen}, nil
}

// UnreadTimes returns the created_at of userID's unread notifications in
// [from, to) (unix ms) whose note is active and readable, for the calendar.
func (s *Service) UnreadTimes(ctx context.Context, userID int64, isAdmin bool, from, to int64) ([]int64, error) {
	t, err := s.db.Read.ListUnreadNotificationTimes(ctx, gen.ListUnreadNotificationTimesParams{
		UserID: userID, IsAdmin: boolInt(isAdmin), FromMs: from, ToMs: to,
	})
	if err != nil {
		return nil, fmt.Errorf("notify: unread times: %w", err)
	}
	return t, nil
}

// MarkSeen marks all of userID's notifications seen (the panel was opened).
func (s *Service) MarkSeen(ctx context.Context, userID int64) error {
	now := s.now().UnixMilli()
	if err := s.db.Write.MarkNotificationsSeen(ctx, gen.MarkNotificationsSeenParams{Now: &now, UserID: userID}); err != nil {
		return fmt.Errorf("notify: mark seen: %w", err)
	}
	return nil
}

// Delete removes notification id of userID (dismissed from the panel).
func (s *Service) Delete(ctx context.Context, userID, id int64) error {
	n, err := s.db.Write.DeleteNotification(ctx, gen.DeleteNotificationParams{ID: id, UserID: userID})
	if err != nil {
		return fmt.Errorf("notify: delete: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// MarkRead marks notification id of userID read, or all of them (id = 0).
func (s *Service) MarkRead(ctx context.Context, userID, id int64) error {
	now := s.now().UnixMilli()
	if _, err := s.db.Write.MarkNotificationsRead(ctx, gen.MarkNotificationsReadParams{
		Now: &now, UserID: userID, ID: id,
	}); err != nil {
		return fmt.Errorf("notify: mark read: %w", err)
	}
	return nil
}

// MarkDocumentRead marks userID's notifications about documentID read (the
// user opened the note).
func (s *Service) MarkDocumentRead(ctx context.Context, userID, documentID int64) error {
	now := s.now().UnixMilli()
	if err := s.db.Write.MarkDocumentNotificationsRead(ctx, gen.MarkDocumentNotificationsReadParams{
		Now: &now, UserID: userID, DocumentID: documentID,
	}); err != nil {
		return fmt.Errorf("notify: mark document read: %w", err)
	}
	return nil
}

// Subscribed reports whether userID follows documentID.
func (s *Service) Subscribed(ctx context.Context, userID, documentID int64) (bool, error) {
	ok, err := s.db.Read.IsSubscribed(ctx, gen.IsSubscribedParams{UserID: userID, DocumentID: documentID})
	if err != nil {
		return false, fmt.Errorf("notify: subscribed: %w", err)
	}
	return ok, nil
}

// SetSubscribed subscribes userID to documentID's changes (on) or ends the
// subscription. Both are idempotent.
func (s *Service) SetSubscribed(ctx context.Context, userID, documentID int64, on bool) error {
	var err error
	if on {
		err = s.db.Write.SubscribeDocument(ctx, gen.SubscribeDocumentParams{UserID: userID, DocumentID: documentID, Now: s.now().UnixMilli()})
	} else {
		err = s.db.Write.UnsubscribeDocument(ctx, gen.UnsubscribeDocumentParams{UserID: userID, DocumentID: documentID})
	}
	if err != nil {
		return fmt.Errorf("notify: subscribe: %w", err)
	}
	return nil
}

// RunRetention deletes notifications older than retention now and then every
// interval, until ctx is done.
func (s *Service) RunRetention(ctx context.Context, retention, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		n, err := s.db.Write.DeleteOldNotifications(ctx, s.now().Add(-retention).UnixMilli())
		switch {
		case err != nil && ctx.Err() == nil:
			s.logger.ErrorContext(ctx, "notification retention", "err", err)
		case n > 0:
			s.logger.InfoContext(ctx, "old notifications removed", "count", n)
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
