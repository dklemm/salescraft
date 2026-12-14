package store_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

func TestWithTenantCommits(t *testing.T) {
	s, _ := newStore(t)
	id := newWorkspace(t, s)

	w, err := getWorkspace(t, s, id)
	if err != nil {
		t.Fatalf("read the committed workspace: %v", err)
	}
	if w.ID != id || w.DefaultLocale != "en-US" || w.CreatedAt.IsZero() {
		t.Errorf("workspace = %+v", w)
	}
}

func TestWithTenantRollsBack(t *testing.T) {
	s, _ := newStore(t)
	id := newID(t)
	failure := errors.New("the command failed")

	err := s.WithTenant(t.Context(), id, func(q *db.Queries, _ pgx.Tx) error {
		if err := createWorkspace(t.Context(), q, id); err != nil {
			t.Fatalf("insert: %v", err)
		}
		return failure
	})
	if !errors.Is(err, failure) {
		t.Fatalf("WithTenant = %v, want the function's error", err)
	}
	if _, err := getWorkspace(t, s, id); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("after the rollback the workspace is still there: %v", err)
	}
}

func TestWithTenantRollsBackOnPanic(t *testing.T) {
	s, _ := newStore(t)
	id := newID(t)
	func() {
		defer func() {
			if recover() == nil {
				t.Error("the panic did not reach the caller")
			}
		}()
		_ = s.WithTenant(t.Context(), id, func(q *db.Queries, _ pgx.Tx) error {
			if err := createWorkspace(t.Context(), q, id); err != nil {
				t.Fatalf("insert: %v", err)
			}
			panic("handler bug")
		})
	}()
	if _, err := getWorkspace(t, s, id); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("after the panic the workspace is still there: %v", err)
	}
}

func TestWithTenantNeedsAWorkspace(t *testing.T) {
	s, _ := newStore(t)
	called := false
	err := s.WithTenant(t.Context(), uuid.Nil, func(*db.Queries, pgx.Tx) error { called = true; return nil })
	if !errors.Is(err, store.ErrNoWorkspace) || called {
		t.Errorf("WithTenant(uuid.Nil) = %v, fn called %v; want ErrNoWorkspace without calling fn", err, called)
	}
}

// The workspace setting is local to WithTenant's transaction: the connection keeps nothing of it. One
// connection in the pool makes every step below run on the connection WithTenant used.
func TestWorkspaceSettingEndsWithTheTransaction(t *testing.T) {
	d := testutil.NewDB(t)
	ctx := t.Context()
	cfg, err := pgxpool.ParseConfig(d.AppURL)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	s := store.New(pool)
	id := newWorkspace(t, s)
	if _, err = getWorkspace(t, s, id); err != nil {
		t.Fatalf("read the workspace in its own transaction: %v", err)
	}

	var setting string
	var visible int
	if err = pool.QueryRow(ctx, "SELECT current_setting('app.workspace_id', true), (SELECT count(*) FROM workspaces)").Scan(&setting, &visible); err != nil {
		t.Fatal(err)
	}
	if setting != "" || visible != 0 {
		t.Errorf("after WithTenant: setting %q, %d workspaces visible; want none", setting, visible)
	}
	err = s.WithGlobal(ctx, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT count(*) FROM workspaces").Scan(&visible)
	})
	if err != nil || visible != 0 {
		t.Errorf("WithGlobal after WithTenant: %d workspaces visible, error %v; want none", visible, err)
	}
}

// Without app.workspace_id, every tenant table shows no rows and takes no writes, for the app role and
// for the owner alike (FORCE ROW LEVEL SECURITY).
func TestNoWorkspaceSeesNothing(t *testing.T) {
	s, d := newStore(t)
	newWorkspace(t, s)
	tables := tenantTables(t, d)
	for role, conn := range map[string]querier{"app": d.App, "owner": d.Owner} {
		for _, tbl := range tables {
			var n int
			if err := conn.QueryRow(t.Context(), "SELECT count(*) FROM "+tbl.ident()).Scan(&n); err != nil {
				t.Fatalf("%s: count %s: %v", role, tbl.name, err)
			}
			if n != 0 {
				t.Errorf("%s sees %d rows of %s without a workspace", role, n, tbl.name)
			}
		}
	}
	err := s.WithGlobal(t.Context(), func(q *db.Queries, _ pgx.Tx) error { return createWorkspace(t.Context(), q, newID(t)) })
	wantCode(t, err, insufficientPrivilege, "insert a workspace without a workspace set")
	_, err = d.App.Exec(t.Context(), "INSERT INTO workspaces (id, slug, name) VALUES ($1, $2, 'x')", newID(t), randomSlug())
	wantCode(t, err, insufficientPrivilege, "insert a workspace outside any transaction helper")
}

