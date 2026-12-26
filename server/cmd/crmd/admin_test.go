package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/config"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// adminDB is a migrated database of the test's own, the environment crmd admin needs for it, and a
// superuser pool that sees past row-level security, to check what crmd wrote.
type adminDB struct {
	env   map[string]string
	super *pgxpool.Pool
}

func newAdminDB(t *testing.T) adminDB {
	t.Helper()
	d := testutil.NewDB(t)
	return adminDB{env: map[string]string{config.EnvDatabaseURL: d.AppURL}, super: d.Superuser(t)}
}

// count runs a count query as the superuser.
func (a adminDB) count(t *testing.T, query string) int {
	t.Helper()
	var n int
	if err := a.super.QueryRow(t.Context(), query).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

// createWorkspace runs crmd admin create-workspace with the arguments and links.
func createWorkspaceCmd(t *testing.T, env map[string]string, links workspace.SetPasswordLinks, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = admin(t.Context(), append([]string{"create-workspace"}, args...), getenv(env), &out, &errOut, links)
	return code, out.String(), errOut.String()
}

// fakeLinks issues a recognisable link, as the auth package will.
type fakeLinks struct{}

func (fakeLinks) SetPasswordLink(_ context.Context, _ command.Tx, w *workspace.Workspace, u *workspace.User) (string, error) {
	return "https://" + w.Slug + ".crm.test/set-password#token-for-" + u.Email, nil
}

// failingLinks cannot issue a link, as when the token store is down.
type failingLinks struct{}

func (failingLinks) SetPasswordLink(context.Context, command.Tx, *workspace.Workspace, *workspace.User) (string, error) {
	return "", errors.New("the token store is down")
}

// When the set-password link cannot be issued, crmd admin create-workspace exits 1 with one line on
// stderr, prints nothing on stdout and leaves nothing written.
func TestCreateWorkspaceLinkFails(t *testing.T) {
	a := newAdminDB(t)
	code, stdout, stderr := createWorkspaceCmd(t, a.env, failingLinks{}, "--slug", "acme", "--name", "Acme", "--owner-email", "olive@example.com")
	if code != 1 || stdout != "" || strings.Count(stderr, "\n") != 1 || !strings.Contains(stderr, "the token store is down") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	for _, table := range []string{"workspaces", "users", "memberships", "events"} {
		if n := a.count(t, "SELECT count(*) FROM "+table); n != 0 {
			t.Errorf("%d %s left after the failed create", n, table)
		}
	}
}

// R-3.1.1: crmd admin create-workspace creates the workspace, its owner's user and the owner
// membership in one transaction with one event (actor system), and prints the owner's one-time
// set-password link; a second run with the same slug fails and writes nothing.
func TestCreateWorkspace(t *testing.T) {
	a := newAdminDB(t)
	code, stdout, stderr := createWorkspaceCmd(t, a.env, fakeLinks{},
		"--slug", "acme", "--name", "Acme Ltd", "--owner-email", "Olive@Example.com", "--owner-name", "Olive")
	if code != 0 {
		t.Fatalf("exit %d; stdout %s stderr %s", code, stdout, stderr)
	}
	for _, want := range []string{"created workspace acme", "olive@example.com (new user)", "https://acme.crm.test/set-password#token-for-olive@example.com"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout %q lacks %q", stdout, want)
		}
	}

	if n := a.count(t, "SELECT count(*) FROM workspaces WHERE slug = 'acme' AND name = 'Acme Ltd'"); n != 1 {
		t.Errorf("%d workspaces", n)
	}
	if n := a.count(t, "SELECT count(*) FROM users WHERE email = 'olive@example.com' AND name = 'Olive' AND password_hash IS NULL"); n != 1 {
		t.Errorf("%d users", n)
	}
	if n := a.count(t, `SELECT count(*) FROM memberships m JOIN workspaces w ON w.id = m.workspace_id JOIN users u ON u.id = m.user_id
		WHERE w.slug = 'acme' AND u.email = 'olive@example.com' AND m.role = 'owner' AND m.all_lines`); n != 1 {
		t.Errorf("%d owner memberships", n)
	}
	if n := a.count(t, `SELECT count(*) FROM events e JOIN workspaces w ON w.id = e.workspace_id
		WHERE w.slug = 'acme' AND e.command = 'workspace.create' AND e.actor_kind = 'system' AND jsonb_array_length(e.entities) = 3`); n != 1 {
		t.Errorf("%d workspace.create events", n)
	}
	if n := a.count(t, "SELECT count(*) FROM events"); n != 1 {
		t.Errorf("%d events in all, want 1", n)
	}
	if n := a.count(t, "SELECT count(*) FROM events WHERE result::text LIKE '%set-password%'"); n != 0 {
		t.Error("the set-password link reached the event log")
	}

	// The same slug again, with another owner: refused, and nothing written.
	code, stdout, stderr = createWorkspaceCmd(t, a.env, fakeLinks{}, "--slug", "acme", "--name", "Copy", "--owner-email", "bob@example.com")
	if code != 1 || !strings.Contains(stderr, "workspace_slug_taken") || strings.Contains(stdout, "created") {
		t.Errorf("second run: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if strings.Contains(stderr, "store:") || strings.Contains(stderr, "SQLSTATE") {
		t.Errorf("the refusal is not clean: %q", stderr)
	}
	if w, u, e := a.count(t, "SELECT count(*) FROM workspaces"), a.count(t, "SELECT count(*) FROM users"), a.count(t, "SELECT count(*) FROM events"); w != 1 || u != 1 || e != 1 {
		t.Errorf("after the refused run: %d workspaces, %d users, %d events; want 1 each", w, u, e)
	}

	// The same owner gets a second workspace: their user is reused.
	code, stdout, _ = createWorkspaceCmd(t, a.env, workspace.NoSetPasswordLinks{}, "--slug", "acme-labs", "--name", "Acme Labs", "--owner-email", "olive@example.com")
	if code != 0 || !strings.Contains(stdout, "(existing user)") || !strings.Contains(stdout, "no set-password link was issued") {
		t.Errorf("second workspace: exit %d, stdout %q", code, stdout)
	}
	if n := a.count(t, "SELECT count(*) FROM users"); n != 1 {
		t.Errorf("%d users, want the one reused", n)
	}
}

func TestCreateWorkspaceArguments(t *testing.T) {
	a := newAdminDB(t)
	full := []string{"--slug", "acme", "--name", "Acme", "--owner-email", "olive@example.com"}
	tests := []struct {
		name   string
		env    map[string]string
		args   []string
		code   int
		stderr string
	}{
		{"no flags", a.env, nil, 2, "--slug, --name, --owner-email required"},
		{"missing email", a.env, full[:4], 2, "--owner-email required"},
		{"extra argument", a.env, append(append([]string{}, full...), "extra"), 2, "nothing else"},
		{"unknown flag", a.env, append([]string{"--colour", "red"}, full...), 2, "flag provided but not defined"},
		{"bad slug", a.env, []string{"--slug", "Acme!", "--name", "Acme", "--owner-email", "olive@example.com"}, 1, "invalid_input"},
		{"bad email", a.env, []string{"--slug", "acme", "--name", "Acme", "--owner-email", "olive"}, 1, "is not an email address"},
		{"no database", nil, full, 1, "CRM_DATABASE_URL: is required"},
		{"unreachable database", map[string]string{config.EnvDatabaseURL: "postgres://crm_app:secret-pw@127.0.0.1:1/crm?connect_timeout=1"}, full, 1, "crmd:"}, //nolint:gosec // G101: a test credential for a port nothing listens on
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := createWorkspaceCmd(t, tt.env, fakeLinks{}, tt.args...)
			if code != tt.code || !strings.Contains(stderr, tt.stderr) || stdout != "" {
				t.Errorf("exit %d, stdout %q, stderr %q; want %d and %q", code, stdout, stderr, tt.code, tt.stderr)
			}
			if strings.Contains(stderr, "secret-pw") {
				t.Errorf("the database password leaked: %q", stderr)
			}
		})
	}
	if n := a.count(t, "SELECT count(*) FROM workspaces"); n != 0 {
		t.Errorf("%d workspaces created by refused runs", n)
	}
}

