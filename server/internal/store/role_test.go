package store_test

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/migrations"
)

const (
	refusalExempt = "bypasses row-level security"
	refusalOwner  = "could disable row-level security"
)

// A role is held to row-level security only when neither it nor any role it belongs to (directly or
// not, whatever the grant's options) is a superuser, bypasses row-level security, or owns a table.
// Each case uses roles of its own, so the app role every other test connects as is left alone.
func TestHeldToRLSRefusesRolesThatCanStepAroundIt(t *testing.T) {
	ident := func(name string) string { return pgx.Identifier{name}.Sanitize() }
	tests := map[string]struct {
		setup func(t *testing.T, d *testutil.DB, su func(string)) string
		want  string // the refusal; empty for none
	}{
		"plain role": {
			setup: func(t *testing.T, d *testutil.DB, _ func(string)) string {
				t.Helper()
				return d.NewRole(t, "")
			},
		},
		"superuser": {
			setup: func(t *testing.T, d *testutil.DB, _ func(string)) string {
				t.Helper()
				return d.NewRole(t, "SUPERUSER")
			},
			want: refusalExempt,
		},
		"BYPASSRLS": {
			setup: func(t *testing.T, d *testutil.DB, _ func(string)) string {
				t.Helper()
				return d.NewRole(t, "BYPASSRLS")
			},
			want: refusalExempt,
		},
		"member of a BYPASSRLS role without inheriting": {
			setup: func(t *testing.T, d *testutil.DB, su func(string)) string {
				t.Helper()
				r, b := d.NewRole(t, ""), d.NewRole(t, "BYPASSRLS")
				su("GRANT " + ident(b) + " TO " + ident(r) + " WITH INHERIT FALSE")
				return r
			},
			want: refusalExempt,
		},
		"member of a superuser through another role": {
			setup: func(t *testing.T, d *testutil.DB, su func(string)) string {
				t.Helper()
				r, mid, s := d.NewRole(t, ""), d.NewRole(t, ""), d.NewRole(t, "SUPERUSER")
				su("GRANT " + ident(s) + " TO " + ident(mid))
				su("GRANT " + ident(mid) + " TO " + ident(r))
				return r
			},
			want: refusalExempt,
		},
		"owner of a table": {
			setup: func(t *testing.T, d *testutil.DB, su func(string)) string {
				t.Helper()
				r := d.NewRole(t, "")
				su("ALTER TABLE workspaces OWNER TO " + ident(r))
				return r
			},
			want: refusalOwner,
		},
		"member of a table's owner": {
			setup: func(t *testing.T, d *testutil.DB, su func(string)) string {
				t.Helper()
				r, o := d.NewRole(t, ""), d.NewRole(t, "")
				su("GRANT " + ident(o) + " TO " + ident(r) + " WITH INHERIT FALSE, SET TRUE")
				su("ALTER TABLE workspaces OWNER TO " + ident(o))
				return r
			},
			want: refusalOwner,
		},
		"no such role": {
			setup: func(*testing.T, *testutil.DB, func(string)) string { return "t_role_missing" },
			want:  "does not exist",
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			d := testutil.NewDB(t)
			admin := d.Superuser(t)
			su := func(q string) {
				t.Helper()
				if _, err := admin.Exec(t.Context(), q); err != nil {
					t.Fatalf("%s: %v", q, err)
				}
			}
			role := tc.setup(t, d, su)
			err := store.HeldToRLS(t.Context(), d.App, role)
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Errorf("HeldToRLS(%s) = %v, want %q", name, err, tc.want)
			}
		})
	}
}

// Open refuses the app role when it owns a table of the database, or belongs to a role that does: it
// could SET ROLE to the owner and switch row-level security off.
func TestOpenRefusesAnAppRoleThatCouldDisableRLS(t *testing.T) {
	tests := map[string]func(t *testing.T, d *testutil.DB, su func(string)){
		"app role owns a table": func(_ *testing.T, _ *testutil.DB, su func(string)) {
			su("ALTER TABLE workspaces OWNER TO " + store.AppRole)
		},
		"app role is a member of a table's owner": func(t *testing.T, d *testutil.DB, su func(string)) {
			t.Helper()
			owner := pgx.Identifier{d.NewRole(t, "")}.Sanitize()
			su("GRANT " + owner + " TO " + store.AppRole)
			su("ALTER TABLE workspaces OWNER TO " + owner)
		},
	}
	for name, setup := range tests {
		t.Run(name, func(t *testing.T) {
			d := testutil.NewDB(t)
			admin := d.Superuser(t)
			setup(t, d, func(q string) {
				if _, err := admin.Exec(t.Context(), q); err != nil {
					t.Fatalf("%s: %v", q, err)
				}
			})
			s, err := store.Open(t.Context(), d.AppURL, noop.NewTracerProvider())
			if err == nil {
				s.Close()
			}
			if err == nil || !strings.Contains(err.Error(), refusalOwner) {
				t.Errorf("Open = %v, want a refusal containing %q", err, refusalOwner)
			}
		})
	}
}

