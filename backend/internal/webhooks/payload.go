package webhooks

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/vukilis/bedocu/internal/events"
)

// TypePing is the event type of a test request; it can't be subscribed to.
const TypePing = "ping"

// OfferedTypes lists the event types a webhook can subscribe to, in
// catalogue order. Edit locks, presence and presentations are left out:
// they are short-lived and only matter to an open browser. Notifications
// belong to one user, so instance-wide webhooks don't get them.
func OfferedTypes(instance bool) []events.Type {
	out := make([]events.Type, 0, len(events.Types))
	for _, t := range events.Types {
		switch area, _, _ := strings.Cut(string(t), "."); area {
		case "lock", "presence", "presentation":
			continue
		case "notification":
			if instance {
				continue
			}
		}
		out = append(out, t)
	}
	return out
}

// Payload is the JSON body of a delivery: what happened to which ids. The
// receiver reads names and content through the API with its own key.
type Payload struct {
	// ID names the event: the same in every webhook that gets it.
	ID               string         `json:"id"`
	Type             string         `json:"type"`
	Time             int64          `json:"time"` // unix ms
	ActorID          int64          `json:"actor_id,omitempty"`
	ProjectID        int64          `json:"project_id,omitempty"`
	CollectionID     int64          `json:"collection_id,omitempty"`
	DocumentID       int64          `json:"document_id,omitempty"`
	PrevProjectID    int64          `json:"prev_project_id,omitempty"`
	PrevCollectionID int64          `json:"prev_collection_id,omitempty"`
	Fields           []string       `json:"fields,omitempty"`
	Meta             map[string]any `json:"meta,omitempty"`
	WebhookID        int64          `json:"webhook_id,omitempty"` // ping only
}

// metaKeys is the event meta a payload may hold, per type: ids, counts,
// flags and fixed codes. Titles, names of projects, collections, folders,
// tags and templates stay out (folder paths are names too).
var metaKeys = map[events.Type][]string{
	events.DocumentCreated:     {"type", "duplicate_of"},
	events.DocumentUpdated:     {"version_id"},
	events.DocumentMoved:       {"version_id"},
	events.DocumentDeleted:     {"expired"},
	events.FolderRenamed:       {"documents"},
	events.FolderMoved:         {"documents"},
	events.ProjectCreated:      {"owner_id"},
	events.ProjectUpdated:      {"owner_id"},
	events.AccessChanged:       {"subject", "access", "member", "reason"},
	events.TemplateCreated:     {"template_id"},
	events.TemplateUpdated:     {"template_id"},
	events.TemplateDeleted:     {"template_id"},
	events.TagRenamed:          {"changed"},
	events.TagRemoved:          {"changed"},
	events.ShareCreated:        {"share_id"},
	events.ShareUpdated:        {"share_id"},
	events.ShareRevoked:        {"share_id"},
	events.ShareExpired:        {"share_id"},
	events.NotificationCreated: {"kind"},
	events.NotificationRead:    {"id", "document_id", "all"},
	events.NotificationDeleted: {"id"},
}

// MetaKeys returns the meta keys a payload may hold for typ (tests, docs).
func MetaKeys(typ events.Type) []string { return metaKeys[typ] }

// safeMeta lets numbers, booleans and codes ([a-z_], e.g. "write") through,
// so a name that ends up under an allowed key is still not sent.
func safeMeta(v any) bool {
	switch v := v.(type) {
	case bool, int, int64:
		return true
	case string:
		return len(v) <= 32 && strings.Trim(v, "abcdefghijklmnopqrstuvwxyz_") == ""
	}
	return false
}

// hidden says which side of a move the webhook's owner can't view: its ids
// are left out, so a hidden project doesn't show even by number.
type hidden struct{ current, previous bool }

// payload is the body for e; epoch is the bus's (Seq restarts with it).
func payload(epoch int64, e *events.Event, hide hidden) string {
	p := Payload{
		ID:   strconv.FormatInt(epoch, 10) + "-" + strconv.FormatUint(e.Seq, 10),
		Type: string(e.Type), Time: e.Time, ActorID: e.ActorID, DocumentID: e.DocumentID, Fields: e.Fields,
	}
	if !hide.current {
		p.ProjectID, p.CollectionID = e.ProjectID, e.CollectionID
	} else if e.Type == events.CollectionMoved {
		p.CollectionID = e.CollectionID // the one that left
	}
	if !hide.previous {
		p.PrevProjectID, p.PrevCollectionID = e.PrevProjectID, e.PrevCollectionID
	}
	for _, k := range metaKeys[e.Type] {
		if v, ok := e.Meta[k]; ok && safeMeta(v) {
			if p.Meta == nil {
				p.Meta = map[string]any{}
			}
			p.Meta[k] = v
		}
	}
	return encode(p)
}

func pingPayload(webhookID, now int64) string {
	return encode(Payload{ID: "ping-" + strconv.FormatInt(now, 10), Type: TypePing, Time: now, WebhookID: webhookID})
}

func encode(p Payload) string {
	b, err := json.Marshal(p)
	if err != nil { // only ids, codes and field names: can't fail
		panic("webhooks: encode payload: " + err.Error())
	}
	return string(b)
}

// Sign returns the X-Bedocu-Signature header for body sent at timestamp
// (X-Bedocu-Timestamp, unix seconds): "sha256=" and the hex HMAC-SHA256 of
// "<timestamp>.<body>" with the whole secret, whsec_ included, as the key.
func Sign(secret, timestamp, body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "." + body))
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}
