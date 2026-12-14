package store_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/testutil"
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
