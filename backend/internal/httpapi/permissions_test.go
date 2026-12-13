package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/db/gen"
)

// newRole creates a role (admins do that elsewhere) and gives it to users.
func (e *notesEnv) newRole(t *testing.T, name string, users ...string) int64 {
	t.Helper()
	ctx := context.Background()
	role, err := e.db.Write.CreateRole(ctx, gen.CreateRoleParams{Name: name, CreatedAt: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range users {
		if err := e.db.Write.AddUserRole(ctx, gen.AddUserRoleParams{UserID: e.ids[u], RoleID: role.ID}); err != nil {
			t.Fatal(err)
		}
	}
	return role.ID
}

func (e *notesEnv) createDocAt(t *testing.T, user string, projectID, collectionID int64, title, content string) DocumentResponse {
	t.Helper()
	loc := fmt.Sprintf(`"project_id":%d`, projectID)
	if collectionID != 0 {
		loc += fmt.Sprintf(`,"collection_id":%d`, collectionID)
	}
	rec := e.as(user, http.MethodPost, "/api/v1/documents", fmt.Sprintf(`{%s,"title":%s,"content":%s}`, loc, jsonString(title), jsonString(content)))
	wantStatus(t, rec, http.StatusCreated, "")
	return decodeBody[DocumentResponse](t, rec)
}

func (e *notesEnv) overrideCount(t *testing.T, collectionID int64) int {
	t.Helper()
	var n int
	if err := e.db.Reader().QueryRowContext(context.Background(),
		"SELECT COUNT(*) FROM collection_permissions WHERE collection_id = ?", collectionID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPermissionsAPI(t *testing.T) {
	e := newNotesEnv(t)
	p := e.createProject(t, "alice", "Handbook")
	hidden := e.createProject(t, "alice", "Private")
	open := e.createCollection(t, "alice", p.ID, "Open")
	secret := e.createCollection(t, "alice", p.ID, "Secret")
	team := e.newRole(t, "team", "bob")
	other := e.newRole(t, "other")

	projURL := fmt.Sprintf("/api/v1/projects/%d/permissions", p.ID)
	collURL := fmt.Sprintf("/api/v1/collections/%d/permissions", secret.ID)

	// The owner binds a role (no admin needed).
	rec := e.as("alice", http.MethodPut, fmt.Sprintf("%s/%d", projURL, team), `{"access":"write"}`)
	wantStatus(t, rec, http.StatusOK, "")
	pp := decodeBody[ProjectPermissionsResponse](t, rec)
	if len(pp.Bindings) != 1 || pp.Bindings[0] != (RoleAccess{RoleID: team, RoleName: "team", Access: "write"}) {
		t.Fatalf("bindings = %+v", pp.Bindings)
	}
	var roleNames []string
	for _, r := range pp.Roles {
		roleNames = append(roleNames, r.Name)
	}
	if !slices.Equal(roleNames, []string{"other", "team", "user"}) {
		t.Fatalf("bindable roles = %v (sorted, admin left out)", roleNames)
	}

	t.Run("who may manage", func(t *testing.T) {
		wantStatus(t, e.as("alice", http.MethodGet, projURL, ""), http.StatusOK, "")
		wantStatus(t, e.as("admin", http.MethodGet, projURL, ""), http.StatusOK, "")
		wantStatus(t, e.as("bob", http.MethodGet, projURL, ""), http.StatusForbidden, CodeForbidden)
		wantStatus(t, e.as("bob", http.MethodPut, fmt.Sprintf("%s/%d", projURL, other), `{"access":"read"}`), http.StatusForbidden, CodeForbidden)
		wantStatus(t, e.as("bob", http.MethodGet, collURL, ""), http.StatusForbidden, CodeForbidden)
		wantStatus(t, e.as("bob", http.MethodGet, fmt.Sprintf("/api/v1/projects/%d/permissions", hidden.ID), ""), http.StatusNotFound, CodeNotFound)
		wantStatus(t, e.as("bob", http.MethodGet, "/api/v1/collections/9999/permissions", ""), http.StatusNotFound, CodeNotFound)
		wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("%s/%d", projURL, team), `{"access":"none"}`), http.StatusBadRequest, CodeBadRequest)
		wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("%s/1", projURL), `{"access":"read"}`), http.StatusBadRequest, CodeBuiltinRole)
		wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("%s/9999", projURL), `{"access":"read"}`), http.StatusNotFound, CodeNotFound)
		wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("%s/%d", collURL, other), `{"access":"read"}`), http.StatusBadRequest, CodeRoleNotBound)
	})

	rootDoc := e.createDocAt(t, "alice", p.ID, 0, "Root walrus", "walrus at the root")
	openDoc := e.createDocAt(t, "alice", p.ID, open.ID, "Open walrus", "walrus in open")
	secretDoc := e.createDocAt(t, "alice", p.ID, secret.ID, "Secret walrus", "walrus in secret")

	t.Run("override narrows", func(t *testing.T) {
		rec := e.as("alice", http.MethodPut, fmt.Sprintf("%s/%d", collURL, team), `{"access":"view"}`)
		wantStatus(t, rec, http.StatusOK, "")
		cp := decodeBody[CollectionPermissionsResponse](t, rec)
		if len(cp.Inherited) != 1 || cp.Inherited[0].Access != "write" || len(cp.Overrides) != 1 || cp.Overrides[0].Access != "view" ||
			len(cp.Roles) != 1 || cp.Roles[0].ID != team {
			t.Fatalf("collection panel = %+v", cp)
		}

		// The note in the narrowed collection is view-only for bob.
		rec = e.as("bob", http.MethodGet, fmt.Sprintf("/api/v1/documents/%d", secretDoc.ID), "")
		wantStatus(t, rec, http.StatusForbidden, CodeViewOnly)
		rec = e.as("bob", http.MethodGet, fmt.Sprintf("/api/v1/documents/%d", openDoc.ID), "")
		wantStatus(t, rec, http.StatusOK, "")
		if d := decodeBody[DocumentResponse](t, rec); !d.CanWrite || !d.CanRead {
			t.Fatalf("open doc flags = %+v", d.DocumentSummary)
		}
		wantStatus(t, e.as("bob", http.MethodPut, fmt.Sprintf("/api/v1/documents/%d", secretDoc.ID),
			`{"title":"x","content":"y"}`, withHeader("If-Match", "1")), http.StatusForbidden, CodeForbidden)
		// Moving a writable note into the narrowed collection is refused.
		wantStatus(t, e.as("bob", http.MethodPost, fmt.Sprintf("/api/v1/documents/%d/move", openDoc.ID),
			fmt.Sprintf(`{"collection_id":%d,"folder":""}`, secret.ID), withHeader("If-Match", "1")), http.StatusForbidden, CodeForbidden)

		// Search applies the override inside the query.
		page := decodeBody[SearchPage](t, e.as("bob", http.MethodGet, "/api/v1/search?q=walrus", ""))
		var titles []string
		for _, h := range page.Items {
			titles = append(titles, h.Title)
		}
		slices.Sort(titles)
		if !slices.Equal(titles, []string{"Open walrus", "Root walrus"}) {
			t.Fatalf("bob's search = %v", titles)
		}
		if page := decodeBody[SearchPage](t, e.as("alice", http.MethodGet, "/api/v1/search?q=walrus", "")); len(page.Items) != 3 {
			t.Fatalf("owner's search = %+v", page.Items)
		}

		// So does the backup.
		rec = e.as("bob", http.MethodGet, "/api/v1/me/backup", "")
		wantStatus(t, rec, http.StatusOK, "")
		zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, f := range zr.File {
			if strings.HasSuffix(f.Name, ".md") {
				names = append(names, f.Name)
			}
		}
		slices.Sort(names)
		if want := []string{"handbook/open/open-walrus.md", "handbook/root-walrus.md"}; !slices.Equal(names, want) {
			t.Fatalf("bob's backup = %v, want %v", names, want)
		}

		// Row flags.
		colls := decodeBody[CollectionList](t, e.as("bob", http.MethodGet, fmt.Sprintf("/api/v1/projects/%d/collections", p.ID), ""))
		for _, c := range colls.Items {
			want := c.ID != secret.ID
			if c.CanRead != want || c.CanWrite != want {
				t.Fatalf("collection %s flags = %v/%v", c.Name, c.CanRead, c.CanWrite)
			}
		}
		docs := decodeBody[DocumentPage](t, e.as("bob", http.MethodGet, fmt.Sprintf("/api/v1/projects/%d/documents", p.ID), ""))
		for _, d := range docs.Items {
			if d.CanWrite != (d.ID != secretDoc.ID) {
				t.Fatalf("doc %q can_write = %v", d.Title, d.CanWrite)
			}
		}
	})

	t.Run("override widens", func(t *testing.T) {
		wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("%s/%d", projURL, team), `{"access":"view"}`), http.StatusOK, "")
		wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("/api/v1/collections/%d/permissions/%d", open.ID, team), `{"access":"write"}`), http.StatusOK, "")
		wantStatus(t, e.as("bob", http.MethodGet, fmt.Sprintf("/api/v1/documents/%d", rootDoc.ID), ""), http.StatusForbidden, CodeViewOnly)
		e.createDocAt(t, "bob", p.ID, open.ID, "Bob's note", "hi")
		wantStatus(t, e.as("bob", http.MethodPost, "/api/v1/documents",
			fmt.Sprintf(`{"project_id":%d,"title":"Root","content":""}`, p.ID)), http.StatusForbidden, CodeForbidden)
		// Collection management stays at the project root.
		wantStatus(t, e.as("bob", http.MethodPatch, fmt.Sprintf("/api/v1/collections/%d", open.ID), `{"color":"red"}`), http.StatusForbidden, CodeForbidden)

		list := decodeBody[struct {
			Items []ProjectResponse `json:"items"`
		}](t, e.as("bob", http.MethodGet, "/api/v1/projects", ""))
		if len(list.Items) != 1 {
			t.Fatalf("bob's projects = %+v", list.Items)
		}
		if pr := list.Items[0]; pr.CanRead || pr.CanWrite || !pr.CanReadAny || !pr.CanWriteAny || pr.CanManage {
			t.Fatalf("project flags = %+v", pr)
		}
	})

	t.Run("deleting the binding drops overrides", func(t *testing.T) {
		if e.overrideCount(t, open.ID) != 1 || e.overrideCount(t, secret.ID) != 1 {
			t.Fatal("expected overrides before the delete")
		}
		// An admin may use the side panel route too (the admin roles route
		// goes through the same rbac.Manager.DeleteBinding; see rbac tests).
		wantStatus(t, e.as("admin", http.MethodDelete, fmt.Sprintf("%s/%d", projURL, team), ""), http.StatusOK, "")
		if e.overrideCount(t, open.ID) != 0 || e.overrideCount(t, secret.ID) != 0 {
			t.Fatal("overrides survived the binding delete")
		}
		wantStatus(t, e.as("bob", http.MethodGet, fmt.Sprintf("/api/v1/documents/%d", openDoc.ID), ""), http.StatusNotFound, CodeNotFound)

		// And the side panel route.
		wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("%s/%d", projURL, team), `{"access":"read"}`), http.StatusOK, "")
		wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("%s/%d", collURL, team), `{"access":"write"}`), http.StatusOK, "")
		rec := e.as("alice", http.MethodDelete, fmt.Sprintf("%s/%d", projURL, team), "")
		wantStatus(t, rec, http.StatusOK, "")
		if pp := decodeBody[ProjectPermissionsResponse](t, rec); len(pp.Bindings) != 0 {
			t.Fatalf("bindings after delete = %+v", pp.Bindings)
		}
		if e.overrideCount(t, secret.ID) != 0 {
			t.Fatal("override survived the binding delete")
		}
	})

	t.Run("collection move drops overrides", func(t *testing.T) {
		dst := e.createProject(t, "alice", "Elsewhere")
		wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("%s/%d", projURL, team), `{"access":"read"}`), http.StatusOK, "")
		wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("%s/%d", collURL, team), `{"access":"view"}`), http.StatusOK, "")
		wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("%s/%d", collURL, team), ""), http.StatusOK, "")
		wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("%s/%d", collURL, team), `{"access":"write"}`), http.StatusOK, "")
		if e.overrideCount(t, secret.ID) != 1 {
			t.Fatal("expected one override")
		}
		wantStatus(t, e.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/collections/%d/move", secret.ID),
			fmt.Sprintf(`{"project_id":%d}`, dst.ID)), http.StatusOK, "")
		if e.overrideCount(t, secret.ID) != 0 {
			t.Fatal("override survived the move")
		}
	})

	t.Run("audit", func(t *testing.T) {
		var actions []string
		for _, a := range e.auditEntries(t, "collection") {
			if a.Action == "permission_set" || a.Action == "permission_delete" {
				actions = append(actions, a.Action)
				if a.Meta["role"] != "team" || a.Meta["project_id"] == nil || a.Meta["collection"] == nil {
					t.Fatalf("meta = %+v", a.Meta)
				}
			}
		}
		if len(actions) == 0 || actions[len(actions)-2] != "permission_delete" || actions[len(actions)-1] != "permission_set" {
			t.Fatalf("collection permission audit = %v", actions)
		}
	})
}

