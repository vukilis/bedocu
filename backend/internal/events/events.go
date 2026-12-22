package events

// Type names what happened, as "<area>.<verb>". The catalogue is closed: add
// a const here and to Types, never publish an ad-hoc string.
type Type string

// Document events (published by the notes service).
const (
	DocumentCreated  Type = "document.created"
	DocumentUpdated  Type = "document.updated"
	DocumentMoved    Type = "document.moved"
	DocumentArchived Type = "document.archived"
	DocumentRestored Type = "document.restored"
	DocumentDeleted  Type = "document.deleted"
)

// Collection and folder events.
const (
	CollectionCreated Type = "collection.created"
	CollectionUpdated Type = "collection.updated"
	CollectionMoved   Type = "collection.moved"
	CollectionDeleted Type = "collection.deleted"

	FolderRenamed Type = "folder.renamed"
	FolderMoved   Type = "folder.moved"
)

// Project events.
const (
	ProjectCreated Type = "project.created"
	ProjectUpdated Type = "project.updated"
	ProjectDeleted Type = "project.deleted"
)

// AccessChanged: permissions changed at a project or collection (its id set),
// or globally (both 0: roles, groups, user roles, user deletion).
const AccessChanged Type = "access.changed"

// Template events.
const (
	TemplateCreated Type = "template.created"
	TemplateUpdated Type = "template.updated"
	TemplateDeleted Type = "template.deleted"
)

// Tag rewrite summaries.
const (
	TagRenamed Type = "tag.renamed"
	TagRemoved Type = "tag.removed"
)

// Public share link events.
const (
	ShareCreated Type = "share.created"
	ShareUpdated Type = "share.updated"
	ShareRevoked Type = "share.revoked"
	ShareExpired Type = "share.expired"
)

// Edit lock events (renewals and lapses emit nothing).
const (
	LockAcquired Type = "lock.acquired"
	LockReleased Type = "lock.released"
)

// Notification events; UserIDs holds the recipients.
const (
	NotificationCreated Type = "notification.created"
	NotificationRead    Type = "notification.read"
	NotificationDeleted Type = "notification.deleted"
	NotificationSeen    Type = "notification.seen"
)

// Presence: a note's online users or public-link guest count changed
// (document ids only; clients refetch the presence list).
const PresenceChanged Type = "presence.changed"

// Live presentations (v8.0.0 Present). Started and ended are project-scoped
// like document events; slide is user-scoped (UserIDs = the followers).
// A session that lapses emits nothing.
const (
	PresentationStarted Type = "presentation.started"
	PresentationEnded   Type = "presentation.ended"
	PresentationSlide   Type = "presentation.slide"
)

// Types lists every event type, in catalogue order.
var Types = []Type{
	DocumentCreated, DocumentUpdated, DocumentMoved, DocumentArchived, DocumentRestored, DocumentDeleted,
	CollectionCreated, CollectionUpdated, CollectionMoved, CollectionDeleted,
	FolderRenamed, FolderMoved,
	ProjectCreated, ProjectUpdated, ProjectDeleted,
	AccessChanged,
	TemplateCreated, TemplateUpdated, TemplateDeleted,
	TagRenamed, TagRemoved,
	ShareCreated, ShareUpdated, ShareRevoked, ShareExpired,
	LockAcquired, LockReleased,
	NotificationCreated, NotificationRead, NotificationDeleted, NotificationSeen,
	PresenceChanged,
	PresentationStarted, PresentationEnded, PresentationSlide,
}

// Event is one change. It carries ids and changed field names only, never
// note content or secrets; Meta stays small (names, ids, counts).
//
// The same Event value (including its slices and Meta map) is handed to every
// subscriber: subscribers must treat it as read-only.
type Event struct {
	Seq              uint64         `json:"seq"`
	Time             int64          `json:"time"` // unix ms
	Type             Type           `json:"type"`
	ActorID          int64          `json:"actor_id,omitempty"` // 0 = system
	ProjectID        int64          `json:"project_id,omitempty"`
	CollectionID     int64          `json:"collection_id,omitempty"`
	DocumentID       int64          `json:"document_id,omitempty"`
	PrevProjectID    int64          `json:"prev_project_id,omitempty"`
	PrevCollectionID int64          `json:"prev_collection_id,omitempty"`
	UserIDs          []int64        `json:"user_ids,omitempty"` // recipients of user-scoped events
	Fields           []string       `json:"fields,omitempty"`   // changed field names
	Meta             map[string]any `json:"meta,omitempty"`
}
