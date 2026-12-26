package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/rbac"
)

// UserRef identifies a user inside another resource; null = deleted user.
type UserRef struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

func userRef(id *int64, username string) *UserRef {
	if id == nil {
		return nil
	}
	return &UserRef{ID: *id, Username: username}
}

// DocumentSummary is a document in a list (no content). Timestamps are unix ms.
// Keep in sync with DocumentSummary in frontend/src/lib/api/types.ts.
type DocumentSummary struct {
	ID        int64 `json:"id"`
	ProjectID int64 `json:"project_id"`
	// CollectionID: null = the project root.
	CollectionID *int64 `json:"collection_id" doc:"null = the project root"`
	// Folder is the slug path inside the collection, "" = its root, e.g. "api/v2".
	Folder string `json:"folder" doc:"Folder path inside the collection, empty = its root"`
	// Dir is the directory relative to the project: [<collection-slug>/][<folder>].
	Dir       string   `json:"dir" doc:"Directory inside the project: collection and folder slugs"`
	Title     string   `json:"title"`
	Slug      string   `json:"slug" doc:"File name without .md"`
	Type      string   `json:"type" enum:"$doctype"`
	Version   int64    `json:"version" doc:"Goes up with every change; send it as If-Match when you save"`
	UpdatedAt int64    `json:"updated_at"`
	UpdatedBy *UserRef `json:"updated_by" doc:"null = a deleted user, or the file was changed outside bedocu"`
	// Editing is who holds the note's edit lock; set only in project
	// document lists (the sidebar), omitted when nobody is editing.
	Editing *UserRef `json:"editing,omitempty" doc:"Who is editing it now; only in the documents of a project, left out when nobody is"`
	// CanWrite: the caller may edit, move and archive the note (write
	// access at its location; collection overrides apply).
	CanWrite bool `json:"can_write" doc:"You can edit, move and archive it"`
}

// DocumentPage is the cursor-paginated document list.
type DocumentPage struct {
	Items      []DocumentSummary `json:"items"`
	NextCursor *string           `json:"next_cursor" doc:"null = the last page"`
}

// DocumentResponse is a document with its content.
// Keep in sync with Document in frontend/src/lib/api/types.ts.
type DocumentResponse struct {
	DocumentSummary
	Content   string   `json:"content" doc:"Markdown"`
	CreatedAt int64    `json:"created_at"`
	CreatedBy *UserRef `json:"created_by" doc:"null = a deleted user, or the file was found on disk"`
	Missing   bool     `json:"missing" doc:"The file is gone from disk; content is empty"`
	// CanRead is always true here (a view-only caller gets 403 view_only).
	CanRead bool `json:"can_read" doc:"Always true: without read access the answer is 403"`
	// ExternalEditAt: when the file was found changed outside bedocu (its
	// mtime, unix ms); null once the app saved the note again.
	ExternalEditAt *int64 `json:"external_edit_at" doc:"when the file was found changed outside bedocu, null once it is saved here again"`
}

// ViewOnlyBody is the 403 body of GET /documents/{id} for a user who can see
// the project (view-only role binding) but not read its content: the error
// envelope plus the document's summary, so the client can show the title.
type ViewOnlyBody struct {
	Error    ErrorDetail     `json:"error"`
	Document DocumentSummary `json:"document"`
}

// VersionConflictBody is the 409 body of a stale save: the error envelope
// plus the server's current document.
type VersionConflictBody struct {
	Error   ErrorDetail      `json:"error"`
	Current DocumentResponse `json:"current"`
}

// CreateDocumentRequest is the body of POST /api/v1/documents.
type CreateDocumentRequest struct {
	ProjectID    int64  `json:"project_id" api:"required"`
	CollectionID *int64 `json:"collection_id" doc:"Left out or null = the project root" api:"nullable"`
	Folder       string `json:"folder" doc:"Folder inside the collection, e.g. api/v2; needs a collection"`
	Title        string `json:"title" api:"required"`
	Content      string `json:"content" doc:"Markdown"`
	Type         string `json:"type" doc:"Default: documentation" enum:"$doctype"`
	// TemplateID: the template the content was made from (read access to
	// it); its relative links are rebased for the note and linked
	// attachments of another project are copied along. 0/absent = none.
	TemplateID int64 `json:"template_id" doc:"The template the content was made from: its links and attachments are carried over"`
}

