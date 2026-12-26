package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vukilis/bedocu/internal/apikeys"
	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/blacklist"
	"github.com/vukilis/bedocu/internal/branding"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/diskusage"
	"github.com/vukilis/bedocu/internal/embedproviders"
	"github.com/vukilis/bedocu/internal/emojis"
	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/httpapi"
	"github.com/vukilis/bedocu/internal/insights"
	"github.com/vukilis/bedocu/internal/live"
	"github.com/vukilis/bedocu/internal/locks"
	"github.com/vukilis/bedocu/internal/mail"
	"github.com/vukilis/bedocu/internal/notify"
	"github.com/vukilis/bedocu/internal/oauthapps"
	"github.com/vukilis/bedocu/internal/passkeys"
	"github.com/vukilis/bedocu/internal/prefs"
	"github.com/vukilis/bedocu/internal/present"
	"github.com/vukilis/bedocu/internal/qrlogin"
	"github.com/vukilis/bedocu/internal/rbac"
	"github.com/vukilis/bedocu/internal/shares"
	"github.com/vukilis/bedocu/internal/ssoproviders"
	"github.com/vukilis/bedocu/internal/totp"
	"github.com/vukilis/bedocu/internal/web"
	"github.com/vukilis/bedocu/internal/webhooks"
)

const shutdownTimeout = 10 * time.Second

// sessionCleanupInterval is how often expired sessions are deleted.
const sessionCleanupInterval = 15 * time.Minute

// auditRetentionInterval is how often audit log entries older than
// logs.retention_days are deleted.
const auditRetentionInterval = 24 * time.Hour

// archiveRetentionInterval is how often archived documents older than
// notes.archive_retention_days are deleted for good.
const archiveRetentionInterval = time.Hour

