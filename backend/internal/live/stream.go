package live

import (
	"encoding/json"
	"fmt"
	"io"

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

	// Filter decides which events the stream's user may receive.
	*Filter

	hub     *Hub
	ch      chan Item
	userID  int64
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
