package httpapi

import (
	"fmt"
	"net/http"
	"testing"
)

func TestAdminGroupsAPI(t *testing.T) {
	e := newNotesEnv(t)

	// Admin only.
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/admin/groups", ""), http.StatusForbidden, "")

	rec := e.as("admin", http.MethodPost, "/api/v1/admin/groups", `{"name":" Writers "}`)
	wantStatus(t, rec, http.StatusCreated, "")
	g := decodeBody[GroupResponse](t, rec)
	if g.Name != "Writers" || g.MemberCount != 0 || g.ID == 0 {
		t.Fatalf("created = %+v", g)
	}
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/groups", `{"name":"writers"}`), http.StatusConflict, CodeGroupNameTaken)
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/groups", `{"name":""}`), http.StatusBadRequest, CodeBadRequest)
	rec = e.as("admin", http.MethodPost, "/api/v1/admin/groups", `{"name":"Alpha"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	alpha := decodeBody[GroupResponse](t, rec)

	gURL := fmt.Sprintf("/api/v1/admin/groups/%d", g.ID)
	wantStatus(t, e.as("admin", http.MethodPatch, gURL, `{"name":"Alpha"}`), http.StatusConflict, CodeGroupNameTaken)
	rec = e.as("admin", http.MethodPatch, gURL, `{"name":"Editors"}`)
	wantStatus(t, rec, http.StatusOK, "")
	if got := decodeBody[GroupResponse](t, rec); got.Name != "Editors" {
		t.Fatalf("renamed = %+v", got)
	}

	// Members.
	member := fmt.Sprintf("%s/members/%d", gURL, e.ids["bob"])
	wantStatus(t, e.as("admin", http.MethodPut, member, ""), http.StatusNoContent, "")
	wantStatus(t, e.as("admin", http.MethodPut, member, ""), http.StatusNoContent, "")
	wantStatus(t, e.as("admin", http.MethodPut, fmt.Sprintf("%s/members/999999", gURL), ""), http.StatusNotFound, CodeNotFound)
	rec = e.as("admin", http.MethodGet, gURL+"/members", "")
	wantStatus(t, rec, http.StatusOK, "")
	members := decodeBody[GroupMemberList](t, rec)
	if len(members.Items) != 1 || members.Items[0].Username != "bob" || members.Items[0].Source != "" {
		t.Fatalf("members = %+v", members)
	}
	rec = e.as("admin", http.MethodGet, "/api/v1/admin/groups", "")
	wantStatus(t, rec, http.StatusOK, "")
	list := decodeBody[GroupList](t, rec)
	if len(list.Items) != 2 || list.Items[0].ID != alpha.ID || list.Items[1].MemberCount != 1 {
		t.Fatalf("list = %+v", list)
	}
	wantStatus(t, e.as("admin", http.MethodDelete, member, ""), http.StatusNoContent, "")
	wantStatus(t, e.as("admin", http.MethodDelete, member, ""), http.StatusNoContent, "")

	// Directory: any signed-in user.
	rec = e.as("alice", http.MethodGet, "/api/v1/directory?q=ED", "")
	wantStatus(t, rec, http.StatusOK, "")
	dir := decodeBody[DirectoryResponse](t, rec)
	if len(dir.Groups) != 1 || dir.Groups[0].Name != "Editors" || len(dir.Users) != 0 {
		t.Fatalf("directory = %+v", dir)
	}
	rec = e.as("alice", http.MethodGet, "/api/v1/directory?q=b&limit=50", "")
	wantStatus(t, rec, http.StatusOK, "")
	if dir = decodeBody[DirectoryResponse](t, rec); len(dir.Users) != 1 || dir.Users[0].Username != "bob" {
		t.Fatalf("directory users = %+v", dir)
	}

	wantStatus(t, e.as("admin", http.MethodDelete, gURL, ""), http.StatusNoContent, "")
	wantStatus(t, e.as("admin", http.MethodDelete, gURL, ""), http.StatusNotFound, CodeNotFound)
}

func TestACLPermissionsAPI(t *testing.T) {
	e := newNotesEnv(t)
	p := e.createProject(t, "alice", "Handbook")
	coll := e.createCollection(t, "alice", p.ID, "Secret")
	projURL := fmt.Sprintf("/api/v1/projects/%d", p.ID)
	permURL := projURL + "/permissions"
	collPermURL := fmt.Sprintf("/api/v1/collections/%d/permissions", coll.ID)
	bob := e.ids["bob"]

	rec := e.as("admin", http.MethodPost, "/api/v1/admin/groups", `{"name":"Team"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	team := decodeBody[GroupResponse](t, rec)

	// bob sees nothing yet.
	wantStatus(t, e.as("bob", http.MethodGet, permURL, ""), http.StatusNotFound, CodeNotFound)

	// A collection entry needs a project entry of the same subject.
	wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("%s/users/%d", collPermURL, bob), `{"access":"read"}`),
		http.StatusBadRequest, CodeSubjectNotBound)
	// Roles never take manage.
	role := e.newRole(t, "r")
	wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("%s/%d", permURL, role), `{"access":"manage"}`), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("%s/users/%d", permURL, bob), `{"access":"owner"}`), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("%s/users/999999", permURL), `{"access":"read"}`), http.StatusNotFound, CodeNotFound)

	// Group read, then bob joins.
	rec = e.as("alice", http.MethodPut, fmt.Sprintf("%s/groups/%d", permURL, team.ID), `{"access":"read"}`)
	wantStatus(t, rec, http.StatusOK, "")
	pp := decodeBody[ProjectPermissionsResponse](t, rec)
	if len(pp.Groups) != 1 || pp.Groups[0] != (GroupAccess{GroupID: team.ID, GroupName: "Team", Access: "read"}) || len(pp.Users) != 0 {
		t.Fatalf("permissions = %+v", pp)
	}
	wantStatus(t, e.as("bob", http.MethodGet, projURL+"/collections", ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("admin", http.MethodPut, fmt.Sprintf("/api/v1/admin/groups/%d/members/%d", team.ID, bob), ""), http.StatusNoContent, "")
	wantStatus(t, e.as("bob", http.MethodGet, projURL+"/collections", ""), http.StatusOK, "")
	wantStatus(t, e.as("bob", http.MethodGet, permURL, ""), http.StatusForbidden, CodeForbidden)

	// A manage user entry: permissions and appearance, not rename or delete.
	rec = e.as("alice", http.MethodPut, fmt.Sprintf("%s/users/%d", permURL, bob), `{"access":"manage"}`)
	wantStatus(t, rec, http.StatusOK, "")
	pp = decodeBody[ProjectPermissionsResponse](t, rec)
	if len(pp.Users) != 1 || pp.Users[0].Username != "bob" || pp.Users[0].Access != "manage" {
		t.Fatalf("users = %+v", pp.Users)
	}
	rec = e.as("bob", http.MethodGet, "/api/v1/projects", "")
	wantStatus(t, rec, http.StatusOK, "")
	var got *ProjectResponse
	for _, pr := range decodeBody[struct {
		Items []ProjectResponse `json:"items"`
	}](t, rec).Items {
		if pr.ID == p.ID {
			got = &pr
		}
	}
	if got == nil || !got.CanManage || got.CanRename || !got.CanWrite {
		t.Fatalf("project flags = %+v", got)
	}
	wantStatus(t, e.as("bob", http.MethodPut, fmt.Sprintf("%s/groups/%d", permURL, team.ID), `{"access":"write"}`), http.StatusOK, "")
	wantStatus(t, e.as("bob", http.MethodPatch, projURL, `{"color":"blue"}`), http.StatusOK, "")
	wantStatus(t, e.as("bob", http.MethodPatch, projURL, `{"name":"Renamed"}`), http.StatusForbidden, CodeForbidden)
	wantStatus(t, e.as("bob", http.MethodPatch, projURL, `{"name":"Handbook","icon":"book"}`), http.StatusOK, "")
	wantStatus(t, e.as("bob", http.MethodDelete, projURL, ""), http.StatusForbidden, CodeForbidden)

	// Collection: narrow bob to view there; he loses manage in it.
	rec = e.as("bob", http.MethodPut, fmt.Sprintf("%s/users/%d", collPermURL, bob), `{"access":"view"}`)
	wantStatus(t, rec, http.StatusOK, "")
	cp := decodeBody[CollectionPermissionsResponse](t, rec)
	if len(cp.OverrideUsers) != 1 || cp.OverrideUsers[0].Access != "view" || len(cp.InheritedUsers) != 1 || len(cp.InheritedGroups) != 1 {
		t.Fatalf("collection permissions = %+v", cp)
	}
	// Group write is not manage: the collection's permissions are closed to
	// him now, its appearance stays open (write at the project root).
	wantStatus(t, e.as("bob", http.MethodGet, collPermURL, ""), http.StatusForbidden, CodeForbidden)
	wantStatus(t, e.as("bob", http.MethodPatch, fmt.Sprintf("/api/v1/collections/%d", coll.ID), `{"icon":"book"}`), http.StatusOK, "")
	wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("%s/groups/%d", collPermURL, team.ID), `{"access":"read"}`), http.StatusOK, "")

	// Deleting bob's project entry drops his collection entry too.
	rec = e.as("alice", http.MethodDelete, fmt.Sprintf("%s/users/%d", permURL, bob), "")
	wantStatus(t, rec, http.StatusOK, "")
	rec = e.as("alice", http.MethodGet, collPermURL, "")
	wantStatus(t, rec, http.StatusOK, "")
	if cp = decodeBody[CollectionPermissionsResponse](t, rec); len(cp.OverrideUsers) != 0 || len(cp.OverrideGroups) != 1 {
		t.Fatalf("after delete = %+v", cp)
	}
	// Without manage, bob is back to the group's write at the root.
	wantStatus(t, e.as("bob", http.MethodGet, permURL, ""), http.StatusForbidden, CodeForbidden)
	wantStatus(t, e.as("bob", http.MethodPatch, fmt.Sprintf("/api/v1/collections/%d", coll.ID), `{"color":"red"}`), http.StatusOK, "")
	wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("%s/groups/%d", collPermURL, team.ID), ""), http.StatusOK, "")
}

