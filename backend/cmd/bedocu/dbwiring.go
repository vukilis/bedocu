package main

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db"
)

// dbOptions maps the database settings to db.Options. SQLite uses
// <paths.data>/bedocu.db and ignores the server settings.
func dbOptions(cfg *config.Config, logger *slog.Logger) db.Options {
	c := cfg.Database
	return db.Options{
		Engine:         db.Engine(c.Driver),
		Path:           cfg.DBPath(),
		Host:           c.Host,
		Port:           c.Port,
		Name:           c.Name,
		User:           c.User,
		Password:       c.Password,
		SSLMode:        c.SSLMode,
		ConnectTimeout: c.ConnectTimeout,
		Logger:         logger,
	}
}

// openDatabase opens the configured database; the error names the engine
// and where it is (file or host:port), never the password.
func openDatabase(ctx context.Context, cfg *config.Config, logger *slog.Logger) (*db.DB, error) {
	o := dbOptions(cfg, logger)
	d, err := db.Open(ctx, o)
	if err != nil {
		if o.Engine.Server() {
			return nil, fmt.Errorf("open %s database %s at %s: %w", o.Engine, o.Name, o.Addr(), err)
		}
		return nil, fmt.Errorf("open sqlite database %s (check ownership/permissions of %s): %w", o.Path, cfg.Paths.Data, err)
	}
	return d, nil
}
