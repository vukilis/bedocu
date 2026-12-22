package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (e *notesEnv) createTemplate(t *testing.T, user, body string) TemplateResponse {
	t.Helper()
	rec := e.as(user, http.MethodPost, "/api/v1/templates", body)
	wantStatus(t, rec, http.StatusCreated, "")
	return decodeBody[TemplateResponse](t, rec)
}

func (e *notesEnv) templateList(t *testing.T, user, query string) []string {
	t.Helper()
	rec := e.as(user, http.MethodGet, "/api/v1/templates"+query, "")
	wantStatus(t, rec, http.StatusOK, "")
	var out []string
	for _, it := range decodeBody[TemplateList](t, rec).Items {
		out = append(out, fmt.Sprintf("%s|%s|%v", it.ProjectName, it.Name, it.CanManage))
	}
	return out
}

func TestTemplatesAPI(t *testing.T) {
	e := newNotesEnv(t)
	cat := e.createProject(t, "alice", "Docs")
	other := e.createProject(t, "bob", "Private")

	ws := e.createTemplate(t, "admin", `{"name":"Meeting","type":"install","content":"# {{title}}"}`)
	if ws.ProjectID != nil || ws.Slug != "meeting" || ws.Type != "install" || ws.Content == nil || *ws.Content != "# {{title}}" ||
		ws.CreatedBy == nil || ws.CreatedBy.Username != "admin" || !ws.CanManage {
		t.Fatalf("workspace template = %+v", ws)
	}
	if !e.exists("_templates/meeting.md") {
		t.Fatal("workspace template file missing")
	}
	pt := e.createTemplate(t, "alice", fmt.Sprintf(`{"projectId":%d,"name":"Runbook","content":"steps"}`, cat.ID))
	if pt.ProjectID == nil || *pt.ProjectID != cat.ID || pt.ProjectName != "Docs" || pt.Type != "documentation" {
		t.Fatalf("project template = %+v", pt)
	}
	if !e.exists("docs/_templates/runbook.md") {
		t.Fatal("project template file missing")
	}
	e.createTemplate(t, "bob", fmt.Sprintf(`{"project_id":%d,"name":"Secret"}`, other.ID))

	errs := []struct {
		name, user, body string
		status           int
		code             string
	}{
		{"workspace needs admin", "alice", `{"name":"Mine"}`, http.StatusForbidden, CodeForbidden},
		{"hidden project", "alice", fmt.Sprintf(`{"project_id":%d,"name":"X"}`, other.ID), http.StatusNotFound, CodeNotFound},
		{"name taken", "admin", `{"name":"MEETING"}`, http.StatusConflict, CodeTemplateNameTaken},
		{"name required", "admin", `{"name":" "}`, http.StatusBadRequest, CodeBadRequest},
		{"bad type", "admin", `{"name":"X","type":"poem"}`, http.StatusBadRequest, CodeInvalidType},
	}
	for _, tc := range errs {
		t.Run(tc.name, func(t *testing.T) {
			wantStatus(t, e.as(tc.user, http.MethodPost, "/api/v1/templates", tc.body), tc.status, tc.code)
		})
	}

	// Lists: workspace templates for everyone, project ones with read access.
	if got := strings.Join(e.templateList(t, "alice", ""), ","); got != "|Meeting|false,Docs|Runbook|true" {
		t.Fatalf("alice list = %s", got)
	}
	if got := strings.Join(e.templateList(t, "admin", ""), ","); got != "|Meeting|true,Docs|Runbook|true,Private|Secret|true" {
		t.Fatalf("admin list = %s", got)
	}
	if got := strings.Join(e.templateList(t, "alice", fmt.Sprintf("?project_id=%d", cat.ID)), ","); got != "Docs|Runbook|true" {
		t.Fatalf("project list = %s", got)
	}
	if got := strings.Join(e.templateList(t, "alice", fmt.Sprintf("?project_id=%d&workspace=1", cat.ID)), ","); got != "|Meeting|false,Docs|Runbook|true" {
		t.Fatalf("project list with workspace = %s", got)
	}
	wantStatus(t, e.as("alice", http.MethodGet, fmt.Sprintf("/api/v1/templates?project_id=%d", other.ID), ""), http.StatusNotFound, CodeNotFound)

	// bob: hidden → 404; view-only → not listed, 403; read → listed, not manageable.
	one := fmt.Sprintf("/api/v1/templates/%d", pt.ID)
	wantStatus(t, e.as("bob", http.MethodGet, one, ""), http.StatusNotFound, CodeNotFound)
	e.grantView(t, "bob", cat.ID)
	wantStatus(t, e.as("bob", http.MethodGet, one, ""), http.StatusForbidden, CodeForbidden)
	if got := strings.Join(e.templateList(t, "bob", ""), ","); got != "|Meeting|false,Private|Secret|true" {
		t.Fatalf("bob view-only list = %s", got)
	}
	e.grant(t, "bob", cat.ID, false)
	rec := e.as("bob", http.MethodGet, one, "")
	wantStatus(t, rec, http.StatusOK, "")
	if got := decodeBody[TemplateResponse](t, rec); got.Content == nil || *got.Content != "steps" || got.CanManage {
		t.Fatalf("bob get = %+v", got)
	}
	wantStatus(t, e.as("bob", http.MethodPatch, one, `{"name":"X"}`), http.StatusForbidden, CodeForbidden)
	wantStatus(t, e.as("alice", http.MethodPatch, fmt.Sprintf("/api/v1/templates/%d", ws.ID), `{"name":"X"}`), http.StatusForbidden, CodeForbidden)
	rec = e.as("alice", http.MethodGet, fmt.Sprintf("/api/v1/templates/%d", ws.ID), "")
	wantStatus(t, rec, http.StatusOK, "")

	// Update: rename moves the file.
	rec = e.as("alice", http.MethodPatch, one, `{"name":"Incident Runbook","type":"diagram","content":"new"}`)
	wantStatus(t, rec, http.StatusOK, "")
	up := decodeBody[TemplateResponse](t, rec)
	if up.Slug != "incident-runbook" || up.Type != "diagram" || up.Content == nil || *up.Content != "new" || up.UpdatedBy.Username != "alice" {
		t.Fatalf("update = %+v", up)
	}
	if e.exists("docs/_templates/runbook.md") || !e.exists("docs/_templates/incident-runbook.md") {
		t.Fatal("template file not renamed")
	}
	wantStatus(t, e.as("alice", http.MethodPatch, one, `{"type":"poem"}`), http.StatusBadRequest, CodeInvalidType)
	wantStatus(t, e.as("alice", http.MethodPatch, "/api/v1/templates/999", `{"name":"x"}`), http.StatusNotFound, CodeNotFound)

	// Delete.
	wantStatus(t, e.as("bob", http.MethodDelete, one, ""), http.StatusForbidden, CodeForbidden)
	wantStatus(t, e.as("alice", http.MethodDelete, one, ""), http.StatusNoContent, "")
	wantStatus(t, e.as("alice", http.MethodGet, one, ""), http.StatusNotFound, CodeNotFound)
	if e.exists("docs/_templates/incident-runbook.md") {
		t.Fatal("deleted template file still there")
	}

	var actions []string
	for _, a := range e.auditEntries(t, "template") {
		actions = append(actions, fmt.Sprintf("%s/%s:%v:%v", a.Category, a.Action, a.Meta["name"], a.Meta["old_name"]))
	}
	want := "document/template_create:Meeting:<nil>,document/template_create:Runbook:<nil>,document/template_create:Secret:<nil>," +
		"document/template_update:Incident Runbook:Runbook,document/template_delete:Incident Runbook:<nil>"
	if strings.Join(actions, ",") != want {
		t.Fatalf("audit = %v", actions)
	}
}

