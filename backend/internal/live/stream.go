package live

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/events"
)

// Stream is one open SSE connection of a user. Its methods (except Close)
// are for the stream's own goroutine only.
type Stream struct {
	// Replay holds the events after the client's Last-Event-ID (unfiltered;
	// pass each through Allow), Resync tells the client to refetch
	// everything instead. Seq is the hub's last Seq when the stream opened;
	// From is the client's Last-Event-ID seq when it replays.
	Replay []*events.Event
	Resync bool
	Seq    uint64
	From   uint64
	// Overflowed: the stream was closed because its buffer was full.
	Overflowed bool

	hub    *Hub
	ch     chan Item
	userID int64

	user    *auth.User
	visible map[int64]bool
	stale   bool

	removed bool // guarded by hub.mu
}

// C delivers the hub's events; it is closed when the stream must end
// (buffer full, hub closed, Close).
func (s *Stream) C() <-chan Item { return s.ch }

// Close unregisters the stream. Safe to call more than once.
func (s *Stream) Close() {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	s.hub.removeLocked(s)
}

// SetUser replaces the stream's user (the session was re-checked); the
// visible set is recomputed on the next event that needs it.
func (s *Stream) SetUser(u *auth.User) {
	if u != nil {
		s.user, s.stale = u, true
	}
}

// User is the stream's user.
func (s *Stream) User() *auth.User { return s.user }

// sees reports whether the user can view project id (recomputing the
// cached visible set when it is stale).
func (s *Stream) sees(ctx context.Context, id int64) (bool, error) {
	if id == 0 {
		return false, nil
	}
	if s.user.IsAdmin() {
		return true, nil
	}
	if s.stale || s.visible == nil {
		ids, err := s.hub.visible(ctx, s.user)
		if err != nil {
			return false, fmt.Errorf("live: visible projects: %w", err)
		}
		m := make(map[int64]bool, len(ids))
		for _, v := range ids {
			m[v] = true
		}
		s.visible, s.stale = m, false
	}
	return s.visible[id], nil
}

// Allow reports whether the stream's user may receive e:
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
func (s *Stream) Allow(ctx context.Context, e *events.Event) (bool, error) {
	uid := s.user.ID
	switch e.Type {
	case events.NotificationCreated, events.NotificationRead, events.NotificationDeleted,
		events.NotificationSeen, events.PresentationSlide:
		return slices.Contains(e.UserIDs, uid), nil
	case events.TagRenamed, events.TagRemoved:
		return e.ActorID == uid, nil
	case events.ProjectCreated:
		s.stale = true
		return e.ActorID == uid || s.user.IsAdmin(), nil
	case events.ProjectUpdated, events.ProjectDeleted:
		ok, err := s.sees(ctx, e.ProjectID)
		s.stale = true
		return ok, err
	case events.AccessChanged:
		if slices.Contains(e.UserIDs, uid) {
			s.stale = true
			return true, nil
		}
		if e.ProjectID == 0 {
			if len(e.UserIDs) == 0 {
				s.stale = true
				return true, nil
			}
			return false, nil
		}
		before, err := s.sees(ctx, e.ProjectID)
		if err != nil {
			return false, err
		}
		s.stale = true
		after, err := s.sees(ctx, e.ProjectID)
		return before || after, err
	case events.TemplateCreated, events.TemplateUpdated, events.TemplateDeleted:
		if e.ProjectID == 0 && e.PrevProjectID == 0 {
			return true, nil
		}
	}
	ok, err := s.sees(ctx, e.ProjectID)
	if ok || err != nil || e.PrevProjectID == 0 {
		return ok, err
	}
	return s.sees(ctx, e.PrevProjectID)
}