// UpdateDocumentRequest is the body of PUT /api/v1/documents/{id}.
type UpdateDocumentRequest struct {
	ProjectID int64 `json:"project_id" doc:"Left out = the current project"`
	// CollectionID: absent keeps the current collection (when the project
	// stays); null = the project root.
	CollectionID optionalID `json:"collection_id" doc:"Left out = the current collection, null = the project root"`
	Folder       *string    `json:"folder" doc:"Left out = the current folder, empty = the root of the collection"`
	Title        string     `json:"title" api:"required"`
	Content      string     `json:"content" doc:"Markdown; the whole new content, left out = empty"`
	Type         string     `json:"type" doc:"Left out = the current type" enum:"$doctype"`
}

// MoveDocumentRequest is the body of POST /api/v1/documents/{id}/move.
type MoveDocumentRequest struct {
	ProjectID    int64      `json:"project_id" doc:"Left out = the current project"`
	CollectionID optionalID `json:"collection_id" doc:"Left out = the current collection, null = the project root"`
	Folder       string     `json:"folder" doc:"Folder inside the collection, empty = its root"`
}

// optionalID is a JSON id that tells absent (Set false) from null (Set,
// Value nil).
type optionalID struct {
	Set   bool
	Value *int64
}

func (o *optionalID) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Value = nil
		return nil
	}
	var v int64
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	o.Value = &v
	return nil
}

// requestLocation is the target location of a save or move of the document
// before: projectID (0 = the current one), the collection (absent: the
// current one if the project stays, else the project root) and the folder
// (nil: the current one if the collection stays, else its root). It reports
// false when nothing names a new location.
func requestLocation(before gen.GetDocumentRow, projectID int64, coll optionalID, folder *string) (notes.Location, bool) {
	if projectID <= 0 {
		projectID = before.ProjectID
	}
	if projectID == before.ProjectID && !coll.Set && folder == nil {
		return notes.Location{}, false
	}
	loc := notes.Location{ProjectID: projectID}
	switch {
	case coll.Set:
		loc.CollectionID = coll.Value
	case projectID == before.ProjectID:
		loc.CollectionID = before.CollectionID
	}
	switch {
	case folder != nil:
		loc.Folder = *folder
	case sameCollection(loc.CollectionID, before.CollectionID) && projectID == before.ProjectID:
		loc.Folder = before.Folder
	}
	return loc, true
}

// authorizeTarget checks write at the target location of a save or move of
// before (write at the source was checked already). Staying in the same
// project and collection needs nothing more: folders inherit it.
func authorizeTarget(w http.ResponseWriter, r *http.Request, d Deps, before gen.GetDocumentRow, loc notes.Location) bool {
	if loc.ProjectID == before.ProjectID && sameCollection(loc.CollectionID, before.CollectionID) {
		return true
	}
	return authorizeAt(w, r, d, rbac.Write, loc.ProjectID, loc.CollectionID)
}

func sameCollection(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// maxDocumentBody is the raw request body limit for document saves. JSON
// escaping can blow content up (\n → 2 bytes, control chars → 6), so it is
// generous; the service enforces the real limit (notes.max_document_mb).
func maxDocumentBody(svc *notes.Service) int64 { return 4*svc.MaxContentBytes() + 16<<10 }

// documentResponse is doc for a caller who can read it; canWrite is their
// write access at its location (true after any write they just made).
func documentResponse(doc notes.Document, canWrite bool) DocumentResponse {
	return DocumentResponse{
		DocumentSummary: DocumentSummary{
			ID: doc.ID, ProjectID: doc.ProjectID, CollectionID: doc.CollectionID, Folder: doc.Folder, Dir: doc.Dir,
			Title: doc.Title, Slug: doc.Slug, Type: doc.Type, Version: doc.Version,
			UpdatedAt: doc.UpdatedAt, UpdatedBy: userRef(doc.UpdatedBy, doc.UpdatedByUsername),
			CanWrite: canWrite,
		},
		Content:   doc.Content,
		CreatedAt: doc.CreatedAt,
		CreatedBy: userRef(doc.CreatedBy, doc.CreatedByUsername),
		Missing:   doc.Missing,
		CanRead:   true,

		ExternalEditAt: doc.ExternalEditAt,
	}
}

// parseDocType validates a document type from a request ("" = documentation)
// and answers 400 invalid_type when it is unknown.
func parseDocType(w http.ResponseWriter, s string) (notes.DocType, bool) {
	t, err := notes.ParseDocType(s)
	if err != nil {
		WriteError(w, http.StatusBadRequest, CodeInvalidType, "type must be documentation, install, diagram or todo")
		return "", false
	}
	return t, true
}

func writeDocument(w http.ResponseWriter, status int, doc notes.Document, canWrite bool) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("ETag", `"`+strconv.FormatInt(doc.Version, 10)+`"`)
	WriteJSON(w, status, documentResponse(doc, canWrite))
}

