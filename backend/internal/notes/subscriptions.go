package notes

import (
	"context"
	"fmt"
	"time"

	"github.com/vukilis/bedocu/internal/db/gen"
)

// Note subscriptions (decided 2026-12-09, migration 00013): a user follows a
// note and is notified when someone else changes its content or title.

// ChangeNotifyGap is how long edits keep folding into a subscriber's seen,
// unread change notification without lighting the bell again: an editing
// session of autosaves is one event, a later session a new one.
const ChangeNotifyGap = 10 * time.Minute

// notifySubscribers tells docID's subscribers (except actor, and those who
// can't read it any more) that actor changed it; each keeps one unread change
// notification per note. notifyDefaultOn is 1 when the config default of
// notify_change is in_app (a follower's own preference wins). Runs in the
// save's transaction.
func notifySubscribers(ctx context.Context, q gen.Querier, docID int64, actor *int64, now, notifyDefaultOn int64) error {
	if err := q.CreateChangeNotifications(ctx, gen.CreateChangeNotificationsParams{
		ActorID: actor, Now: now, Gap: ChangeNotifyGap.Milliseconds(), DocumentID: docID,
		NotifyDefaultOn: notifyDefaultOn,
	}); err != nil {
		return fmt.Errorf("notify subscribers: %w", err)
	}
	if err := q.DeleteStaleChangeNotifications(ctx, docID); err != nil {
		return fmt.Errorf("notify subscribers: %w", err)
	}
	return nil
}

// onFlag is 1 for true, 0 for false (SQL flag parameters).
func onFlag(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
