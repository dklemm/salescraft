// Command crmd is the CRM server: HTTP API, MCP, ingest, jobs and the embedded SPA in one binary
// (docs/SPEC.md §4.2). `crmd serve` (the default) runs the server; `crmd admin ...` holds the operator
// commands.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/chaordic-io/crm/server/internal/app"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/config"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/telemetry"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// version is set at build time (-ldflags "-X main.version=...").
var version = "dev"

// stopBudget is the time from the stop signal to exit, under Docker's default 10 s between SIGTERM and
// SIGKILL: the graceful shutdown (up to app.DefaultShutdownTimeout) and then the final export of
// traces, metrics and logs share it, so the flush gets whatever the shutdown left.
const stopBudget = 9500 * time.Millisecond

// flushTimeout is what is left of stopBudget at now for a stop that began at stopped.
func flushTimeout(stopped, now time.Time) time.Duration { return stopBudget - now.Sub(stopped) }

const usage = `usage: crmd [command]

Commands:
  serve   run the server (the default)
  admin   operator commands
  help    show this help

Configuration comes from environment variables only: CRM_HTTP_ADDR, CRM_DATABASE_URL,
CRM_DATABASE_OWNER_URL, CRM_BASE_DOMAIN, CRM_SINGLE_WORKSPACE, CRM_SMTP_URL, CRM_SESSION_KEY, OTEL_EXPORTER_OTLP_ENDPOINT.
`

