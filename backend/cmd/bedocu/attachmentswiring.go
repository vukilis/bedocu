package main

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/vukilis/bedocu/internal/attachments"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/notes"
)

// newAttachmentsService builds the upload service on top of the notes store
// (it also clears staged uploads left by a crash) and indexes attachment
// files found on disk without a row.
func newAttachmentsService(ctx context.Context, cfg *config.Config, database *db.DB, notesSvc *notes.Service, logger *slog.Logger) (*attachments.Service, error) {
	svc, err := attachments.NewService(database, notesSvc, attachments.Options{
		MaxBytes:     cfg.Uploads.MaxUploadBytes(),
		AllowedTypes: cfg.Uploads.AllowedTypes,
		Logger:       logger,
	})
	if err != nil {
		return nil, fmt.Errorf("attachments: %w", err)
	}
	// Files that arrived with the notes (an unzipped backup, a copied
	// category folder) get their rows, so links to them resolve.
	st, err := svc.Reconcile(ctx)
	if err != nil {
		return nil, err
	}
	if st.Indexed > 0 || st.Skipped > 0 {
		logger.Info("attachments reconciled", "indexed", st.Indexed, "skipped", st.Skipped)
	}
	return svc, nil
}
