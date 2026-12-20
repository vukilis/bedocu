package notes

import (
	"context"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/events"
)

// publish hands e to the event bus (a no-op without one). Call it only after
// the change is committed and its files are in place, never inside a
// transaction callback; mutations that hold mu publish before releasing it,
// so Seq order is commit order.
func (s *Service) publish(e events.Event) {
	s.opts.Events.Publish(e)
}

// actorID is who made a change: uid when known, else the signed-in user of
// ctx (methods whose callers pass no user id), else 0 (system).
func actorID(ctx context.Context, uid int64) int64 {
	if uid != 0 {
		return uid
	}
	if u := auth.UserFromContext(ctx); u != nil {
		return u.ID
	}
	return 0
}

// idOf is *p, or 0 for nil.
func idOf(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}
