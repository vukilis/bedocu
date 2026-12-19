package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"testing"

	"github.com/vukilis/bedocu/internal/db/gen"
)

// adminAccessFixture: alice owns project Docs (collection Guides, one
// active and one archived note); bob reaches it through role Team (view),
// his own entry (read) and group Ops (write, read in Guides).
type adminAccessFixture struct {
	project, coll, team, ops, alice, bob int64
}

func newAdminAccessFixture(t *testing.T, e *adminEnv) adminAccessFixture {
	t.Helper()
	var f adminAccessFixture
	for _, u := range []string{"alice", "bob"} {
		wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/users",
			`{"username":"`+u+`","password":"`+testPassword+`"}`), http.StatusCreated, "")
		e.login(t, u, testPassword)
	}
	f.alice, f.bob = e.userID(t, "alice"), e.userID(t, "bob")

	rec := e.as("alice", http.MethodPost, "/api/v1/projects", `{"name":"Docs"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	f.project = decodeBody[ProjectResponse](t, rec).ID
	rec = e.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/collections", f.project), `{"name":"Guides"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	f.coll = decodeBody[CollectionResponse](t, rec).ID
	var docs []int64
	for i := range 2 {
		rec = e.as("alice", http.MethodPost, "/api/v1/documents",
			fmt.Sprintf(`{"project_id":%d,"collection_id":%d,"title":"N%d","content":"hello"}`, f.project, f.coll, i))
		wantStatus(t, rec, http.StatusCreated, "")
		docs = append(docs, decodeBody[DocumentResponse](t, rec).ID)
	}
	wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("/api/v1/documents/%d", docs[1]), ""), http.StatusNoContent, "")

	rec = e.as("admin", http.MethodPost, "/api/v1/admin/roles", `{"name":"Team"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	f.team = decodeBody[RoleResponse](t, rec).ID
	wantStatus(t, e.as("admin", http.MethodPut, fmt.Sprintf("/api/v1/admin/users/%d/roles", f.bob),
		fmt.Sprintf(`{"role_ids":[2,%d]}`, f.team)), http.StatusOK, "")
	wantStatus(t, e.as("admin", http.MethodPut, fmt.Sprintf("/api/v1/admin/roles/%d/projects/%d", f.team, f.project),
		`{"can_view":true}`), http.StatusOK, "")

	rec = e.as("admin", http.MethodPost, "/api/v1/admin/groups", `{"name":"Ops"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	f.ops = decodeBody[GroupResponse](t, rec).ID
	wantStatus(t, e.as("admin", http.MethodPut, fmt.Sprintf("/api/v1/admin/groups/%d/members/%d", f.ops, f.bob), ""), http.StatusNoContent, "")

	for _, p := range []struct{ path, access string }{
		{fmt.Sprintf("/api/v1/projects/%d/permissions/users/%d", f.project, f.bob), "read"},
		{fmt.Sprintf("/api/v1/projects/%d/permissions/groups/%d", f.project, f.ops), "write"},
		{fmt.Sprintf("/api/v1/collections/%d/permissions/groups/%d", f.coll, f.ops), "read"},
	} {
		wantStatus(t, e.as("alice", http.MethodPut, p.path, `{"access":"`+p.access+`"}`), http.StatusOK, "")
	}
	return f
}

func TestAdminAccess(t *testing.T) {
	e := newAdminEnv(t)
	f := newAdminAccessFixture(t, e)
	path := func(uid, pid int64) string {
		return fmt.Sprintf("/api/v1/admin/access?user_id=%d&project_id=%d", uid, pid)
	}

	for _, tc := range []struct {
		name, path string
		status     int
	}{
		{"missing user", "/api/v1/admin/access?project_id=1", http.StatusBadRequest},
		{"bad project", "/api/v1/admin/access?user_id=1&project_id=x", http.StatusBadRequest},
		{"unknown user", path(9999, f.project), http.StatusNotFound},
		{"unknown project", path(f.bob, 9999), http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) { wantStatus(t, e.as("admin", http.MethodGet, tc.path, ""), tc.status, "") })
	}

	ops := AccessSourceResponse{Kind: "group", ID: f.ops, Name: "Ops", Level: "write"}
	team := AccessSourceResponse{Kind: "role", ID: f.team, Name: "Team", Level: "view"}
	bob := AccessSourceResponse{Kind: "user", ID: f.bob, Name: "bob", Level: "read"}
	opsOverride := AccessSourceResponse{Kind: "group", ID: f.ops, Name: "Ops", Level: "read", Override: true}
	owner := AccessSourceResponse{Kind: "owner", Level: "full"}
	admin := AccessSourceResponse{Kind: "admin", Level: "full"}

	for _, tc := range []struct {
		name       string
		user       int64
		root, coll LocationAccessResponse
	}{
		{"role, user and group entries with a narrower collection override", f.bob,
			LocationAccessResponse{Level: "write", Sources: []AccessSourceResponse{ops, team, bob}},
			LocationAccessResponse{Level: "read", Sources: []AccessSourceResponse{opsOverride, team, bob}}},
		{"owner", f.alice,
			LocationAccessResponse{Level: "full", Sources: []AccessSourceResponse{owner}},
			LocationAccessResponse{Level: "full", Sources: []AccessSourceResponse{owner}}},
		{"admin", 1,
			LocationAccessResponse{Level: "full", Sources: []AccessSourceResponse{admin}},
			LocationAccessResponse{Level: "full", Sources: []AccessSourceResponse{admin}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := e.as("admin", http.MethodGet, path(tc.user, f.project), "")
			wantStatus(t, rec, http.StatusOK, "")
			got := decodeBody[AdminAccessResponse](t, rec)
			if got.User.ID != tc.user || got.Project.Name != "Docs" || got.Project.OwnerUsername != "alice" || len(got.Collections) != 1 {
				t.Fatalf("answer = %+v", got)
			}
			if !reflect.DeepEqual(got.Root, tc.root) {
				t.Errorf("root = %+v, want %+v", got.Root, tc.root)
			}
			if c := got.Collections[0]; c.Name != "Guides" || !reflect.DeepEqual(c.LocationAccessResponse, tc.coll) {
				t.Errorf("collection = %+v, want %+v", c, tc.coll)
			}
		})
	}
}