// TestTemplateScopeChange: PATCH project_id moves a template between the
// workspace and projects (manage rights on both scopes), with a silent slug
// suffix, a name conflict, attachment copies and audit meta.
func TestTemplateScopeChange(t *testing.T) {
	e := newEditorEnv(t)
	a := e.createProject(t, "alice", "Alpha")
	b := e.createProject(t, "alice", "Beta")
	hidden := e.createProject(t, "bob", "Hidden")
	body, ct := multipartBody(t, "file", "pic.png", testPNG(t, 8))
	rec := e.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/attachments", a.ID), body, withHeader("Content-Type", ct))
	wantStatus(t, rec, http.StatusCreated, "")
	att := decodeBody[AttachmentResponse](t, rec)
	link := "../_attachments/" + att.StoredName

	pt := e.createTemplate(t, "alice", fmt.Sprintf(`{"project_id":%d,"name":"Report","content":%s}`, a.ID, jsonString("![p]("+link+")\n")))
	e.createTemplate(t, "alice", fmt.Sprintf(`{"project_id":%d,"name":"Other","content":"x"}`, b.ID))
	// A file (not a row) already takes the slug in Beta.
	if err := os.WriteFile(filepath.Join(e.root, "beta", "_templates", "report.md"), []byte("stray"), 0o600); err != nil {
		t.Fatal(err)
	}
	one := fmt.Sprintf("/api/v1/templates/%d", pt.ID)

	errs := []struct {
		name, user, body string
		status           int
		code             string
	}{
		{"workspace needs admin", "alice", `{"project_id":null}`, http.StatusForbidden, CodeForbidden},
		{"hidden target", "alice", fmt.Sprintf(`{"project_id":%d}`, hidden.ID), http.StatusNotFound, CodeNotFound},
		{"missing target", "admin", `{"project_id":9999}`, http.StatusNotFound, CodeNotFound},
		{"name taken in target", "alice", fmt.Sprintf(`{"project_id":%d,"name":"other"}`, b.ID), http.StatusConflict, CodeTemplateNameTaken},
	}
	for _, tc := range errs {
		t.Run(tc.name, func(t *testing.T) {
			wantStatus(t, e.as(tc.user, http.MethodPatch, one, tc.body), tc.status, tc.code)
		})
	}

	// Alpha → Beta: slug suffixed, attachment copied with its row.
	rec = e.as("alice", http.MethodPatch, one, fmt.Sprintf(`{"project_id":%d}`, b.ID))
	wantStatus(t, rec, http.StatusOK, "")
	moved := decodeBody[TemplateResponse](t, rec)
	if moved.ProjectID == nil || *moved.ProjectID != b.ID || moved.ProjectName != "Beta" || moved.Slug != "report-2" ||
		moved.Content == nil || *moved.Content != "![p]("+link+")\n" {
		t.Fatalf("moved = %+v", moved)
	}
	if e.exists("alpha/_templates/report.md") || !e.exists("beta/_templates/report-2.md") {
		t.Fatal("template file not moved")
	}
	if !e.exists("beta/_attachments/"+att.StoredName) || !e.exists("alpha/_attachments/"+att.StoredName) {
		t.Fatal("attachment not copied")
	}
	if got := e.attachmentCount(t, b.ID); got != 1 {
		t.Fatalf("beta attachments = %d", got)
	}

	// Beta → workspace (admin) → Alpha (admin).
	rec = e.as("admin", http.MethodPatch, one, `{"projectId":null}`)
	wantStatus(t, rec, http.StatusOK, "")
	if got := decodeBody[TemplateResponse](t, rec); got.ProjectID != nil || got.Slug != "report" || !e.exists("_templates/report.md") {
		t.Fatalf("to workspace = %+v", got)
	}
	wantStatus(t, e.as("alice", http.MethodPatch, one, fmt.Sprintf(`{"project_id":%d}`, a.ID)), http.StatusForbidden, CodeForbidden)
	rec = e.as("admin", http.MethodPatch, one, fmt.Sprintf(`{"project_id":%d}`, a.ID))
	wantStatus(t, rec, http.StatusOK, "")
	if got := decodeBody[TemplateResponse](t, rec); got.ProjectID == nil || *got.ProjectID != a.ID || !e.exists("alpha/_templates/report.md") {
		t.Fatalf("to alpha = %+v", got)
	}

	var moves []string
	for _, en := range e.auditEntries(t, "template") {
		if fp, ok := en.Meta["from_project"]; ok {
			moves = append(moves, fmt.Sprintf("%v>%v", fp, en.Meta["project"]))
		}
	}
	if got := strings.Join(moves, ","); got != "Alpha>Beta,Beta>,>Alpha" {
		t.Fatalf("audit moves = %s", got)
	}
}

