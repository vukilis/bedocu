package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/config"
)

// runResetAdmin is the admin recovery path (see AGENTS.md "Admin bootstrap").
// It sets a new password for the user, re-enables the account, ensures the
// admin role and revokes all of the user's sessions; a missing user is
// created as admin. It works on the database directly, with or without the
// server running (SQLite WAL + busy_timeout handle the concurrency).
//
// The password is never taken from a flag (it would leak into the process
// list and shell history): it comes from BEDOCU_ADMIN_PASSWORD or, with
// -password-stdin, from the first line of stdin.
func runResetAdmin(ctx context.Context, args []string, stdout io.Writer, logger *slog.Logger) error {
	return resetAdmin(ctx, args, os.Stdin, stdout, config.EnvLookup(os.Environ()), logger)
}

func resetAdmin(ctx context.Context, args []string, stdin io.Reader, stdout io.Writer, lookup config.LookupFunc, _ *slog.Logger) error {
	env := func(k string) string { v, _ := lookup(k); return v }

	fs := flag.NewFlagSet("reset-admin", flag.ContinueOnError)
	fs.SetOutput(stdout)
	username := fs.String("username", env("BEDOCU_ADMIN_USERNAME"), "admin username (default $BEDOCU_ADMIN_USERNAME)")
	email := fs.String("email", env("BEDOCU_ADMIN_EMAIL"), "email, used only when the user is created (default $BEDOCU_ADMIN_EMAIL)")
	fromStdin := fs.Bool("password-stdin", false, "read the new password from the first line of stdin instead of $BEDOCU_ADMIN_PASSWORD")
	fs.Usage = func() {
		fmt.Fprint(stdout, "Usage: bedocu reset-admin [-username NAME] [-email EMAIL] [-password-stdin]\n\n"+
			"Resets the password of NAME (from $BEDOCU_ADMIN_PASSWORD or stdin), re-enables the account,\n"+
			"grants the admin role, turns its two-factor authentication off and revokes all its sessions. Creates the user if it does not exist.\n\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return fmt.Errorf("%w: %w", errUsage, err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("%w: unexpected arguments %q", errUsage, fs.Args())
	}
	if strings.TrimSpace(*username) == "" {
		return fmt.Errorf("%w: set -username or BEDOCU_ADMIN_USERNAME", errUsage)
	}

	password := env("BEDOCU_ADMIN_PASSWORD")
	if *fromStdin {
		line, err := bufio.NewReader(io.LimitReader(stdin, auth.MaxPasswordBytes+2)).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("read password from stdin: %w", err)
		}
		password = strings.TrimRight(line, "\r\n")
	}
	if password == "" {
		return fmt.Errorf("%w: set BEDOCU_ADMIN_PASSWORD or use -password-stdin", errUsage)
	}

	// The admin env vars are handled here; hide them from config.Load so its
	// bootstrap checks don't reject e.g. a -username without BEDOCU_ADMIN_USERNAME.
	cfg, err := config.Load(func(k string) (string, bool) {
		if strings.HasPrefix(k, "BEDOCU_ADMIN_") {
			return "", false
		}
		return lookup(k)
	})
	if err != nil {
		return err
	}
	database, err := openDatabase(ctx, cfg, nil)
	if err != nil {
		return err
	}
	defer func() { _ = database.Close() }()

	res, err := auth.ResetAdmin(ctx, database, auth.NewHasher(auth.DefaultArgon2Params),
		auth.AdminCredentials{Username: *username, Password: password, Email: *email},
		cfg.Auth.PasswordMinLength)
	if err != nil {
		return err
	}
	action := "reset_admin"
	if res.Created {
		action = "reset_admin_create"
	}
	// Synchronous: the CLI has no background audit writer. A failure here
	// must not hide that the reset itself worked.
	if err := audit.Insert(ctx, database, audit.Entry{
		UserID: res.UserID, Category: audit.CatAuth, Action: action, TargetType: "user", TargetID: audit.ID(res.UserID),
		Meta: map[string]any{"username": strings.TrimSpace(*username), "revoked_sessions": res.RevokedSessions, "totp_reset": res.TOTPReset, "via": "cli"},
	}); err != nil {
		fmt.Fprintf(stdout, "warning: could not write the audit log entry: %v\n", err)
	}
	if res.Created {
		fmt.Fprintf(stdout, "created admin user %q (id %d)\n", strings.TrimSpace(*username), res.UserID)
	} else {
		totpNote := ""
		if res.TOTPReset {
			totpNote = ", two-factor authentication turned off"
		}
		fmt.Fprintf(stdout, "reset admin user %q (id %d): password updated, account enabled, admin role ensured, %d session(s) revoked%s\n",
			strings.TrimSpace(*username), res.UserID, res.RevokedSessions, totpNote)
	}
	return nil
}
