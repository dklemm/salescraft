package store_test

import (
	"io/fs"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3/lock"

	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/migrations"
)

var migrationName = regexp.MustCompile(`^(\d{5})_[a-z0-9]+(?:_[a-z0-9]+)*\.sql$`)

// migrationVersions returns the versions of the embedded migrations, failing on a misnamed file.
func migrationVersions(t *testing.T) []int64 {
	t.Helper()
	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		t.Fatal(err)
	}
	var versions []int64
	for _, e := range entries {
		m := migrationName.FindStringSubmatch(e.Name())
		if m == nil {
			t.Errorf("migration %q is not named NNNNN_lower_snake_case.sql", e.Name())
			continue
		}
		v, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		versions = append(versions, v)
	}
	return versions
}

// Migration numbers run 1..n without gaps or duplicates (forward only: a new migration takes n+1).
func TestMigrationNumbersHaveNoGaps(t *testing.T) {
	versions := migrationVersions(t)
	if len(versions) == 0 {
		t.Fatal("no migrations embedded")
	}
	slices.Sort(versions)
	for i, v := range versions {
		if v != int64(i+1) {
			t.Fatalf("migration versions %v: want 1..%d without gaps or duplicates", versions, len(versions))
		}
	}
}

// Migrations are forward only: none has a Down section.
func TestMigrationsAreForwardOnly(t *testing.T) {
	err := fs.WalkDir(migrations.FS, ".", func(path string, _ fs.DirEntry, err error) error {
		if err != nil || path == "." {
			return err
		}
		b, err := fs.ReadFile(migrations.FS, path)
		if err != nil {
			return err
		}
		if strings.Contains(string(b), "+goose Down") {
			t.Errorf("%s has a Down section; migrations are forward only", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Migrating an empty database applies every migration; a second start finds nothing to do and leaves a
// working database.
func TestMigrateEmptyDatabaseTwice(t *testing.T) {
	d := testutil.NewEmptyDB(t)
	want := migrationVersions(t)
	slices.Sort(want)

	applied, err := store.Migrate(t.Context(), d.OwnerURL)
	if err != nil {
		t.Fatalf("first migrate: %v", err)
	}
	if !slices.Equal(applied, want) {
		t.Errorf("first migrate applied %v, want %v", applied, want)
	}
	applied, err = store.Migrate(t.Context(), d.OwnerURL)
	if err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	if len(applied) != 0 {
		t.Errorf("second migrate applied %v, want nothing", applied)
	}

	s := store.New(d.App)
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.WithTenant(t.Context(), id, func(q *db.Queries, _ pgx.Tx) error { return createWorkspace(t.Context(), q, id) }); err != nil {
		t.Errorf("the migrated database does not take a workspace: %v", err)
	}
}

// Several crmd processes starting at once migrate once: they wait for goose's session lock, so none
// migrates while another holds it, none fails, and every migration is applied exactly once. The test
// holds the lock first, as a migrating process would, so the starts must wait for it.
func TestMigrateConcurrently(t *testing.T) {
	d := testutil.NewEmptyDB(t)
	want := migrationVersions(t)
	slices.Sort(want)
	ctx := t.Context()
	holder, err := d.Owner.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Release()
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_lock($1)", lock.DefaultLockID); err != nil {
		t.Fatal(err)
	}

	const starts = 4
	results := make([][]int64, starts)
	errs := make([]error, starts)
	finished := make(chan int, starts)
	var wg sync.WaitGroup
	for i := range starts {
		wg.Go(func() {
			results[i], errs[i] = store.Migrate(ctx, d.OwnerURL)
			finished <- i
		})
	}
	select {
	case i := <-finished:
		t.Errorf("start %d finished while another session held the migration lock", i)
	case <-time.After(time.Second):
	}
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_unlock($1)", lock.DefaultLockID); err != nil {
		t.Fatal(err)
	}
	wg.Wait()

	var applied []int64
	for i := range starts {
		if errs[i] != nil {
			t.Errorf("start %d: %v", i, errs[i])
		}
		applied = append(applied, results[i]...)
	}
	slices.Sort(applied)
	if !slices.Equal(applied, want) {
		t.Errorf("the starts applied %v together, want each of %v once", applied, want)
	}
	id := newID(t)
	if err := store.New(d.App).WithTenant(ctx, id, func(q *db.Queries, _ pgx.Tx) error { return createWorkspace(ctx, q, id) }); err != nil {
		t.Errorf("the migrated database does not take a workspace: %v", err)
	}
}

// The app role may not run migrations: it can create nothing in the schema.
func TestAppRoleCannotMigrate(t *testing.T) {
	d := testutil.NewDB(t)
	if _, err := d.App.Exec(t.Context(), "CREATE TABLE sneaky (id int)"); err == nil {
		t.Error("the app role created a table")
	}
	var n int
	if err := d.App.QueryRow(t.Context(), "SELECT count(*) FROM goose_db_version").Scan(&n); err == nil {
		t.Error("the app role reads the migration table")
	}
}

func TestMigrateErrorsHideThePassword(t *testing.T) {
	const secret = "owner-secret-pw"
	for _, url := range []string{
		"postgres://crm_owner:" + secret + "@db:notaport/crm",
		"postgres://crm_owner:" + secret + "@127.0.0.1:1/crm?connect_timeout=2",
	} {
		_, err := store.Migrate(t.Context(), url)
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("Migrate(%s) = %v, want an error without the password", strings.ReplaceAll(url, secret, "xxx"), err)
		}
	}
}

// A workspace id must be a UUIDv7 (docs/SPEC.md §4.4) and the slug and locale valid.
func TestWorkspaceConstraints(t *testing.T) {
	s, _ := newStore(t)
	v4 := uuid.New()
	err := s.WithTenant(t.Context(), v4, func(q *db.Queries, _ pgx.Tx) error { return createWorkspace(t.Context(), q, v4) })
	wantCode(t, err, "23514", "a UUIDv4 workspace id") // check_violation

	for _, p := range []db.CreateWorkspaceParams{
		{Slug: "Not A Slug", Name: "x", DefaultLocale: "en-US"},
		{Slug: randomSlug(), Name: "  ", DefaultLocale: "en-US"},
		{Slug: randomSlug(), Name: "x", DefaultLocale: "pt-BR"},
	} {
		p.ID = newID(t)
		wantCode(t, insertWorkspace(t, s, p), "23514", "workspace "+p.Slug+"/"+p.Name+"/"+p.DefaultLocale)
	}

	a, err := getWorkspace(t, s, newWorkspace(t, s))
	if err != nil {
		t.Fatal(err)
	}
	err = insertWorkspace(t, s, db.CreateWorkspaceParams{ID: newID(t), Slug: a.Slug, Name: "x", DefaultLocale: "en-US"})
	wantCode(t, err, "23505", "a second workspace with the same slug") // unique_violation
}