func registerDocumentRoutes(api *routeTable, d Deps) {
	api.handleFunc("GET /api/v1/documents/resolve", ResDocuments, Read, handleResolveDocumentPath(d),
		doc("Find a document by its path", returns(ResolvedDocumentResponse{}), fails(CodeNotFound),
			param(paramDoc{In: "query", Name: "path", Type: "string", Required: true,
				Text: "`<project>/[<collection>/[<folder>/...]]<document>` as in a /docs/ link; a path it had before a rename or move works too"})))
	api.handleFunc("GET /api/v1/documents/recent", ResDocuments, Read, handleRecentDocuments(d),
		doc("List recently changed documents", returns(RecentList{}), ofProject(), inRange(query, 366),
			queryOf("field", "created,updated,modified,any", "With a range: which date must be in it (default `created`; `modified` = changed after it was created)"),
			paged(20, notes.MaxRecent), fails(CodeNotFound),
			detail("Newest change first. With `from` and `to`, the documents of that time range, and only then more than one page.")))
	api.handleFunc("GET /api/v1/documents/calendar", ResDocuments, Read, handleDocumentCalendar(d),
		doc("Count documents per day", returns(CalendarDays{}), inRange(needsQuery, 62), ofProject(),
			queryOf("field", "created,updated,modified,any", "Which date counts (default `created`; `any` = the day it was created and the day it was last changed)"),
			query("tz", "string", "Time zone of the days, e.g. `Europe/Belgrade` (default UTC)"), fails(CodeNotFound)))
	api.handleFunc("GET /api/v1/documents/calendar/summary", ResDocuments, Read, handleCalendarSummary(d),
		doc("Summarize the activity of a time range", returns(CalendarSummary{}), inRange(needsQuery, 366), ofProject(), fails(CodeNotFound)))
	api.handleFunc("GET /api/v1/documents/{id}", ResDocuments, Read, handleGetDocument(d),
		doc("Get a document", returns(DocumentResponse{}), fails(CodeViewOnly),
			detail("The document with its Markdown content. Keep its `version` for `If-Match` when you change it.")))
	api.handleFunc("POST /api/v1/documents", ResDocuments, Write, handleCreateDocument(d),
		doc("Create a document", takes(CreateDocumentRequest{}), creates(DocumentResponse{}),
			fails(CodeNotFound, CodeInvalidType, CodeInvalidLocation, CodeContentBlocked),
			detail("Needs write access where it goes. A folder that does not exist yet is made.")))
	api.handleFunc("PUT /api/v1/documents/{id}", ResDocuments, Write, handleUpdateDocument(d),
		doc("Save a document", takes(UpdateDocumentRequest{}), returns(DocumentResponse{}), needsVersion(), respectsLock(),
			query("autosave", "boolean", "`1` = an automatic save: it adds a version to the history only now and then"),
			fails(CodeInvalidType, CodeInvalidLocation, CodeContentBlocked),
			detail("Replaces title and content; a new `project_id`, `collection_id` or `folder` also moves it (write access on both sides).")))
	api.handleFunc("POST /api/v1/documents/{id}/move", ResDocuments, Write, handleMoveDocument(d),
		doc("Move a document", takes(MoveDocumentRequest{}), returns(DocumentResponse{}), needsVersion(), respectsLock(),
			fails(CodeInvalidLocation),
			detail("Needs write access on both sides. Links to it and its attachments keep working.")))
	api.handleFunc("POST /api/v1/documents/{id}/duplicate", ResDocuments, Write, handleDuplicateDocument(d),
		doc("Duplicate a document", creates(DocumentResponse{}), fails(CodeContentBlocked),
			detail("Copies type and content into the same place as `<title> (copy)`. Needs write access.")))
	api.handleFunc("DELETE /api/v1/documents/{id}", ResDocuments, Write, handleArchiveDocument(d),
		doc("Archive a document", returnsNothing(), respectsLock(),
			detail("Moves it to the archive, where it can be restored or deleted for good. Its public links stop working. Needs write access.")))
}

