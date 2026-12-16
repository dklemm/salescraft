// Package store is the server's database access: the connection pool as the app role, the embedded
// migrations, and the one way into the data, the tenant transaction helper (docs/SPEC.md §4.4).
//
// Tenant isolation rests on Postgres row-level security, not on the queries: every tenant table has
// the policy tenant_isolation on app_current_workspace(), which WithTenant sets for its transaction.
// The app connects as crm_app, which is neither a superuser, nor exempt from row-level security, nor
// the owner of any table, nor a member of a role that is any of these.
package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/exaring/otelpgx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace"

	"github.com/chaordic-io/crm/server/internal/store/db"
)

// AppRole is the database role the app connects as.
const AppRole = "crm_app"

// ErrNoWorkspace is returned by WithTenant when it is called without a workspace.
var ErrNoWorkspace = errors.New("store: no workspace given")

// Store is the app's access to the database, connected as AppRole.
type Store struct {
	pool *pgxpool.Pool
}

// DefaultMaxConns is the size of the pool Open makes when the database URL names none
// (pool_max_conns): a known number, of which the query tool takes a share (analysis.Reader), well
// within Postgres's default max_connections of 100.
const DefaultMaxConns = 16

// Open connects to the database at url (credentials of AppRole), traced through tp, and verifies that
// the role is one row-level security applies to. The pool has DefaultMaxConns connections unless the
// URL's pool_max_conns says otherwise. The caller closes the store.
func Open(ctx context.Context, url string, tp trace.TracerProvider) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		// The parse error can quote the URL, password included.
		return nil, errors.New("store: the database URL is not a valid connection string")
	}
	if !strings.Contains(url, "pool_max_conns") {
		cfg.MaxConns = DefaultMaxConns
	}
	cfg.ConnConfig.Tracer = otelpgx.NewTracer(otelpgx.WithTracerProvider(tp), otelpgx.WithDisableConnectionDetailsInAttributes())
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("store: open pool: %w", err)
	}
	s := &Store{pool: pool}
	if err := s.checkRole(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return s, nil
}

// New wraps a pool that is already connected as AppRole.
func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// MaxConns is the most connections the pool opens; 0 for no store (the contract's generator defines
// the API without a database).
func (s *Store) MaxConns() int {
	if s == nil || s.pool == nil {
		return 0
	}
	return int(s.pool.Config().MaxConns)
}

// Close closes the pool.
func (s *Store) Close() { s.pool.Close() }

// Ping reports whether the database answers; it is crmd's readiness check.
func (s *Store) Ping(ctx context.Context) error {
	if err := s.pool.Ping(ctx); err != nil {
		return fmt.Errorf("store: ping: %w", err)
	}
	return nil
}

// checkRole refuses a connection whose role would not be held to row-level security: another role than
// AppRole, or one that heldToRLS refuses.
func (s *Store) checkRole(ctx context.Context) error {
	var user string
	if err := s.pool.QueryRow(ctx, "SELECT current_user").Scan(&user); err != nil {
		return fmt.Errorf("store: check the database role: %w", err)
	}
	if user != AppRole {
		return fmt.Errorf("store: connected as role %q, want %q", user, AppRole)
	}
	return heldToRLS(ctx, s.pool, user)
}

// heldToRLS refuses a role that is, or is a member of, a superuser or a role with BYPASSRLS, or that is a
// member of the owner of a table in this database (pg_has_role MEMBER: direct or through other roles,
// whatever its INHERIT and SET options, and including the role itself). Any of these could step around
// row-level security: SET ROLE to the bypassing role, or to the owner and then disable it.
func heldToRLS(ctx context.Context, pool *pgxpool.Pool, role string) error {
	var bypass, ownsTables bool
	err := pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT FROM pg_roles m WHERE pg_has_role(r.oid, m.oid, 'MEMBER') AND (m.rolsuper OR m.rolbypassrls)),
		       EXISTS (SELECT FROM pg_class c WHERE c.relkind IN ('r', 'p') AND pg_has_role(r.oid, c.relowner, 'MEMBER'))
		FROM pg_roles r WHERE r.rolname = $1`, role).Scan(&bypass, &ownsTables)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("store: role %q does not exist", role)
	case err != nil:
		return fmt.Errorf("store: check the database role: %w", err)
	case bypass:
		return fmt.Errorf("store: role %q is or is a member of a superuser or a role that bypasses row-level security", role)
	case ownsTables:
		return fmt.Errorf("store: role %q owns tables or is a member of their owner, so it could disable row-level security", role)
	}
	return nil
}

// TxFunc is the work done in a transaction: the generated queries and the transaction itself, for the
// few statements sqlc cannot express. Its error rolls the transaction back.
type TxFunc func(q *db.Queries, tx pgx.Tx) error

// WithTenant runs fn in one transaction scoped to the workspace: it sets app.workspace_id for the
// transaction only (SET LOCAL), so row-level security shows fn that workspace's rows and accepts only
// rows of it. It commits when fn returns nil and rolls back otherwise. All access to tenant tables goes
// through here (CLAUDE.md "Tenancy").
func (s *Store) WithTenant(ctx context.Context, workspaceID uuid.UUID, fn TxFunc) error {
	if workspaceID == uuid.Nil {
		return ErrNoWorkspace
	}
	return s.inTx(ctx, workspaceID.String(), fn)
}

// WithGlobal runs fn in one transaction without a workspace, for the few global tables (users, the
// session lookup). Row-level security then shows no row of any tenant table and accepts no write to
// one, so it cannot reach tenant data.
func (s *Store) WithGlobal(ctx context.Context, fn TxFunc) error {
	return s.inTx(ctx, "", fn)
}

// ReadTenant runs fn as WithTenant does, in a read-only transaction at REPEATABLE READ: every
// statement in it sees the same snapshot, so a read made of several queries (a report's rows, totals and
// names) agrees with itself, and nothing in it can write. Postgres refuses a write in it (25006).
func (s *Store) ReadTenant(ctx context.Context, workspaceID uuid.UUID, fn TxFunc) error {
	if workspaceID == uuid.Nil {
		return ErrNoWorkspace
	}
	return s.inTxWith(ctx, &pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, workspaceID.String(), fn)
}

func (s *Store) inTx(ctx context.Context, workspace string, fn TxFunc) error {
	return s.inTxWith(ctx, &pgx.TxOptions{}, workspace, fn)
}

func (s *Store) inTxWith(ctx context.Context, opts *pgx.TxOptions, workspace string, fn TxFunc) error {
	err := pgx.BeginTxFunc(ctx, s.pool, *opts, func(tx pgx.Tx) error {
		// set_config(..., true) is SET LOCAL with a bound parameter: it ends with the transaction.
		if _, err := tx.Exec(ctx, "SELECT set_config('app.workspace_id', $1, true)", workspace); err != nil {
			return fmt.Errorf("store: set the workspace: %w", err)
		}
		return fn(db.New(tx), tx)
	})
	if err != nil {
		return fmt.Errorf("store: transaction: %w", err)
	}
	return nil
}