const adminUsage = `usage: crmd admin <command>

Commands:
  migrate   apply the pending database migrations (needs only CRM_DATABASE_OWNER_URL)
  create-workspace --slug <slug> --name <name> --owner-email <email> [--owner-name <name>]
            create a workspace and its first owner, and print the owner's one-time link to set
            their password (needs only CRM_DATABASE_URL)
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	// After the first signal the default handling is back, so a second one ends the process at once.
	context.AfterFunc(ctx, stop)
	code := run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// run is crmd without the process: arguments, environment and output are passed in; the result is the
// exit code.
func run(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	cmd := "serve"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "serve":
		if len(args) > 0 {
			_, _ = fmt.Fprintf(stderr, "crmd serve takes no arguments\n\n%s", usage)
			return 2
		}
		return serve(ctx, getenv, stdout, stderr)
	case "admin":
		return admin(ctx, args, getenv, stdout, stderr, workspace.NoSetPasswordLinks{})
	case "help", "-h", "--help":
		_, _ = fmt.Fprint(stdout, usage)
		return 0
	default:
		_, _ = fmt.Fprintf(stderr, "crmd: unknown command %q\n\n%s", cmd, usage)
		return 2
	}
}

func serve(ctx context.Context, getenv func(string) string, stdout, stderr io.Writer) int {
	cfg, err := config.Load(getenv)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "crmd: %v\n", err)
		return 1
	}
	tel, err := telemetry.Setup(ctx, cfg.OTLPEndpoint.Reveal(), version)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "crmd: %v\n", err)
		return 1
	}
	logger := slog.New(telemetry.NewHandler(stdout, slog.LevelInfo, tel.LoggerProvider))
	logger.InfoContext(ctx, "starting crmd", "version", version, "config", cfg)

	st, err := startStore(ctx, &cfg, logger, tel)
	if err != nil && ctx.Err() != nil {
		// A stop asked for while migrating or waiting for another start's migration lock: no failure.
		logger.InfoContext(ctx, "stopped before the database was ready")
		if !flush(ctx, logger, tel, time.Now()) {
			return 1
		}
		return 0
	}
	if err != nil {
		logger.ErrorContext(ctx, "database not ready", "error", err.Error())
		flush(ctx, logger, tel, time.Now())
		return 1
	}
	defer st.Close()

	stoppedAt := make(chan time.Time, 1)
	notStopped := context.AfterFunc(ctx, func() { stoppedAt <- time.Now() })

	code := 0
	ready := app.ReadinessCheck{Name: "database", Check: st.Ping}
	server := app.New(&cfg, logger, tel, ready)
	// Until sign-in exists (task foundation/05) no request is authenticated.
	server.MountCommands(command.NewLayer(st, app.Commands(), command.WithTracerProvider(tel.TracerProvider)), httpapi.Unauthenticated)
	if err := server.Run(ctx); err != nil {
		logger.ErrorContext(ctx, "server failed", "error", err.Error())
		code = 1
	}

	stopped := time.Now() // the server stopped by itself: the budget starts now
	if !notStopped() {
		stopped = <-stoppedAt
	}
	if !flush(ctx, logger, tel, stopped) {
		code = 1
	}
	return code
}

// flush exports what telemetry holds, within what is left of the stop budget; false when that fails.
func flush(ctx context.Context, logger *slog.Logger, tel *telemetry.Telemetry, stopped time.Time) bool {
	flushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), flushTimeout(stopped, time.Now()))
	defer cancel()
	if err := tel.Shutdown(flushCtx); err != nil {
		// The exporters are gone, so this line goes to stdout only.
		logger.ErrorContext(ctx, "telemetry flush failed", "error", err.Error())
		return false
	}
	return true
}

// startStore migrates the database as its owner (forward only) and connects as the app role.
func startStore(ctx context.Context, cfg *config.Config, logger *slog.Logger, tel *telemetry.Telemetry) (*store.Store, error) {
	applied, err := store.Migrate(ctx, cfg.DatabaseOwnerURL.Reveal())
	if err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	logger.InfoContext(ctx, "database migrated", "applied", applied)
	st, err := store.Open(ctx, cfg.DatabaseURL.Reveal(), tel.TracerProvider)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	return st, nil
}

// admin runs an operator command. links issues the new owner's set-password link (create-workspace).
func admin(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer, links workspace.SetPasswordLinks) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, adminUsage)
		return 2
	}
	switch args[0] {
	case "migrate":
		if len(args) > 1 {
			_, _ = fmt.Fprintf(stderr, "crmd admin migrate takes no arguments\n\n%s", adminUsage)
			return 2
		}
		ownerURL, err := config.LoadDatabaseOwnerURL(getenv)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "crmd: %v\n", err)
			return 1
		}
		applied, err := store.Migrate(ctx, ownerURL.Reveal())
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "crmd: %v\n", err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "applied %d migrations %v\n", len(applied), applied)
		return 0
	case "create-workspace":
		return createWorkspace(ctx, args[1:], getenv, stdout, stderr, links)
	default:
		_, _ = fmt.Fprintf(stderr, "crmd admin: unknown command %q\n\n%s", args[0], adminUsage)
		return 2
	}
}

// createWorkspace is `crmd admin create-workspace`: the workspace, the owner's user (unless one with
// that email exists) and the owner membership, in one transaction with one event (actor system),
// then the owner's one-time set-password link on stdout.
func createWorkspace(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer, links workspace.SetPasswordLinks) int {
	fs := flag.NewFlagSet("crmd admin create-workspace", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var in workspace.CreateInput
	fs.StringVar(&in.Slug, "slug", "", "the workspace's slug, its subdomain (required)")
	fs.StringVar(&in.Name, "name", "", "the workspace's name (required)")
	fs.StringVar(&in.OwnerEmail, "owner-email", "", "the first owner's email (required)")
	fs.StringVar(&in.OwnerName, "owner-name", "", "the first owner's name, if they are a new user")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	var missing []string
	for _, f := range []struct{ name, value string }{{"--slug", in.Slug}, {"--name", in.Name}, {"--owner-email", in.OwnerEmail}} {
		if f.value == "" {
			missing = append(missing, f.name)
		}
	}
	if len(missing) > 0 || fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "crmd admin create-workspace: %s required, and nothing else\n\n%s", strings.Join(missing, ", "), adminUsage)
		return 2
	}
	dbURL, err := config.LoadDatabaseURL(getenv)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "crmd: %v\n", err)
		return 1
	}
	st, err := store.Open(ctx, dbURL.Reveal(), tracenoop.NewTracerProvider())
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "crmd: %v\n", err)
		return 1
	}
	defer st.Close()
	out, err := workspace.Create(ctx, st, links, in)
	if expected, ok := errors.AsType[*command.Error](err); ok {
		_, _ = fmt.Fprintf(stderr, "crmd: %v\n", expected)
		return 1
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "crmd: %v\n", err)
		return 1
	}
	printCreated(stdout, &out)
	return 0
}

// printCreated reports a created workspace. The set-password link is a secret for the owner alone.
func printCreated(w io.Writer, out *workspace.CreateOutput) {
	owner := "existing user"
	if out.NewUser {
		owner = "new user"
	}
	_, _ = fmt.Fprintf(w, "created workspace %s (%q), id %s\nowner: %s (%s), membership %s\n",
		out.Workspace.Slug, out.Workspace.Name, out.Workspace.ID, out.Owner.Email, owner, out.Membership.ID)
	switch {
	case out.SetPasswordLink != "":
		_, _ = fmt.Fprintf(w, "one-time link for the owner to set their password (give it to them only):\n%s\n", out.SetPasswordLink)
	case out.Owner.HasPassword:
		_, _ = fmt.Fprintln(w, "the owner signs in with the password they already have")
	default:
		_, _ = fmt.Fprintln(w, "no set-password link was issued: this build has no password sign-in yet")
	}
}
