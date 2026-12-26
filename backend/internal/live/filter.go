package live

import (
	"context"
	"fmt"
	"slices"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/events"
)

// Filter decides which events one user may receive. It is shared by the live
// streams and the users' webhooks (internal/webhooks), so both follow the
// same rule. It must see every event in order (Allow, or Invalidate for one
// it skips) and is for one goroutine only.
type Filter struct {
	load    VisibleFunc
	user    *auth.User
	visible map[int64]bool
	stale   bool
}

// NewFilter returns a filter for u; visible lists the projects u can view.
func NewFilter(u *auth.User, visible VisibleFunc) *Filter {
	return &Filter{load: visible, user: u, stale: true}
}

// SetUser replaces the user (the session or account was re-checked); the
// visible set is recomputed on the next event that needs it.
func (f *Filter) SetUser(u *auth.User) {
	if u != nil {
		f.user, f.stale = u, true
	}
}

// User is the filter's user.
func (f *Filter) User() *auth.User { return f.user }

// Invalidate makes the next event that needs the visible set recompute it.
func (f *Filter) Invalidate() { f.stale = true }

// Refresh recomputes the visible set now if it is stale, so a later
// project.deleted is judged with a set that still holds the project.
func (f *Filter) Refresh(ctx context.Context) error {
	if f.user.IsAdmin() || (!f.stale && f.visible != nil) {
		return nil
	}
	ids, err := f.load(ctx, f.user)
	if err != nil {
		return fmt.Errorf("live: visible projects: %w", err)
	}
	m := make(map[int64]bool, len(ids))
	for _, v := range ids {
		m[v] = true
	}
	f.visible, f.stale = m, false
	return nil
}

// Sees reports whether the user can view project id (recomputing the
// cached visible set when it is stale).
func (f *Filter) Sees(ctx context.Context, id int64) (bool, error) {
	if id == 0 {
		return false, nil
	}
	if f.user.IsAdmin() {
		return true, nil
	}
	if err := f.Refresh(ctx); err != nil {
		return false, err
	}
	return f.visible[id], nil
}

// Allow reports whether the user may receive e:
//   - user-scoped types (notification.*, presentation.slide): only UserIDs;
//   - tag.*: only the actor;
//   - project.created: the actor and admins;
//   - access.changed: UserIDs, plus users who can view its project (before
//     or after the change); global without users: everyone;
//   - workspace templates (project 0): everyone;
//   - everything else: users who can view project_id or prev_project_id.
//
// The visible set is cached and recomputed lazily after project.* and
// access.changed; project.deleted is judged with the set from before.
func (f *Filter) Allow(ctx context.Context, e *events.Event) (bool, error) {
	uid := f.user.ID
	switch e.Type {
	case events.NotificationCreated, events.NotificationRead, events.NotificationDeleted,
		events.NotificationSeen, events.PresentationSlide:
		return slices.Contains(e.UserIDs, uid), nil
	case events.TagRenamed, events.TagRemoved:
		return e.ActorID == uid, nil
	case events.ProjectCreated:
		f.stale = true
		return e.ActorID == uid || f.user.IsAdmin(), nil
	case events.ProjectUpdated, events.ProjectDeleted:
		ok, err := f.Sees(ctx, e.ProjectID)
		f.stale = true
		// Whoever deletes a project saw it, also when the set was reloaded
		// after the delete (created and deleted in quick succession).
		return ok || (uid != 0 && e.ActorID == uid), err
	case events.AccessChanged:
		if slices.Contains(e.UserIDs, uid) {
			f.stale = true
			return true, nil
		}
		if e.ProjectID == 0 {
			if len(e.UserIDs) == 0 {
				f.stale = true
				return true, nil
			}
			return false, nil
		}
		before, err := f.Sees(ctx, e.ProjectID)
		if err != nil {
			return false, err
		}
		f.stale = true
		after, err := f.Sees(ctx, e.ProjectID)
		return before || after, err
	case events.TemplateCreated, events.TemplateUpdated, events.TemplateDeleted:
		if e.ProjectID == 0 && e.PrevProjectID == 0 {
			return true, nil
		}
	}
	ok, err := f.Sees(ctx, e.ProjectID)
	if ok || err != nil || e.PrevProjectID == 0 {
		return ok, err
	}
	return f.Sees(ctx, e.PrevProjectID)
}