func TestAppearanceAPI(t *testing.T) {
	e := newNotesEnv(t)
	p := e.createProject(t, "alice", "Handbook")
	c := e.createCollection(t, "alice", p.ID, "Guides")
	e.grant(t, "bob", p.ID, true) // write at the root: may style collections, not the project
	projURL := fmt.Sprintf("/api/v1/projects/%d", p.ID)
	collURL := fmt.Sprintf("/api/v1/collections/%d", c.ID)

	for _, url := range []string{projURL, collURL} {
		for _, tc := range []struct {
			body, code string
		}{
			{`{}`, CodeBadRequest},
			{`{"icon":"Book"}`, CodeInvalidIcon},
			{`{"icon":"book!"}`, CodeInvalidIcon},
			{`{"icon":"` + strings.Repeat("a", 49) + `"}`, CodeInvalidIcon},
			{`{"color":"purple"}`, CodeInvalidColor},
		} {
			wantStatus(t, e.as("alice", http.MethodPatch, url, tc.body), http.StatusBadRequest, tc.code)
		}
	}

	rec := e.as("alice", http.MethodPatch, projURL, `{"icon":"book-open","color":"teal"}`)
	wantStatus(t, rec, http.StatusOK, "")
	if pr := decodeBody[ProjectResponse](t, rec); pr.Icon != "book-open" || pr.Color != "teal" || pr.Name != "Handbook" || !pr.CanManage {
		t.Fatalf("project = %+v", pr)
	}
	wantStatus(t, e.as("bob", http.MethodPatch, projURL, `{"color":"red"}`), http.StatusForbidden, CodeForbidden)
	wantStatus(t, e.as("alice", http.MethodPatch, projURL, `{"name":"Manual","color":""}`), http.StatusOK, "")
	pr := decodeBody[ProjectResponse](t, e.as("alice", http.MethodPatch, projURL, `{"name":"Manual"}`))
	if pr.Name != "Manual" || pr.Icon != "book-open" || pr.Color != "" {
		t.Fatalf("project after rename = %+v", pr)
	}

	rec = e.as("bob", http.MethodPatch, collURL, `{"icon":"rocket","color":"violet"}`)
	wantStatus(t, rec, http.StatusOK, "")
	if cr := decodeBody[CollectionResponse](t, rec); cr.Icon != "rocket" || cr.Color != "violet" || cr.Name != "Guides" || !cr.CanWrite {
		t.Fatalf("collection = %+v", cr)
	}

	var appearance int
	for _, tt := range []string{"project", "collection"} {
		for _, a := range e.auditEntries(t, tt) {
			if a.Action == "appearance_update" {
				appearance++
			}
		}
	}
	if appearance != 3 {
		t.Fatalf("appearance_update entries = %d, want 3", appearance)
	}
}
