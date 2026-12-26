package httpapi

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/vukilis/bedocu/internal/attachments"
	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/rbac"
)

// AttachmentResponse is an uploaded file.
// Keep in sync with Attachment in frontend/src/lib/api/types.ts.
type AttachmentResponse struct {
	ID         int64  `json:"id"`
	ProjectID  int64  `json:"project_id"`
	DocumentID *int64 `json:"document_id" doc:"The document it was uploaded for, null = none"`
	Name       string `json:"name" doc:"Original file name"`
	StoredName string `json:"stored_name" doc:"Unique file name on disk and in links"`
	MimeType   string `json:"mime_type"`
	SizeBytes  int64  `json:"size_bytes"`
	CreatedAt  int64  `json:"created_at"`
	// Path is relative to the project directory: "_attachments/<stored_name>".
	// A document in folder a/b links to it as "../../" + Path.
	Path string `json:"path" doc:"Path inside the project, for relative links in documents"`
	// URL serves the file through the API (session + rbac).
	URL string `json:"url" doc:"Where to download it"`
}

func attachmentResponse(a gen.Attachment) AttachmentResponse {
	return AttachmentResponse{
		ID: a.ID, ProjectID: a.ProjectID, DocumentID: a.DocumentID, Name: a.Name, StoredName: a.StoredName,
		MimeType: a.MimeType, SizeBytes: a.SizeBytes, CreatedAt: a.CreatedAt,
		Path: notes.AttachmentsDir + "/" + a.StoredName,
		URL:  "/api/v1/projects/" + strconv.FormatInt(a.ProjectID, 10) + "/attachments/" + url.PathEscape(a.StoredName),
	}
}

func registerAttachmentRoutes(api *routeTable, d Deps) {
	api.handleFunc("POST /api/v1/projects/{id}/attachments", ResAttachments, Write, handleUploadAttachment(d),
		doc("Upload an attachment", creates(AttachmentResponse{}), takesUpload("The file; its name and type are kept"),
			query("document_id", "integer", "The document it is uploaded for"), fails(CodeTooLarge, CodeUnsupportedType),
			detail("Link to it from a document with a relative link to `path`: `../` once per level of the document's `dir`, then `path`. The size limit and the allowed types are in `GET /api/v1/config`. Needs write access.")))
	api.handleFunc("GET /api/v1/projects/{id}/attachments/{name}", ResAttachments, Read, handleGetAttachment(d),
		doc("Download an attachment", returnsFile("*/*"), pathText("name", "The attachment's `stored_name`")))
	api.handleFunc("GET /api/v1/attachments", ResAttachments, Read, handleListAttachments(d),
		doc("List attachments", returns(Page[AttachmentListItem]{}), ofProject(), paged(attachments.MaxPageSize, attachments.MaxPageSize), fails(CodeNotFound),
			detail("In the projects you can read, newest first.")))
	api.handleFunc("DELETE /api/v1/attachments/{id}", ResAttachments, Write, handleDeleteAttachment(d),
		doc("Delete an attachment", returnsNothing(), detail("Links to it in documents break. Needs write access.")))
}

// AttachmentListItem is one entry of the attachments list.
// Keep in sync with AttachmentListItem in frontend/src/lib/api/types.ts.
type AttachmentListItem struct {
	AttachmentResponse
	ProjectName string `json:"project_name"`
	// Document is the document it was uploaded from, while that document is
	// still in the same project; null otherwise.
	Document   *AttachmentDocument `json:"document" doc:"The document it was uploaded for, if it is still in the project"`
	UploadedBy *UserRef            `json:"uploaded_by" doc:"null = a deleted user"`
	// CanDelete: the user has write access to the project.
	CanDelete bool `json:"can_delete" doc:"You can delete it"`
}

// AttachmentDocument names an attachment's document.
type AttachmentDocument struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	Archived bool   `json:"archived"`
}

// GET /api/v1/attachments?project_id=&cursor=&limit=: attachments in the
// readable projects, newest first.
func handleListAttachments(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		catID, cursor, limit, ok := listQuery(w, r, d)
		if !ok {
			return
		}
		u := auth.UserFromContext(r.Context())
		rows, next, err := d.Attachments.List(r.Context(), attachments.ListFilter{
			UserID: u.ID, IsAdmin: u.IsAdmin(), ProjectID: catID, Cursor: cursor, Limit: limit,
		})
		if errors.Is(err, attachments.ErrInvalidCursor) {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "invalid cursor")
			return
		}
		if err != nil {
			internalError(w, r, d, "list attachments", err)
			return
		}
		items := make([]AttachmentListItem, len(rows))
		for i, a := range rows {
			item := AttachmentListItem{
				AttachmentResponse: attachmentResponse(gen.Attachment{
					ID: a.ID, ProjectID: a.ProjectID, DocumentID: a.DocumentID, StoredName: a.StoredName, Name: a.Name,
					MimeType: a.MimeType, SizeBytes: a.SizeBytes, UploadedBy: a.UploadedBy, CreatedAt: a.CreatedAt,
				}),
				ProjectName: a.ProjectName,
				UploadedBy:  userRef(a.UploadedBy, a.UploadedByUsername),
				CanDelete:   a.CanWrite == 1,
			}
			if a.DocumentID != nil && a.DocumentTitle != "" {
				item.Document = &AttachmentDocument{ID: *a.DocumentID, Title: a.DocumentTitle, Archived: a.DocumentArchived == 1}
			}
			items[i] = item
		}
		writePage(w, items, next)
	}
}

