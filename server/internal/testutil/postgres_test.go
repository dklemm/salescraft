package testutil_test

import (
	"context"
	"crypto/rand"
	"net"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/testcontainers/testcontainers-go"

	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

func TestNewDBConnectsAsBothRoles(t *testing.T) {
	d := testutil.NewDB(t)
	for pool, want := range map[string]string{"app": store.AppRole, "owner": testutil.OwnerRole} {
		p := d.App
		if pool == "owner" {
			p = d.Owner
		}
		var user, dbname string
		var tables int
		err := p.QueryRow(t.Context(),
			"SELECT current_user, current_database(), (SELECT count(*) FROM pg_tables WHERE tablename = 'workspaces')",
		).Scan(&user, &dbname, &tables)
		if err != nil {
			t.Fatalf("%s pool: %v", pool, err)
		}
		if user != want || dbname != d.Name || tables != 1 {
			t.Errorf("%s pool: user %s, database %s, workspaces tables %d; want %s, %s, 1", pool, user, dbname, tables, want, d.Name)
		}
	}
}

// Each test gets a database of its own: what one writes, another never sees.
func TestNewDBIsFreshEachTime(t *testing.T) {
	a, b := testutil.NewDB(t), testutil.NewDB(t)
	if a.Name == b.Name {
		t.Fatalf("two tests share database %s", a.Name)
	}
	if _, err := a.Owner.Exec(t.Context(), "CREATE TABLE only_in_a (id int)"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := b.Owner.QueryRow(t.Context(), "SELECT count(*) FROM pg_tables WHERE tablename = 'only_in_a'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Error("a table created in one test database shows in another")
	}
}

func TestNewEmptyDBHasNoTables(t *testing.T) {
	d := testutil.NewEmptyDB(t)
	var n int
	if err := d.Owner.QueryRow(t.Context(), "SELECT count(*) FROM pg_tables WHERE schemaname = 'public'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("empty database has %d tables", n)
	}
}

func TestMigrationHashIsStable(t *testing.T) {
	h1, err := testutil.MigrationHash()
	if err != nil {
		t.Fatal(err)
	}
	h2, err := testutil.MigrationHash()
	if err != nil {
		t.Fatal(err)
	}
	if h1 != h2 || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(h1) {
		t.Errorf("MigrationHash = %q then %q", h1, h2)
	}
}

func TestContainerName(t *testing.T) {
	withRyuk := testutil.ContainerName(func(string) string { return "" })
	withoutRyuk := testutil.ContainerName(func(k string) string {
		if k == "TESTCONTAINERS_RYUK_DISABLED" {
			return "true"
		}
		return ""
	})
	if !regexp.MustCompile(`^crm-test-postgres-[0-9a-f]{12}$`).MatchString(withoutRyuk) {
		t.Errorf("name without Ryuk = %q, want one per image", withoutRyuk)
	}
	if withRyuk == withoutRyuk || len(withRyuk) <= len(withoutRyuk) {
		t.Errorf("name with Ryuk = %q, want one per test session", withRyuk)
	}
}

// A container reused from before the lock table's setting changed is refused, naming itself; one with
// the setting is used.
func TestLockSettingError(t *testing.T) {
	if err := testutil.LockSettingError(strconv.Itoa(testutil.MaxLocksPerTransaction), "c"); err != nil {
		t.Errorf("the setting itself: %v", err)
	}
	err := testutil.LockSettingError("64", "crm-test-postgres-x")
	if err == nil || !strings.Contains(err.Error(), "docker rm -f crm-test-postgres-x") {
		t.Errorf("the stock setting: %v", err)
	}
}

func TestFirstDialable(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	open := ln.Addr().String()
	closed, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedAddr := closed.Addr().String()
	_ = closed.Close()
	t.Cleanup(func() { _ = ln.Close() })

	if got, err := testutil.FirstDialable(t.Context(), closedAddr, open); got != open || err != nil {
		t.Errorf("FirstDialable(closed, open) = %q, %v; want the open one", got, err)
	}
	if got, err := testutil.FirstDialable(t.Context(), closedAddr); err == nil {
		t.Errorf("FirstDialable(closed) = %q, want an error", got)
	}
}

// A template built from scratch is migrated and gives clones that are.
func TestBuildTemplate(t *testing.T) {
	d := testutil.BuildTemplate(t)
	var n int
	if err := d.Owner.QueryRow(t.Context(), "SELECT count(*) FROM goose_db_version WHERE version_id > 0").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Error("a clone of a fresh template has no migrations applied")
	}
}

func TestEnsureRole(t *testing.T) {
	login, super, bypass := testutil.EnsureRole(t, "crm_test_role_"+strings.ToLower(rand.Text()[:8]))
	if !login || super || bypass {
		t.Errorf("role: login %v, superuser %v, bypassrls %v; want a login role held to row-level security", login, super, bypass)
	}
}

// With Ryuk enabled, the reaper image testcontainers starts by tag is the one pinned by digest.
func TestPinReaperTagsThePinnedDigest(t *testing.T) {
	ctx := t.Context()
	if err := testutil.PinReaper(ctx, func(string) string { return "" }, ""); err != nil {
		t.Fatalf("PinReaper: %v", err)
	}
	cli, err := testcontainers.NewDockerClientWithOpts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cli.Close() }()
	tag, digest, _ := strings.Cut(testutil.RyukImage, "@")
	repo, _, _ := strings.Cut(tag, ":")
	tagged, err := cli.ImageInspect(ctx, tag)
	if err != nil {
		t.Fatal(err)
	}
	pinned, err := cli.ImageInspect(ctx, repo+"@"+digest)
	if err != nil {
		t.Fatal(err)
	}
	if tagged.ID != pinned.ID {
		t.Errorf("%s is image %s, want the pinned %s", tag, tagged.ID, pinned.ID)
	}
}