// TestCreateDocumentFromTemplate: a note made from a project template gets
// its attachment links rebased for its dir; in another project the linked
// files (and rows) are copied along.
func TestCreateDocumentFromTemplate(t *testing.T) {
	e := newEditorEnv(t)
	a := e.createProject(t, "alice", "Alpha")
	b := e.createProject(t, "alice", "Beta")
	hidden := e.createProject(t, "bob", "Hidden")
	body, ct := multipartBody(t, "file", "pic.png", testPNG(t, 8))
	rec := e.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/attachments", a.ID), body, withHeader("Content-Type", ct))
	wantStatus(t, rec, http.StatusCreated, "")
	att := decodeBody[AttachmentResponse](t, rec)
	content := "![p](../_attachments/" + att.StoredName + ")\n\n```\n../_attachments/" + att.StoredName + "\n```\n"
	pt := e.createTemplate(t, "alice", fmt.Sprintf(`{"project_id":%d,"name":"Report","content":%s}`, a.ID, jsonString(content)))
	secret := e.createTemplate(t, "bob", fmt.Sprintf(`{"project_id":%d,"name":"Secret","content":"x"}`, hidden.ID))

	tests := []struct {
		name    string
		project ProjectResponse
		dir     string
		want    string
	}{
		{"same project root", a, "", "_attachments/"},
		{"same project folder", a, "guides/api/v2", "../../../_attachments/"},
		{"other project", b, "guides", "../_attachments/"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := e.as("alice", http.MethodPost, "/api/v1/documents", fmt.Sprintf(`{%s,"title":%s,"content":%s,"template_id":%d}`,
				e.locationJSON(t, tc.project.ID, tc.dir), jsonString(tc.name), jsonString(content), pt.ID))
			wantStatus(t, rec, http.StatusCreated, "")
			doc := decodeBody[DocumentResponse](t, rec)
			want := "![p](" + tc.want + att.StoredName + ")\n\n```\n../_attachments/" + att.StoredName + "\n```\n"
			if doc.Content != want {
				t.Fatalf("content = %q, want %q", doc.Content, want)
			}
			if !e.exists(tc.project.Slug + "/_attachments/" + att.StoredName) {
				t.Fatal("linked attachment missing in the note's project")
			}
		})
	}
	if got := e.attachmentCount(t, b.ID); got != 1 {
		t.Fatalf("beta attachments = %d", got)
	}
	// A template the user can't read.
	rec = e.as("alice", http.MethodPost, "/api/v1/documents", fmt.Sprintf(`{"project_id":%d,"title":"X","content":"x","template_id":%d}`, a.ID, secret.ID))
	wantStatus(t, rec, http.StatusNotFound, CodeNotFound)
	rec = e.as("alice", http.MethodPost, "/api/v1/documents", fmt.Sprintf(`{"project_id":%d,"title":"X","content":"x","template_id":9999}`, a.ID))
	wantStatus(t, rec, http.StatusNotFound, CodeNotFound)
}

