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
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/chaordic-io/crm/server/internal/app"
	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/config"
	"github.com/chaordic-io/crm/server/internal/ingest"
	"github.com/chaordic-io/crm/server/internal/oidc"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/telemetry"
	"github.com/chaordic-io/crm/server/internal/webui"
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
CRM_DATABASE_OWNER_URL, CRM_BASE_DOMAIN, CRM_SINGLE_WORKSPACE, CRM_PUBLIC_URL, CRM_SMTP_URL,
CRM_SESSION_KEY, CRM_INGEST_KEY, CRM_QUERY_TOOL, CRM_OIDC_PRIVATE_ISSUERS,
OTEL_EXPORTER_OTLP_ENDPOINT.
`

const adminUsage = `usage: crmd admin <command>

Commands:
  migrate   apply the pending database migrations (needs only CRM_DATABASE_OWNER_URL; with
            CRM_QUERY_TOOL=off, for a server without the query tool)
  create-workspace --slug <slug> --name <name> --owner-email <email> [--owner-name <name>]
            create a workspace and its first owner, and print the owner's one-time link to set
            their password (needs CRM_DATABASE_URL, and CRM_BASE_DOMAIN or CRM_SINGLE_WORKSPACE
            with CRM_PUBLIC_URL for the link)
  seed-demo --slug <slug> [--seed <n>]
            fill a workspace without CRM data with fictional demo data, dated over the last 120
            days; the same seed gives the same data (needs CRM_DATABASE_URL)
  sign-in-mode --workspace <slug> password|oidc
            switch how a workspace signs in: back to passwords when its provider breaks, or to its
            provider (which must be set up; ends every password session) (needs CRM_DATABASE_URL)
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
		return admin(ctx, args, getenv, stdout, stderr, nil)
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
	authSvc, err := newAuth(ctx, &cfg, st, logger, tel, stdout)
	if err != nil {
		logger.ErrorContext(ctx, "email not ready", "error", err.Error())
		flush(ctx, logger, tel, time.Now())
		return 1
	}
	// Product ingest is on only with CRM_INGEST_KEY (docs/SPEC.md §3.10); nil secrets leave it off.
	var ingestSecrets *ingest.Secrets
	if cfg.IngestKey.IsSet() {
		ingestSecrets = ingest.NewSecrets(cfg.IngestKey.Bytes())
	}
	withIngest := app.WithIngest(st, ingestSecrets)
	crmOpts := []app.Option{withIngest}
	if cfg.QueryToolOff {
		crmOpts = append(crmOpts, app.WithoutQueryTool())
	}
	server.MountCRM(st, authSvc, crmOpts...)
	web := webui.Embedded(http.HandlerFunc(app.NotFound))
	warnWebUI(ctx, logger, web)
	server.MountWebUI(web)
	if err := server.Run(ctx); err != nil {
		logger.ErrorContext(ctx, "server failed", "error", err.Error())
		code = 1
	}

	stopped := time.Now() // the server stopped by itself: the budget starts now
	if !notStopped() {
		stopped = <-stoppedAt
	}
	waitForEmails(ctx, logger, authSvc, stopped)
	if !flush(ctx, logger, tel, stopped) {
		code = 1
	}
	return code
}

// warnWebUI warns once at start when the binary cannot serve the web app (docs/SPEC.md R-4.2.2),
// naming the cause: a build whose index page is unusable, or no build at all.
func warnWebUI(ctx context.Context, logger *slog.Logger, web *webui.Handler) {
	if err := web.Unusable(); err != nil {
		logger.WarnContext(ctx, "the web app built into this binary is unusable: fix web/index.html, run make build-web, then build crmd", "cause", err.Error())
		return
	}
	if !web.Built() {
		logger.WarnContext(ctx, "the web app is not built into this binary: run make build-web before building crmd")
	}
}

// newAuth is sign-in: sessions signed with the session key, links to the workspaces' origins, and
// email over SMTP, or written to stdout when CRM_SMTP_URL is unset.
func newAuth(ctx context.Context, cfg *config.Config, st *store.Store, logger *slog.Logger, tel *telemetry.Telemetry, stdout io.Writer) (*auth.Service, error) {
	origins := auth.Origins(cfg.LinkOrigin())
	if err := origins.Validate(); err != nil {
		return nil, fmt.Errorf("links: %w", err)
	}
	mailer, err := auth.NewMailer(ctx, cfg.SMTPURL.Reveal(), origins.DefaultFrom(), stdout, logger)
	if err != nil {
		return nil, fmt.Errorf("email: %w", err)
	}
	return auth.New(&auth.Config{
		Store: st, Origins: origins, Mailer: mailer, SessionKey: cfg.SessionKey.Bytes(),
		Logger: logger, TracerProvider: tel.TracerProvider,
	}), nil
}

// flushReserve is the part of the stop budget kept for the telemetry flush: the emails still being sent
// in the background get what the graceful shutdown left, less this.
const flushReserve = time.Second

