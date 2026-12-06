package main

import (
	"fmt"
	"log/slog"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db"
)

// authOptions maps the application config to auth.Options.
func authOptions(cfg *config.Config) auth.Options {
	return auth.Options{
		SessionTTL:         cfg.Auth.SessionTTL,
		IdleTimeout:        cfg.Auth.SessionIdleTimeout,
		MaxSessionsPerUser: cfg.Auth.MaxSessionsPerUser,
		CookieSecure:       cfg.Auth.CookieSecure,
		PasswordMinLength:  cfg.Auth.PasswordMinLength,
		LoginMaxAttempts:   cfg.Auth.LoginMaxAttempts,
		LoginWindow:        cfg.Auth.LoginWindow,
		TrustedProxies:     cfg.Server.TrustedProxies,
		BaseURL:            cfg.Server.BaseURL,
	}
}

func adminCredentials(cfg *config.Config) auth.AdminCredentials {
	return auth.AdminCredentials{Username: cfg.Admin.Username, Password: cfg.Admin.Password, Email: cfg.Admin.Email}
}

// newAuthService builds the auth service. The returned close func releases
// the GeoIP database (if one is configured).
func newAuthService(cfg *config.Config, database *db.DB, logger *slog.Logger) (*auth.Service, func() error, error) {
	var geo auth.GeoLocator = auth.NoGeo{}
	closeGeo := func() error { return nil }
	if cfg.Auth.GeoIPDB != "" {
		g, err := auth.OpenGeoIP(cfg.Auth.GeoIPDB)
		if err != nil {
			return nil, nil, fmt.Errorf("BEDOCU_GEOIP_DB: %w", err)
		}
		geo, closeGeo = g, g.Close
		logger.Info("geoip enabled", "db", cfg.Auth.GeoIPDB)
	}
	svc := auth.NewService(auth.ServiceConfig{
		DB:      database,
		Options: authOptions(cfg),
		Geo:     geo,
		Logger:  logger,
	})
	return svc, closeGeo, nil
}