// With Ryuk disabled there is no reaper to pin, and no Docker call is made.
func TestPinReaperDoesNothingWithoutRyuk(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel() // any Docker call would fail on this context
	if err := testutil.PinReaper(ctx, func(k string) string {
		if k == "TESTCONTAINERS_RYUK_DISABLED" {
			return "true"
		}
		return ""
	}, "mirror.example"); err != nil {
		t.Errorf("PinReaper with Ryuk disabled: %v", err)
	}
}

// With a Docker Hub image prefix set, testcontainers starts the reaper under the prefix, so that is the
// name pinned, and the digest is pulled from the prefixed repository.
func TestReaperRefsFollowTheHubPrefix(t *testing.T) {
	tag, digest, _ := strings.Cut(testutil.RyukImage, "@")
	repo, _, _ := strings.Cut(tag, ":")
	for _, c := range []struct{ prefix, byDigest, tag string }{
		{"", repo + "@" + digest, tag},
		{"mirror.example", "mirror.example/" + repo + "@" + digest, "mirror.example/" + tag},
		{"mirror.example:5000/hub/", "mirror.example:5000/hub/" + repo + "@" + digest, "mirror.example:5000/hub/" + tag},
	} {
		byDigest, gotTag := testutil.ReaperRefs(c.prefix)
		if byDigest != c.byDigest || gotTag != c.tag {
			t.Errorf("ReaperRefs(%q) = %q, %q; want %q, %q", c.prefix, byDigest, gotTag, c.byDigest, c.tag)
		}
	}
}

// With a prefix, the prefixed tag testcontainers starts is the pinned digest. docker.io is a prefix
// any daemon can pull from.
func TestPinReaperTagsThePrefixedName(t *testing.T) {
	ctx := t.Context()
	if err := testutil.PinReaper(ctx, func(string) string { return "" }, "docker.io"); err != nil {
		t.Fatalf("PinReaper: %v", err)
	}
	cli, err := testcontainers.NewDockerClientWithOpts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cli.Close() }()
	byDigest, tag := testutil.ReaperRefs("docker.io")
	tagged, err := cli.ImageInspect(ctx, tag)
	if err != nil {
		t.Fatal(err)
	}
	pinned, err := cli.ImageInspect(ctx, byDigest)
	if err != nil {
		t.Fatal(err)
	}
	if tagged.ID != pinned.ID {
		t.Errorf("%s is image %s, want the pinned %s", tag, tagged.ID, pinned.ID)
	}
}

func TestSuperuserPoolIsSuperuser(t *testing.T) {
	d := testutil.NewDB(t)
	var super bool
	var dbname string
	err := d.Superuser(t).QueryRow(t.Context(),
		"SELECT rolsuper, current_database() FROM pg_roles WHERE rolname = current_user").Scan(&super, &dbname)
	if err != nil {
		t.Fatal(err)
	}
	if !super || dbname != d.Name {
		t.Errorf("superuser pool: rolsuper %v, database %s; want true, %s", super, dbname, d.Name)
	}
}

// A test's role exists, with the options given, while the test runs, and is gone after it, with what it
// owned handed back to the migration owner.
func TestNewRoleLivesForTheTest(t *testing.T) {
	d := testutil.NewDB(t)
	roleExists := func(name string) (exists, canLogin bool) {
		t.Helper()
		err := d.Owner.QueryRow(t.Context(),
			"SELECT count(*) > 0, coalesce(bool_or(rolcanlogin), false) FROM pg_roles WHERE rolname = $1", name).
			Scan(&exists, &canLogin)
		if err != nil {
			t.Fatal(err)
		}
		return exists, canLogin
	}
	var name, owner string
	t.Run("in the test", func(t *testing.T) {
		name = d.NewRole(t, "")
		if exists, canLogin := roleExists(name); !exists || canLogin {
			t.Errorf("role %s: exists %v, login %v; want a NOLOGIN role", name, exists, canLogin)
		}
		su := d.Superuser(t)
		if _, err := su.Exec(t.Context(), "CREATE TABLE owned_by_role (id int)"); err != nil {
			t.Fatal(err)
		}
		if _, err := su.Exec(t.Context(), "ALTER TABLE owned_by_role OWNER TO "+name); err != nil {
			t.Fatal(err)
		}
	})
	if exists, _ := roleExists(name); exists {
		t.Errorf("role %s still exists after its test", name)
	}
	if err := d.Owner.QueryRow(t.Context(),
		"SELECT tableowner FROM pg_tables WHERE tablename = 'owned_by_role'").Scan(&owner); err != nil {
		t.Fatal(err)
	}
	if owner != testutil.OwnerRole {
		t.Errorf("owned_by_role belongs to %s after the role was dropped; want %s", owner, testutil.OwnerRole)
	}

	login := d.NewRole(t, "LOGIN")
	if exists, canLogin := roleExists(login); !exists || !canLogin {
		t.Errorf("role %s with LOGIN: exists %v, login %v", login, exists, canLogin)
	}
}