// WithGlobal never touches tenant tables: it sees none of their rows, changes none, and inserts none,
// in every tenant table there is.
func TestWithGlobalNeverTouchesTenantTables(t *testing.T) {
	s, d := newStore(t)
	a, b := newWorkspace(t, s), newWorkspace(t, s)
	tables := tenantTables(t, d)
	seedTenantRows(t, s, tables, a, b)

	for _, tbl := range tables {
		err := s.WithGlobal(t.Context(), func(_ *db.Queries, tx pgx.Tx) error {
			var n int
			if err := tx.QueryRow(t.Context(), "SELECT count(*) FROM "+tbl.ident()).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("WithGlobal sees %d rows of %s", n, tbl.name)
			}
			for privilege, q := range map[string]string{
				"UPDATE": "UPDATE " + tbl.ident() + " SET " + tbl.keyIdent() + " = " + tbl.keyIdent(),
				"DELETE": "DELETE FROM " + tbl.ident(),
			} {
				if !privileged(t, d, tbl, privilege) {
					continue // the app role may not do this at all
				}
				tag, err := tx.Exec(t.Context(), q)
				if err != nil {
					return err
				}
				if tag.RowsAffected() != 0 {
					t.Errorf("WithGlobal changed %d rows of %s: %s", tag.RowsAffected(), tbl.name, q)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("WithGlobal over %s: %v", tbl.name, err)
		}
		// A's parent rows exist, made in A; only the row under test comes through WithGlobal.
		f := fixtureFor(t, tbl.name)
		var aParents parents
		err = s.WithTenant(t.Context(), a, func(q *db.Queries, _ pgx.Tx) error {
			var perr error
			aParents, perr = f.parents(t.Context(), q, a)
			return perr
		})
		if err != nil {
			t.Fatalf("parents of %s in A: %v", tbl.name, err)
		}
		err = s.WithGlobal(t.Context(), func(q *db.Queries, tx pgx.Tx) error {
			return f.insert(t.Context(), q, tx, a, aParents)
		})
		wantCode(t, err, insufficientPrivilege, "WithGlobal inserting into "+tbl.name)
	}
	assertRowsPerWorkspace(t, s, tables, a, b)
}

func TestWithGlobalCommitsAndRollsBack(t *testing.T) {
	s, _ := newStore(t)
	failure := errors.New("failed")
	if err := s.WithGlobal(t.Context(), func(_ *db.Queries, tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), "SELECT 1")
		return err
	}); err != nil {
		t.Errorf("WithGlobal = %v", err)
	}
	if err := s.WithGlobal(t.Context(), func(*db.Queries, pgx.Tx) error { return failure }); !errors.Is(err, failure) {
		t.Errorf("WithGlobal = %v, want the function's error", err)
	}
}

// The app role can neither switch row-level security off nor step around it.
func TestAppRoleCannotDisableRowLevelSecurity(t *testing.T) {
	s, d := newStore(t)
	newWorkspace(t, s)
	for _, tbl := range tenantTables(t, d) {
		for _, q := range []string{
			"ALTER TABLE " + tbl.ident() + " DISABLE ROW LEVEL SECURITY",
			"ALTER TABLE " + tbl.ident() + " NO FORCE ROW LEVEL SECURITY",
			"DROP POLICY tenant_isolation ON " + tbl.ident(),
			"ALTER POLICY tenant_isolation ON " + tbl.ident() + " USING (true)",
			"CREATE POLICY open ON " + tbl.ident() + " USING (true)",
		} {
			_, err := d.App.Exec(t.Context(), q)
			wantCode(t, err, insufficientPrivilege, q)
		}
	}
	for _, q := range []string{
		"SET ROLE " + testutil.OwnerRole,
		"ALTER ROLE " + store.AppRole + " BYPASSRLS",
	} {
		_, err := d.App.Exec(t.Context(), q)
		wantCode(t, err, insufficientPrivilege, q)
	}
	// With row_security off, a query that RLS would filter fails instead of showing every row.
	err := s.WithGlobal(t.Context(), func(_ *db.Queries, tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "SET LOCAL row_security = off"); err != nil {
			return err
		}
		var n int
		return tx.QueryRow(t.Context(), "SELECT count(*) FROM workspaces").Scan(&n)
	})
	wantCode(t, err, insufficientPrivilege, "SELECT with row_security off")
}

func TestOpenAcceptsOnlyTheAppRole(t *testing.T) {
	d := testutil.NewDB(t)
	tp := noop.NewTracerProvider()

	s, err := store.Open(t.Context(), d.AppURL, tp)
	if err != nil {
		t.Fatalf("Open as the app role: %v", err)
	}
	if err := s.Ping(t.Context()); err != nil {
		t.Errorf("Ping: %v", err)
	}
	s.Close()

	if _, err := store.Open(t.Context(), d.OwnerURL, tp); err == nil || !strings.Contains(err.Error(), `want "crm_app"`) {
		t.Errorf("Open as the owner = %v, want a refusal", err)
	}
	const secret = "pa55word-in-url"
	if _, err := store.Open(t.Context(), "postgres://crm_app:"+secret+"@db:notaport/crm", tp); err == nil || strings.Contains(err.Error(), secret) {
		t.Errorf("Open with a bad URL = %v, want an error without the password", err)
	}
	if _, err := store.Open(t.Context(), "postgres://crm_app:"+secret+"@127.0.0.1:1/crm?connect_timeout=2", tp); err == nil || strings.Contains(err.Error(), secret) {
		t.Errorf("Open with no server = %v, want an error without the password", err)
	}
}

func TestPingFailsOnAClosedStore(t *testing.T) {
	d := testutil.NewDB(t)
	s, err := store.Open(t.Context(), d.AppURL, noop.NewTracerProvider())
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	if err := s.Ping(t.Context()); err == nil {
		t.Error("Ping on a closed store succeeded")
	}
}
