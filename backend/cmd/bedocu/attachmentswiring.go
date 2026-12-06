package main

import (
	"fmt"
	"log/slog"

	"github.com/vukilis/bedocu/internal/attachments"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/notes"
)

// newAttachmentsService builds the upload service on top of the notes store
// (it also clears staged uploads left by a crash).
func newAttachmentsService(cfg *config.Config, database *db.DB, notesSvc *notes.Service, logger *slog.Logger) (*attachments.Service, error) {
	svc, err := attachments.NewService(database, notesSvc, attachments.Options{
		MaxBytes:     cfg.Uploads.MaxUploadBytes(),
		AllowedTypes: cfg.Uploads.AllowedTypes,
		Logger:       logger,
	})
	if err != nil {
		return nil, fmt.Errorf("attachments: %w", err)
	}
	return svc, nil
}