// Migration 1 refuses an app role that belongs to the migration owner, which will own every table.
// The owner here is a role of the test's own, so other tests' app role stays as it was.
func TestMigrationRefusesAnAppRoleInTheOwnersRole(t *testing.T) {
	d := testutil.NewEmptyDB(t)
	const password = "owner-of-one-test" //nolint:gosec // G101: the password of a throwaway role in the test container
	owner := d.NewRole(t, "LOGIN PASSWORD '"+password+"'")
	admin := d.Superuser(t)
	for _, q := range []string{
		"ALTER DATABASE " + pgx.Identifier{d.Name}.Sanitize() + " OWNER TO " + pgx.Identifier{owner}.Sanitize(),
		"GRANT " + pgx.Identifier{owner}.Sanitize() + " TO " + store.AppRole,
		// As a deployment prepares the database for its owner (the session functions, goose's lock).
		store.SessionFunctionsSQL,
	} {
		if _, err := admin.Exec(t.Context(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	u, err := url.Parse(d.OwnerURL)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(owner, password)
	_, err = store.Migrate(t.Context(), u.String())
	if err == nil || !strings.Contains(err.Error(), "must not be a member of the migration owner") {
		t.Errorf("Migrate = %v, want a refusal", err)
	}
}

// The query role (docs/SPEC.md §4.4, "The query role"): NOLOGIN and exempt from nothing, a member of
// no role, taken by the app role only by SET ROLE (not inherited), reading the views of analytics and
// nothing else: no schema public, no table, none of the functions that change a session. The
// migrated database answers no problem for it.
func TestQueryRoleReadsTheViewsOnly(t *testing.T) {
	d := testutil.NewDB(t)
	ctx := t.Context()
	var login, exempt, member, inherits, sets bool
	err := d.Owner.QueryRow(ctx, `
		SELECT r.rolcanlogin, r.rolsuper OR r.rolbypassrls OR r.rolcreaterole OR r.rolcreatedb OR r.rolreplication,
		       EXISTS (SELECT FROM pg_auth_members m WHERE m.member = r.oid),
		       pg_has_role($2, r.oid, 'USAGE'), pg_has_role($2, r.oid, 'SET')
		FROM pg_roles r WHERE r.rolname = $1`, store.QueryRole, store.AppRole).Scan(&login, &exempt, &member, &inherits, &sets)
	switch {
	case err != nil:
		t.Fatal(err)
	case login || exempt || member:
		t.Errorf("crm_query: login %v, exempt or creating %v, member of a role %v; want none", login, exempt, member)
	case inherits || !sets:
		t.Errorf("crm_app inherits crm_query's privileges %v, may SET ROLE to it %v; want false, true", inherits, sets)
	}
	var problem *string
	if err = d.App.QueryRow(ctx, "SELECT app_query_role_problem()").Scan(&problem); err != nil || problem != nil {
		t.Errorf("app_query_role_problem() = %v, %v; want NULL", problem, err)
	}

	var publicUsage, analyticsUsage bool
	if err = d.Owner.QueryRow(ctx, "SELECT has_schema_privilege($1, 'public', 'USAGE'), has_schema_privilege($1, 'analytics', 'USAGE')",
		store.QueryRole).Scan(&publicUsage, &analyticsUsage); err != nil {
		t.Fatal(err)
	}
	if publicUsage || !analyticsUsage {
		t.Errorf("crm_query: USAGE on public %v, on analytics %v; want false, true", publicUsage, analyticsUsage)
	}
	// Every relation of the database: crm_query may only SELECT the views of analytics.
	rows, err := d.Owner.Query(ctx, `
		SELECT n.nspname || '.' || c.relname, c.relkind::text, n.nspname = 'analytics',
		       has_table_privilege($1, c.oid, 'SELECT'),
		       has_table_privilege($1, c.oid, 'INSERT, UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER')
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname NOT IN ('pg_catalog', 'information_schema', 'pg_toast') AND c.relkind IN ('r', 'p', 'v', 'm', 'f', 'S')`, store.QueryRole)
	if err != nil {
		t.Fatal(err)
	}
	views := 0
	for rows.Next() {
		var name, kind string
		var analytics, sel, write bool
		if err := rows.Scan(&name, &kind, &analytics, &sel, &write); err != nil {
			t.Fatal(err)
		}
		switch {
		case write:
			t.Errorf("crm_query may change %s", name)
		case analytics && (kind != "v" || !sel):
			t.Errorf("%s (kind %s): crm_query may read it %v; want a view it reads", name, kind, sel)
		case !analytics && sel:
			t.Errorf("crm_query may read %s, outside analytics", name)
		case analytics:
			views++
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if views < 19 {
		t.Errorf("crm_query reads %d views of analytics, want the 19 of the design (docs/proposals/agents.md §3.6)", views)
	}

	var callable []string
	if err := d.Owner.QueryRow(ctx, `
		SELECT coalesce(array_agg(p.oid::regprocedure::text ORDER BY 1), '{}') FROM pg_proc p
		WHERE p.pronamespace = 'pg_catalog'::regnamespace
		  AND p.proname IN ('set_config', 'pg_notify', 'setseed', 'pg_advisory_lock', 'pg_try_advisory_lock',
		                    'pg_advisory_lock_shared', 'pg_advisory_xact_lock', 'pg_advisory_unlock', 'pg_advisory_unlock_all')
		  AND has_function_privilege($1, p.oid, 'EXECUTE')`, store.QueryRole).Scan(&callable); err != nil {
		t.Fatal(err)
	}
	if len(callable) > 0 {
		t.Errorf("crm_query may execute %v", callable)
	}
	var appMay, ownerMay bool
	if err := d.Owner.QueryRow(ctx, `SELECT has_function_privilege($1, 'set_config(text,text,boolean)', 'EXECUTE'),
		has_function_privilege($2, 'pg_try_advisory_lock(bigint)', 'EXECUTE')`, store.AppRole, testutil.OwnerRole).Scan(&appMay, &ownerMay); err != nil {
		t.Fatal(err)
	}
	if !appMay || !ownerMay {
		t.Errorf("crm_app may call set_config %v, the owner may take goose's lock %v; want both", appMay, ownerMay)
	}
}

// app_query_role_problem names a session function the query role may execute again, whichever it is
// (granted to PUBLIC, or to crm_query itself), and the query tool's transaction refuses to start on
// such a database (store.ErrQueryRoleUnsafe), before it takes the role.
func TestQueryRoleProblemNamesAFunctionItMayCall(t *testing.T) {
	for _, tc := range []struct{ fn, to string }{
		{"set_config(text,text,boolean)", "PUBLIC"},
		{"pg_advisory_lock(bigint)", "PUBLIC"},
		{"pg_try_advisory_xact_lock_shared(integer,integer)", store.QueryRole},
		{"pg_notify(text,text)", store.QueryRole},
		{"setseed(double precision)", "PUBLIC"},
	} {
		t.Run(tc.fn, func(t *testing.T) {
			s, d := newStore(t)
			if _, err := d.Superuser(t).Exec(t.Context(), "GRANT EXECUTE ON FUNCTION "+tc.fn+" TO "+tc.to); err != nil {
				t.Fatal(err)
			}
			var problem *string
			if err := d.App.QueryRow(t.Context(), "SELECT app_query_role_problem()").Scan(&problem); err != nil {
				t.Fatal(err)
			}
			name, _, _ := strings.Cut(tc.fn, "(")
			if problem == nil || !strings.Contains(*problem, "may execute "+name) {
				t.Errorf("app_query_role_problem() = %v, want it to name %s", problem, tc.fn)
			}
			err := s.ReadAnalytics(t.Context(), &store.AnalyticsScope{Workspace: newWorkspace(t, s), AllLines: true, Timeout: time.Second},
				func(context.Context, *pgconn.PgConn) error {
					t.Error("the query ran on an unsafe database")
					return nil
				})
			if !errors.Is(err, store.ErrQueryRoleUnsafe) {
				t.Errorf("ReadAnalytics = %v, want ErrQueryRoleUnsafe", err)
			}
		})
	}
}

// Migration 28 refuses a database the deployment did not prepare: one where the query role could still
// call set_config (store.SessionFunctionsSQL not run), naming the function and what to do.
func TestMigrationRefusesAnUnpreparedDatabase(t *testing.T) {
	d := testutil.NewEmptyDB(t)
	if _, err := d.Superuser(t).Exec(t.Context(), "GRANT EXECUTE ON FUNCTION set_config(text,text,boolean) TO PUBLIC"); err != nil {
		t.Fatal(err)
	}
	_, err := store.Migrate(t.Context(), d.OwnerURL)
	if err == nil || !strings.Contains(err.Error(), "may execute set_config(text,text,boolean)") || !strings.Contains(err.Error(), "db-init") {
		t.Errorf("Migrate = %v, want a refusal naming set_config and db-init", err)
	}
}

// ReadAnalytics runs its function as crm_query, read-only, with the workspace, the lines, the timeout
// and the search path set for its transaction only; afterwards the pool's connection is the app
// role's again with every setting at its default, whether the function succeeded or failed.
func TestReadAnalyticsScopesItsTransactionOnly(t *testing.T) {
	d := testutil.NewDB(t)
	cfg, err := pgxpool.ParseConfig(d.AppURL)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1 // every read below gets the connection the query used
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s := store.New(pool)
	ws := newWorkspace(t, s)
	line := newID(t)
	scope := &store.AnalyticsScope{Workspace: ws, Lines: []uuid.UUID{line, newID(t)}, Timeout: 1500 * time.Millisecond}
	want := []string{store.QueryRole, ws.String(), line.String() + ",", "1500ms", "analytics", "on"}
	for _, fail := range []bool{false, true} {
		err := s.ReadAnalytics(t.Context(), scope, func(ctx context.Context, conn *pgconn.PgConn) error {
			res := conn.ExecParams(ctx, `SELECT current_user::text, current_setting('app.workspace_id'), current_setting('app.line_scope'),
				current_setting('statement_timeout'), current_setting('search_path'), current_setting('transaction_read_only')`,
				nil, nil, nil, nil).Read()
			if res.Err != nil || len(res.Rows) != 1 {
				return fmt.Errorf("read the settings: %w", res.Err)
			}
			for i, w := range want {
				if got := string(res.Rows[0][i]); !strings.HasPrefix(got, w) {
					t.Errorf("setting %d: %q, want %q", i, got, w)
				}
			}
			if fail {
				return conn.ExecParams(ctx, "SELECT 1/0", nil, nil, nil, nil).Read().Err
			}
			return nil
		})
		if fail != (err != nil) {
			t.Errorf("fail %v: ReadAnalytics = %v", fail, err)
		}
		var user, scopeAfter, path, timeout string
		if err := pool.QueryRow(t.Context(), `SELECT current_user, current_setting('app.line_scope', true),
			current_setting('search_path'), current_setting('statement_timeout')`).Scan(&user, &scopeAfter, &path, &timeout); err != nil {
			t.Fatal(err)
		}
		if user != store.AppRole || scopeAfter != "" || path != `"$user", public` || timeout != "0" {
			t.Errorf("fail %v: afterwards the connection is %s, line scope %q, search path %q, timeout %q", fail, user, scopeAfter, path, timeout)
		}
	}
}

// Without a line scope (unset or empty), the line-scoped views show nothing, and with one they show
// only those lines' rows: app_line_visible fails closed.
func TestLineScopeFailsClosed(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	line := newID(t)
	if err := execIn(t, s, ws, "INSERT INTO business_lines (workspace_id, id, name, colour, default_currency) VALUES ($1, $2, 'Advisory', 'indigo', 'EUR')", ws, line); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		scope store.AnalyticsScope
		want  int
	}{
		{store.AnalyticsScope{Workspace: ws}, 0},
		{store.AnalyticsScope{Workspace: ws, Lines: []uuid.UUID{newID(t)}}, 0},
		{store.AnalyticsScope{Workspace: ws, Lines: []uuid.UUID{line}}, 1},
		{store.AnalyticsScope{Workspace: ws, AllLines: true}, 1},
	} {
		tc.scope.Timeout = time.Second
		err := s.ReadAnalytics(t.Context(), &tc.scope, func(ctx context.Context, conn *pgconn.PgConn) error {
			res := conn.ExecParams(ctx, "SELECT count(*) FROM business_lines", nil, nil, nil, nil).Read()
			if res.Err != nil {
				return res.Err
			}
			if got := string(res.Rows[0][0]); got != strconv.Itoa(tc.want) {
				t.Errorf("scope %+v: %s lines, want %d", tc.scope, got, tc.want)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// deploy/compose.yml's db-init prepares the database as testutil does and migration 28 expects: the
// query role with its attributes and grant (QueryRoleStatements) and, in the database crm, the
// session functions taken from PUBLIC (SessionFunctionsSQL; Compose reads $$ as $).
func TestComposePreparesTheDatabase(t *testing.T) {
	b, err := os.ReadFile("../../../deploy/compose.yml")
	if err != nil {
		t.Fatal(err)
	}
	norm := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	compose := norm(strings.ReplaceAll(string(b), "$$", "$"))
	for _, want := range append(slices.Clone(store.QueryRoleStatements), `\c crm `+store.SessionFunctionsSQL) {
		if !strings.Contains(compose, norm(want)) {
			t.Errorf("deploy/compose.yml's db-init lacks:\n%s", want)
		}
	}
}

// ReadAnalytics refuses a scope without a timeout of at least a millisecond before it runs anything:
// the statement timeout is set in whole milliseconds and Postgres reads 0 as none (docs/SPEC.md
// R-3.13.10 bounds every query). A sub-millisecond timeout would truncate to 0ms, so it is refused
// too (regression: time.Microsecond used to run unbounded).
func TestReadAnalyticsRefusesAScopeWithoutTimeout(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	for _, timeout := range []time.Duration{0, -time.Second, time.Nanosecond, time.Microsecond, time.Millisecond - 1, time.Millisecond, time.Second} {
		called := false
		err := s.ReadAnalytics(t.Context(), &store.AnalyticsScope{Workspace: ws, AllLines: true, Timeout: timeout},
			func(context.Context, *pgconn.PgConn) error {
				called = true
				return nil
			})
		if timeout < time.Millisecond && (!errors.Is(err, store.ErrNoQueryTimeout) || called) {
			t.Errorf("timeout %s: ReadAnalytics = %v, fn called %v; want ErrNoQueryTimeout without calling fn", timeout, err, called)
		}
		// 1ms is accepted, though the statements before fn may well run past it; a second runs fn.
		if timeout >= time.Millisecond && errors.Is(err, store.ErrNoQueryTimeout) {
			t.Errorf("timeout %s: ReadAnalytics = %v, want it accepted", timeout, err)
		}
		if timeout >= time.Second && (err != nil || !called) {
			t.Errorf("timeout %s: ReadAnalytics = %v, fn called %v; want it to run", timeout, err, called)
		}
	}
}

// When the connection cannot be reset after the query (here the function closed it), ReadAnalytics
// answers the failure and the connection never goes back to the pool: the next read gets a fresh
// connection, the app role's, with every setting at its default.
func TestReadAnalyticsDiscardsAConnectionItCannotReset(t *testing.T) {
	d := testutil.NewDB(t)
	cfg, err := pgxpool.ParseConfig(d.AppURL)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1 // the next read gets the query's connection, unless it was discarded
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s := store.New(pool)
	scope := &store.AnalyticsScope{Workspace: newWorkspace(t, s), AllLines: true, Timeout: time.Second}
	var pid uint32
	err = s.ReadAnalytics(t.Context(), scope, func(ctx context.Context, conn *pgconn.PgConn) error {
		pid = conn.PID()
		return conn.Close(ctx) // the reset that follows fails
	})
	if err == nil || !strings.Contains(err.Error(), "reset the connection") {
		t.Errorf("ReadAnalytics = %v, want the failed reset", err)
	}
	var user, lineScope string
	var after uint32
	if err := pool.QueryRow(t.Context(), "SELECT current_user, coalesce(current_setting('app.line_scope', true), ''), pg_backend_pid()").
		Scan(&user, &lineScope, &after); err != nil {
		t.Fatal(err)
	}
	if user != store.AppRole || lineScope != "" || after == pid {
		t.Errorf("afterwards the connection is %s (backend %d, the query's %d), line scope %q; want a fresh one as %s",
			user, after, pid, lineScope, store.AppRole)
	}
}

// Open makes a pool of a known size, DefaultMaxConns, unless the URL names one (pool_max_conns); the
// query tool's share of the connections is taken from it.
func TestOpenSizesThePool(t *testing.T) {
	d := testutil.NewDB(t)
	sep := "?"
	if strings.Contains(d.AppURL, "?") {
		sep = "&"
	}
	for conn, want := range map[string]int{d.AppURL: store.DefaultMaxConns, d.AppURL + sep + "pool_max_conns=3": 3} {
		s, err := store.Open(t.Context(), conn, noop.NewTracerProvider())
		if err != nil {
			t.Fatal(err)
		}
		if got := s.MaxConns(); got != want {
			t.Errorf("MaxConns = %d, want %d", got, want)
		}
		s.Close()
	}
	var none *store.Store
	if got := none.MaxConns(); got != 0 {
		t.Errorf("MaxConns of no store = %d, want 0", got)
	}
}

// With the query tool off (docs/SPEC.md §4.4; docs/decisions/2026-12-20-the-query-tool-can-be-switched-off-for-a-postgres-without-a-.md),
// migration 28 takes a database no superuser prepared, as a managed Postgres is: every migration
// applies. The query role there is still unsafe, and ReadAnalytics still refuses to read as it, so
// switching the tool on later opens nothing.
func TestMigrationWithoutTheQueryToolTakesAnUnpreparedDatabase(t *testing.T) {
	d := testutil.NewEmptyDB(t)
	if _, err := d.Superuser(t).Exec(t.Context(), "GRANT EXECUTE ON FUNCTION set_config(text,text,boolean) TO PUBLIC"); err != nil {
		t.Fatal(err)
	}
	applied, err := store.Migrate(t.Context(), d.OwnerURL, store.WithoutQueryTool())
	if err != nil || !slices.Contains(applied, 28) {
		t.Fatalf("Migrate without the query tool = %v, %v; want every migration applied", applied, err)
	}
	s, err := store.Open(t.Context(), d.AppURL, noop.NewTracerProvider())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	err = s.ReadAnalytics(t.Context(), &store.AnalyticsScope{Workspace: newWorkspace(t, s), AllLines: true, Timeout: time.Second},
		func(context.Context, *pgconn.PgConn) error {
			t.Error("the query ran on an unsafe database")
			return nil
		})
	if !errors.Is(err, store.ErrQueryRoleUnsafe) {
		t.Errorf("ReadAnalytics = %v, want ErrQueryRoleUnsafe", err)
	}
}

// With the query tool off, migration 28 still refuses a query role that is missing or misconfigured,
// with its instruction: those an administrator without superuser rights can fix (assumed 2026-12-22,
// not confirmed; docs/assumptions/managed-postgres.md#a3). Roles belong to the cluster the test run
// shares, so each case breaks crm_query in a superuser transaction that is rolled back, and runs
// migration 28's refusal there, as written in the migration.
func TestMigrationWithoutTheQueryToolStillRefusesABrokenQueryRole(t *testing.T) {
	refusal := migration28Refusal(t)
	d := testutil.NewDB(t)
	su := d.Superuser(t)
	for _, tc := range []struct{ name, breakIt, want string }{
		{"missing", "ALTER ROLE crm_query RENAME TO crm_query_gone", "create it (NOLOGIN)"},
		{"login", "ALTER ROLE crm_query LOGIN", "must not log in"},
		{"bypassing row-level security", "ALTER ROLE crm_query BYPASSRLS", "NOBYPASSRLS"},
		{"session functions only", "GRANT EXECUTE ON FUNCTION set_config(text,text,boolean) TO PUBLIC", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx, err := su.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(t.Context()) }() // undoes the break for the other tests
			for _, q := range []string{"SET LOCAL " + store.QueryToolSetting + " = 'off'", tc.breakIt} {
				if _, qerr := tx.Exec(t.Context(), q); qerr != nil {
					t.Fatalf("%s: %v", q, qerr)
				}
			}
			_, err = tx.Exec(t.Context(), refusal)
			if tc.want == "" && err != nil {
				t.Errorf("refusal with the tool off = %v, want none", err)
			}
			if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Errorf("refusal with the tool off = %v, want one naming %q", err, tc.want)
			}
		})
	}
}

// migration28Refusal is migration 28's DO block, the refusal of an unsafe query role.
func migration28Refusal(t *testing.T) string {
	t.Helper()
	src, err := migrations.FS.ReadFile("00028_analytics.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, block, found := strings.Cut(string(src), "\nDO $$\n")
	block, _, ended := strings.Cut(block, "-- +goose StatementEnd")
	if !found || !ended {
		t.Fatal("migration 28 has no DO block")
	}
	return "DO $$\n" + block
}
