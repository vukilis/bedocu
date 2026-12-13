// Command bedocu is the bedocu server and its maintenance subcommands.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
)

const usage = `Usage: bedocu <command> [flags]

Commands:
  serve         start the HTTP server
  healthcheck   probe GET /healthz on the local server (for container health checks)
  reset-admin   reset or recreate the admin account
  migrate-db    copy the SQLite database to PostgreSQL or MariaDB
  version       print version and build date
  help          show this help
`

// Set at build time: -ldflags "-X main.version=... -X main.buildDate=..."
// (see justfile `build` and the Dockerfile).
var (
	version   = "dev"
	buildDate = "unknown"
)

// errUsage marks command-line mistakes; main exits with status 2 for them.
var errUsage = errors.New("usage error")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	if err != nil {
		fmt.Fprintf(os.Stderr, "bedocu: %v\n", err)
		if errors.Is(err, errUsage) {
			os.Exit(2)
		}
		os.Exit(1)
	}
}

// run dispatches to a subcommand. ctx is cancelled on SIGINT/SIGTERM.
// Logs (JSON) go to stderr; stdout is reserved for command output.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return fmt.Errorf("%w: missing command", errUsage)
	}
	logger := newLogger(stderr)

	cmd, rest := args[0], args[1:]
	switch cmd {
	case "serve":
		return runServe(ctx, rest, logger)
	case "healthcheck":
		return runHealthcheck(ctx, rest, stdout)
	case "reset-admin":
		return runResetAdmin(ctx, rest, stdout, logger)
	case "migrate-db":
		return runMigrateDB(ctx, rest, stdout, logger)
	case "version", "--version":
		fmt.Fprintf(stdout, "bedocu %s (built %s)\n", version, buildDate)
		return nil
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return nil
	default:
		fmt.Fprint(stderr, usage)
		return fmt.Errorf("%w: unknown command %q", errUsage, cmd)
	}
}

func newLogger(w io.Writer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: slog.LevelInfo}))
}
