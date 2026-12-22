package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// insufficientPrivilege is SQLSTATE 42501: what Postgres answers to a write row-level security
// rejects, and to a role changing what it does not own.
const insufficientPrivilege = "42501"

// querier is what a pool, a connection and a transaction share for reads.
type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// newStore returns a store on a fresh migrated database, connected as the app role, and the database.
func newStore(t *testing.T) (*store.Store, *testutil.DB) {
	t.Helper()
	d := testutil.NewDB(t)
	return store.New(d.App), d
}

func newID(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// randomSlug, createWorkspace and newWorkspace are testutil's workspace setup (WorkspaceSlug,
// CreateWorkspace, NewWorkspace), shared with every package that needs a workspace.
var (
	randomSlug      = testutil.WorkspaceSlug
	createWorkspace = testutil.CreateWorkspace
	newWorkspace    = testutil.NewWorkspace
)

// newEarlyWorkspace creates a workspace in a database migrated to an early version, with the columns
// workspaces had in migration 1 only, and answers its id and slug: the generated queries read and write
// today's columns, which such a database does not have yet.
func newEarlyWorkspace(t *testing.T, s *store.Store) (id uuid.UUID, slug string) {
	t.Helper()
	id, slug = newID(t), randomSlug()
	if err := execIn(t, s, id, `INSERT INTO workspaces (id, slug, name) VALUES ($1, $2, 'Workspace')`, id, slug); err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	return id, slug
}

// getWorkspace reads workspace id through a transaction scoped to it.
func getWorkspace(t *testing.T, s *store.Store, id uuid.UUID) (db.Workspace, error) {
	t.Helper()
	var w db.Workspace
	err := s.WithTenant(t.Context(), id, func(q *db.Queries, _ pgx.Tx) error {
		var qerr error
		w, qerr = q.GetWorkspace(t.Context(), id)
		return qerr
	})
	return w, err
}

// insertWorkspace creates the workspace p through a transaction scoped to p.ID.
func insertWorkspace(t *testing.T, s *store.Store, p db.CreateWorkspaceParams) error {
	t.Helper()
	return s.WithTenant(t.Context(), p.ID, func(q *db.Queries, _ pgx.Tx) error {
		_, qerr := q.CreateWorkspace(t.Context(), p)
		return qerr
	})
}

// execIn runs one statement in a transaction scoped to the workspace.
func execIn(t *testing.T, s *store.Store, workspace uuid.UUID, sql string, args ...any) error {
	t.Helper()
	return s.WithTenant(t.Context(), workspace, func(_ *db.Queries, tx pgx.Tx) error {
		_, qerr := tx.Exec(t.Context(), sql, args...)
		return qerr
	})
}

// wantCode fails the test unless err is a Postgres error with this SQLSTATE.
func wantCode(t *testing.T, err error, code, what string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != code {
		t.Errorf("%s: got %v, want SQLSTATE %s", what, err, code)
	}
}