// DELETE /api/v1/attachments/{id}: requires write on the attachment's
// project. Links to it in documents break; the UI warns before deleting.
func handleDeleteAttachment(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		row, err := d.Attachments.Get(r.Context(), id)
		if errors.Is(err, attachments.ErrNotFound) {
			WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
			return
		}
		if err != nil {
			internalError(w, r, d, "load attachment", err)
			return
		}
		if !authorizeAnywhere(w, r, d, rbac.Write, row.ProjectID) {
			return
		}
		if err := d.Attachments.Delete(r.Context(), row); err != nil {
			if errors.Is(err, attachments.ErrNotFound) {
				WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
				return
			}
			internalError(w, r, d, "delete attachment", err)
			return
		}
		record(d, r, audit.Entry{
			Category: audit.CatAttachment, Action: "delete", TargetType: "attachment", TargetID: audit.ID(row.ID),
			Meta: map[string]any{"name": row.Name, "size_bytes": row.SizeBytes, "project_id": row.ProjectID, "document_id": row.DocumentID},
		})
		w.WriteHeader(http.StatusNoContent)
	}
}

// POST /api/v1/projects/{id}/attachments[?document_id=N]: multipart/form-data
// with one "file" part. Requires write somewhere in the project (the root
// or a collection); document_id must be an active document of that project
// the user can write.
func handleUploadAttachment(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		catID, ok := pathID(w, r)
		if !ok || !authorizeAnywhere(w, r, d, rbac.Write, catID) {
			return
		}
		var docID *int64
		if v := r.URL.Query().Get("document_id"); v != "" {
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n <= 0 {
				WriteError(w, http.StatusBadRequest, CodeBadRequest, "invalid document_id")
				return
			}
			meta, err := d.Notes.DocumentMeta(r.Context(), n)
			if err != nil || meta.ProjectID != catID {
				WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
				return
			}
			if !authorizeAt(w, r, d, rbac.Write, meta.ProjectID, meta.CollectionID) {
				return
			}
			docID = &n
		}

		// Stream the part straight to disk: no ParseMultipartForm temp files.
		r.Body = http.MaxBytesReader(w, r.Body, d.Attachments.MaxBytes()+64<<10)
		mr, err := r.MultipartReader()
		if err != nil {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "expected multipart/form-data with a file part")
			return
		}
		for {
			part, err := mr.NextPart()
			if errors.Is(err, io.EOF) {
				WriteError(w, http.StatusBadRequest, CodeBadRequest, "missing file part")
				return
			}
			if err != nil {
				writeUploadError(w, r, d, err)
				return
			}
			if part.FormName() != "file" {
				_ = part.Close()
				continue
			}
			row, err := d.Attachments.Upload(r.Context(), attachments.UploadInput{
				ProjectID: catID, DocumentID: docID, UserID: auth.UserFromContext(r.Context()).ID,
				Name: part.FileName(), Body: part,
			})
			_ = part.Close()
			if err != nil {
				writeUploadError(w, r, d, err)
				return
			}
			record(d, r, audit.Entry{
				Category: audit.CatAttachment, Action: "upload", TargetType: "attachment", TargetID: audit.ID(row.ID),
				Meta: map[string]any{"name": row.Name, "size_bytes": row.SizeBytes, "project_id": row.ProjectID, "document_id": row.DocumentID},
			})
			w.Header().Set("Cache-Control", "no-store")
			WriteJSON(w, http.StatusCreated, attachmentResponse(row))
			return
		}
	}
}

func writeUploadError(w http.ResponseWriter, r *http.Request, d Deps, err error) {
	var mbe *http.MaxBytesError
	switch {
	case errors.Is(err, attachments.ErrTooLarge), errors.As(err, &mbe):
		WriteError(w, http.StatusRequestEntityTooLarge, CodeTooLarge,
			"the file is larger than "+strconv.FormatInt(d.Attachments.MaxBytes()>>20, 10)+" MB")
	case errors.Is(err, attachments.ErrTypeNotAllowed):
		WriteError(w, http.StatusUnsupportedMediaType, CodeUnsupportedType, "this file type is not allowed")
	case errors.Is(err, attachments.ErrEmpty):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "the file is empty")
	case errors.Is(err, attachments.ErrNotFound):
		WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
	default:
		internalError(w, r, d, "upload attachment", err)
	}
}

// GET /api/v1/projects/{id}/attachments/{name}: requires read somewhere in
// the project (attachments are project-wide). Images are
// served inline, everything else as a download; never sniffed, never
// scriptable (CSP sandbox).
func handleGetAttachment(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		catID, ok := pathID(w, r)
		if !ok || !authorizeAnywhere(w, r, d, rbac.Read, catID) {
			return
		}
		row, f, err := d.Attachments.Open(r.Context(), catID, r.PathValue("name"))
		if errors.Is(err, attachments.ErrNotFound) {
			WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
			return
		}
		if err != nil {
			internalError(w, r, d, "open attachment", err)
			return
		}
		defer f.Close()

		h := w.Header()
		h.Set("Content-Type", row.MimeType)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
		// Stored names are unique and never rewritten, but access can be revoked.
		h.Set("Cache-Control", "private, max-age=86400")
		disposition := "attachment"
		if attachments.IsImage(row.MimeType) {
			disposition = "inline"
		}
		h.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": row.Name}))
		http.ServeContent(w, r, "", time.UnixMilli(row.CreatedAt), f)
	}
}
