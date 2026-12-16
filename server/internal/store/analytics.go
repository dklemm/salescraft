package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// QueryRole is the role the query tool reads as (docs/SPEC.md §4.4, "The query role"): NOLOGIN, a
// member of no role, held to row-level security, with USAGE on the schema analytics and SELECT on its
// views only. The deployment creates it and grants it to AppRole WITH INHERIT FALSE, SET TRUE, so the
// app takes it only by SET LOCAL ROLE, inside ReadAnalytics.
const QueryRole = "crm_query"

// AnalyticsSchema is the schema of the curated views the query tool reads.
const AnalyticsSchema = "analytics"

// SessionFunctionsSQL is what a superuser runs in the CRM's database before its first migration, and
// again at every start of the deployment (idempotent; deploy/compose.yml's db-init carries the same
// text, which TestComposePreparesTheDatabase pins): the functions that change a session's state or
// reach other sessions (set_config, the advisory locks, pg_notify, setseed) are taken from PUBLIC and
// given to the app role and the database's owner only, so the query role cannot change
// app.workspace_id, app.line_scope or its role from inside a SELECT. Only a superuser may: the
// functions belong to the bootstrap superuser. Migration 28 refuses a database where the query role
// may still execute one (app_query_role_problem), and ReadAnalytics checks it again before every query.
const SessionFunctionsSQL = `DO $$
DECLARE
    f regprocedure;
    owner_name name := (SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = current_database());
BEGIN
    FOR f IN
        SELECT p.oid::regprocedure FROM pg_proc p
        WHERE p.pronamespace = 'pg_catalog'::regnamespace
          AND (p.proname IN ('set_config', 'pg_notify', 'setseed') OR p.proname ~ '^pg_(try_)?advisory_')
    LOOP
        EXECUTE format('REVOKE EXECUTE ON FUNCTION %s FROM PUBLIC', f);
        EXECUTE format('GRANT EXECUTE ON FUNCTION %s TO crm_app, %I', f, owner_name);
    END LOOP;
END
$$;`

// QueryRoleStatements are what a superuser runs once the query role exists (deploy's db-init creates
// it NOLOGIN, testutil likewise), before the first migration and again at every start of the
// deployment (each is idempotent; TestComposePreparesTheDatabase pins db-init's copy): the role's
// attributes, and its grant to the app role, which may only SET ROLE to it.
var QueryRoleStatements = []string{
	"ALTER ROLE crm_query WITH NOLOGIN NOSUPERUSER NOBYPASSRLS NOCREATEROLE NOCREATEDB NOREPLICATION",
	"GRANT crm_query TO crm_app WITH INHERIT FALSE, SET TRUE",
}

// ErrQueryRoleUnsafe is a database whose query role could step out of what the query tool allows it
// (app_query_role_problem answers why): a broken invariant of the deployment. The query tool refuses
// to run on it.
var ErrQueryRoleUnsafe = errors.New("store: the query role is not safe to read as")

// ErrNoQueryTimeout is an AnalyticsScope with a Timeout under a millisecond: the statement timeout is
// set in whole milliseconds and Postgres reads 0 as none, so ReadAnalytics refuses it rather than run
// the caller's SQL unbounded.
var ErrNoQueryTimeout = errors.New("store: the analytics scope has no timeout of at least a millisecond")

// AnalyticsScope is what ReadAnalytics reads in: the workspace, the business lines the reader may see
// (all of them, or the ones listed; none listed and not all: none), and the statement timeout.
type AnalyticsScope struct {
	Workspace uuid.UUID
	AllLines  bool
	Lines     []uuid.UUID
	Timeout   time.Duration
}

// lineScope is the value of app.line_scope for the scope: 'all', or the lines' ids separated by
// commas (” for none, which shows no line).
func (s *AnalyticsScope) lineScope() string {
	if s.AllLines {
		return "all"
	}
	ids := make([]string, len(s.Lines))
	for i, l := range s.Lines {
		ids[i] = l.String()
	}
	return strings.Join(ids, ",")
}

