package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/rbac"
)

// Templates (v2.3.0): workspace templates (project_id null) are usable by
// every user and managed by admins; project templates are usable with read
// access to the project and managed with write access. A template of a
// hidden project is 404.

// TemplateResponse is a template; Content is set only on GET one, create
// and update.
// Keep in sync with Template in frontend/src/lib/api/types.ts.
type TemplateResponse struct {
	ID          int64    `json:"id"`
	ProjectID   *int64   `json:"project_id" doc:"null = a workspace template"`
	ProjectName string   `json:"project_name" doc:"Empty for a workspace template"`
	Name        string   `json:"name"`
	Slug        string   `json:"slug"`
	Type        string   `json:"type" enum:"$doctype"`
	CreatedBy   *UserRef `json:"created_by" doc:"null = a deleted user"`
	UpdatedBy   *UserRef `json:"updated_by" doc:"null = a deleted user"`
	CreatedAt   int64    `json:"created_at"`
	UpdatedAt   int64    `json:"updated_at"`
	// CanManage: the user may edit and delete it (admin for workspace
	// templates, write access for project templates).
	CanManage bool    `json:"can_manage" doc:"You can change and delete it"`
	Content   *string `json:"content,omitempty" doc:"Markdown; left out in the list"`
}

// TemplateList is the answer of GET /api/v1/templates.
type TemplateList struct {
	Items []TemplateResponse `json:"items"`
}

// CreateTemplateRequest is the body of POST /api/v1/templates.
type CreateTemplateRequest struct {
	ProjectID *int64 `json:"project_id" doc:"Left out or null = a workspace template (admins only)" api:"nullable"`
	Name      string `json:"name" api:"required"`
	Type      string `json:"type" doc:"Default: documentation" enum:"$doctype"`
	Content   string `json:"content" doc:"Markdown; the placeholders {{title}}, {{date}}, {{time}}, {{author}} and {{project}} are filled in by the app when a document is made from it"`
	// CollectionID is the collection of the note the template is made from
	// (Templatize); null/absent = the project root or no source note. It
	// must belong to project_id, and the user needs write there too.
	CollectionID *int64 `json:"collection_id" doc:"Collection of the document it is made from"`
	// AttachmentsFrom is the project the content's attachment links were
	// uploaded into while the new template's scope was still undecided; its
	// linked attachments are copied into project_id (read access to it
	// needed). Ignored for a workspace template or the same project.
	AttachmentsFrom *int64 `json:"attachments_from" doc:"Project the linked attachments are copied from"`
}

// UpdateTemplateRequest is the body of PATCH /api/v1/templates/{id}; absent
// fields are kept.
type UpdateTemplateRequest struct {
	Name    *string `json:"name"`
	Type    *string `json:"type" enum:"$doctype"`
	Content *string `json:"content" doc:"Markdown"`
	// ProjectID moves the template: null = the workspace (admins), a
	// number = that project (write access). Absent keeps the scope.
	ProjectID optionalID `json:"project_id" doc:"Moves the template to this project, null = to the workspace (admins only)"`
}

func templateResponse(t notes.TemplateRow, canManage bool) TemplateResponse {
	return TemplateResponse{
		ID: t.ID, ProjectID: t.ProjectID, ProjectName: t.ProjectName, Name: t.Name, Slug: t.Slug, Type: t.Type,
		CreatedBy: userRef(t.CreatedBy, t.CreatedByUsername), UpdatedBy: userRef(t.UpdatedBy, t.UpdatedByUsername),
		CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt, CanManage: canManage,
	}
}

func writeTemplate(w http.ResponseWriter, status int, t notes.Template) {
	resp := templateResponse(t.TemplateRow, true)
	resp.Content = &t.Content
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, status, resp)
}

func registerTemplateRoutes(api *routeTable, d Deps) {
	api.handleFunc("GET /api/v1/templates", ResTemplates, Read, handleListTemplates(d),
		doc("List templates", returns(TemplateList{}), ofProject(),
			query("workspace", "boolean", "With `project_id`: `1` = also the workspace templates"), fails(CodeNotFound),
			detail("Workspace templates and those of the projects you can read, without their content.")))
	api.handleFunc("POST /api/v1/templates", ResTemplates, Write, handleCreateTemplate(d),
		doc("Create a template", takes(CreateTemplateRequest{}), creates(TemplateResponse{}),
			fails(CodeNotFound, CodeInvalidType, CodeInvalidLocation, CodeTemplateNameTaken),
			detail("Project templates need write access to the project, workspace templates an admin.")))
	api.handleFunc("GET /api/v1/templates/{id}", ResTemplates, Read, handleGetTemplate(d),
		doc("Get a template with its content", returns(TemplateResponse{})))
	api.handleFunc("PATCH /api/v1/templates/{id}", ResTemplates, Write, handleUpdateTemplate(d),
		doc("Change a template", takes(UpdateTemplateRequest{}), returns(TemplateResponse{}), fails(CodeInvalidType, CodeTemplateNameTaken),
			detail("Fields you leave out stay. Needs the same access as creating one, on both sides when it moves.")))
	api.handleFunc("DELETE /api/v1/templates/{id}", ResTemplates, Write, handleDeleteTemplate(d),
		doc("Delete a template", returnsNothing()))
}

