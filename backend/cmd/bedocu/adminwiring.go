package main

import (
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/users"
)

// newUsersService builds the admin user-management service. It shares the
// auth service's password hasher (and its concurrency cap) and the notes
// service's category lock (ownership transfer on user delete).
func newUsersService(cfg *config.Config, database *db.DB, authSvc *auth.Service, notesSvc *notes.Service) *users.Service {
	return users.NewService(users.Config{
		DB:                database,
		Hasher:            authSvc.Hasher(),
		Notes:             notesSvc,
		PasswordMinLength: cfg.Auth.PasswordMinLength,
	})
}