// authorizeDocument loads document id's metadata and checks act at its
// location (project root or collection; overrides apply). Missing, archived
// and hidden documents are all 404.
func authorizeDocument(w http.ResponseWriter, r *http.Request, d Deps, act rbac.Action) (id int64, meta gen.GetDocumentRow, ok bool) {
	id, ok = pathID(w, r)
	if !ok {
		return 0, meta, false
	}
	meta, err := d.Notes.DocumentMeta(r.Context(), id)
	if err != nil {
		writeNotesError(w, r, d, "load document", err)
		return 0, meta, false
	}
	if !authorizeAt(w, r, d, act, meta.ProjectID, meta.CollectionID) {
		return 0, meta, false
	}
	return id, meta, true
}

// ResolvedDocumentResponse is the body of GET /documents/resolve.
type ResolvedDocumentResponse struct {
	ID int64 `json:"id"`
}

// GET /api/v1/documents/resolve?path=<project>/[<collection>/[<folder>/...]]<doc>[.md]:
// the note a readable /docs/... link names, also after it was renamed or
// moved (the client then shows it at its current path). Needs view access;
// a hidden or unknown path is 404.
func handleResolveDocumentPath(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.Trim(r.URL.Query().Get("path"), "/"), "/")
		if len(parts) < 2 {
			WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
			return
		}
		docSlug := strings.TrimSuffix(parts[len(parts)-1], ".md")
		dir := strings.Join(parts[1:len(parts)-1], "/")
		id, projectID, err := d.Notes.ResolvePath(r.Context(), parts[0], dir, docSlug)
		if err != nil {
			writeNotesError(w, r, d, "resolve document path", err)
			return
		}
		if !authorize(w, r, d, rbac.View, projectID) {
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, ResolvedDocumentResponse{ID: id})
	}
}

// GET /api/v1/documents/{id}. A view-only user gets 403 view_only with the
// document's summary (title, folder, last change), never its content.
func handleGetDocument(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, meta, ok := authorizeDocument(w, r, d, rbac.View)
		if !ok {
			return
		}
		a, err := d.RBAC.AccessAt(r.Context(), auth.UserFromContext(r.Context()), meta.ProjectID, meta.CollectionID)
		if err != nil {
			internalError(w, r, d, "rbac", err)
			return
		}
		if !a.Read {
			w.Header().Set("Cache-Control", "no-store")
			WriteJSON(w, http.StatusForbidden, ViewOnlyBody{
				Error: ErrorDetail{Code: CodeViewOnly, Message: "you can see this document but not its content"},
				Document: DocumentSummary{
					ID: meta.ID, ProjectID: meta.ProjectID, CollectionID: meta.CollectionID, Folder: meta.Folder, Dir: meta.Dir,
					Title: meta.Title, Slug: meta.Slug, Type: meta.Type,
					Version: meta.Version, UpdatedAt: meta.UpdatedAt, UpdatedBy: userRef(meta.UpdatedBy, meta.UpdatedByUsername),
				},
			})
			return
		}
		doc, err := d.Notes.GetDocument(r.Context(), id)
		if err != nil {
			writeNotesError(w, r, d, "get document", err)
			return
		}
		writeDocument(w, http.StatusOK, doc, a.Write)
	}
}