// An empty database is handed over as a deployment prepares it (store.SessionFunctionsSQL): the query
// role may not call set_config or take an advisory lock, the app role and the owner may. Preparing it
// again changes nothing; a database that does not exist is an error.
func TestNewEmptyDBIsPreparedForTheQueryRole(t *testing.T) {
	d := testutil.NewEmptyDB(t)
	check := func() {
		t.Helper()
		var query, app, owner bool
		err := d.Owner.QueryRow(t.Context(), `SELECT has_function_privilege($1, 'set_config(text,text,boolean)', 'EXECUTE'),
			has_function_privilege($2, 'set_config(text,text,boolean)', 'EXECUTE'), has_function_privilege($3, 'pg_try_advisory_lock(bigint)', 'EXECUTE')`,
			store.QueryRole, store.AppRole, testutil.OwnerRole).Scan(&query, &app, &owner)
		if err != nil {
			t.Fatal(err)
		}
		if query || !app || !owner {
			t.Errorf("set_config for crm_query %v, crm_app %v; goose's lock for the owner %v; want false, true, true", query, app, owner)
		}
	}
	check()
	if err := testutil.PrepareDB(t, d.Name); err != nil {
		t.Fatalf("preparing again: %v", err)
	}
	check()
	if err := testutil.PrepareDB(t, "t_no_such_database"); err == nil {
		t.Error("preparing a database that does not exist succeeded")
	}
}

// The query role, as testutil keeps it: NOLOGIN, and the app role may SET ROLE to it without inheriting
// its privileges; giving it its attributes and grant again changes nothing.
func TestQueryRoleAsADeploymentHasIt(t *testing.T) {
	testutil.EnsureQueryRole(t)
	d := testutil.NewDB(t)
	var login, inherits, sets bool
	err := d.Owner.QueryRow(t.Context(), `SELECT r.rolcanlogin, pg_has_role($2, r.oid, 'USAGE'), pg_has_role($2, r.oid, 'SET')
		FROM pg_roles r WHERE r.rolname = $1`, store.QueryRole, store.AppRole).Scan(&login, &inherits, &sets)
	if err != nil {
		t.Fatal(err)
	}
	if login || inherits || !sets {
		t.Errorf("crm_query logs in %v; crm_app inherits it %v, may SET ROLE to it %v; want false, false, true", login, inherits, sets)
	}
}

// A role made as the query role is (ensureRoleWith) is created NOLOGIN once, then given what the
// statements say each time; a statement that fails is the error.
func TestEnsureRoleWithCreatesOnce(t *testing.T) {
	name := "t_role_" + strings.ToLower(rand.Text()[:12])
	if err := testutil.EnsureRoleWith(t, name, []string{"ALTER ROLE " + name + " NOCREATEDB"}); err != nil {
		t.Fatalf("EnsureRoleWith: %v", err)
	}
	other := "t_role_" + strings.ToLower(rand.Text()[:12])
	if err := testutil.EnsureRoleWith(t, other, []string{"ALTER ROLE no_such_role_at_all NOCREATEDB"}); err == nil || !strings.Contains(err.Error(), other) {
		t.Errorf("a failing statement: %v", err)
	}
}

// The template's key covers what prepareDB runs before the migrations, not only the migrations: a
// change to store.SessionFunctionsSQL builds a new template rather than reusing a kept container's.
func TestTemplateKeyCoversThePreparation(t *testing.T) {
	migrationsOnly, err := testutil.MigrationHash()
	if err != nil {
		t.Fatal(err)
	}
	key, err := testutil.TemplateKey()
	if err != nil {
		t.Fatal(err)
	}
	changed, err := testutil.TemplateKeyOf(store.SessionFunctionsSQL + "\nSELECT 1;")
	if err != nil {
		t.Fatal(err)
	}
	same, err := testutil.TemplateKeyOf(store.SessionFunctionsSQL)
	if err != nil {
		t.Fatal(err)
	}
	if key == migrationsOnly || key == changed || key != same {
		t.Errorf("TemplateKey %s, migrations only %s, with a changed preparation %s, again %s: want it to follow the preparation",
			key, migrationsOnly, changed, same)
	}
}