// A manage entry on a collection alone (project view): the collection's
// permissions and appearance, nothing at the project.
func TestCollectionManagerAPI(t *testing.T) {
	e := newNotesEnv(t)
	p := e.createProject(t, "alice", "Handbook")
	coll := e.createCollection(t, "alice", p.ID, "Docs")
	bob := e.ids["bob"]
	permURL := fmt.Sprintf("/api/v1/projects/%d/permissions", p.ID)
	collPermURL := fmt.Sprintf("/api/v1/collections/%d/permissions", coll.ID)
	wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("%s/users/%d", permURL, bob), `{"access":"view"}`), http.StatusOK, "")
	wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("%s/users/%d", collPermURL, bob), `{"access":"manage"}`), http.StatusOK, "")

	rec := e.as("bob", http.MethodGet, fmt.Sprintf("/api/v1/projects/%d/collections", p.ID), "")
	wantStatus(t, rec, http.StatusOK, "")
	items := decodeBody[CollectionList](t, rec).Items
	if len(items) != 1 || !items[0].CanManage || !items[0].CanWrite {
		t.Fatalf("collections = %+v", items)
	}
	wantStatus(t, e.as("bob", http.MethodGet, collPermURL, ""), http.StatusOK, "")
	wantStatus(t, e.as("bob", http.MethodPatch, fmt.Sprintf("/api/v1/collections/%d", coll.ID), `{"color":"teal"}`), http.StatusOK, "")
	wantStatus(t, e.as("bob", http.MethodPatch, fmt.Sprintf("/api/v1/collections/%d", coll.ID), `{"name":"X"}`), http.StatusForbidden, CodeForbidden)
	wantStatus(t, e.as("bob", http.MethodGet, permURL, ""), http.StatusForbidden, CodeForbidden)
	// A note inside the collection is writable for him.
	e.createDocAt(t, "bob", p.ID, coll.ID, "Inside", "text")
}