// TestCreateDocumentFromWorkspaceTemplate: a workspace template's note
// links are written from notes/_templates/; a note made from it (template_id)
// gets them rebased for its own dir. Without template_id they stay as sent.
func TestCreateDocumentFromWorkspaceTemplate(t *testing.T) {
	e := newEditorEnv(t)
	a := e.createProject(t, "alice", "Alpha")
	b := e.createProject(t, "alice", "Beta")
	e.createDocAt(t, "alice", a.ID, e.collection(t, a.ID, "guides"), "Plan", "x")
	content := "See [plan](../alpha/guides/plan.md#goals) and `../alpha/guides/plan.md`.\n"
	wt := e.createTemplate(t, "admin", fmt.Sprintf(`{"name":"Brief","content":%s}`, jsonString(content)))
	if wt.ProjectID != nil {
		t.Fatalf("not a workspace template: %+v", wt)
	}

	tests := []struct {
		name     string
		project  ProjectResponse
		dir      string
		template bool
		want     string
	}{
		{"project root", a, "", true, "guides/plan.md#goals"},
		{"same collection folder", a, "guides/api", true, "../plan.md#goals"},
		{"other project", b, "notes", true, "../../alpha/guides/plan.md#goals"},
		{"no template_id", a, "", false, "../alpha/guides/plan.md#goals"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tpl := ""
			if tc.template {
				tpl = fmt.Sprintf(`,"template_id":%d`, wt.ID)
			}
			rec := e.as("alice", http.MethodPost, "/api/v1/documents", fmt.Sprintf(`{%s,"title":%s,"content":%s%s}`,
				e.locationJSON(t, tc.project.ID, tc.dir), jsonString(tc.name), jsonString(content), tpl))
			wantStatus(t, rec, http.StatusCreated, "")
			doc := decodeBody[DocumentResponse](t, rec)
			want := "See [plan](" + tc.want + ") and `../alpha/guides/plan.md`.\n"
			if doc.Content != want {
				t.Fatalf("content = %q, want %q", doc.Content, want)
			}
		})
	}
}

