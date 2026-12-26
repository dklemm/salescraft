package testutil

import (
	"context"
	"crypto/rand"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Unexported helpers, exposed to the package's external tests.
var (
	ContainerName    = containerName
	FirstDialable    = firstDialable
	LockSettingError = lockSettingError
	PinReaper        = pinReaper
	RealmDefinition  = realmDefinition
	ReaperRefs       = reaperRefs
	TemplateKeyOf    = templateKey
	WaitForKeycloak  = waitForKeycloak
)

// BuildTemplate builds a migrated template under a name of its own and returns a database cloned from
// it, whatever templates the shared container holds already. Both are dropped when the test ends.
func BuildTemplate(t *testing.T) *DB {
	t.Helper()
	srv := sharedServer(t)
	name := "tmpl_test_" + strings.ToLower(rand.Text()[:12])
	t.Cleanup(func() {
		q := "DROP DATABASE IF EXISTS " + pgx.Identifier{name}.Sanitize() + " WITH (FORCE)"
		if _, err := srv.admin.Exec(context.Background(), "ALTER DATABASE "+pgx.Identifier{name}.Sanitize()+" IS_TEMPLATE false"); err != nil {
			t.Errorf("unmark template: %v", err)
		}
		if _, err := srv.admin.Exec(context.Background(), q); err != nil {
			t.Errorf("drop template: %v", err)
		}
	})
	conn, err := srv.admin.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if err := srv.buildTemplate(t.Context(), conn, name); err != nil {
		t.Fatalf("build template: %v", err)
	}
	return srv.newDB(t, name)
}

// EnsureRole creates the role (twice, to show the second call leaves it), dropped when the test ends,
// and reports whether it can log in and is held to row-level security.
func EnsureRole(t *testing.T, name string) (login, super, bypassRLS bool) {
	t.Helper()
	srv := sharedServer(t)
	conn, err := srv.admin.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	t.Cleanup(func() {
		if _, err := srv.admin.Exec(context.Background(), "DROP ROLE IF EXISTS "+pgx.Identifier{name}.Sanitize()); err != nil {
			t.Errorf("drop role: %v", err)
		}
	})
	for range 2 {
		if err := ensureRole(t.Context(), conn, name, "pw"); err != nil {
			t.Fatalf("ensureRole: %v", err)
		}
	}
	if err := conn.QueryRow(t.Context(), "SELECT rolcanlogin, rolsuper, rolbypassrls FROM pg_roles WHERE rolname = $1", name).
		Scan(&login, &super, &bypassRLS); err != nil {
		t.Fatal(err)
	}
	return login, super, bypassRLS
}

// PrepareDB prepares the named database of the shared container as a deployment's superuser does.
func PrepareDB(t *testing.T, name string) error {
	t.Helper()
	return sharedServer(t).prepareDB(t.Context(), name)
}

// EnsureQueryRole gives the query role its attributes and grant again, twice, as every test run's
// first package does (the role exists by then: the shared container created it).
func EnsureQueryRole(t *testing.T) {
	t.Helper()
	srv := sharedServer(t)
	conn, err := srv.admin.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	for range 2 {
		if err := ensureQueryRole(t.Context(), conn); err != nil {
			t.Fatalf("ensureQueryRole: %v", err)
		}
	}
}

// EnsureRoleWith creates the role with the statements as ensureQueryRole does the query role, twice,
// dropped when the test ends, and answers the second call's error.
func EnsureRoleWith(t *testing.T, name string, stmts []string) error {
	t.Helper()
	srv := sharedServer(t)
	conn, err := srv.admin.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	t.Cleanup(func() {
		if _, err := srv.admin.Exec(context.Background(), "DROP ROLE IF EXISTS "+pgx.Identifier{name}.Sanitize()); err != nil {
			t.Errorf("drop role: %v", err)
		}
	})
	if err := ensureRoleWith(t.Context(), conn, name, stmts); err != nil {
		return err
	}
	return ensureRoleWith(t.Context(), conn, name, stmts)
}
