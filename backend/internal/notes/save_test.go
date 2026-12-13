package notes

import (
	"context"
	"reflect"
	"testing"

	"github.com/vukilis/bedocu/internal/db/gen"
)

// TestUpdateReturnsStoredRow: a save answers the document as it is stored
// (the row is not read back), so every field must equal a fresh GetDocument.
func TestUpdateReturnsStoredRow(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	p, err := e.svc.CreateProject(ctx, e.user, "Ideas")
	if err != nil {
		t.Fatal(err)
	}
	bob, err := e.d.Write.CreateUser(ctx, gen.CreateUserParams{Username: "bob", PasswordHash: "x", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.d.Write.AddUserRole(ctx, gen.AddUserRoleParams{UserID: bob.ID, RoleID: 2}); err != nil {
		t.Fatal(err)
	}
	d, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: p.ID}, Title: "Plan", Content: "# Plan\n"})
	if err != nil {
		t.Fatal(err)
	}
	guides := e.coll(t, p, "guides")

	steps := []struct {
		name    string
		by      int64
		version int64
		in      UpdateInput
	}{
		{"same user, content", e.user, 1, UpdateInput{Title: "Plan", Content: "v2"}},
		{"other user, content", bob.ID, 2, UpdateInput{Title: "Plan", Content: "v3"}},
		{"rename", e.user, 3, UpdateInput{Title: "Plan 2", Content: "v3"}},
		{"type", e.user, 4, UpdateInput{Title: "Plan 2", Content: "v3", Type: DocTypeInstall}},
		{"move into collection folder", bob.ID, 5, UpdateInput{Title: "Plan 2", Content: "v3",
			Location: &Location{ProjectID: p.ID, CollectionID: guides, Folder: "api"}}},
		{"move to project root", e.user, 6, UpdateInput{Title: "Plan 2", Content: "v3",
			Location: &Location{ProjectID: p.ID}}},
	}
	for _, st := range steps {
		e.tick(60_000_000_000)
		got, err := e.svc.UpdateDocument(ctx, st.by, d.ID, st.version, st.in)
		if err != nil {
			t.Fatalf("%s: %v", st.name, err)
		}
		want, err := e.svc.GetDocument(ctx, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.GetDocumentRow, want.GetDocumentRow) || got.Content != want.Content || got.Missing != want.Missing {
			t.Fatalf("%s: returned\n%+v\nstored\n%+v", st.name, got, want)
		}
	}
}
