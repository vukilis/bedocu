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

// VersionSummary is one entry of a document's version history (no content).
// Keep in sync with VersionSummary in frontend/src/lib/api/types.ts.
type VersionSummary struct {
	ID         int64    `json:"id"`
	DocumentID int64    `json:"document_id"`
	Version    int64    `json:"version" doc:"Version of the document when this was saved"`
	Title      string   `json:"title"`
	SizeBytes  int64    `json:"size_bytes"`
	CreatedAt  int64    `json:"created_at"`
	CreatedBy  *UserRef `json:"created_by" doc:"null = a deleted user"`
	// Type is the note's type when the version was written; null for
	// versions from before v8.0.0 (use the note's current type).
	Type *string `json:"type" doc:"null for versions from before v8.0.0" enum:"$doctype"`
	// ExternalEditAt is set on the first version saved after the file was
	// edited outside bedocu (when that edit was found, unix ms).
	ExternalEditAt *int64 `json:"external_edit_at" doc:"set on the first version after the file was changed outside bedocu"`
}

// LinkMarker is an entry between versions: the note's links were rewritten
// because a note, folder, collection or project it links to was renamed or
// moved (no version was made). Keep in sync with LinkMarker in
// frontend/src/lib/api/types.ts.
type LinkMarker struct {
	At         int64    `json:"at"`
	Reason     string   `json:"reason" enum:"rename,move"`
	TargetType string   `json:"target_type" doc:"What was renamed or moved" enum:"document,folder,collection,project"`
	Name       string   `json:"name" doc:"Its name"`
	From       string   `json:"from" doc:"Its old path"`
	To         string   `json:"to" doc:"Its new path"`
	User       *UserRef `json:"user" doc:"null = unknown or deleted user"`
}

// VersionResponse is one version with its content.
type VersionResponse struct {
	VersionSummary
	Content string `json:"content" doc:"Markdown"`
}

// VersionPage is the cursor-paginated version list (newest first).
type VersionPage struct {
	Items []VersionSummary `json:"items"`
	// Markers are the link rewrites that fall on this page (newest first):
	// after the previous page's last version and, unless this is the last
	// page, not older than this page's last version.
	Markers    []LinkMarker `json:"markers" doc:"Times the links in the document were rewritten because something they point to was renamed or moved"`
	NextCursor *string      `json:"next_cursor" doc:"null = the last page"`
}

func registerVersionRoutes(api *routeTable, d Deps) {
	api.handleFunc("GET /api/v1/documents/{id}/versions", ResDocuments, Read, handleListVersions(d),
		doc("List a document's versions", returns(VersionPage{}), paged(notes.MaxPageSize, notes.MaxPageSize),
			detail("Newest first, without their content.")))
	api.handleFunc("GET /api/v1/documents/{id}/versions/{vid}", ResDocuments, Read, handleGetVersion(d),
		doc("Get a version with its content", returns(VersionResponse{}), pathText("vid", "Version id (`id` in the version list)")))
	api.handleFunc("POST /api/v1/documents/{id}/versions/{vid}/restore", ResDocuments, Write, handleRestoreVersion(d),
		doc("Restore a version", returns(DocumentResponse{}), needsVersion(), respectsLock(), fails(CodeContentBlocked),
			pathText("vid", "Version id (`id` in the version list)"),
			detail("Brings back its title and content as a new version. Needs write access.")))
}

// versionID parses the {vid} path value; ok=false means a 404 was written.
func versionID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("vid"), 10, 64)
	if err != nil || id <= 0 {
		WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
		return 0, false
	}
	return id, true
}