// POST /api/v1/documents: requires write at the target location.
func handleCreateDocument(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req CreateDocumentRequest
		if !decodeJSON(w, r, maxDocumentBody(d.Notes), &req) {
			return
		}
		if req.ProjectID <= 0 {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "project_id is required")
			return
		}
		typ, ok := parseDocType(w, req.Type)
		if !ok {
			return
		}
		if !authorizeAt(w, r, d, rbac.Write, req.ProjectID, req.CollectionID) {
			return
		}
		if req.TemplateID < 0 {
			req.TemplateID = 0
		}
		if req.TemplateID != 0 {
			tpl, err := d.Notes.TemplateMeta(r.Context(), req.TemplateID)
			if err != nil {
				writeTemplateError(w, r, d, "create document: template", err)
				return
			}
			if !authorizeTemplateScope(w, r, d, rbac.Read, tpl.ProjectID) {
				return
			}
		}
		u := auth.UserFromContext(r.Context())
		doc, err := d.Notes.CreateDocument(r.Context(), u.ID, notes.CreateInput{
			Location: notes.Location{ProjectID: req.ProjectID, CollectionID: req.CollectionID, Folder: req.Folder},
			Title:    req.Title, Content: req.Content, Type: typ, FromTemplate: req.TemplateID,
		})
		if err != nil {
			writeNotesError(w, r, d, "create document", err)
			return
		}
		meta := map[string]any{"title": doc.Title, "type": doc.Type, "project_id": doc.ProjectID, "collection_id": doc.CollectionID, "folder": doc.Folder}
		if req.TemplateID != 0 {
			meta["template_id"] = req.TemplateID
		}
		record(d, r, audit.Entry{
			Category: audit.CatDocument, Action: "create", TargetType: "document", TargetID: audit.ID(doc.ID),
			Meta: meta,
		})
		logContentFlags(d, r, doc)
		writeDocument(w, http.StatusCreated, doc, true)
	}
}

// POST /api/v1/documents/{id}/duplicate: copies the note into its own
// location (read access to it and write there); 201 with the new document.
func handleDuplicateDocument(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, src, ok := authorizeDocument(w, r, d, rbac.Write)
		if !ok {
			return
		}
		u := auth.UserFromContext(r.Context())
		doc, err := d.Notes.DuplicateDocument(r.Context(), u.ID, id)
		if err != nil {
			writeNotesError(w, r, d, "duplicate document", err)
			return
		}
		record(d, r, audit.Entry{
			Category: audit.CatDocument, Action: "duplicate", TargetType: "document", TargetID: audit.ID(doc.ID),
			Meta: map[string]any{"from_id": id, "from_title": src.Title, "title": doc.Title},
		})
		logContentFlags(d, r, doc)
		writeDocument(w, http.StatusCreated, doc, true)
	}
}

// parseIfMatch accepts `3`, `"3"` and `W/"3"`.
func parseIfMatch(v string) (int64, bool) {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "W/")
	v = strings.Trim(v, `"`)
	n, err := strconv.ParseInt(v, 10, 64)
	return n, err == nil && n > 0
}

// PUT /api/v1/documents/{id} with If-Match: <version>. Requires write at the
// document's location and, when moving, at the target location.
// ?autosave=1 applies the version_interval rule to the version snapshot.
func handleUpdateDocument(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		version, ok := requireIfMatch(w, r)
		if !ok {
			return
		}
		id, before, ok := authorizeDocument(w, r, d, rbac.Write)
		if !ok {
			return
		}
		fromProject := before.ProjectID
		var req UpdateDocumentRequest
		if !decodeJSON(w, r, maxDocumentBody(d.Notes), &req) {
			return
		}
		if req.ProjectID <= 0 {
			req.ProjectID = fromProject
		}
		var typ notes.DocType // "": keep the current type
		if req.Type != "" {
			if typ, ok = parseDocType(w, req.Type); !ok {
				return
			}
		}
		loc, moving := requestLocation(before, req.ProjectID, req.CollectionID, req.Folder)
		if moving && !authorizeTarget(w, r, d, before, loc) {
			return
		}
		if !checkLock(w, r, d, id) {
			return
		}
		u := auth.UserFromContext(r.Context())
		autosave := r.URL.Query().Get("autosave")
		isAutosave := autosave == "1" || autosave == "true"
		in := notes.UpdateInput{Title: req.Title, Content: req.Content, Type: typ, Autosave: isAutosave}
		if moving {
			in.Location = &loc
		}
		doc, err := d.Notes.UpdateDocument(r.Context(), u.ID, id, version, in)
		var ce *notes.ConflictError
		if errors.As(err, &ce) {
			writeVersionConflict(w, ce)
			return
		}
		if err != nil {
			writeNotesError(w, r, d, "update document", err)
			return
		}
		logDocumentUpdate(d, r, before, doc, isAutosave)
		writeDocument(w, http.StatusOK, doc, true)
	}
}

