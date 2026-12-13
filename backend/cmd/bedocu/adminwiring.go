package main

import (
	"fmt"
	"log/slog"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/users"
)

// newUsersService builds the user-management service (admin panel and
// self-service settings). It shares the auth service's password hasher (and
// its concurrency cap) and the notes service's project lock (ownership
// transfer on user delete). The returned close func releases the avatars
// directory handle.
func newUsersService(cfg *config.Config, database *db.DB, authSvc *auth.Service, notesSvc *notes.Service, removeLogo func(string), logger *slog.Logger) (*users.Service, func() error, error) {
	avatars, err := users.OpenAvatarStore(cfg.AvatarsDir())
	if err != nil {
		return nil, nil, fmt.Errorf("%w (check ownership/permissions of %s)", err, cfg.Paths.Data)
	}
	svc := users.NewService(users.Config{
		DB:                database,
		Hasher:            authSvc.Hasher(),
		Notes:             notesSvc,
		PasswordMinLength: cfg.Auth.PasswordMinLength,
		Avatars:           avatars,
		MaxAvatarBytes:    cfg.Uploads.MaxAvatarBytes(),
		RemoveBrandLogo:   removeLogo,
		Logger:            logger,
	})
	return svc, avatars.Close, nil
}