// emailSender sends emails in the background (auth.Service: password-reset links).
type emailSender interface {
	WaitContext(ctx context.Context) bool
}

// waitForEmails waits for the emails still being sent in the background, before the store closes and
// telemetry is flushed, within the stop budget less flushReserve. Emails still unsent then are lost: a
// real failure, logged at error level so that it is exported with the flush.
func waitForEmails(ctx context.Context, logger *slog.Logger, sender emailSender, stopped time.Time) {
	waitCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), flushTimeout(stopped, time.Now())-flushReserve)
	defer cancel()
	if !sender.WaitContext(waitCtx) {
		logger.ErrorContext(ctx, "emails still being sent at shutdown were abandoned")
	}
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
	applied, err := store.Migrate(ctx, cfg.DatabaseOwnerURL.Reveal(), migrateOptions(cfg.QueryToolOff)...)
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

// migrateOptions are Migrate's options for the configuration: without the query tool
// (CRM_QUERY_TOOL=off), a database whose query role is not safe is migrated all the same.
func migrateOptions(queryToolOff bool) []store.MigrateOption {
	if queryToolOff {
		return []store.MigrateOption{store.WithoutQueryTool()}
	}
	return nil
}

// admin runs an operator command. links issues the new owner's set-password link (create-workspace);
// nil means the auth package's, to the origin the environment configures.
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
		queryToolOff, err := config.LoadQueryToolOff(getenv)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "crmd: %v\n", err)
			return 1
		}
		applied, err := store.Migrate(ctx, ownerURL.Reveal(), migrateOptions(queryToolOff)...)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "crmd: %v\n", err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "applied %d migrations %v\n", len(applied), applied)
		return 0
	case "create-workspace":
		return createWorkspace(ctx, args[1:], getenv, stdout, stderr, links)
	case "seed-demo":
		return seedDemo(ctx, args[1:], getenv, stdout, stderr)
	case "sign-in-mode":
		return signInMode(ctx, args[1:], getenv, stdout, stderr)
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
	if single := getenv(config.EnvSingleWorkspace); single != "" && in.Slug != single {
		// Every request goes to the single workspace (R-4.5.9): another one could never be reached,
		// nor its owner's set-password link used.
		_, _ = fmt.Fprintf(stderr, "crmd: --slug must be %s (%s) in self-hosting mode\n", config.EnvSingleWorkspace, single)
		return 1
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
	if links == nil {
		if links, err = authLinks(getenv, st); err != nil {
			_, _ = fmt.Fprintf(stderr, "crmd: %v\n", err)
			return 1
		}
	}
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

// authLinks issues set-password links to the origin the environment configures (config.LoadLinkOrigin,
// which applies checkMode, stricter than Origins.Validate).
func authLinks(getenv func(string) string, st *store.Store) (workspace.SetPasswordLinks, error) {
	origin, err := config.LoadLinkOrigin(getenv)
	if err != nil {
		return nil, err //nolint:wrapcheck // a configuration error, reported as it is
	}
	return auth.New(&auth.Config{Store: st, Origins: auth.Origins(origin)}), nil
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
		_, _ = fmt.Fprintln(w, "no set-password link was issued")
	}
}

// signInMode is `crmd admin sign-in-mode`: workspace.set_sign_in_mode run as crmd itself (actor system,
// one event), the operator's way back to passwords when a workspace's provider breaks (docs/SPEC.md
// R-4.5.33).
func signInMode(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("crmd admin sign-in-mode", flag.ContinueOnError)
	fs.SetOutput(stderr)
	slug := fs.String("workspace", "", "the workspace's slug (required)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *slug == "" || fs.NArg() != 1 || (fs.Arg(0) != oidc.ModePassword && fs.Arg(0) != oidc.ModeOIDC) {
		_, _ = fmt.Fprintf(stderr, "crmd admin sign-in-mode: --workspace and one mode, password or oidc, required, and nothing else\n\n%s", adminUsage)
		return 2
	}
	mode := fs.Arg(0)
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
	id, err := workspaceBySlug(ctx, st, *slug)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "crmd: %v\n", err)
		return 1
	}
	out, err := oidc.SwitchMode(ctx, st, id, mode)
	if expected, ok := errors.AsType[*command.Error](err); ok {
		_, _ = fmt.Fprintf(stderr, "crmd: %v\n", expected)
		return 1
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "crmd: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "workspace %s signs in with %s now\n", *slug, describeMode(out.Mode))
	_, _ = fmt.Fprintf(stdout, "password sessions ended: %d\n", out.EndedSessions) // R-4.5.33: 0 too
	return 0
}

// describeMode is the mode as the operator reads it.
func describeMode(mode string) string {
	if mode == oidc.ModeOIDC {
		return "its OpenID Connect provider (oidc)"
	}
	return "passwords (password)"
}