// Wire is an event as a stream sends it: no user_ids, meta whitelisted.
type Wire struct {
	Seq              uint64         `json:"seq"`
	Time             int64          `json:"time"`
	Type             events.Type    `json:"type"`
	ActorID          int64          `json:"actor_id,omitempty"`
	ProjectID        int64          `json:"project_id,omitempty"`
	CollectionID     int64          `json:"collection_id,omitempty"`
	DocumentID       int64          `json:"document_id,omitempty"`
	PrevProjectID    int64          `json:"prev_project_id,omitempty"`
	PrevCollectionID int64          `json:"prev_collection_id,omitempty"`
	Fields           []string       `json:"fields,omitempty"`
	Meta             map[string]any `json:"meta,omitempty"`
}

// metaKeys is the meta a stream may pass on, per type: ids, counts, flags,
// document titles and project/collection names (all visible to whoever gets
// the event), never names of roles, groups or tags.
var metaKeys = map[events.Type][]string{
	events.DocumentCreated:     {"title", "type", "duplicate_of"},
	events.DocumentUpdated:     {"title", "followers_notified", "version_id"},
	events.DocumentMoved:       {"title", "followers_notified", "version_id", "folder", "prev_folder"},
	events.DocumentArchived:    {"title"},
	events.DocumentRestored:    {"title"},
	events.DocumentDeleted:     {"title", "expired"},
	events.CollectionCreated:   {"name"},
	events.CollectionUpdated:   {"name"},
	events.CollectionMoved:     {"name"},
	events.CollectionDeleted:   {"name"},
	events.FolderRenamed:       {"folder", "new_folder", "documents"},
	events.FolderMoved:         {"folder", "new_folder", "documents", "old_collection_id", "new_collection_id"},
	events.ProjectCreated:      {"name", "owner_id"},
	events.ProjectUpdated:      {"name", "owner_id"},
	events.ProjectDeleted:      {"name"},
	events.AccessChanged:       {"subject", "access", "member", "reason"},
	events.TemplateCreated:     {"template_id", "name"},
	events.TemplateUpdated:     {"template_id", "name"},
	events.TemplateDeleted:     {"template_id", "name"},
	events.TagRenamed:          {"changed"},
	events.TagRemoved:          {"changed"},
	events.ShareCreated:        {"share_id"},
	events.ShareUpdated:        {"share_id"},
	events.ShareRevoked:        {"share_id"},
	events.ShareExpired:        {"share_id"},
	events.LockAcquired:        {"takeover"},
	events.NotificationCreated: {"kind"},
	events.NotificationRead:    {"id", "document_id", "all"},
	events.NotificationDeleted: {"id"},
	events.PresentationStarted: {"slide", "slides", "takeover"},
	events.PresentationSlide:   {"slide", "slides"},
}

// MetaKeys returns the meta keys streams pass on for typ (tests, docs).
func MetaKeys(typ events.Type) []string { return metaKeys[typ] }

// ToWire is e as streams send it.
func ToWire(e *events.Event) Wire {
	w := Wire{
		Seq: e.Seq, Time: e.Time, Type: e.Type, ActorID: e.ActorID,
		ProjectID: e.ProjectID, CollectionID: e.CollectionID, DocumentID: e.DocumentID,
		PrevProjectID: e.PrevProjectID, PrevCollectionID: e.PrevCollectionID, Fields: e.Fields,
	}
	for _, k := range metaKeys[e.Type] {
		if v, ok := e.Meta[k]; ok {
			if w.Meta == nil {
				w.Meta = map[string]any{}
			}
			w.Meta[k] = v
		}
	}
	return w
}

// WriteFrame writes one SSE message; id "" leaves the id line out.
func WriteFrame(w io.Writer, id, event string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("live: encode %s: %w", event, err)
	}
	buf := make([]byte, 0, len(b)+len(id)+len(event)+24)
	if id != "" {
		buf = append(buf, "id: "...)
		buf = append(buf, id...)
		buf = append(buf, '\n')
	}
	buf = append(buf, "event: "...)
	buf = append(buf, event...)
	buf = append(buf, "\ndata: "...)
	buf = append(buf, b...)
	buf = append(buf, "\n\n"...)
	if _, err := w.Write(buf); err != nil {
		return fmt.Errorf("live: write %s: %w", event, err)
	}
	return nil
}