// shareExpiryInterval is how often expired public links are marked ended
// (and their expiry audit-logged). Expired links stop working right away
// regardless; the sweep only records it.
const shareExpiryInterval = 10 * time.Minute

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
	cfg, err := config.Load(config.EnvLookup(os.Environ()))
	if err != nil {
		return err // already lists every problem
	}
	logger := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.Server.SlogLevel()}))
	logger.Info("config loaded", "version", version, "file", cfg.ConfigFile, "notes", cfg.Paths.Notes, "data", cfg.Paths.Data, "database", cfg.Database.Driver)

	// Fail fast on unwritable bind mounts (the container runs as UID 65532).
	if err := os.MkdirAll(cfg.Paths.Notes, 0o750); err != nil {
		return fmt.Errorf("create notes directory (check ownership/permissions): %w", err)
	}
	database, err := openDatabase(ctx, cfg, logger)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := database.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("close database: %w", cerr))
			return
		}
		logger.Info("database closed")
	}()

	// The audit writer drains its buffer into the DB on shutdown, after the
	// HTTP server has stopped and before the DB is closed.
	auditLog := audit.New(database, audit.Options{Logger: logger})
	// Mail goes out from its own worker; on shutdown it sends what is queued.
	mailer := mail.New(cfg.Mail, logger)
	go mailer.Run(context.WithoutCancel(ctx))
	hooks := []shutdownHook{{name: "audit log", fn: auditLog.Close}, {name: "mail", fn: mailer.Close}}
	logger.Info("sign-in methods", "methods", cfg.Auth.Methods, "mail", mailMode(cfg.Mail))
	// Startup failures return before the hooks run; Close is idempotent, so
	// this only does work on those paths (defers run before the DB close).
	defer func() {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
		defer cancel()
		_ = auditLog.Close(cctx)
		_ = mailer.Close(cctx)
	}()

	authSvc, closeGeo, err := newAuthService(cfg, database, logger)
	if err != nil {
		return err
	}
	defer func() { _ = closeGeo() }()
	created, err := auth.Bootstrap(ctx, database, authSvc.Hasher(), adminCredentials(cfg), cfg.Auth.PasswordMinLength, logger)
	if err != nil {
		return err
	}
	if created {
		logBootstrap(ctx, database, auditLog, cfg.Admin.Username)
	}
	// Sign-up and content blacklists (v5.1.0), cached in memory.
	blacklistSvc, err := blacklist.New(ctx, database, nil)
	if err != nil {
		return err
	}
	// Rule hits are written in batches by their own worker (v6.0.0).
	go blacklistSvc.RunHits(context.WithoutCancel(ctx))
	hooks = append(hooks, shutdownHook{name: "blacklist hits", fn: blacklistSvc.Close})
	defer func() {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
		defer cancel()
		_ = blacklistSvc.Close(cctx)
	}()
	// In-process event bus (v7.1.0): services and handlers publish, closed
	// first on shutdown (after HTTP stops, before the audit flush and the
	// DB close). Built before the notes service, which publishes.
	bus := events.New(events.Options{Logger: logger})
	hooks = append([]shutdownHook{{name: "events", fn: func(context.Context) error { bus.Close(); return nil }}}, hooks...)
	defer bus.Close()
	notesSvc, closeNotes, err := newNotesService(ctx, cfg, database, blacklistSvc, bus, auditLog, logger)
	if err != nil {
		return err
	}
	defer func() { _ = closeNotes() }()
	attachmentsSvc, err := newAttachmentsService(ctx, cfg, database, notesSvc, logger)
	if err != nil {
		return err
	}
	brandingSvc, err := branding.Open(ctx, branding.Config{
		DB: database, Dir: cfg.BrandingDir(), MaxLogoBytes: cfg.Uploads.MaxLogoBytes(), Logger: logger,
	})
	if err != nil {
		return fmt.Errorf("%w (check ownership/permissions of %s)", err, cfg.Paths.Data)
	}
	defer func() { _ = brandingSvc.Close() }()
	usersSvc, closeAvatars, err := newUsersService(cfg, database, authSvc, notesSvc, brandingSvc.RemoveFile, logger)
	if err != nil {
		return err
	}
	defer func() { _ = closeAvatars() }()
	emojisSvc, err := emojis.Open(emojis.Config{DB: database, Dir: cfg.EmojisDir(), MaxBytes: cfg.Uploads.MaxEmojiBytes()})
	if err != nil {
		return fmt.Errorf("%w (check ownership/permissions of %s)", err, cfg.Paths.Data)
	}
	defer func() { _ = emojisSvc.Close() }()
	// OAuth applications (v9.0.0).
	oauthSvc, err := oauthapps.Open(ctx, oauthapps.Config{
		DB: database, LogoDir: cfg.OAuthLogosDir(), MaxLogoBytes: cfg.Uploads.MaxLogoBytes(), Logger: logger,
	})
	if err != nil {
		return fmt.Errorf("%w (check ownership/permissions of %s)", err, cfg.Paths.Data)
	}
	defer func() { _ = oauthSvc.Close() }()
	prefsSvc := prefs.NewService(database, cfg.Defaults)
	// Expired-session cleanup + limiter sweep and audit log retention;
	// stopped and awaited before the DB closes.
	bgCtx, stopBG := context.WithCancel(ctx)
	var bg sync.WaitGroup
	bg.Go(func() { authSvc.RunMaintenance(bgCtx, sessionCleanupInterval) })
	bg.Go(func() {
		auditLog.RunRetention(bgCtx, time.Duration(cfg.Logs.RetentionDays)*24*time.Hour, auditRetentionInterval)
	})
	sharesSvc := shares.NewService(database, notesSvc, shares.Options{Logger: logger, Events: bus})
	bg.Go(func() { sharesSvc.RunExpiry(bgCtx, shareExpiryInterval, logShareExpired(auditLog)) })
	if days := cfg.Notes.ArchiveRetentionDays; days > 0 {
		bg.Go(func() {
			notesSvc.RunArchiveRetention(bgCtx, time.Duration(days)*24*time.Hour, archiveRetentionInterval, logArchiveExpired(auditLog, days))
		})
	}
	notifySvc := notify.NewService(database, logger)
	bg.Go(func() { notifySvc.RunRetention(bgCtx, notify.Retention, notify.RetentionInterval) })
	bg.Go(func() { oauthSvc.RunSweep(bgCtx, oauthapps.SweepInterval) })
	defer func() { stopBG(); bg.Wait() }()

	spa, err := web.Handler()
	if err != nil {
		return fmt.Errorf("load frontend: %w", err)
	}

	ssoSvc, err := ssoproviders.New(ssoproviders.Config{
		DB: database, SecretKey: cfg.Auth.SecretKey, BaseURL: cfg.Server.BaseURL, Logger: logger,
		Env: cfg.Auth.SSO,
	})
	if err != nil {
		return fmt.Errorf("sso providers: %w", err)
	}
	// Env SSO providers (BEDOCU_SSO_PROVIDERS) into auth_providers; a name
	// clash stops startup. Failed OpenID discoveries retry in the background.
	if err := ssoSvc.Sync(ctx); err != nil {
		return fmt.Errorf("sso providers: %w", err)
	}
	bg.Go(func() { ssoSvc.RunDiscovery(bgCtx, ssoproviders.DiscoveryRetryInterval) })

	// TOTP second factor (v5.1.0): secrets sealed with BEDOCU_SECRET_KEY.
	totpSvc, err := totp.New(totp.Config{DB: database, SecretKey: cfg.Auth.SecretKey, BaseURL: cfg.Server.BaseURL})
	if err != nil {
		return fmt.Errorf("totp: %w", err)
	}

	// Embed providers (v9.0.0): BEDOCU_EMBEDS plus the admins' switches.
	embedsSvc, err := embedproviders.New(ctx, database, cfg.Embeds.Providers)
	if err != nil {
		return err
	}

	rbacChecker := rbac.New(database)
	// Live events (v8.0.0): one bus subscription fanned out to SSE streams.
	// Its streams end when HTTP shutdown starts (RegisterOnShutdown below),
	// so srv.Shutdown never waits on an open stream.
	liveHub := live.New(live.Options{Bus: bus, Visible: httpapi.LiveVisible(rbacChecker), Logger: logger})
	defer liveHub.Close()
	// Webhooks (v9.0.0): a bus subscriber queues deliveries in the database
	// and a sender posts them. On shutdown it runs right after the bus is
	// closed: queues what the bus still held, then stops sending.
	hooksSvc, err := webhooks.New(webhooks.Options{
		DB: database, Bus: bus, Visible: httpapi.LiveVisible(rbacChecker), SecretKey: cfg.Auth.SecretKey,
		AllowPrivate: cfg.Webhooks.AllowPrivate, Version: version, Logger: logger, OnDisabled: logWebhookDisabled(auditLog),
	})
	if err != nil {
		return err
	}
	hooksSvc.Start()
	hooks = slices.Insert(hooks, 1, shutdownHook{name: "webhooks", fn: hooksSvc.Close})
	defer func() {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
		defer cancel()
		_ = hooksSvc.Close(cctx)
	}()
	bg.Go(func() { hooksSvc.RunRetention(bgCtx, webhooks.RetentionInterval) })

	router := httpapi.NewRouter(httpapi.Deps{
		Logger: logger,
		SPA:    spa,
		Config: cfg,
		DB:     database,
		Auth:   authSvc,
		Prefs:  prefsSvc,
		Notes:  notesSvc,
		RBAC:   rbacChecker,

		Attachments: attachmentsSvc,
		Users:       usersSvc,
		Roles:       rbac.NewManager(database),
		Audit:       auditLog,
		Shares:      sharesSvc,
		Locks:       locks.New(),
		Insights:    insights.NewService(database, cfg.Defaults.ViewerInsights),
		Notify:      notifySvc,
		Emojis:      emojisSvc,
		Branding:    brandingSvc,
		Mail:        mailer,
		SSO:         ssoSvc,
		Passkeys:    newPasskeys(cfg, database, logger),
		QRLogin:     qrlogin.New(nil),
		TOTP:        totpSvc,
		Blacklist:   blacklistSvc,
		APIKeys:     apikeys.New(database, logger, nil),
		OAuthApps:   oauthSvc,
		Webhooks:    hooksSvc,
		DiskUsage: diskusage.New(diskusage.Options{
			NotesDir: cfg.Paths.Notes, DataDir: cfg.Paths.Data, SQLitePath: cfg.DBPath(), DB: database,
		}),
		Events:  bus,
		Live:    liveHub,
		Present: present.New(),
		Embeds:  embedsSvc,
		Build:   httpapi.BuildInfo{Version: version, BuildDate: buildDate},
	})

	addr := cfg.Server.Addr()
	srv := newHTTPServer(addr, router, logger)
	srv.RegisterOnShutdown(liveHub.Close)
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}
	serveErr := serveUntilDone(ctx, srv, ln, logger)
	return errors.Join(serveErr, runShutdownHooks(ctx, hooks, logger))
}

