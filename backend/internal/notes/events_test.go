package notes

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/events/eventstest"
)

// eventsEnv is a test env whose service publishes to a recorded bus.
type eventsEnv struct {
	*env
	bus *events.Bus
	rec *eventstest.Recorder
}

func newEventsEnv(t *testing.T) *eventsEnv {
	t.Helper()
	e := newEnv(t)
	bus := events.New(events.Options{Logger: slog.New(slog.DiscardHandler)})
	e.svc.opts.Events = bus
	return &eventsEnv{env: e, bus: bus, rec: eventstest.Record(t, bus)}
}

// settle returns the events published so far (in Seq order) and forgets
// them: it publishes a marker and waits for it, so everything published
// before has been recorded.
func (e *eventsEnv) settle(t *testing.T) []events.Event {
	t.Helper()
	e.bus.Publish(events.Event{Type: events.LockReleased, Meta: map[string]any{"marker": true}})
	deadline := time.Now().Add(2 * time.Second)
	for {
		got := e.rec.Events()
		if n := len(got); n > 0 && got[n-1].Meta["marker"] == true {
			e.rec.Reset()
			return got[:n-1]
		}
		if time.Now().After(deadline) {
			t.Fatalf("marker event not recorded (got %v)", e.rec.Types())
		}
		time.Sleep(time.Millisecond)
	}
}

func typesOf(evs []events.Event) []events.Type {
	out := make([]events.Type, len(evs))
	for i, ev := range evs {
		out[i] = ev.Type
	}
	return out
}

// one asserts that exactly one event of type typ was published and returns it.
func (e *eventsEnv) one(t *testing.T, typ events.Type) events.Event {
	t.Helper()
	evs := e.settle(t)
	if len(evs) != 1 || evs[0].Type != typ {
		t.Fatalf("events = %v, want [%s]", typesOf(evs), typ)
	}
	return evs[0]
}

func (e *eventsEnv) none(t *testing.T) {
	t.Helper()
	if evs := e.settle(t); len(evs) != 0 {
		t.Fatalf("events = %v, want none", typesOf(evs))
	}
}

// docCase is one document mutation of TestEventsDocuments.
type docCase struct {
	name string
	run  func(t *testing.T) Document
	want events.Type
	chk  func(t *testing.T, ev events.Event, d Document)
}