// GET /api/v1/documents/{id}/versions?cursor=&limit=: requires read.
func handleListVersions(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, _, ok := authorizeDocument(w, r, d, rbac.Read)
		if !ok {
			return
		}
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		cursor := r.URL.Query().Get("cursor")
		rows, next, err := d.Notes.ListVersions(r.Context(), id, cursor, limit)
		if err != nil {
			writeNotesError(w, r, d, "list versions", err)
			return
		}
		markers, err := d.Notes.LinkMarkers(r.Context(), id, cursor, next, rows)
		if err != nil {
			writeNotesError(w, r, d, "list versions", err)
			return
		}
		page := VersionPage{Items: make([]VersionSummary, len(rows)), Markers: make([]LinkMarker, len(markers))}
		for i, v := range rows {
			page.Items[i] = VersionSummary{
				ID: v.ID, DocumentID: v.DocumentID, Version: v.Version, Title: v.Title, SizeBytes: v.SizeBytes,
				CreatedAt: v.CreatedAt, CreatedBy: userRef(v.CreatedBy, v.CreatedByUsername),
				Type: v.Type, ExternalEditAt: v.ExternalEditAt,
			}
		}
		for i, m := range markers {
			page.Markers[i] = LinkMarker{
				At: m.At, Reason: m.Reason, TargetType: m.TargetType, Name: m.Name, From: m.From, To: m.To,
				User: userRef(m.UserID, m.Username),
			}
		}
		if next != "" {
			page.NextCursor = &next
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, page)
	}
}

// GET /api/v1/documents/{id}/versions/{vid}: requires read.
func handleGetVersion(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, _, ok := authorizeDocument(w, r, d, rbac.Read)
		if !ok {
			return
		}
		vid, ok := versionID(w, r)
		if !ok {
			return
		}
		v, err := d.Notes.GetVersion(r.Context(), id, vid)
		if err != nil {
			writeNotesError(w, r, d, "get version", err)
			return
		}
		// Versions never change; let the browser keep them for a while.
		w.Header().Set("Cache-Control", "private, max-age=3600")
		WriteJSON(w, http.StatusOK, VersionResponse{
			VersionSummary: VersionSummary{
				ID: v.ID, DocumentID: v.DocumentID, Version: v.Version, Title: v.Title,
				SizeBytes: int64(len(v.Content)), CreatedAt: v.CreatedAt, CreatedBy: userRef(v.CreatedBy, v.CreatedByUsername),
				Type: v.Type, ExternalEditAt: v.ExternalEditAt,
			},
			Content: v.Content,
		})
	}
}

// POST /api/v1/documents/{id}/versions/{vid}/restore with If-Match:
// <current version>. Requires write; answers with the saved document (or 409
// like a stale PUT).
func handleRestoreVersion(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		expected, ok := requireIfMatch(w, r)
		if !ok {
			return
		}
		id, _, ok := authorizeDocument(w, r, d, rbac.Write)
		if !ok || !checkLock(w, r, d, id) {
			return
		}
		vid, ok := versionID(w, r)
		if !ok {
			return
		}
		u := auth.UserFromContext(r.Context())
		doc, err := d.Notes.RestoreVersion(r.Context(), u.ID, id, vid, expected)
		var ce *notes.ConflictError
		if errors.As(err, &ce) {
			writeVersionConflict(w, ce)
			return
		}
		if err != nil {
			writeNotesError(w, r, d, "restore version", err)
			return
		}
		record(d, r, audit.Entry{
			Category: audit.CatDocument, Action: "version_restore", TargetType: "document", TargetID: audit.ID(id),
			Meta: map[string]any{"title": doc.Title, "version_id": vid},
		})
		logContentFlags(d, r, doc)
		writeDocument(w, http.StatusOK, doc, true)
	}
}

// requireIfMatch parses the If-Match document version; ok=false means a
// 428/400 was written.
func requireIfMatch(w http.ResponseWriter, r *http.Request) (int64, bool) {
	v := r.Header.Get("If-Match")
	if v == "" {
		WriteError(w, http.StatusPreconditionRequired, CodePreconditionRequired, "If-Match: <version> is required")
		return 0, false
	}
	n, ok := parseIfMatch(v)
	if !ok {
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "If-Match must be a document version")
		return 0, false
	}
	return n, true
}

// writeVersionConflict answers 409 version_conflict with the current document.
func writeVersionConflict(w http.ResponseWriter, ce *notes.ConflictError) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("ETag", `"`+strconv.FormatInt(ce.Current.Version, 10)+`"`)
	WriteJSON(w, http.StatusConflict, VersionConflictBody{
		Error: ErrorDetail{
			Code:    CodeVersionConflict,
			Message: "the document was changed by someone else (now at version " + strconv.FormatInt(ce.Current.Version, 10) + ")",
		},
		Current: documentResponse(ce.Current, true),
	})
}