// TestCreateTemplateAttachmentsFrom: a new template whose attachment was
// uploaded into another project before its scope changed gets the linked
// files and rows copied into its project (attachments_from).
func TestCreateTemplateAttachmentsFrom(t *testing.T) {
	e := newEditorEnv(t)
	a := e.createProject(t, "alice", "Alpha")
	b := e.createProject(t, "alice", "Beta")
	hidden := e.createProject(t, "bob", "Hidden")
	body, ct := multipartBody(t, "file", "pic.png", testPNG(t, 8))
	rec := e.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/attachments", a.ID), body, withHeader("Content-Type", ct))
	wantStatus(t, rec, http.StatusCreated, "")
	att := decodeBody[AttachmentResponse](t, rec)
	content := jsonString("![p](../_attachments/" + att.StoredName + ")\n")

	// A project the user can't see answers 404 and creates nothing.
	rec = e.as("alice", http.MethodPost, "/api/v1/templates",
		fmt.Sprintf(`{"project_id":%d,"name":"X","content":%s,"attachments_from":%d}`, b.ID, content, hidden.ID))
	wantStatus(t, rec, http.StatusNotFound, CodeNotFound)

	tpl := e.createTemplate(t, "alice", fmt.Sprintf(`{"project_id":%d,"name":"Report","content":%s,"attachmentsFrom":%d}`, b.ID, content, a.ID))
	if tpl.Content == nil || *tpl.Content != "![p](../_attachments/"+att.StoredName+")\n" {
		t.Fatalf("template = %+v", tpl)
	}
	if !e.exists("beta/_attachments/"+att.StoredName) || !e.exists("alpha/_attachments/"+att.StoredName) {
		t.Fatal("attachment not copied")
	}
	if got := e.attachmentCount(t, b.ID); got != 1 {
		t.Fatalf("beta attachments = %d", got)
	}
	// Same project or a workspace template: nothing to copy, nothing refused.
	e.createTemplate(t, "alice", fmt.Sprintf(`{"project_id":%d,"name":"Same","content":%s,"attachments_from":%d}`, a.ID, content, a.ID))
	e.createTemplate(t, "admin", fmt.Sprintf(`{"name":"Ws","content":%s,"attachments_from":%d}`, content, hidden.ID))
	if got := e.attachmentCount(t, a.ID); got != 1 {
		t.Fatalf("alpha attachments = %d", got)
	}
}

func (e *notesEnv) attachmentCount(t *testing.T, projectID int64) int {
	t.Helper()
	var n int
	if err := e.db.Reader().QueryRowContext(context.Background(), "SELECT COUNT(*) FROM attachments WHERE project_id = ?", projectID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestTemplatizeCollectionWrite: a template made from a note (collection_id
// of its source) needs write in that collection too, not only at the root.
func TestTemplatizeCollectionWrite(t *testing.T) {
	e := newNotesEnv(t)
	p := e.createProject(t, "alice", "Handbook")
	open := e.createCollection(t, "alice", p.ID, "Open")
	locked := e.createCollection(t, "alice", p.ID, "Locked")
	hidden := e.createCollection(t, "alice", e.createProject(t, "alice", "Private").ID, "Inner")
	own := e.createCollection(t, "bob", e.createProject(t, "bob", "Mine").ID, "Stuff")
	team := e.newRole(t, "team", "bob")
	wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("/api/v1/projects/%d/permissions/%d", p.ID, team), `{"access":"write"}`), http.StatusOK, "")
	wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("/api/v1/collections/%d/permissions/%d", locked.ID, team), `{"access":"read"}`), http.StatusOK, "")

	body := func(name string, collectionID int64) string {
		return fmt.Sprintf(`{"project_id":%d,"name":%q,"content":"x","collection_id":%d}`, p.ID, name, collectionID)
	}
	cases := []struct {
		name         string
		collectionID int64
		status       int
		code         string
	}{
		{"writable collection", open.ID, http.StatusCreated, ""},
		{"read-only collection", locked.ID, http.StatusForbidden, CodeForbidden},
		{"hidden project's collection", hidden.ID, http.StatusNotFound, CodeNotFound},
		{"collection of another project", own.ID, http.StatusBadRequest, CodeInvalidLocation},
		{"unknown collection", 9999, http.StatusNotFound, CodeNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wantStatus(t, e.as("bob", http.MethodPost, "/api/v1/templates", body(tc.name, tc.collectionID)), tc.status, tc.code)
		})
	}
	// Without a source collection (a note at the project root) root write is enough.
	e.createTemplate(t, "bob", fmt.Sprintf(`{"project_id":%d,"name":"Root note","content":"x"}`, p.ID))
}