func TestEventsDocuments(t *testing.T) {
	e := newEventsEnv(t)
	ctx := context.Background()

	p := e.project(t, "Docs")
	if ev := e.one(t, events.ProjectCreated); ev.ProjectID != p.ID || ev.ActorID != e.user {
		t.Fatalf("project.created = %+v", ev)
	}
	other := e.project(t, "Other")
	e.settle(t)
	coll := e.coll(t, p, "guides") // insertCollection directly: no event
	e.none(t)

	var doc Document
	tests := []docCase{
		{"create", func(t *testing.T) Document {
			doc = e.doc(t, at(p.ID, coll, "a"), "Plan", "secret body")
			return doc
		}, events.DocumentCreated, func(t *testing.T, ev events.Event, d Document) {
			if ev.DocumentID != d.ID || ev.ProjectID != p.ID || ev.CollectionID != *coll || ev.ActorID != e.user {
				t.Fatalf("event = %+v", ev)
			}
		}},
		{"update title and content", func(t *testing.T) Document {
			d, err := e.svc.UpdateDocument(ctx, e.user, doc.ID, doc.Version, UpdateInput{Title: "Plan 2", Content: "other"})
			if err != nil {
				t.Fatal(err)
			}
			doc = d
			return d
		}, events.DocumentUpdated, func(t *testing.T, ev events.Event, d Document) {
			if !slices.Equal(ev.Fields, []string{"title", "content"}) || ev.DocumentID != d.ID || ev.PrevProjectID != 0 {
				t.Fatalf("event = %+v", ev)
			}
		}},
		{"type only", func(t *testing.T) Document {
			d, err := e.svc.UpdateDocument(ctx, e.user, doc.ID, doc.Version, UpdateInput{Title: doc.Title, Content: doc.Content, Type: DocTypeTodo})
			if err != nil {
				t.Fatal(err)
			}
			doc = d
			return d
		}, events.DocumentUpdated, func(t *testing.T, ev events.Event, _ Document) {
			if !slices.Equal(ev.Fields, []string{"type"}) {
				t.Fatalf("fields = %v", ev.Fields)
			}
		}},
		{"move to another project", func(t *testing.T) Document {
			d, err := e.svc.MoveDocument(ctx, e.user, doc.ID, doc.Version, at(other.ID, nil, ""))
			if err != nil {
				t.Fatal(err)
			}
			doc = d
			return d
		}, events.DocumentMoved, func(t *testing.T, ev events.Event, _ Document) {
			if ev.ProjectID != other.ID || ev.CollectionID != 0 || ev.PrevProjectID != p.ID || ev.PrevCollectionID != *coll ||
				!slices.Contains(ev.Fields, "location") || slices.Contains(ev.Fields, "title") {
				t.Fatalf("event = %+v", ev)
			}
		}},
		{"restore version", func(t *testing.T) Document {
			vs, _, err := e.svc.ListVersions(ctx, doc.ID, "", 10)
			if err != nil || len(vs) < 2 {
				t.Fatalf("versions %v %v", vs, err)
			}
			oldest := vs[len(vs)-1]
			d, err := e.svc.RestoreVersion(ctx, e.user, doc.ID, oldest.ID, doc.Version)
			if err != nil {
				t.Fatal(err)
			}
			doc = d
			e.tick(time.Second)
			return d
		}, events.DocumentUpdated, func(t *testing.T, ev events.Event, _ Document) {
			if _, ok := ev.Meta["version_id"].(int64); !ok {
				t.Fatalf("meta = %v", ev.Meta)
			}
		}},
		{"archive", func(t *testing.T) Document {
			if err := e.svc.ArchiveDocument(ctx, e.user, doc.ID); err != nil {
				t.Fatal(err)
			}
			return doc
		}, events.DocumentArchived, func(t *testing.T, ev events.Event, d Document) {
			if ev.DocumentID != d.ID || ev.ProjectID != other.ID {
				t.Fatalf("event = %+v", ev)
			}
		}},
		{"restore", func(t *testing.T) Document {
			d, err := e.svc.RestoreDocument(ctx, e.user, doc.ID)
			if err != nil {
				t.Fatal(err)
			}
			doc = d
			return d
		}, events.DocumentRestored, func(t *testing.T, ev events.Event, d Document) {
			if ev.DocumentID != d.ID {
				t.Fatalf("event = %+v", ev)
			}
		}},
		{"purge by a signed-in user", func(t *testing.T) Document {
			if err := e.svc.ArchiveDocument(ctx, e.user, doc.ID); err != nil {
				t.Fatal(err)
			}
			if ev := e.one(t, events.DocumentArchived); ev.DocumentID != doc.ID {
				t.Fatalf("archive event = %+v", ev)
			}
			uctx := auth.WithUser(ctx, &auth.User{ID: e.admin})
			if _, err := e.svc.PurgeDocument(uctx, doc.ID); err != nil {
				t.Fatal(err)
			}
			return doc
		}, events.DocumentDeleted, func(t *testing.T, ev events.Event, d Document) {
			if ev.DocumentID != d.ID || ev.ActorID != e.admin || ev.Meta["expired"] != nil {
				t.Fatalf("event = %+v", ev)
			}
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := tc.run(t)
			ev := e.one(t, tc.want)
			tc.chk(t, ev, d)
			for _, v := range ev.Meta {
				if v == "secret body" || v == "other" {
					t.Fatalf("event carries note content: %v", ev.Meta)
				}
			}
		})
	}
}

