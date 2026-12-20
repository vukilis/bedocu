package httpapi

import (
	"net/http"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/events"
)

// emit publishes e on the event bus for a change only HTTP makes (locks,
// permissions, notification read state, tag rewrite summaries); services
// publish their own events. ActorID defaults to the signed-in user, like
// record. Call it only after the change succeeded. Nil-safe.
func emit(d Deps, r *http.Request, e events.Event) {
	if d.Events == nil {
		return
	}
	if e.ActorID == 0 {
		if u := auth.UserFromContext(r.Context()); u != nil {
			e.ActorID = u.ID
		}
	}
	d.Events.Publish(e)
}

// idOf is *p, or 0 for nil.
func idOf(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

// documentEvent is an event about document id with its project and
// collection filled in (looked up; left 0 when the note is gone).
func documentEvent(d Deps, r *http.Request, typ events.Type, id int64) events.Event {
	e := events.Event{Type: typ, DocumentID: id}
	if d.Notes != nil {
		if meta, err := d.Notes.DocumentMeta(r.Context(), id); err == nil {
			e.ProjectID, e.CollectionID = meta.ProjectID, idOf(meta.CollectionID)
		}
	}
	return e
}
