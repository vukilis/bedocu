package notes

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestVersionHistory(t *testing.T) {
	e := newEnv(t)
	e.svc.opts.MaxVersionsPerDoc = 0 // keep all
	ctx := context.Background()
	cat, err := e.svc.CreateCategory(ctx, e.user, "History")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := e.svc.CreateDocument(ctx, e.user, CreateInput{CategoryID: cat.ID, Title: "Doc", Content: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 2; i <= 5; i++ {
		e.tick(time.Second)
		if doc, err = e.svc.UpdateDocument(ctx, e.user, doc.ID, doc.Version, UpdateInput{
			CategoryID: cat.ID, Title: "Doc", Content: fmt.Sprintf("v%d", i),
		}); err != nil {
			t.Fatal(err)
		}
	}

	// Paginate newest first, two per page.
	var got []int64
	cursor := ""
	for range 10 {
		rows, next, err := e.svc.ListVersions(ctx, doc.ID, cursor, 2)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			got = append(got, r.Version)
			if r.CreatedByUsername != "alice" || r.SizeBytes != 2 {
				t.Fatalf("row %+v", r)
			}
		}
		if next == "" {
			break
		}
		cursor = next
	}
	if fmt.Sprint(got) != "[5 4 3 2 1]" {
		t.Fatalf("versions %v", got)
	}
	if _, _, err := e.svc.ListVersions(ctx, doc.ID, "%%%", 2); err == nil {
		t.Fatal("bad cursor accepted")
	}

	rows, _, err := e.svc.ListVersions(ctx, doc.ID, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	oldest := rows[len(rows)-1]
	v, err := e.svc.GetVersion(ctx, doc.ID, oldest.ID)
	if err != nil || v.Content != "v1" {
		t.Fatalf("get version: %+v %v", v, err)
	}
	// A version id of another document is not found.
	if _, err := e.svc.GetVersion(ctx, doc.ID+1, oldest.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign version: %v", err)
	}

	// Restore with a stale version conflicts; with the current one it saves.
	var ce *ConflictError
	if _, err := e.svc.RestoreVersion(ctx, e.admin, doc.ID, oldest.ID, doc.Version-1); !errors.As(err, &ce) {
		t.Fatalf("stale restore: %v", err)
	}
	e.tick(time.Second)
	restored, err := e.svc.RestoreVersion(ctx, e.admin, doc.ID, oldest.ID, doc.Version)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Content != "v1" || restored.Version != doc.Version+1 || *restored.UpdatedBy != e.admin {
		t.Fatalf("restored %+v", restored)
	}
	if c, _ := e.file(t, restored.Path); c != "v1" {
		t.Fatalf("file %q", c)
	}
	if n := e.versions(t, doc.ID); n != 6 {
		t.Fatalf("restore should snapshot a version, have %d", n)
	}
}

// An explicit save of content that autosave stored without a snapshot
// records the missing version; repeating it adds nothing.
func TestExplicitSaveSnapshotsAutosavedContent(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	cat, err := e.svc.CreateCategory(ctx, e.user, "Auto")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := e.svc.CreateDocument(ctx, e.user, CreateInput{CategoryID: cat.ID, Title: "Doc", Content: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	e.tick(time.Second)
	in := UpdateInput{CategoryID: cat.ID, Title: "Doc", Content: "v2", Autosave: true}
	if doc, err = e.svc.UpdateDocument(ctx, e.user, doc.ID, doc.Version, in); err != nil {
		t.Fatal(err)
	}
	if n := e.versions(t, doc.ID); n != 1 {
		t.Fatalf("autosave within the interval snapshotted: %d", n)
	}
	in.Autosave = false
	for range 2 {
		got, err := e.svc.UpdateDocument(ctx, e.user, doc.ID, doc.Version, in)
		if err != nil {
			t.Fatal(err)
		}
		if got.Version != doc.Version {
			t.Fatalf("unchanged save bumped the version: %d", got.Version)
		}
		if n := e.versions(t, doc.ID); n != 2 {
			t.Fatalf("versions %d, want 2", n)
		}
	}
}
