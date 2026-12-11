package notes

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/db/gen"
)

func TestArchiveRestorePurge(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name        string
		dropFile    bool // the archived file vanished (deleted by hand)
		wantMissing bool
	}{
		{name: "file present"},
		{name: "archived file gone", dropFile: true, wantMissing: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			cat, err := e.svc.CreateProject(ctx, e.user, "Notes")
			if err != nil {
				t.Fatal(err)
			}
			doc, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: cat.ID}, Title: "Plan", Content: "body"})
			if err != nil {
				t.Fatal(err)
			}
			e.tick(time.Second)
			if err := e.svc.ArchiveDocument(ctx, e.user, doc.ID); err != nil {
				t.Fatal(err)
			}
			if tc.dropFile {
				if err := os.Remove(filepath.Join(e.root, ".archive", "notes", "plan.md")); err != nil {
					t.Fatal(err)
				}
			}
			rows, next, err := e.svc.ListArchived(ctx, ArchiveFilter{UserID: e.user, Limit: 10})
			if err != nil || len(rows) != 1 || next != "" || rows[0].ID != doc.ID || rows[0].CanWrite != 1 {
				t.Fatalf("list: %+v %q %v", rows, next, err)
			}
			// Another user without access sees nothing; an admin sees it.
			if rows, _, _ := e.svc.ListArchived(ctx, ArchiveFilter{UserID: e.admin, Limit: 10}); len(rows) != 0 {
				t.Fatalf("admin without IsAdmin flag: %+v", rows)
			}
			if rows, _, _ := e.svc.ListArchived(ctx, ArchiveFilter{UserID: e.admin, IsAdmin: true, Limit: 10}); len(rows) != 1 {
				t.Fatalf("admin: %+v", rows)
			}

			restored, err := e.svc.RestoreDocument(ctx, e.admin, doc.ID)
			if err != nil {
				t.Fatal(err)
			}
			if restored.Missing != tc.wantMissing || restored.ArchivedAt != nil || restored.Version != doc.Version+1 ||
				restored.UpdatedBy == nil || *restored.UpdatedBy != e.admin {
				t.Fatalf("restored: %+v", restored)
			}
			if _, ok := e.file(t, "notes/plan.md"); ok == tc.wantMissing {
				t.Fatalf("restored file present = %v", ok)
			}
			if _, err := e.svc.RestoreDocument(ctx, e.user, doc.ID); !errors.Is(err, ErrNotFound) {
				t.Fatalf("restore active: %v", err)
			}
			if _, err := e.svc.PurgeDocument(ctx, doc.ID); !errors.Is(err, ErrNotFound) {
				t.Fatalf("purge active: %v", err)
			}

			if err := e.svc.ArchiveDocument(ctx, e.user, doc.ID); err != nil {
				t.Fatal(err)
			}
			row, err := e.svc.PurgeDocument(ctx, doc.ID)
			if err != nil || row.Title != "Plan" {
				t.Fatalf("purge: %+v %v", row, err)
			}
			if _, err := e.svc.ArchivedDocumentMeta(ctx, doc.ID); !errors.Is(err, ErrNotFound) {
				t.Fatalf("meta after purge: %v", err)
			}
			if n := e.versions(t, doc.ID); n != 0 {
				t.Fatalf("versions after purge: %d", n)
			}
			if _, ok := e.file(t, ".archive/notes/plan.md"); ok {
				t.Fatal("archived file left after purge")
			}
			if err := e.svc.DeleteProject(ctx, cat.ID); err != nil {
				t.Fatalf("delete emptied project: %v", err)
			}
		})
	}
}

func TestPurgeExpired(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	cat, err := e.svc.CreateProject(ctx, e.user, "Notes")
	if err != nil {
		t.Fatal(err)
	}
	mk := func(title string) Document {
		t.Helper()
		d, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: cat.ID}, Title: title, Content: "body"})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	old, recent, active := mk("Old"), mk("Recent"), mk("Active")
	if err := e.svc.ArchiveDocument(ctx, e.user, old.ID); err != nil {
		t.Fatal(err)
	}
	e.tick(20 * 24 * time.Hour)
	if err := e.svc.ArchiveDocument(ctx, e.user, recent.ID); err != nil {
		t.Fatal(err)
	}
	e.tick(15 * 24 * time.Hour) // old: 35 days archived, recent: 15

	var purged []int64
	n, err := e.svc.PurgeExpired(ctx, e.svc.now().Add(-30*24*time.Hour), func(row gen.GetDocumentRow) {
		purged = append(purged, row.ID)
	})
	if err != nil || n != 1 || len(purged) != 1 || purged[0] != old.ID {
		t.Fatalf("purge expired: n=%d purged=%v err=%v", n, purged, err)
	}
	if _, ok := e.file(t, ".archive/notes/old.md"); ok {
		t.Fatal("expired file still on disk")
	}
	if _, err := e.svc.ArchivedDocumentMeta(ctx, recent.ID); err != nil {
		t.Fatalf("recent archived document gone: %v", err)
	}
	if _, err := e.svc.GetDocument(ctx, active.ID); err != nil {
		t.Fatalf("active document gone: %v", err)
	}
	// A second run has nothing left to do.
	if n, err := e.svc.PurgeExpired(ctx, e.svc.now().Add(-30*24*time.Hour), nil); err != nil || n != 0 {
		t.Fatalf("second run: n=%d err=%v", n, err)
	}
}
