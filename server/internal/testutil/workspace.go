package testutil

import (
	"context"
	"crypto/rand"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// WorkspaceSlug is a valid workspace slug, unique for the test run.
func WorkspaceSlug() string { return "ws-" + strings.ToLower(rand.Text()[:12]) }

// CreateWorkspace inserts a workspace with id and a fresh slug through q: the transaction must be
// scoped to id.
func CreateWorkspace(ctx context.Context, q *db.Queries, id uuid.UUID) error {
	if _, err := q.CreateWorkspace(ctx, db.CreateWorkspaceParams{ID: id, Slug: WorkspaceSlug(), Name: "Workspace", DefaultLocale: "en-US"}); err != nil {
		return fmt.Errorf("create workspace %s: %w", id, err)
	}
	return nil
}

// NewWorkspace creates a workspace through a transaction scoped to it and returns its id: the setup of
// every test that needs tenant data.
func NewWorkspace(tb testing.TB, st *store.Store) uuid.UUID {
	tb.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		tb.Fatalf("workspace id: %v", err)
	}
	err = st.WithTenant(tb.Context(), id, func(q *db.Queries, _ pgx.Tx) error { return CreateWorkspace(tb.Context(), q, id) })
	if err != nil {
		tb.Fatalf("create workspace: %v", err)
	}
	return id
}
