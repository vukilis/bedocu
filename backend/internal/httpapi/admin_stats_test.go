package httpapi

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

func TestCountFolders(t *testing.T) {
	c1, c2 := int64(1), int64(2)
	for _, tc := range []struct {
		name string
		rows []gen.AdminStatsFoldersRow
		want int64
	}{
		{"none", nil, 0},
		{"one", []gen.AdminStatsFoldersRow{{CollectionID: &c1, Folder: "a"}}, 1},
		{"nested adds parents", []gen.AdminStatsFoldersRow{{CollectionID: &c1, Folder: "a/b/c"}}, 3},
		{"shared parent once", []gen.AdminStatsFoldersRow{
			{CollectionID: &c1, Folder: "a/b"}, {CollectionID: &c1, Folder: "a/c"}, {CollectionID: &c1, Folder: "a"},
		}, 3},
		{"per collection", []gen.AdminStatsFoldersRow{
			{CollectionID: &c1, Folder: "a"}, {CollectionID: &c2, Folder: "a"},
		}, 2},
		{"no collection ignored", []gen.AdminStatsFoldersRow{{Folder: "a"}}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := countFolders(tc.rows); got != tc.want {
				t.Fatalf("countFolders = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestAdminStats(t *testing.T) {
	e := newAdminEnv(t)
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/users",
		`{"username":"alice","password":"`+testPassword+`"}`), http.StatusCreated, "")
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/roles", `{"name":"Team"}`), http.StatusCreated, "")

	rec := e.as("admin", http.MethodPost, "/api/v1/projects", `{"name":"Docs"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	p := decodeBody[ProjectResponse](t, rec)
	rec = e.as("admin", http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/collections", p.ID), `{"name":"Guides"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	c := decodeBody[CollectionResponse](t, rec)

	var ids []int64
	for i, folder := range []string{"", "api/v2", "api"} {
		body := fmt.Sprintf(`{"project_id":%d,"collection_id":%d,"folder":%q,"title":"N%d","content":"x"}`, p.ID, c.ID, folder, i)
		rec = e.as("admin", http.MethodPost, "/api/v1/documents", body)
		wantStatus(t, rec, http.StatusCreated, "")
		ids = append(ids, decodeBody[DocumentResponse](t, rec).ID)
	}
	wantStatus(t, e.as("admin", http.MethodDelete, fmt.Sprintf("/api/v1/documents/%d", ids[0]), ""), http.StatusNoContent, "")

	rec = e.as("admin", http.MethodGet, "/api/v1/admin/stats", "")
	wantStatus(t, rec, http.StatusOK, "")
	got := decodeBody[AdminStatsResponse](t, rec)
	if got.Database.Engine != string(e.db.Engine()) || got.Database.Version == "" ||
		strings.ContainsAny(got.Database.Version, " -") {
		t.Fatalf("database = %+v, want engine %q and a bare version", got.Database, e.db.Engine())
	}
	// Two active notes and one archived note on disk.
	if st := got.Storage; st == nil || st.Notes <= 0 || st.Archive <= 0 || st.Attachments != 0 || st.Database < 0 {
		t.Fatalf("storage = %+v", got.Storage)
	}
	if len(got.Activity) != activityDays || got.SessionsActive != 1 || got.Warnings == nil {
		t.Fatalf("dashboard: %d days, %d sessions, warnings %v", len(got.Activity), got.SessionsActive, got.Warnings)
	}
	got.Activity, got.Warnings, got.SessionsActive = nil, nil, 0
	want := AdminStatsResponse{
		Users: 2, Roles: 3, Projects: 1, Collections: 1, Folders: 2, Documents: 2, Archived: 1,
		Database: got.Database, Storage: got.Storage,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("stats = %+v, want %+v", got, want)
	}
}

func TestTrimVersion(t *testing.T) {
	for _, tc := range []struct {
		e       db.Engine
		in, out string
	}{
		{db.EngineSQLite, "3.50.4", "3.50.4"},
		{db.EnginePostgres, "17.2", "17.2"},
		{db.EnginePostgres, "16.4 (Debian 16.4-1.pgdg120+2)", "16.4"},
		{db.EngineMariaDB, "11.4.2-MariaDB-ubu2404", "11.4.2"},
		{db.EngineMariaDB, "10.11.6-MariaDB-log", "10.11.6"},
	} {
		if got := trimVersion(tc.e, tc.in); got != tc.out {
			t.Errorf("trimVersion(%s, %q) = %q, want %q", tc.e, tc.in, got, tc.out)
		}
	}
}