func TestAdminProjectsList(t *testing.T) {
	e := newAdminEnv(t)
	f := newAdminAccessFixture(t, e)
	rec := e.as("admin", http.MethodGet, "/api/v1/admin/projects", "")
	wantStatus(t, rec, http.StatusOK, "")
	items := decodeBody[struct {
		Items []AdminProjectResponse `json:"items"`
	}](t, rec).Items
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	p := items[0]
	if p.ID != f.project || p.OwnerUsername != "alice" || p.DocumentCount != 1 || p.CollectionsCount != 1 ||
		p.ArchivedCount != 1 || p.AttachmentsCount != 0 || p.LastChangeAt <= 0 || p.SizeBytes < int64(2*len("hello")) {
		t.Fatalf("row = %+v", p)
	}
	want := []ProjectShareEntry{
		{Kind: "role", ID: f.team, Name: "Team", Access: "view"},
		{Kind: "user", ID: f.bob, Name: "bob", Access: "read"},
		{Kind: "group", ID: f.ops, Name: "Ops", Access: "write"},
	}
	if !reflect.DeepEqual(p.SharedWith, want) {
		t.Fatalf("shared_with = %+v, want %+v", p.SharedWith, want)
	}
}

func TestAdminGroupsProjectsAndSources(t *testing.T) {
	e := newAdminEnv(t)
	f := newAdminAccessFixture(t, e)
	ctx := context.Background()
	prov, err := e.db.Write.CreateAuthProvider(ctx, gen.CreateAuthProviderParams{
		Name: "Corp SSO", Template: "custom", Scopes: "openid", FieldSubject: "sub", Enabled: true, Now: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	for uid, source := range map[int64]string{f.alice: fmt.Sprintf("sso:%d", prov.ID), 1: "sso:9999"} {
		if err := e.db.Write.UpsertGroupMember(ctx, gen.UpsertGroupMemberParams{GroupID: f.ops, UserID: uid, Source: source, CreatedAt: 1}); err != nil {
			t.Fatal(err)
		}
	}

	rec := e.as("admin", http.MethodGet, "/api/v1/admin/groups", "")
	wantStatus(t, rec, http.StatusOK, "")
	groups := decodeBody[GroupList](t, rec).Items
	if len(groups) != 1 || groups[0].MemberCount != 3 ||
		!reflect.DeepEqual(groups[0].Projects, []GroupProjectRef{{ProjectID: f.project, ProjectName: "Docs", Access: "write"}}) {
		t.Fatalf("groups = %+v", groups)
	}

	rec = e.as("admin", http.MethodGet, fmt.Sprintf("/api/v1/admin/groups/%d/members", f.ops), "")
	wantStatus(t, rec, http.StatusOK, "")
	got := map[string][2]string{}
	for _, m := range decodeBody[GroupMemberList](t, rec).Items {
		got[m.Username] = [2]string{m.Source, m.SourceName}
	}
	want := map[string][2]string{
		"admin": {"sso:9999", ""},
		"alice": {fmt.Sprintf("sso:%d", prov.ID), "Corp SSO"},
		"bob":   {"", ""},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("members = %v, want %v", got, want)
	}

	// A group without entries lists no projects (an empty array, not null).
	rec = e.as("admin", http.MethodPost, "/api/v1/admin/groups", `{"name":"Empty"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	if g := decodeBody[GroupResponse](t, rec); g.Projects == nil || len(g.Projects) != 0 {
		t.Fatalf("new group projects = %#v", g.Projects)
	}
}