// R-3.1.1: crmd dispatches create-workspace from the command line and prints the owner's set-password
// link to the workspace's host (hosted) or to CRM_PUBLIC_URL (self-hosting); without either it refuses
// and creates nothing.
func TestCreateWorkspaceFromRun(t *testing.T) {
	a := newAdminDB(t)
	createWith := func(env map[string]string, slug string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		for k, v := range a.env {
			env[k] = v
		}
		code := run(t.Context(), []string{"admin", "create-workspace", "--slug", slug, "--name", "Solo", "--owner-email", slug + "@example.com"},
			getenv(env), &stdout, &stderr)
		return code, stdout.String(), stderr.String()
	}
	code, stdout, stderr := createWith(map[string]string{config.EnvBaseDomain: "crm.test"}, "solo")
	if code != 0 || !strings.Contains(stdout, "created workspace solo") || !strings.Contains(stdout, "\nhttps://solo.crm.test/set-password#token=") {
		t.Errorf("hosted: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	code, stdout, stderr = createWith(map[string]string{config.EnvSingleWorkspace: "duo", config.EnvPublicURL: "http://localhost:8080"}, "duo")
	if code != 0 || !strings.Contains(stdout, "\nhttp://localhost:8080/set-password#token=") {
		t.Errorf("single workspace: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	// In self-hosting mode every request goes to CRM_SINGLE_WORKSPACE (R-4.5.9), so a workspace with
	// another slug could never be reached: refused, nothing created.
	code, stdout, stderr = createWith(map[string]string{config.EnvSingleWorkspace: "duo", config.EnvPublicURL: "http://localhost:8080"}, "quattro")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "--slug must be CRM_SINGLE_WORKSPACE (duo) in self-hosting mode") {
		t.Errorf("another slug in self-hosting mode: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if n := a.count(t, "SELECT count(*) FROM workspaces WHERE slug = 'quattro'"); n != 0 {
		t.Error("a workspace other than the single one was created")
	}
	if n := a.count(t, "SELECT count(*) FROM password_tokens WHERE purpose = 'set'"); n != 2 {
		t.Errorf("%d set-password links stored, want 2", n)
	}
	code, stdout, stderr = createWith(map[string]string{}, "trio")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "CRM_BASE_DOMAIN: is required to build links") {
		t.Errorf("no origin: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if n := a.count(t, "SELECT count(*) FROM workspaces WHERE slug = 'trio'"); n != 0 {
		t.Error("a workspace was created without a link origin")
	}
}

// seedDemoCmd runs crmd admin seed-demo with the arguments.
func seedDemoCmd(t *testing.T, env map[string]string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(t.Context(), append([]string{"admin", "seed-demo"}, args...), getenv(env), &out, &errOut)
	return code, out.String(), errOut.String()
}

// crmd admin seed-demo fills a workspace without CRM data with the demo data, through the command
// layer as crmd itself, logs one info line with the counts and prints a summary; the same seed gives
// another workspace the same data; a second run into the same workspace is refused and writes nothing.
func TestSeedDemo(t *testing.T) {
	a := newAdminDB(t)
	for _, slug := range []string{"acme", "copy"} {
		if code, stdout, stderr := createWorkspaceCmd(t, a.env, workspace.NoSetPasswordLinks{}, "--slug", slug, "--name", slug, "--owner-email", slug+"@crm.example"); code != 0 {
			t.Fatalf("create %s: exit %d, %s %s", slug, code, stdout, stderr)
		}
	}
	code, stdout, stderr := seedDemoCmd(t, a.env, "--slug", "acme", "--seed", "3")
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"level":"INFO","msg":"demo data seeded"`) || !strings.Contains(lines[0], `"deals":50`) ||
		!strings.HasPrefix(lines[1], "seeded workspace acme (seed 3): 3 business lines, 40 organisations, 90 people, 50 deals (9 won, 7 lost), ") {
		t.Errorf("stdout %q", stdout)
	}
	for query, want := range map[string]int{
		"SELECT count(*) FROM deals d JOIN workspaces w ON w.id = d.workspace_id WHERE w.slug = 'acme'":                     50,
		"SELECT count(*) FROM organisations o JOIN workspaces w ON w.id = o.workspace_id WHERE w.slug = 'acme'":             40,
		"SELECT count(*) FROM people p JOIN workspaces w ON w.id = p.workspace_id WHERE w.slug = 'acme'":                    90,
		"SELECT count(*) FROM events e WHERE e.actor_kind <> 'system'":                                                      0,
		"SELECT count(*) FROM events e WHERE e.command <> 'workspace.create' AND e.occurred_at > now() - interval '1 hour'": 0,
	} {
		if n := a.count(t, query); n != want {
			t.Errorf("%s = %d, want %d", query, n, want)
		}
	}

	// The same seed into another workspace: the same names, titles and values.
	if code, _, stderr = seedDemoCmd(t, a.env, "--slug", "copy", "--seed", "3"); code != 0 {
		t.Fatalf("copy: exit %d, %s", code, stderr)
	}
	const content = `SELECT string_agg(d.title || ' ' || d.value_minor || ' ' || d.status, '|' ORDER BY d.title, d.value_minor, d.status)
		FROM deals d JOIN workspaces w ON w.id = d.workspace_id WHERE w.slug = $1`
	var acme, copied string
	if err := a.super.QueryRow(t.Context(), content, "acme").Scan(&acme); err != nil {
		t.Fatal(err)
	}
	if err := a.super.QueryRow(t.Context(), content, "copy").Scan(&copied); err != nil {
		t.Fatal(err)
	}
	if acme == "" || acme != copied {
		t.Errorf("the same seed gave different deals:\n%s\n%s", acme, copied)
	}

	// Again into acme: refused, nothing written.
	events := a.count(t, "SELECT count(*) FROM events")
	code, stdout, stderr = seedDemoCmd(t, a.env, "--slug", "acme")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "the workspace has CRM data") {
		t.Errorf("second run: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if n := a.count(t, "SELECT count(*) FROM events"); n != events {
		t.Errorf("the refused run wrote %d events", n-events)
	}
}

func TestSeedDemoArguments(t *testing.T) {
	a := newAdminDB(t)
	tests := []struct {
		name   string
		env    map[string]string
		args   []string
		code   int
		stderr string
	}{
		{"no flags", a.env, nil, 2, "--slug required"},
		{"extra argument", a.env, []string{"--slug", "acme", "extra"}, 2, "nothing else"},
		{"seed not a number", a.env, []string{"--slug", "acme", "--seed", "seven"}, 2, "invalid value"},
		{"unknown workspace", a.env, []string{"--slug", "nowhere"}, 1, `no workspace has this slug: "nowhere"`},
		{"no database", nil, []string{"--slug", "acme"}, 1, "CRM_DATABASE_URL: is required"},
		{"unreachable database", map[string]string{config.EnvDatabaseURL: "postgres://crm_app:secret-pw@127.0.0.1:1/crm?connect_timeout=1"}, []string{"--slug", "acme"}, 1, "crmd:"}, //nolint:gosec // G101: a test credential for a port nothing listens on
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := seedDemoCmd(t, tt.env, tt.args...)
			if code != tt.code || !strings.Contains(stderr, tt.stderr) || stdout != "" {
				t.Errorf("exit %d, stdout %q, stderr %q; want %d and %q", code, stdout, stderr, tt.code, tt.stderr)
			}
			if strings.Contains(stderr, "secret-pw") {
				t.Errorf("the database password leaked: %q", stderr)
			}
		})
	}
	if n := a.count(t, "SELECT count(*) FROM events"); n != 0 {
		t.Errorf("%d events written by refused runs", n)
	}
}

// signInModeCmd runs crmd admin sign-in-mode with the arguments.
func signInModeCmd(t *testing.T, env map[string]string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(t.Context(), append([]string{"admin", "sign-in-mode"}, args...), getenv(env), &out, &errOut)
	return code, out.String(), errOut.String()
}

// R-4.5.33: crmd admin sign-in-mode switches a workspace both ways as crmd itself, one event each
// (workspace.set_sign_in_mode, actor system, the mode recorded). To oidc it needs the workspace's
// provider (status 1, oidc_not_configured, nothing written) but no owner's identity, and ends every
// password session there; another workspace's sessions stay. Back to password always works.
func TestSignInMode(t *testing.T) {
	a := newAdminDB(t)
	for _, slug := range []string{"acme", "other"} {
		if code, stdout, stderr := createWorkspaceCmd(t, a.env, workspace.NoSetPasswordLinks{}, "--slug", slug, "--name", slug, "--owner-email", slug+"@crm.example"); code != 0 {
			t.Fatalf("create %s: exit %d, %s %s", slug, code, stdout, stderr)
		}
	}
	modeOf := func(slug string) string {
		var mode string
		if err := a.super.QueryRow(t.Context(), "SELECT sign_in_mode FROM workspaces WHERE slug = $1", slug).Scan(&mode); err != nil {
			t.Fatal(err)
		}
		return mode
	}
	modeEvents := func() int {
		return a.count(t, "SELECT count(*) FROM events WHERE command = 'workspace.set_sign_in_mode'")
	}

	code, stdout, stderr := signInModeCmd(t, a.env, "--workspace", "acme", "oidc")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "oidc_not_configured") {
		t.Errorf("no provider: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if modeOf("acme") != "password" || modeEvents() != 0 {
		t.Error("the refused switch changed something")
	}

	_, err := a.super.Exec(t.Context(), `INSERT INTO oidc_providers (workspace_id, display_name, issuer, client_id)
		SELECT id, 'Keycloak', 'https://idp.example/realms/crm', 'crm' FROM workspaces WHERE slug = 'acme'`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = a.super.Exec(t.Context(), `INSERT INTO sessions (id, token_hash, user_id, workspace_id, created_at, last_seen, expires_at)
		SELECT uuidv7(), sha256(convert_to(w.slug, 'UTF8')), m.user_id, w.id, now(), now(), now() + interval '1 day'
		FROM workspaces w JOIN memberships m ON m.workspace_id = w.id`)
	if err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr = signInModeCmd(t, a.env, "--workspace", "acme", "oidc")
	if code != 0 || stderr != "" || stdout != "workspace acme signs in with its OpenID Connect provider (oidc) now\npassword sessions ended: 1\n" {
		t.Errorf("to oidc: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if modeOf("acme") != "oidc" || modeOf("other") != "password" {
		t.Errorf("modes: acme %s, other %s", modeOf("acme"), modeOf("other"))
	}
	if n := a.count(t, "SELECT count(*) FROM sessions s JOIN workspaces w ON w.id = s.workspace_id WHERE w.slug = 'acme'"); n != 0 {
		t.Errorf("%d password sessions left in acme", n)
	}
	if n := a.count(t, "SELECT count(*) FROM sessions s JOIN workspaces w ON w.id = s.workspace_id WHERE w.slug = 'other'"); n != 1 {
		t.Errorf("%d sessions in the other workspace, want 1", n)
	}

	// R-4.5.33: it prints how many sessions it ended, none included.
	code, stdout, stderr = signInModeCmd(t, a.env, "--workspace", "acme", "password")
	if code != 0 || stderr != "" || stdout != "workspace acme signs in with passwords (password) now\npassword sessions ended: 0\n" {
		t.Errorf("back to password: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if modeOf("acme") != "password" {
		t.Error("not switched back")
	}
	if n := a.count(t, `SELECT count(*) FROM events e JOIN workspaces w ON w.id = e.workspace_id
		WHERE w.slug = 'acme' AND e.command = 'workspace.set_sign_in_mode' AND e.actor_kind = 'system' AND e.actor_id = '00000000-0000-0000-0000-000000000000'
		AND e.arguments->>'mode' IN ('oidc', 'password')`); n != 2 || modeEvents() != 2 {
		t.Errorf("%d system events in acme, %d in all; want 2 each", n, modeEvents())
	}

	// To oidc again, with no password session left: it says it ended none.
	code, stdout, stderr = signInModeCmd(t, a.env, "--workspace", "acme", "oidc")
	if code != 0 || stderr != "" || stdout != "workspace acme signs in with its OpenID Connect provider (oidc) now\npassword sessions ended: 0\n" {
		t.Errorf("to oidc with no password session: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestSignInModeArguments(t *testing.T) {
	a := newAdminDB(t)
	tests := []struct {
		name   string
		env    map[string]string
		args   []string
		code   int
		stderr string
	}{
		{"no arguments", a.env, nil, 2, "--workspace and one mode"},
		{"no mode", a.env, []string{"--workspace", "acme"}, 2, "--workspace and one mode"},
		{"no workspace", a.env, []string{"oidc"}, 2, "--workspace and one mode"},
		{"unknown mode", a.env, []string{"--workspace", "acme", "saml"}, 2, "password or oidc"},
		{"two modes", a.env, []string{"--workspace", "acme", "oidc", "password"}, 2, "nothing else"},
		{"unknown flag", a.env, []string{"--slug", "acme", "oidc"}, 2, "flag provided but not defined"},
		{"unknown workspace", a.env, []string{"--workspace", "nowhere", "password"}, 1, `no workspace has this slug: "nowhere"`},
		{"no database", nil, []string{"--workspace", "acme", "password"}, 1, "CRM_DATABASE_URL: is required"},
		{"unreachable database", map[string]string{config.EnvDatabaseURL: "postgres://crm_app:secret-pw@127.0.0.1:1/crm?connect_timeout=1"}, []string{"--workspace", "acme", "password"}, 1, "crmd:"}, //nolint:gosec // G101: a test credential for a port nothing listens on
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := signInModeCmd(t, tt.env, tt.args...)
			if code != tt.code || !strings.Contains(stderr, tt.stderr) || stdout != "" {
				t.Errorf("exit %d, stdout %q, stderr %q; want %d and %q", code, stdout, stderr, tt.code, tt.stderr)
			}
			if strings.Contains(stderr, "secret-pw") {
				t.Errorf("the database password leaked: %q", stderr)
			}
		})
	}
	if n := a.count(t, "SELECT count(*) FROM events"); n != 0 {
		t.Errorf("%d events written by refused runs", n)
	}
}