// authorizeTemplateScope checks act on the scope of a template: the project
// (rbac; 404 hidden, 403 not allowed) or, for projectID nil, the workspace
// (Read: everyone; Write: admins only, else 403).
func authorizeTemplateScope(w http.ResponseWriter, r *http.Request, d Deps, act rbac.Action, projectID *int64) bool {
	if projectID != nil {
		return authorize(w, r, d, act, *projectID)
	}
	if act != rbac.Read && !auth.IsAdmin(r.Context()) {
		WriteError(w, http.StatusForbidden, CodeForbidden, "only admins can manage workspace templates")
		return false
	}
	return true
}

// authorizeTemplateSource checks write in collection collectionID, where the
// note a template is made from lives (Templatize): a collection override may
// narrow write at the project root to read there. For a project template the
// collection must belong to that project.
func authorizeTemplateSource(w http.ResponseWriter, r *http.Request, d Deps, projectID *int64, collectionID int64) bool {
	c, err := d.Notes.CollectionMeta(r.Context(), collectionID)
	if err != nil {
		writeNotesError(w, r, d, "load collection", err)
		return false
	}
	// Access first, so a collection of a hidden project answers 404.
	if !authorizeAt(w, r, d, rbac.Write, c.ProjectID, &c.ID) {
		return false
	}
	if projectID != nil && c.ProjectID != *projectID {
		WriteError(w, http.StatusBadRequest, CodeInvalidLocation, "the collection belongs to another project")
		return false
	}
	return true
}

// loadTemplate loads template {id} and checks act on its scope.
func loadTemplate(w http.ResponseWriter, r *http.Request, d Deps, act rbac.Action) (notes.TemplateRow, bool) {
	id, ok := pathID(w, r)
	if !ok {
		return notes.TemplateRow{}, false
	}
	t, err := d.Notes.TemplateMeta(r.Context(), id)
	if err != nil {
		writeTemplateError(w, r, d, "load template", err)
		return t, false
	}
	return t, authorizeTemplateScope(w, r, d, act, t.ProjectID)
}

func writeTemplateError(w http.ResponseWriter, r *http.Request, d Deps, what string, err error) {
	if errors.Is(err, notes.ErrTemplateNameTaken) {
		WriteError(w, http.StatusConflict, CodeTemplateNameTaken, "a template with this name already exists here")
		return
	}
	writeNotesError(w, r, d, what, err)
}

// GET /api/v1/templates[?project_id=<id>]: workspace templates plus those of
// every project the user can read; with project_id only that project's
// (read access, else 404/403) and, with workspace=1, the workspace ones too.
func handleListTemplates(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		q := r.URL.Query()
		var only int64
		withWorkspace := true
		if v := q.Get("project_id"); v != "" {
			id, err := strconv.ParseInt(v, 10, 64)
			if err != nil || id <= 0 {
				WriteError(w, http.StatusBadRequest, CodeBadRequest, "project_id must be a positive integer")
				return
			}
			if !authorize(w, r, d, rbac.Read, id) {
				return
			}
			only, withWorkspace = id, q.Get("workspace") == "1" || q.Get("workspace") == "true"
		}
		rows, err := d.Notes.ListTemplates(r.Context(), u.ID, u.IsAdmin(), only, withWorkspace)
		if err != nil {
			internalError(w, r, d, "list templates", err)
			return
		}
		writable, err := d.RBAC.Writable(r.Context(), u)
		if err != nil {
			internalError(w, r, d, "list templates: writable projects", err)
			return
		}
		canWrite := make(map[int64]bool, len(writable))
		for _, p := range writable {
			canWrite[p.ID] = true
		}
		out := TemplateList{Items: make([]TemplateResponse, len(rows))}
		for i, t := range rows {
			manage := u.IsAdmin()
			if t.ProjectID != nil {
				manage = canWrite[*t.ProjectID]
			}
			out.Items[i] = templateResponse(t, manage)
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, out)
	}
}

// GET /api/v1/templates/{id}: the template with its content.
func handleGetTemplate(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		meta, ok := loadTemplate(w, r, d, rbac.Read)
		if !ok {
			return
		}
		t, err := d.Notes.GetTemplate(r.Context(), meta.ID)
		if err != nil {
			writeTemplateError(w, r, d, "get template", err)
			return
		}
		resp := templateResponse(t.TemplateRow, canManageTemplate(r, d, t.ProjectID))
		resp.Content = &t.Content
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, resp)
	}
}

