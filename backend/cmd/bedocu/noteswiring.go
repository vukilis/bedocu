package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/notes"
)

// newNotesService opens the notes root, builds the document service and runs
// the startup reconcile (must happen after the admin bootstrap, which owns
// projects found on disk, and before the server listens). The returned
// close func releases the notes root handle. content checks saves against
// the content blacklist; bus receives its events (nil: none).
func newNotesService(ctx context.Context, cfg *config.Config, database *db.DB, content notes.ContentChecker, bus *events.Bus, auditLog *audit.Service, logger *slog.Logger) (*notes.Service, func() error, error) {
	store, err := notes.OpenStore(cfg.Paths.Notes)
	if err != nil {
		return nil, nil, fmt.Errorf("open notes directory %s: %w", cfg.Paths.Notes, err)
	}
	svc := notes.NewService(database, store, notes.Options{
		VersionInterval:   cfg.Notes.VersionInterval,
		MaxVersionsPerDoc: cfg.Notes.MaxVersionsPerDoc,
		MaxContentBytes:   cfg.Notes.MaxDocumentBytes(),
		NotifyMentionOff:  cfg.Defaults.NotifyMention == "off",
		NotifyChangeOff:   cfg.Defaults.NotifyChange == "off",
		Content:           content,
		Events:            bus,
		Audit:             auditLog,
		Logger:            logger,
	})
	start := time.Now()
	st, err := svc.Reconcile(ctx)
	if err != nil {
		_ = store.Close()
		return nil, nil, fmt.Errorf("reconcile notes: %w", err)
	}
	logger.Info("notes reconciled",
		"took", time.Since(start).Round(time.Millisecond).String(),
		"unchanged", st.Unchanged,
		"indexed", st.Indexed,
		"changed_on_disk", st.ChangedOnDisk,
		"marked_missing", st.MarkedMissing,
		"reappeared", st.Reappeared,
		"projects_created", st.ProjectsCreated,
		"collections_created", st.CollectionsCreated,
		"locations_fixed", st.LocationsFixed,
		"renamed", st.Renamed,
		"folders_renamed", st.FoldersRenamed,
		"skipped", st.Skipped,
		"search_indexed", st.SearchIndexed,
		"search_removed", st.SearchRemoved,
		"refs_indexed", st.RefsIndexed,
	)
	return svc, store.Close, nil
}
