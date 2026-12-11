package httpapi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMoveFolderAPI(t *testing.T) {
	e := newNotesEnv(t)
	src := e.createProject(t, "alice", "Docs")
	dst := e.createProject(t, "alice", "Archive")
	hidden := e.createProject(t, "admin", "Admin only")
	guide := e.createCollection(t, "alice", src.ID, "Guide")
	other := e.createCollection(t, "alice", src.ID, "Other")
	target := e.createCollection(t, "alice", dst.ID, "Target")
	hiddenColl := e.createCollection(t, "admin", hidden.ID, "Secret")
	newDoc := func(coll int64, folder, title string) DocumentResponse {
		t.Helper()
		rec := e.as("alice", http.MethodPost, "/api/v1/documents",
			fmt.Sprintf(`{"project_id":%d,"collection_id":%d,"folder":%s,"title":%s,"content":"hi"}`,
				src.ID, coll, jsonString(folder), jsonString(title)))
		wantStatus(t, rec, http.StatusCreated, "")
		return decodeBody[DocumentResponse](t, rec)
	}
	intro := newDoc(guide.ID, "api/v2", "Intro")
	newDoc(guide.ID, "api/v2/deep", "Deep")
	newDoc(other.ID, "v2", "Taken")

	moveURL := fmt.Sprintf("/api/v1/collections/%d/folders/move", guide.ID)
	move := func(user string, body string) *httptest.ResponseRecorder {
		return e.as(user, http.MethodPost, moveURL, body)
	}
	body := func(folder string, coll int64, parent string) string {
		return fmt.Sprintf(`{"folder":%s,"collection_id":%d,"parent":%s}`, jsonString(folder), coll, jsonString(parent))
	}

	for _, tc := range []struct {
		name, user, body string
		status           int
		code             string
	}{
		{"bad json", "alice", `nope`, http.StatusBadRequest, CodeBadRequest},
		{"no target", "alice", `{"folder":"api"}`, http.StatusBadRequest, CodeBadRequest},
		{"empty folder", "alice", body("", guide.ID, "x"), http.StatusBadRequest, CodeInvalidLocation},
		{"same place", "alice", body("api/v2", guide.ID, "api"), http.StatusBadRequest, CodeInvalidLocation},
		{"into itself", "alice", body("api", guide.ID, "api/v2"), http.StatusBadRequest, CodeInvalidLocation},
		{"too deep", "alice", body("api", guide.ID, "a/b/c/d/e/f"), http.StatusBadRequest, CodeInvalidLocation},
		{"no documents", "alice", body("nope", guide.ID, "x"), http.StatusNotFound, CodeNotFound},
		{"unknown target", "alice", body("api", 999, ""), http.StatusNotFound, CodeNotFound},
		{"hidden target", "alice", body("api", hiddenColl.ID, ""), http.StatusNotFound, CodeNotFound},
		{"hidden source", "bob", body("api", target.ID, ""), http.StatusNotFound, CodeNotFound},
		{"taken", "alice", body("api/v2", other.ID, ""), http.StatusConflict, CodeFolderTaken},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wantStatus(t, move(tc.user, tc.body), tc.status, tc.code)
		})
	}

	// Write on both projects is needed.
	e.grant(t, "bob", src.ID, true)
	wantStatus(t, move("bob", body("api/v2", target.ID, "")), http.StatusNotFound, CodeNotFound)
	e.grantView(t, "bob", dst.ID)
	wantStatus(t, move("bob", body("api/v2", target.ID, "")), http.StatusForbidden, CodeForbidden)
	e.grant(t, "bob", dst.ID, true)

	// A note another user is editing blocks the move.
	lockURL := fmt.Sprintf("/api/v1/documents/%d/lock", intro.ID)
	const token = "alice-editor-token-0123456789"
	wantStatus(t, e.as("alice", http.MethodPut, lockURL, `{"token":"`+token+`"}`), http.StatusOK, "")
	rec := move("bob", body("api/v2", target.ID, "imported"))
	wantStatus(t, rec, http.StatusLocked, CodeDocumentLocked)
	if got := decodeBody[LockedBody](t, rec); got.Lock.User.Username != "alice" {
		t.Fatalf("lock = %+v", got.Lock)
	}
	if !e.exists("docs/guide/api/v2/intro.md") {
		t.Fatal("refused move changed the disk")
	}
	wantStatus(t, e.as("alice", http.MethodDelete, lockURL, "", withHeader(LockTokenHeader, token)), http.StatusNoContent, "")

	rec = move("bob", body("api/v2", target.ID, "Imported"))
	wantStatus(t, rec, http.StatusOK, "")
	got := decodeBody[MoveFolderResponse](t, rec)
	if got != (MoveFolderResponse{Folder: "imported/v2", CollectionID: target.ID, ProjectID: dst.ID, Moved: 2}) {
		t.Fatalf("response = %+v", got)
	}
	if !e.exists("archive/target/imported/v2/deep/deep.md") || e.exists("docs/guide/api") {
		t.Fatal("folder not moved on disk (or source not pruned)")
	}
	rec = e.as("alice", http.MethodGet, fmt.Sprintf("/api/v1/documents/%d", intro.ID), "")
	wantStatus(t, rec, http.StatusOK, "")
	if d := decodeBody[DocumentResponse](t, rec); d.ProjectID != dst.ID || d.CollectionID == nil || *d.CollectionID != target.ID ||
		d.Folder != "imported/v2" || d.Version != intro.Version+1 {
		t.Fatalf("document after move = %+v", d)
	}

	logs := e.auditEntries(t, "folder")
	if len(logs) != 1 {
		t.Fatalf("audit = %+v", logs)
	}
	m := logs[0].Meta
	if logs[0].Category != "project" || logs[0].Action != "folder_move" ||
		m["folder"] != "api/v2" || m["new_folder"] != "imported/v2" ||
		m["collection"] != "Guide" || m["collection_id"] != float64(guide.ID) ||
		m["to_collection"] != "Target" || m["to_collection_id"] != float64(target.ID) ||
		m["project"] != "Docs" || m["to_project"] != "Archive" || m["moved"] != float64(2) {
		t.Fatalf("audit = %+v", logs[0])
	}
}
