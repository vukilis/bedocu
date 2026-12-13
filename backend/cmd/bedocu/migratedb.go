package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"text/tabwriter"
	"time"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/dbcopy"
	"github.com/vukilis/bedocu/internal/notes"
)

// runMigrateDB copies the SQLite instance into the configured PostgreSQL or
// MariaDB database (see AGENTS.md "Switching engines" and DOCUMENTATION.md
// "Switch the database"). bedocu must not be running.
func runMigrateDB(ctx context.Context, args []string, stdout io.Writer, logger *slog.Logger) error {
	return migrateDB(ctx, args, stdout, config.EnvLookup(os.Environ()), logger)
}

func migrateDB(ctx context.Context, args []string, stdout io.Writer, lookup config.LookupFunc, logger *slog.Logger) error {
	flags := flag.NewFlagSet("migrate-db", flag.ContinueOnError)
	flags.SetOutput(stdout)
	from := flags.String("from", "sqlite", "source engine (only sqlite)")
	to := flags.String("to", "", "target engine: postgres or mariadb (must match BEDOCU_DB_DRIVER)")
	flags.Usage = func() {
		fmt.Fprint(stdout, "Usage: bedocu migrate-db --from sqlite --to postgres|mariadb\n\n"+
			"Copies the SQLite database (<data>/bedocu.db) into the database configured with\n"+
			"BEDOCU_DB_* (which must be empty), in one transaction, then rebuilds the search\n"+
			"index from notes/. Stop bedocu first. notes/ and data/ stay as they are.\n\n")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return fmt.Errorf("%w: %w", errUsage, err)
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("%w: unexpected arguments %q", errUsage, flags.Args())
	}
	if *from != string(db.EngineSQLite) {
		return fmt.Errorf("%w: --from must be sqlite", errUsage)
	}
	if *to != string(db.EnginePostgres) && *to != string(db.EngineMariaDB) {
		return fmt.Errorf("%w: --to must be postgres or mariadb", errUsage)
	}

	cfg, err := config.Load(lookup)
	if err != nil {
		return err
	}
	if cfg.Database.Driver != *to {
		return fmt.Errorf("%w: --to is %s but the configured database driver is %q; set BEDOCU_DB_DRIVER=%s and the other BEDOCU_DB_* settings of the target",
			errUsage, *to, cfg.Database.Driver, *to)
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	// Source: the SQLite file. db.Open would create a missing one, so check
	// first. Opening it runs pending SQLite migrations, so the copy starts
	// from the current schema.
	srcPath := cfg.DBPath()
	if fi, err := os.Stat(srcPath); err != nil || !fi.Mode().IsRegular() {
		if err == nil || errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("no SQLite database at %s (check paths.data in config.yaml)", srcPath)
		}
		return fmt.Errorf("source database %s: %w", srcPath, err)
	}
	src, err := db.Open(ctx, db.Options{Engine: db.EngineSQLite, Path: srcPath, Logger: logger})
	if err != nil {
		return fmt.Errorf("open sqlite database %s: %w", srcPath, err)
	}
	defer func() { _ = src.Close() }()

	dst, err := openDatabase(ctx, cfg, logger)
	if err != nil {
		return err
	}
	defer func() { _ = dst.Close() }()

	start := time.Now()
	res, err := dbcopy.Copy(ctx, src, dst)
	if err != nil {
		return fmt.Errorf("copy to %s: %w (nothing was written)", *to, err)
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', tabwriter.AlignRight)
	for _, t := range res.Tables {
		fmt.Fprintf(tw, "%s\t%d\t\n", t.Name, t.Rows)
	}
	_ = tw.Flush()
	fmt.Fprintf(stdout, "copied %d rows in %d tables from %s to %s %s at %s (%s)\n",
		res.Rows(), len(res.Tables), srcPath, *to, cfg.Database.Name, cfg.Database.Addr(),
		time.Since(start).Round(time.Millisecond))

	// The search index is rebuilt from the files by the startup reconcile.
	store, err := notes.OpenStore(cfg.Paths.Notes)
	if err != nil {
		return fmt.Errorf("the rows are copied, but the search index was not built (bedocu builds it on start): open notes directory %s: %w", cfg.Paths.Notes, err)
	}
	defer func() { _ = store.Close() }()
	svc := notes.NewService(dst, store, notes.Options{
		VersionInterval:   cfg.Notes.VersionInterval,
		MaxVersionsPerDoc: cfg.Notes.MaxVersionsPerDoc,
		MaxContentBytes:   cfg.Notes.MaxDocumentBytes(),
		Logger:            logger,
	})
	st, err := svc.Reconcile(ctx)
	if err != nil {
		return fmt.Errorf("the rows are copied, but the search index was not built (bedocu builds it on start): %w", err)
	}
	fmt.Fprintf(stdout, "search index: %d notes indexed\n", st.SearchIndexed)

	// Synchronous like reset-admin: the CLI has no background audit writer.
	if err := audit.Insert(ctx, dst, audit.Entry{
		UserID: audit.Anonymous, Category: audit.CatAdmin, Action: "migrate_db",
		Meta: map[string]any{"from": *from, "to": *to, "tables": len(res.Tables), "rows": res.Rows(), "via": "cli"},
	}); err != nil {
		fmt.Fprintf(stdout, "warning: could not write the audit log entry: %v\n", err)
	}
	fmt.Fprintf(stdout, "done: set BEDOCU_DB_DRIVER=%s for bedocu serve; %s is no longer used\n", *to, srcPath)
	return nil
}