// POST /api/v1/documents/{id}/move with If-Match: <version>: moves the
// document to another project and/or folder without sending its content
// (sidebar drag and drop). Requires write at the source and the target
// location.
func handleMoveDocument(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		version, ok := requireIfMatch(w, r)
		if !ok {
			return
		}
		id, before, ok := authorizeDocument(w, r, d, rbac.Write)
		if !ok {
			return
		}
		var req MoveDocumentRequest
		if !decodeJSON(w, r, 16<<10, &req) {
			return
		}
		if req.ProjectID <= 0 {
			req.ProjectID = before.ProjectID
		}
		loc, _ := requestLocation(before, req.ProjectID, req.CollectionID, &req.Folder)
		if !authorizeTarget(w, r, d, before, loc) {
			return
		}
		if !checkLock(w, r, d, id) {
			return
		}
		u := auth.UserFromContext(r.Context())
		doc, err := d.Notes.MoveDocument(r.Context(), u.ID, id, version, loc)
		var ce *notes.ConflictError
		if errors.As(err, &ce) {
			writeVersionConflict(w, ce)
			return
		}
		if err != nil {
			writeNotesError(w, r, d, "move document", err)
			return
		}
		logDocumentUpdate(d, r, before, doc, false)
		writeDocument(w, http.StatusOK, doc, true)
	}
}

// DELETE /api/v1/documents/{id}: archive (requires write at its location).
func handleArchiveDocument(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, meta, ok := authorizeDocument(w, r, d, rbac.Write)
		if !ok || !checkLock(w, r, d, id) {
			return
		}
		u := auth.UserFromContext(r.Context())
		if err := d.Notes.ArchiveDocument(r.Context(), u.ID, id); err != nil {
			writeNotesError(w, r, d, "archive document", err)
			return
		}
		if d.Locks != nil {
			if _, dropped := d.Locks.Drop(id); dropped {
				emit(d, r, events.Event{
					Type: events.LockReleased, ProjectID: meta.ProjectID, CollectionID: idOf(meta.CollectionID), DocumentID: id,
				})
			}
		}
		record(d, r, audit.Entry{
			Category: audit.CatDocument, Action: "archive", TargetType: "document", TargetID: audit.ID(id),
			Meta: map[string]any{"title": meta.Title, "project_id": meta.ProjectID},
		})
		w.WriteHeader(http.StatusNoContent)
	}
}

// logDocumentUpdate records a save. Autosaves run every second while typing,
// so they are logged only when they rename, retype or move the document;
// explicit saves are always logged.
func logDocumentUpdate(d Deps, r *http.Request, before gen.GetDocumentRow, doc notes.Document, autosave bool) {
	logContentFlags(d, r, doc)
	renamed := before.Title != doc.Title
	retyped := before.Type != doc.Type
	moved := before.ProjectID != doc.ProjectID || !sameCollection(before.CollectionID, doc.CollectionID) || before.Folder != doc.Folder
	if autosave && !renamed && !retyped && !moved {
		return
	}
	meta := map[string]any{"title": doc.Title, "version": doc.Version}
	if renamed {
		meta["old_title"] = before.Title
	}
	if retyped {
		meta["type"], meta["old_type"] = doc.Type, before.Type
	}
	if moved {
		meta["from_project_id"], meta["from_collection_id"], meta["from_folder"] = before.ProjectID, before.CollectionID, before.Folder
		meta["project_id"], meta["collection_id"], meta["folder"] = doc.ProjectID, doc.CollectionID, doc.Folder
	}
	if autosave {
		meta["autosave"] = true
	}
	record(d, r, audit.Entry{
		Category: audit.CatDocument, Action: "update", TargetType: "document", TargetID: audit.ID(doc.ID), Meta: meta,
	})
}