func TestEventsNothingOnFailure(t *testing.T) {
	e := newEventsEnv(t)
	ctx := context.Background()
	p := e.project(t, "P")
	d := e.doc(t, at(p.ID, nil, ""), "Note", "x")
	e.settle(t)

	tests := []struct {
		name string
		run  func() error
	}{
		{"stale If-Match", func() error {
			_, err := e.svc.UpdateDocument(ctx, e.user, d.ID, d.Version+1, UpdateInput{Title: "N", Content: "y"})
			var ce *ConflictError
			if !errors.As(err, &ce) {
				return errors.New("want a conflict")
			}
			return nil
		}},
		{"unchanged save", func() error {
			_, err := e.svc.UpdateDocument(ctx, e.user, d.ID, d.Version, UpdateInput{Title: d.Title, Content: d.Content})
			return err
		}},
		{"project name taken", func() error {
			if _, err := e.svc.CreateProject(ctx, e.user, "P"); !errors.Is(err, ErrNameTaken) {
				return errors.New("want name taken")
			}
			return nil
		}},
		{"delete non-empty project", func() error {
			if err := e.svc.DeleteProject(ctx, p.ID); !errors.Is(err, ErrNotEmpty) {
				return errors.New("want not empty")
			}
			return nil
		}},
		{"purge an active note", func() error {
			if _, err := e.svc.PurgeDocument(ctx, d.ID); !errors.Is(err, ErrNotFound) {
				return errors.New("want not found")
			}
			return nil
		}},
		{"transfer to the same owner", func() error {
			_, err := e.svc.TransferProject(ctx, p.ID, e.user)
			return err
		}},
		{"move a collection to its own project", func() error {
			c, err := e.svc.CreateCollection(ctx, e.user, p.ID, "Same")
			if err != nil {
				return err
			}
			e.settle(t)
			_, err = e.svc.MoveCollection(ctx, e.user, c.ID, p.ID, nil)
			return err
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.run(); err != nil {
				t.Fatal(err)
			}
			e.none(t)
		})
	}
}