func canManageTemplate(r *http.Request, d Deps, projectID *int64) bool {
	u := auth.UserFromContext(r.Context())
	if projectID == nil {
		return u.IsAdmin()
	}
	ok, err := d.RBAC.Can(r.Context(), u, rbac.Write, *projectID)
	return err == nil && ok
}

// POST /api/v1/templates: {project_id, name, type, content, attachments_from} → 201.
func handleCreateTemplate(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req CreateTemplateRequest
		if !decodeJSON(w, r, maxDocumentBody(d.Notes), &req) {
			return
		}
		typ, ok := parseDocType(w, req.Type)
		if !ok {
			return
		}
		if req.ProjectID != nil && *req.ProjectID <= 0 {
			req.ProjectID = nil
		}
		if !authorizeTemplateScope(w, r, d, rbac.Write, req.ProjectID) {
			return
		}
		if req.CollectionID != nil && !authorizeTemplateSource(w, r, d, req.ProjectID, *req.CollectionID) {
			return
		}
		u := auth.UserFromContext(r.Context())
		var pid, from int64
		if req.ProjectID != nil {
			pid = *req.ProjectID
		}
		if req.AttachmentsFrom != nil && pid != 0 && *req.AttachmentsFrom != pid {
			from = *req.AttachmentsFrom
			if !authorizeAnywhere(w, r, d, rbac.Read, from) {
				return
			}
		}
		t, err := d.Notes.CreateTemplate(r.Context(), u.ID, notes.TemplateInput{
			ProjectID: pid, Name: req.Name, Type: typ, Content: req.Content, AttachmentsFrom: from,
		})
		if err != nil {
			writeTemplateError(w, r, d, "create template", err)
			return
		}
		record(d, r, audit.Entry{
			Category: audit.CatDocument, Action: "template_create", TargetType: "template", TargetID: audit.ID(t.ID),
			Meta: templateMeta(t.TemplateRow, map[string]any{"type": t.Type}),
		})
		writeTemplate(w, http.StatusCreated, t)
	}
}

// templateMeta is the audit meta of template t plus extra.
func templateMeta(t notes.TemplateRow, extra map[string]any) map[string]any {
	m := map[string]any{"name": t.Name}
	if t.ProjectID != nil {
		m["project"], m["project_id"] = t.ProjectName, *t.ProjectID
	} else {
		m["project"] = ""
	}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

// PATCH /api/v1/templates/{id}: {name?, type?, content?, project_id?}.
// A project_id change needs manage rights on both scopes.
func handleUpdateTemplate(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req UpdateTemplateRequest
		if !decodeJSON(w, r, maxDocumentBody(d.Notes), &req) {
			return
		}
		var patch notes.TemplatePatch
		if req.Type != nil {
			typ, ok := parseDocType(w, *req.Type)
			if !ok {
				return
			}
			patch.Type = &typ
		}
		patch.Name, patch.Content = req.Name, req.Content
		meta, ok := loadTemplate(w, r, d, rbac.Write)
		if !ok {
			return
		}
		if req.ProjectID.Set {
			target := req.ProjectID.Value
			if target != nil && *target <= 0 {
				target = nil
			}
			if !authorizeTemplateScope(w, r, d, rbac.Write, target) {
				return
			}
			scope := int64(0)
			if target != nil {
				scope = *target
			}
			patch.Scope = &scope
		}
		u := auth.UserFromContext(r.Context())
		before, t, err := d.Notes.UpdateTemplate(r.Context(), u.ID, meta.ID, patch)
		if err != nil {
			writeTemplateError(w, r, d, "update template", err)
			return
		}
		extra := map[string]any{"content_changed": req.Content != nil}
		if !sameProject(before.ProjectID, t.ProjectID) {
			extra["from_project"] = before.ProjectName
			if before.ProjectID != nil {
				extra["from_project_id"] = *before.ProjectID
			}
		}
		if before.Name != t.Name {
			extra["old_name"] = before.Name
		}
		if before.Type != t.Type {
			extra["type"], extra["old_type"] = t.Type, before.Type
		}
		record(d, r, audit.Entry{
			Category: audit.CatDocument, Action: "template_update", TargetType: "template", TargetID: audit.ID(t.ID),
			Meta: templateMeta(t.TemplateRow, extra),
		})
		writeTemplate(w, http.StatusOK, t)
	}
}

func sameProject(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// DELETE /api/v1/templates/{id} → 204.
func handleDeleteTemplate(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		meta, ok := loadTemplate(w, r, d, rbac.Write)
		if !ok {
			return
		}
		t, err := d.Notes.DeleteTemplate(r.Context(), meta.ID)
		if err != nil {
			writeTemplateError(w, r, d, "delete template", err)
			return
		}
		record(d, r, audit.Entry{
			Category: audit.CatDocument, Action: "template_delete", TargetType: "template", TargetID: audit.ID(t.ID),
			Meta: templateMeta(t, nil),
		})
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
	}
}
