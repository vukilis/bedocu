package blacklist

import (
	"context"
	"fmt"
	"strconv"

	"github.com/vukilis/bedocu/internal/db/gen"
)

// MaxFlagPage caps one page of the flag list.
const MaxFlagPage = 100

// Flag is one row of the flag list.
type Flag = gen.ListBlacklistFlagsRow

// ListFlags answers one page of open (open = true) or resolved flags,
// newest first, and the next cursor ("" = last page). cursor "" = first page.
func (s *Service) ListFlags(ctx context.Context, open bool, cursor string, limit int) ([]Flag, string, error) {
	var before int64
	if cursor != "" {
		n, err := strconv.ParseInt(cursor, 10, 64)
		if err != nil || n <= 0 {
			return nil, "", invalid("invalid cursor")
		}
		before = n
	}
	if limit <= 0 || limit > MaxFlagPage {
		limit = MaxFlagPage
	}
	var o int64
	if open {
		o = 1
	}
	rows, err := s.db.Read.ListBlacklistFlags(ctx, gen.ListBlacklistFlagsParams{Open: o, BeforeID: before, Lim: int64(limit) + 1})
	if err != nil {
		return nil, "", fmt.Errorf("blacklist: list flags: %w", err)
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		next = strconv.FormatInt(rows[limit-1].ID, 10)
	}
	return rows, next, nil
}

// ResolveFlag marks flag id resolved by admin by. Resolving a resolved flag
// is a no-op (resolved = false); an unknown one is ErrNotFound.
func (s *Service) ResolveFlag(ctx context.Context, id, by int64) (resolved bool, err error) {
	now := s.now().UnixMilli()
	n, err := s.db.Write.ResolveBlacklistFlag(ctx, gen.ResolveBlacklistFlagParams{Now: &now, ResolvedBy: &by, ID: id})
	if err != nil {
		return false, fmt.Errorf("blacklist: resolve flag: %w", err)
	}
	if n > 0 {
		return true, nil
	}
	found, err := s.db.Read.BlacklistFlagExists(ctx, id)
	if err != nil {
		return false, fmt.Errorf("blacklist: resolve flag: %w", err)
	}
	if !found {
		return false, ErrNotFound
	}
	return false, nil
}

// RecordFlags stores the flags of a save of document docID by userID inside
// the save's transaction (q) and tells every active admin but userID: one
// open flag per note and rule, one unread flagged notification per admin
// and note. It answers the flags that were new.
func RecordFlags(ctx context.Context, q gen.Querier, docID, userID int64, flags []Match, now int64) ([]Match, error) {
	var added []Match
	var uid *int64
	if userID > 0 {
		uid = &userID
	}
	for _, f := range flags {
		rid := f.RuleID
		n, err := q.CreateBlacklistFlag(ctx, gen.CreateBlacklistFlagParams{
			RuleID: &rid, UserID: uid, MatchText: Truncate(f.Text), Now: now, DocumentID: docID,
		})
		if err != nil {
			return nil, fmt.Errorf("record flag: %w", err)
		}
		if n > 0 {
			added = append(added, f)
		}
	}
	if len(added) > 0 {
		if err := q.CreateFlagNotifications(ctx, gen.CreateFlagNotificationsParams{ActorID: uid, Now: now, DocumentID: docID}); err != nil {
			return nil, fmt.Errorf("notify flag: %w", err)
		}
	}
	return added, nil
}