// newPasskeys is the passkey service (nil when the base URL can't serve as
// a WebAuthn RP ID). It exists while the method is off too, so users can
// still list, rename and delete their passkeys; sign-in and registration
// check the method.
func newPasskeys(cfg *config.Config, database *db.DB, logger *slog.Logger) *passkeys.Service {
	svc, err := passkeys.New(passkeys.Config{DB: database, BaseURL: cfg.Server.BaseURL, RPName: cfg.Auth.WebAuthnRPName})
	if err != nil {
		if cfg.Auth.MethodEnabled(config.MethodPasskey) {
			logger.Error("passkey sign-in unavailable", "err", err)
		}
		return nil
	}
	return svc
}

// mailMode names how mail goes out, for the startup log.
func mailMode(m config.Mail) string {
	switch {
	case m.Dev:
		return "dev (logged)"
	case m.Host != "":
		return "smtp " + m.Host
	}
	return "off"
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

// logBootstrap records the creation of the first admin (area auth).
func logBootstrap(ctx context.Context, database *db.DB, log *audit.Service, username string) {
	var uid int64
	if u, err := database.Read.GetUserByUsername(ctx, strings.TrimSpace(username)); err == nil {
		uid = u.ID
	}
	log.Log(audit.Entry{
		UserID: uid, Category: audit.CatAuth, Action: "admin_bootstrap", TargetType: "user", TargetID: audit.ID(uid),
		Meta: map[string]any{"username": strings.TrimSpace(username)},
	})
}

// logShareExpired records a public link that reached its expiry (area
// document, attributed to whoever created it).
func logShareExpired(log *audit.Service) func(shares.Expired) {
	return func(e shares.Expired) {
		uid := audit.Anonymous
		if e.CreatedBy != nil {
			uid = *e.CreatedBy
		}
		log.Log(audit.Entry{
			UserID: uid, Category: audit.CatDocument, Action: "share_expire", TargetType: "document",
			TargetID: audit.ID(e.DocumentID), Meta: map[string]any{"share_id": e.ID},
		})
	}
}

// logArchiveExpired records an archived document deleted by the retention
// job (area document, no user: the system did it).
func logArchiveExpired(log *audit.Service, days int) func(gen.GetDocumentRow) {
	return func(row gen.GetDocumentRow) {
		log.Log(audit.Entry{
			UserID: audit.Anonymous, Category: audit.CatDocument, Action: "archive_expire", TargetType: "document",
			TargetID: audit.ID(row.ID),
			Meta:     map[string]any{"title": row.Title, "project_id": row.ProjectID, "collection_id": row.CollectionID, "folder": row.Folder, "retention_days": days},
		})
	}
}

// logWebhookDisabled records a webhook that bedocu switched off itself: for
// its owner in area settings, or for an instance-wide one in area admin (no
// user). The URL may hold a token, so only its host is logged.
func logWebhookDisabled(log *audit.Service) func(webhooks.Disabled) {
	return func(e webhooks.Disabled) {
		entry := audit.Entry{
			UserID: e.Webhook.Owner, Level: audit.Warn, Category: audit.CatSettings, Action: "webhook_auto_disable",
			TargetType: "webhook", TargetID: audit.ID(e.Webhook.ID),
			Meta: map[string]any{"name": e.Webhook.Name, "host": e.Webhook.Host(), "reason": e.Reason},
		}
		if e.Webhook.Owner == webhooks.Instance {
			entry.UserID, entry.Category = audit.Anonymous, audit.CatAdmin
		}
		log.Log(entry)
	}
}
