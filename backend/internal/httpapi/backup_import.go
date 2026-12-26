package httpapi

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/rbac"
)

// ---------------------------------------------------------------- backup import

const (
	// defaultMaxImportBytes applies when Deps.Config is nil (tests).
	defaultMaxImportBytes = 512 << 20
	// importUnpackFactor: the unpacked backup may be this many times the zip.
	importUnpackFactor = 4
	// importDeadline is how long upload plus import may take; the server's
	// ReadTimeout and WriteTimeout are too short for a large backup.
	importDeadline = 30 * time.Minute
)

// ImportIssueResponse is a file of the backup that was not imported.
type ImportIssueResponse struct {
	Path   string `json:"path" doc:"Path in the zip"`
	Reason string `json:"reason"`
}

// ImportResponse is the result of POST /api/v1/me/backup/import.
type ImportResponse struct {
	ProjectsCreated    int                   `json:"projects_created"`
	ProjectsMatched    int                   `json:"projects_matched" doc:"Projects that existed and were used"`
	CollectionsCreated int                   `json:"collections_created"`
	DocumentsCreated   int                   `json:"documents_created"`
	DocumentsUpdated   int                   `json:"documents_updated"`
	DocumentsUnchanged int                   `json:"documents_unchanged" doc:"Documents that were the same already"`
	DocumentsSkipped   int                   `json:"documents_skipped" doc:"Documents that existed and were kept"`
	AttachmentsCreated int                   `json:"attachments_created"`
	AttachmentsSkipped int                   `json:"attachments_skipped"`
	TemplatesCreated   int                   `json:"templates_created"`
	Failed             int                   `json:"failed" doc:"Files that could not be imported"`
	Issues             []ImportIssueResponse `json:"issues" doc:"What was not imported and why, at most 200"`
}

// POST /api/v1/me/backup/import?conflict=skip|overwrite|copy: the body is a
// backup zip (as GET /api/v1/me/backup makes it). Folders become the user's
// projects: an existing one the user can write when the slug (or an owned
// one's name) matches, otherwise a new owned project. See notes.ImportBackup.
func handleBackupImport(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		conflict, err := notes.ParseImportConflict(r.URL.Query().Get("conflict"))
		if err != nil {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, err.Error())
			return
		}
		limit := int64(defaultMaxImportBytes)
		if d.Config != nil {
			limit = d.Config.Uploads.MaxImportBytes()
		}
		if r.ContentLength > limit {
			WriteError(w, http.StatusRequestEntityTooLarge, CodeTooLarge, "the backup is larger than the import limit")
			return
		}
		rc := http.NewResponseController(w)
		_ = rc.SetReadDeadline(time.Now().Add(importDeadline))
		_ = rc.SetWriteDeadline(time.Now().Add(importDeadline))

		// zip needs random access: stage the upload under notes/.uploads
		// (removed below, and on startup after a crash).
		store := d.Notes.Store()
		staged, size, err := store.StageUpload(r.Body, limit)
		if errors.Is(err, notes.ErrTooLarge) {
			WriteError(w, http.StatusRequestEntityTooLarge, CodeTooLarge, "the backup is larger than the import limit")
			return
		}
		if err != nil {
			internalError(w, r, d, "import: stage upload", err)
			return
		}
		defer func() {
			if err := store.Remove(staged); err != nil {
				d.Logger.ErrorContext(r.Context(), "import: remove staged upload", "path", staged, "err", err)
			}
		}()
		f, err := store.Open(staged)
		if err != nil {
			internalError(w, r, d, "import: open staged upload", err)
			return
		}
		defer func() { _ = f.Close() }()
		zr, err := zip.NewReader(f, size)
		if err != nil {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "the file is not a zip archive")
			return
		}

		writable, err := d.RBAC.Writable(r.Context(), u)
		if err != nil {
			internalError(w, r, d, "import: writable projects", err)
			return
		}
		targets := make([]notes.ImportTarget, len(writable))
		for i, c := range writable {
			targets[i] = notes.ImportTarget{ID: c.ID, Name: c.Name, Slug: c.Slug, Owned: c.Owned}
		}
		in := notes.ImportInput{
			UserID: u.ID, Zip: zr, Conflict: conflict, Writable: targets, Admin: u.IsAdmin(),
			MaxBytes: limit * importUnpackFactor,
			CanWriteCollection: func(ctx context.Context, projectID, collectionID int64) (bool, error) {
				return d.RBAC.CanAt(ctx, u, rbac.Write, projectID, &collectionID)
			},
		}
		if d.Attachments != nil {
			in.Attachment = func(ctx context.Context, cat gen.Project, storedName string, body io.Reader) (bool, error) {
				return d.Attachments.Import(ctx, cat, u.ID, storedName, body)
			}
		}
		st, err := d.Notes.ImportBackup(r.Context(), in)
		meta := map[string]any{
			"conflict": string(conflict), "projects_created": st.ProjectsCreated,
			"collections_created": st.CollectionsCreated,
			"documents_created":   st.DocumentsCreated, "documents_updated": st.DocumentsUpdated,
			"attachments_created": st.AttachmentsCreated, "templates_created": st.TemplatesCreated, "failed": st.Failed,
		}
		var inv *notes.InvalidError
		if errors.As(err, &inv) {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, inv.Msg)
			return
		}
		if err != nil {
			meta["error"] = "interrupted"
			record(d, r, audit.Entry{Level: audit.Error, Category: audit.CatDocument, Action: "backup_import", Meta: meta})
			internalError(w, r, d, "import backup", err)
			return
		}
		level := audit.Info
		if st.Failed > 0 {
			level = audit.Warn
		}
		record(d, r, audit.Entry{Level: level, Category: audit.CatDocument, Action: "backup_import", Meta: meta})

		resp := ImportResponse{
			ProjectsCreated: st.ProjectsCreated, ProjectsMatched: st.ProjectsMatched,
			CollectionsCreated: st.CollectionsCreated,
			DocumentsCreated:   st.DocumentsCreated, DocumentsUpdated: st.DocumentsUpdated,
			DocumentsUnchanged: st.DocumentsUnchanged, DocumentsSkipped: st.DocumentsSkipped,
			AttachmentsCreated: st.AttachmentsCreated, AttachmentsSkipped: st.AttachmentsSkipped,
			TemplatesCreated: st.TemplatesCreated,
			Failed:           st.Failed, Issues: make([]ImportIssueResponse, len(st.Issues)),
		}
		for i, is := range st.Issues {
			resp.Issues[i] = ImportIssueResponse{Path: is.Path, Reason: is.Reason}
		}
		WriteJSON(w, http.StatusOK, resp)
	}
}
