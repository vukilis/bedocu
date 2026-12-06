package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/httpapi"
	"github.com/vukilis/bedocu/internal/prefs"
	"github.com/vukilis/bedocu/internal/rbac"
	"github.com/vukilis/bedocu/internal/web"
)

const shutdownTimeout = 10 * time.Second

// sessionCleanupInterval is how often expired sessions are deleted.
const sessionCleanupInterval = 15 * time.Minute

// shutdownHook runs after the HTTP server has stopped and before the
// database is closed, e.g. to flush buffered writers into the DB.
type shutdownHook struct {
	name string
	fn   func(context.Context) error
}

// runServe wires dependencies and runs the HTTP server until ctx is cancelled.
// Shutdown order (reverse of startup): stop HTTP → run shutdownHooks → close DB.
// The logger is rebuilt with the configured level (BEDOCU_LOG_LEVEL), so the
// default one from main is not used.
func runServe(ctx context.Context, _ []string, _ *slog.Logger) (err error) {
	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		return err // already lists every problem
	}
	logger := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.Server.SlogLevel()}))
	logger.Info("config loaded", "version", version, "file", cfg.ConfigFile, "notes", cfg.Paths.Notes, "data", cfg.Paths.Data)

	// Fail fast on unwritable bind mounts (the container runs as UID 65532).
	if err := os.MkdirAll(cfg.Paths.Notes, 0o750); err != nil {
		return fmt.Errorf("create notes directory (check ownership/permissions): %w", err)
	}
	database, err := db.Open(ctx, cfg.DBPath())
	if err != nil {
		return fmt.Errorf("open database %s (check ownership/permissions of %s): %w", cfg.DBPath(), cfg.Paths.Data, err)
	}
	defer func() {
		if cerr := database.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("close database: %w", cerr))
			return
		}
		logger.Info("database closed")
	}()

	// TODO(phase7): append the audit log writer's flush here, e.g.
	// {name: "audit log", fn: auditWriter.Close}; it must drain its buffer
	// into database.Write before the DB is closed.
	var hooks []shutdownHook

	authSvc, closeGeo, err := newAuthService(cfg, database, logger)
	if err != nil {
		return err
	}
	defer func() { _ = closeGeo() }()
	if _, err := auth.Bootstrap(ctx, database, authSvc.Hasher(), adminCredentials(cfg), cfg.Auth.PasswordMinLength, logger); err != nil {
		return err
	}
	notesSvc, closeNotes, err := newNotesService(ctx, cfg, database, logger)
	if err != nil {
		return err
	}
	defer func() { _ = closeNotes() }()
	attachmentsSvc, err := newAttachmentsService(cfg, database, notesSvc, logger)
	if err != nil {
		return err
	}
	// Expired-session cleanup + limiter sweep; stopped and awaited before the DB closes.
	bgCtx, stopBG := context.WithCancel(ctx)
	bgDone := make(chan struct{})
	go func() { defer close(bgDone); authSvc.RunMaintenance(bgCtx, sessionCleanupInterval) }()
	defer func() { stopBG(); <-bgDone }()

	spa, err := web.Handler()
	if err != nil {
		return fmt.Errorf("load frontend: %w", err)
	}

	router := httpapi.NewRouter(httpapi.Deps{
		Logger: logger,
		SPA:    spa,
		Config: cfg,
		DB:     database,
		Auth:   authSvc,
		Prefs:  prefs.NewService(database, cfg.Defaults),
		Notes:  notesSvc,
		RBAC:   rbac.New(database),

		Attachments: attachmentsSvc,
		Users:       newUsersService(cfg, database, authSvc, notesSvc),
		Roles:       rbac.NewManager(database),
	})

	addr := cfg.Server.Addr()
	srv := newHTTPServer(addr, router, logger)
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}
	serveErr := serveUntilDone(ctx, srv, ln, logger)
	return errors.Join(serveErr, runShutdownHooks(ctx, hooks, logger))
}

// runShutdownHooks runs every hook (even if one fails) within shutdownTimeout.
func runShutdownHooks(ctx context.Context, hooks []shutdownHook, logger *slog.Logger) error {
	if len(hooks) == 0 {
		return nil
	}
	hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	var errs []error
	for _, h := range hooks {
		if err := h.fn(hctx); err != nil {
			errs = append(errs, fmt.Errorf("shutdown %s: %w", h.name, err))
			continue
		}
		logger.Info("shutdown hook done", "hook", h.name)
	}
	return errors.Join(errs...)
}

func newHTTPServer(addr string, h http.Handler, logger *slog.Logger) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		// Long-running streams (backup zip) must extend their own deadline with
		// http.NewResponseController(w).SetWriteDeadline.
		WriteTimeout:   120 * time.Second,
		IdleTimeout:    120 * time.Second,
		MaxHeaderBytes: 64 << 10,
		ErrorLog:       slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
}

// serveUntilDone serves on ln until ctx is cancelled, then shuts down gracefully.
func serveUntilDone(ctx context.Context, srv *http.Server, ln net.Listener, logger *slog.Logger) error {
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	logger.Info("listening", "addr", ln.Addr().String())

	select {
	case err := <-errCh:
		return fmt.Errorf("http server: %w", err)
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("http shutdown: %w", err)
	}
	if err := <-errCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("http server: %w", err)
	}
	// Shutdown hooks (audit flush) and DB close follow in runServe.
	logger.Info("http server stopped")
	return nil
}
