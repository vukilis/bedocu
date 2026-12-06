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
	CategoryID int64  `json:"category_id"`
	DocumentID *int64 `json:"document_id"`
	Name       string `json:"name"`        // original file name
	StoredName string `json:"stored_name"` // <uuid>-<slug>.<ext>
	MimeType   string `json:"mime_type"`
	SizeBytes  int64  `json:"size_bytes"`
	CreatedAt  int64  `json:"created_at"`
	// Path is relative to the category directory: "_attachments/<stored_name>".
	// A document in folder a/b links to it as "../../" + Path.
	Path string `json:"path"`
	// URL serves the file through the API (session + rbac).
	URL string `json:"url"`
}

func attachmentResponse(a gen.Attachment) AttachmentResponse {
	return AttachmentResponse{
		ID: a.ID, CategoryID: a.CategoryID, DocumentID: a.DocumentID, Name: a.Name, StoredName: a.StoredName,
		MimeType: a.MimeType, SizeBytes: a.SizeBytes, CreatedAt: a.CreatedAt,
		Path: notes.AttachmentsDir + "/" + a.StoredName,
		URL:  "/api/v1/categories/" + strconv.FormatInt(a.CategoryID, 10) + "/attachments/" + url.PathEscape(a.StoredName),
	}
}

func registerAttachmentRoutes(api *http.ServeMux, d Deps) {
	api.HandleFunc("POST /api/v1/categories/{id}/attachments", handleUploadAttachment(d))
	api.HandleFunc("GET /api/v1/categories/{id}/attachments/{name}", handleGetAttachment(d))
}

// POST /api/v1/categories/{id}/attachments[?document_id=N]: multipart/form-data
// with one "file" part. Requires write on the category; document_id must be
// an active document of that category.
func handleUploadAttachment(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		catID, ok := pathID(w, r)
		if !ok || !authorize(w, r, d, rbac.Write, catID) {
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
			if err != nil || meta.CategoryID != catID {
				WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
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
				CategoryID: catID, DocumentID: docID, UserID: auth.UserFromContext(r.Context()).ID,
				Name: part.FileName(), Body: part,
			})
			_ = part.Close()
			if err != nil {
				writeUploadError(w, r, d, err)
				return
			}
			record(d, r, audit.Entry{
				Category: audit.CatAttachment, Action: "upload", TargetType: "attachment", TargetID: audit.ID(row.ID),
				Meta: map[string]any{"name": row.Name, "size_bytes": row.SizeBytes, "category_id": row.CategoryID, "document_id": row.DocumentID},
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

// GET /api/v1/categories/{id}/attachments/{name}: requires read. Images are
// served inline, everything else as a download; never sniffed, never
// scriptable (CSP sandbox).
func handleGetAttachment(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		catID, ok := pathID(w, r)
		if !ok || !authorize(w, r, d, rbac.Read, catID) {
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