// AnalyticsFunc reads through the raw connection, which runs as QueryRole inside ReadAnalytics'
// transaction. Its statements go through no tracer, so the caller's SQL text never reaches a span.
type AnalyticsFunc func(ctx context.Context, conn *pgconn.PgConn) error

// ReadAnalytics runs fn on one connection of the pool, in a read-only REPEATABLE READ transaction
// scoped to the workspace (as WithTenant), with app.line_scope set to the scope's lines, the
// statement timeout, search_path analytics and, last, SET LOCAL ROLE crm_query. It first checks that
// the query role is safe (ErrQueryRoleUnsafe otherwise). The transaction is rolled back (it wrote
// nothing); then the connection is reset (session authorization, every setting, any advisory lock)
// before it goes back to the pool, and closed instead when the reset fails. A scope without a
// workspace is ErrNoWorkspace, one with a timeout under a millisecond
// ErrNoQueryTimeout.
func (s *Store) ReadAnalytics(ctx context.Context, scope *AnalyticsScope, fn AnalyticsFunc) (err error) {
	if scope.Workspace == uuid.Nil {
		return ErrNoWorkspace
	}
	if scope.Timeout < time.Millisecond { // set in whole milliseconds below, where 0 is no limit
		return ErrNoQueryTimeout
	}
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("store: acquire a connection: %w", err)
	}
	defer func() {
		// The reset runs whatever the context: the connection must not go back to the pool as the
		// query role or with anything the query left behind.
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if rerr := resetConn(rctx, conn.Conn()); rerr != nil {
			_ = conn.Hijack().Close(rctx) // the connection is discarded; a failed close leaves nothing to do
			if err == nil {
				err = rerr
			}
			return
		}
		conn.Release()
	}()
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }() // read-only: nothing to commit; a failed rollback ends with the reset
	if err := beginAnalytics(ctx, tx, scope); err != nil {
		return err
	}
	return fn(ctx, conn.Conn().PgConn())
}

// beginAnalytics sets up the transaction for the query role: workspace, lines, timeout, search path,
// the role check, then the role.
func beginAnalytics(ctx context.Context, tx pgx.Tx, scope *AnalyticsScope) error {
	timeout := fmt.Sprintf("%dms", scope.Timeout.Milliseconds())
	// set_config(..., true) is SET LOCAL with bound parameters: it ends with the transaction.
	if _, err := tx.Exec(ctx, `SELECT set_config('app.workspace_id', $1, true), set_config('app.line_scope', $2, true),
		set_config('statement_timeout', $3, true), set_config('search_path', $4, true)`,
		scope.Workspace.String(), scope.lineScope(), timeout, AnalyticsSchema); err != nil {
		return fmt.Errorf("store: set up the query: %w", err)
	}
	var problem *string
	if err := tx.QueryRow(ctx, "SELECT public.app_query_role_problem()").Scan(&problem); err != nil {
		return fmt.Errorf("store: check the query role: %w", err)
	}
	if problem != nil {
		return fmt.Errorf("%w: %s", ErrQueryRoleUnsafe, *problem)
	}
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+QueryRole); err != nil {
		return fmt.Errorf("store: take the query role: %w", err)
	}
	return nil
}

// resetConn gives the connection back its session's state: the app role, every setting at its
// default, no advisory lock. It fails when the connection is not the app role's afterwards.
func resetConn(ctx context.Context, c *pgx.Conn) error {
	for _, q := range []string{"SET SESSION AUTHORIZATION DEFAULT", "RESET ALL", "SELECT pg_advisory_unlock_all()"} {
		if _, err := c.Exec(ctx, q); err != nil {
			return fmt.Errorf("store: reset the connection: %w", err)
		}
	}
	var user string
	if err := c.QueryRow(ctx, "SELECT current_user").Scan(&user); err != nil {
		return fmt.Errorf("store: reset the connection: %w", err)
	}
	if user != AppRole {
		return fmt.Errorf("store: reset the connection: it is role %q, not %q", user, AppRole)
	}
	return nil
}