func TestEventsProjectsCollectionsFolders(t *testing.T) {
	e := newEventsEnv(t)
	ctx := context.Background()
	uctx := auth.WithUser(ctx, &auth.User{ID: e.user})
	p := e.project(t, "Alpha")
	q := e.project(t, "Beta")
	e.settle(t)

	var c, c2 int64
	tests := []struct {
		name string
		run  func(t *testing.T)
		want events.Type
		chk  func(t *testing.T, ev events.Event)
	}{
		{"rename project", func(t *testing.T) {
			if _, err := e.svc.RenameProject(uctx, p.ID, "Alpha Two"); err != nil {
				t.Fatal(err)
			}
		}, events.ProjectUpdated, func(t *testing.T, ev events.Event) {
			if ev.ProjectID != p.ID || ev.ActorID != e.user || !slices.Equal(ev.Fields, []string{"name"}) || ev.Meta["name"] != "Alpha Two" {
				t.Fatalf("event = %+v", ev)
			}
		}},
		{"project appearance", func(t *testing.T) {
			if err := e.svc.SetProjectAppearance(uctx, p.ID, "book", "blue"); err != nil {
				t.Fatal(err)
			}
		}, events.ProjectUpdated, func(t *testing.T, ev events.Event) {
			if !slices.Equal(ev.Fields, []string{"icon", "color"}) {
				t.Fatalf("event = %+v", ev)
			}
		}},
		{"transfer project", func(t *testing.T) {
			if _, err := e.svc.TransferProject(ctx, q.ID, e.admin); err != nil {
				t.Fatal(err)
			}
		}, events.ProjectUpdated, func(t *testing.T, ev events.Event) {
			if ev.ProjectID != q.ID || !slices.Equal(ev.Fields, []string{"owner"}) || ev.ActorID != 0 {
				t.Fatalf("event = %+v", ev)
			}
		}},
		{"create collection", func(t *testing.T) {
			col, err := e.svc.CreateCollection(ctx, e.user, p.ID, "Guides")
			if err != nil {
				t.Fatal(err)
			}
			c = col.ID
		}, events.CollectionCreated, func(t *testing.T, ev events.Event) {
			if ev.CollectionID != c || ev.ProjectID != p.ID || ev.ActorID != e.user || ev.Meta["name"] != "Guides" {
				t.Fatalf("event = %+v", ev)
			}
		}},
		{"create target collection", func(t *testing.T) {
			col, err := e.svc.CreateCollection(ctx, e.user, q.ID, "Target")
			if err != nil {
				t.Fatal(err)
			}
			c2 = col.ID
		}, events.CollectionCreated, func(t *testing.T, ev events.Event) {
			if ev.CollectionID != c2 || ev.ProjectID != q.ID {
				t.Fatalf("event = %+v", ev)
			}
		}},
		{"rename collection", func(t *testing.T) {
			if _, err := e.svc.RenameCollection(ctx, e.user, c, "Handbook"); err != nil {
				t.Fatal(err)
			}
		}, events.CollectionUpdated, func(t *testing.T, ev events.Event) {
			if ev.CollectionID != c || !slices.Equal(ev.Fields, []string{"name"}) {
				t.Fatalf("event = %+v", ev)
			}
		}},
		{"collection appearance", func(t *testing.T) {
			if _, err := e.svc.SetCollectionAppearance(ctx, c, "book", "red"); err != nil {
				t.Fatal(err)
			}
		}, events.CollectionUpdated, func(t *testing.T, ev events.Event) {
			if !slices.Equal(ev.Fields, []string{"icon", "color"}) {
				t.Fatalf("event = %+v", ev)
			}
		}},
		{"rename folder", func(t *testing.T) {
			e.doc(t, at(p.ID, &c, "api/v1"), "One", "1")
			e.doc(t, at(p.ID, &c, "api/v1"), "Two", "2")
			if got := typesOf(e.settle(t)); !slices.Equal(got, []events.Type{events.DocumentCreated, events.DocumentCreated}) {
				t.Fatalf("setup events = %v", got)
			}
			if _, _, err := e.svc.RenameFolder(uctx, c, "api/v1", "v2"); err != nil {
				t.Fatal(err)
			}
		}, events.FolderRenamed, func(t *testing.T, ev events.Event) {
			if ev.CollectionID != c || ev.ActorID != e.user || ev.Meta["folder"] != "api/v1" || ev.Meta["new_folder"] != "api/v2" || ev.Meta["documents"] != int64(2) {
				t.Fatalf("event = %+v", ev)
			}
		}},
		{"move folder across projects", func(t *testing.T) {
			if _, err := e.svc.MoveFolder(ctx, e.user, c, "api", c2, "", nil); err != nil {
				t.Fatal(err)
			}
		}, events.FolderMoved, func(t *testing.T, ev events.Event) {
			if ev.ProjectID != q.ID || ev.CollectionID != c2 || ev.PrevProjectID != p.ID || ev.PrevCollectionID != c ||
				ev.Meta["old_collection_id"] != c || ev.Meta["new_collection_id"] != c2 {
				t.Fatalf("event = %+v", ev)
			}
		}},
		{"move collection", func(t *testing.T) {
			if _, err := e.svc.MoveCollection(ctx, e.user, c, q.ID, nil); err != nil {
				t.Fatal(err)
			}
		}, events.CollectionMoved, func(t *testing.T, ev events.Event) {
			if ev.CollectionID != c || ev.ProjectID != q.ID || ev.PrevProjectID != p.ID {
				t.Fatalf("event = %+v", ev)
			}
		}},
		{"delete collection", func(t *testing.T) {
			if err := e.svc.DeleteCollection(ctx, e.user, c); err != nil {
				t.Fatal(err)
			}
		}, events.CollectionDeleted, func(t *testing.T, ev events.Event) {
			if ev.CollectionID != c || ev.ProjectID != q.ID {
				t.Fatalf("event = %+v", ev)
			}
		}},
		{"delete project", func(t *testing.T) {
			if err := e.svc.DeleteProject(uctx, p.ID); err != nil {
				t.Fatal(err)
			}
		}, events.ProjectDeleted, func(t *testing.T, ev events.Event) {
			if ev.ProjectID != p.ID || ev.ActorID != e.user {
				t.Fatalf("event = %+v", ev)
			}
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.run(t)
			tc.chk(t, e.one(t, tc.want))
		})
	}
}

func TestEventsTemplates(t *testing.T) {
	e := newEventsEnv(t)
	ctx := context.Background()
	p := e.project(t, "P")
	e.settle(t)

	ws, err := e.svc.CreateTemplate(ctx, e.admin, TemplateInput{Name: "Meeting", Content: "# {{title}}"})
	if err != nil {
		t.Fatal(err)
	}
	if ev := e.one(t, events.TemplateCreated); ev.ProjectID != 0 || ev.Meta["template_id"] != ws.ID || ev.Meta["name"] != "Meeting" || ev.ActorID != e.admin {
		t.Fatalf("created = %+v", ev)
	}
	name, scope := "Standup", p.ID
	if _, _, err := e.svc.UpdateTemplate(ctx, e.admin, ws.ID, TemplatePatch{Name: &name, Scope: &scope}); err != nil {
		t.Fatal(err)
	}
	if ev := e.one(t, events.TemplateUpdated); ev.ProjectID != p.ID || ev.PrevProjectID != 0 || !slices.Equal(ev.Fields, []string{"name", "scope"}) {
		t.Fatalf("updated = %+v", ev)
	}
	if _, err := e.svc.DeleteTemplate(auth.WithUser(ctx, &auth.User{ID: e.admin}), ws.ID); err != nil {
		t.Fatal(err)
	}
	if ev := e.one(t, events.TemplateDeleted); ev.ProjectID != p.ID || ev.ActorID != e.admin || ev.Meta["name"] != "Standup" {
		t.Fatalf("deleted = %+v", ev)
	}
}

