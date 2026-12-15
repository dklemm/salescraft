package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/chaordic-io/crm/server/internal/app"
	"github.com/chaordic-io/crm/server/internal/config"
	"github.com/chaordic-io/crm/server/internal/demo"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/telemetry"
)

// defaultDemoSeed is the seed of `crmd admin seed-demo` without --seed.
const defaultDemoSeed = 1

// seedDemo is `crmd admin seed-demo` (docs/SPEC.md §4.6, "Demo data"): the demo plan for the seed,
// dated back from now, run in the workspace through the command layer as crmd itself. It logs one info
// line with the counts (JSON, on stdout) and prints a summary.
func seedDemo(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("crmd admin seed-demo", flag.ContinueOnError)
	fs.SetOutput(stderr)
	slug := fs.String("slug", "", "the workspace's slug (required)")
	seed := fs.Int64("seed", defaultDemoSeed, "the seed: the same one gives the same data")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *slug == "" || fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "crmd admin seed-demo: --slug required, and nothing else\n\n%s", adminUsage)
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
	id, err := workspaceBySlug(ctx, st, *slug)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "crmd: %v\n", err)
		return 1
	}
	logger := slog.New(telemetry.NewHandler(stdout, slog.LevelInfo, nil))
	plan := demo.New(*seed, time.Now())
	counts, err := demo.Seed(ctx, &demo.Config{Store: st, Registry: app.Commands(nil), Logger: logger}, id, &plan)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "crmd: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "seeded workspace %s (seed %d): %d business lines, %d organisations, %d people, %d deals (%d won, %d lost), %d activities, %d notes\n",
		*slug, *seed, counts.Lines, counts.Organisations, counts.People, counts.Deals, counts.Won, counts.Lost, counts.Activities, counts.Notes)
	return 0
}

// errNoWorkspace: no workspace has the slug.
var errNoWorkspace = errors.New("no workspace has this slug")

// workspaceBySlug is the id of the workspace with the slug, from the workspace directory.
func workspaceBySlug(ctx context.Context, st *store.Store, slug string) (uuid.UUID, error) {
	var id uuid.UUID
	err := st.WithGlobal(ctx, func(q *db.Queries, _ pgx.Tx) error {
		var err error
		id, err = q.GetWorkspaceIDBySlug(ctx, slug)
		return err //nolint:wrapcheck // wrapped below
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return uuid.Nil, fmt.Errorf("%w: %q", errNoWorkspace, slug)
	case err != nil:
		return uuid.Nil, fmt.Errorf("find the workspace: %w", err)
	}
	return id, nil
}