func TestEventsMentionsAndFollowers(t *testing.T) {
	e := newEventsEnv(t)
	ctx := context.Background()
	p := e.project(t, "P")
	e.settle(t)

	d := e.doc(t, at(p.ID, nil, ""), "Hello", "hi @admin and @alice and @nobody")
	evs := e.settle(t)
	if got := typesOf(evs); !slices.Equal(got, []events.Type{events.DocumentCreated, events.NotificationCreated}) {
		t.Fatalf("events = %v", got)
	}
	n := evs[1]
	if !slices.Equal(n.UserIDs, []int64{e.admin}) || n.DocumentID != d.ID || n.ProjectID != p.ID || n.Meta["kind"] != "mention" || n.ActorID != e.user {
		t.Fatalf("notification = %+v", n)
	}

	// The admin follows the note: the next content change says so; the
	// mention stays unread, so no new mention notification.
	if err := e.d.Write.SubscribeDocument(ctx, gen.SubscribeDocumentParams{UserID: e.admin, DocumentID: d.ID, Now: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.UpdateDocument(ctx, e.user, d.ID, d.Version, UpdateInput{Title: d.Title, Content: d.Content + " more"}); err != nil {
		t.Fatal(err)
	}
	ev := e.one(t, events.DocumentUpdated)
	if ev.Meta["followers_notified"] != true {
		t.Fatalf("updated = %+v", ev)
	}

	// Import is quiet: a created note, but nobody is notified.
	_ = e.importZip(t, testZip(t, "p/imported.md", "ping @admin"), ImportTarget{ID: p.ID, Name: p.Name, Slug: p.Slug, Owned: true})
	if got := typesOf(e.settle(t)); !slices.Contains(got, events.DocumentCreated) || slices.Contains(got, events.NotificationCreated) {
		t.Fatalf("import events = %v", got)
	}
}

func TestEventsArchiveRetention(t *testing.T) {
	e := newEventsEnv(t)
	ctx := context.Background()
	p := e.project(t, "P")
	d := e.doc(t, at(p.ID, nil, ""), "Old", "x")
	if err := e.svc.ArchiveDocument(ctx, e.user, d.ID); err != nil {
		t.Fatal(err)
	}
	e.settle(t)
	e.tick(time.Hour)
	if n, err := e.svc.PurgeExpired(ctx, *e.clock, nil); err != nil || n != 1 {
		t.Fatalf("purged %d, %v", n, err)
	}
	if ev := e.one(t, events.DocumentDeleted); ev.ActorID != 0 || ev.Meta["expired"] != true || ev.DocumentID != d.ID {
		t.Fatalf("event = %+v", ev)
	}
}

func TestEventsReconcileQuiet(t *testing.T) {
	e := newEventsEnv(t)
	ctx := context.Background()
	for rel, body := range map[string]string{
		"handmade/readme.md":           "# Readme\n@admin",
		"handmade/guides/intro.md":     "intro",
		"handmade/_templates/daily.md": "# Daily",
	} {
		full := filepath.Join(e.root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	st, err := e.svc.Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Indexed == 0 {
		t.Fatalf("reconcile indexed nothing: %+v", st)
	}
	e.none(t)
}

func TestEventsNilBus(t *testing.T) {
	e := newEnv(t) // no Events: every mutation still works
	ctx := context.Background()
	p := e.project(t, "P")
	d := e.doc(t, at(p.ID, nil, ""), "N", "@admin")
	if _, err := e.svc.UpdateDocument(ctx, e.user, d.ID, d.Version, UpdateInput{Title: "M", Content: "y"}); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.ArchiveDocument(ctx, e.user, d.ID); err != nil {
		t.Fatal(err)
	}
}
