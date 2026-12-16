package testutil

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/moby/moby/client"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/migrations"
)

// PostgresImage is the test database: the latest stable Postgres, pinned by digest.
const PostgresImage = "postgres:19.0-alpine3.25@sha256:5ff02674c0b20dbb699e58729e56619dec69c9f3f691f303b629c0326f552c89"

// RyukImage is the reaper testcontainers starts unless Ryuk is disabled (its default image, by tag),
// pinned by the tag's index digest: the reaper runs with the Docker socket mounted, so the image must be
// exactly the one reviewed. Before the container starts, pinReaper pulls it by digest and tags it with
// the tag testcontainers asks for, which it then finds locally instead of pulling by tag. Where a Docker
// Hub image prefix is configured (TESTCONTAINERS_HUB_IMAGE_NAME_PREFIX or hub.image.name.prefix),
// testcontainers asks for the prefixed name, so pinReaper pulls the digest from the prefixed repository
// and tags the prefixed name. Update it with testcontainers-go: pinReaper fails when the tag no longer
// matches.
const RyukImage = "testcontainers/ryuk:0.14.0@sha256:7c1a8a9a47c780ed0f983770a662f80deb115d95cce3e2daa3d12115b8cd28f0"

// Roles and passwords in the test container. The passwords are test values for a throwaway container.
const (
	OwnerRole     = "crm_owner"
	ownerPassword = "owner-test-password"
	appPassword   = "app-test-password"
	superUser     = "postgres"
	superPassword = "super-test-password"
)

// DB is one test's own database, cloned from the migrated template (or empty, from NewEmptyDB).
type DB struct {
	// Name is the database's name.
	Name string
	// App is a pool connected as the app role (store.AppRole), held to row-level security.
	App *pgxpool.Pool
	// Owner is a pool connected as the migration owner, which owns the tables (and is held to
	// row-level security too: FORCE).
	Owner *pgxpool.Pool
	// AppURL and OwnerURL are the connection URLs of the two roles.
	AppURL, OwnerURL string

	srv *server
}

// Superuser returns a pool connected to this database as the container's superuser, closed when the
// test ends: for tests that change what the app and owner roles may not (ownership, role membership).
func (d *DB) Superuser(tb testing.TB) *pgxpool.Pool {
	tb.Helper()
	pool, err := pgxpool.New(tb.Context(), d.srv.url(superUser, superPassword, d.Name))
	if err != nil {
		tb.Fatalf("superuser pool: %v", err)
	}
	tb.Cleanup(pool.Close)
	return pool
}

// NewRole creates a role of the test's own, with the CREATE ROLE options given (NOLOGIN when they say
// nothing else), and returns its name. Roles belong to the cluster, so tests running at the same time
// share them: give one only to the roles of this test. When the test ends, what it owns in this
// database goes back to the migration owner and the role is dropped, its memberships with it.
func (d *DB) NewRole(tb testing.TB, options string) string {
	tb.Helper()
	name := "t_role_" + strings.ToLower(rand.Text()[:12])
	if _, err := d.srv.admin.Exec(tb.Context(), "CREATE ROLE "+pgx.Identifier{name}.Sanitize()+" "+options); err != nil {
		tb.Fatalf("create role: %v", err)
	}
	tb.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		conn, err := pgx.Connect(ctx, d.srv.url(superUser, superPassword, d.Name))
		if err != nil {
			tb.Errorf("drop role %s: %v", name, err)
			return
		}
		defer func() { _ = conn.Close(ctx) }() // a failed close of a finished connection leaves nothing to do
		role := pgx.Identifier{name}.Sanitize()
		for _, q := range []string{
			"REASSIGN OWNED BY " + role + " TO " + OwnerRole,
			"DROP OWNED BY " + role,
			"DROP ROLE " + role,
		} {
			if _, err := conn.Exec(ctx, q); err != nil {
				tb.Errorf("drop role %s: %s: %v", name, q, err)
				return
			}
		}
	})
	return name
}

// NewDB returns a fresh database with every migration applied, cloned from a template database per
// migration hash in the one Postgres container shared by the test run. It is dropped when the test ends.
func NewDB(tb testing.TB) *DB {
	tb.Helper()
	srv := sharedServer(tb)
	tmpl, err := srv.template(tb.Context())
	if err != nil {
		tb.Fatalf("test database template: %v", err)
	}
	return srv.newDB(tb, tmpl)
}

// NewEmptyDB returns a fresh database without migrations, owned by the migration owner, as a
// deployment hands it to the first migration (prepared by the superuser: store.SessionFunctionsSQL).
func NewEmptyDB(tb testing.TB) *DB {
	tb.Helper()
	srv := sharedServer(tb)
	d := srv.newDB(tb, "template0")
	if err := srv.prepareDB(tb.Context(), d.Name); err != nil {
		tb.Fatalf("test database: %v", err)
	}
	return d
}

// server is the shared Postgres container, reached as the superuser.
type server struct {
	addr  string // host:port
	admin *pgxpool.Pool

	mu        sync.Mutex
	templates map[string]string // migration hash → template database
}

var shared struct {
	once sync.Once
	srv  *server
	err  error
}

func sharedServer(tb testing.TB) *server {
	tb.Helper()
	shared.once.Do(func() {
		// Not the test's context: the container outlives this test, and the run's other packages
		// share it (reused by name for the test run's session; Ryuk removes it when the run ends).
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		shared.srv, shared.err = startServer(ctx)
	})
	if shared.err != nil {
		tb.Fatalf("test Postgres: %v", shared.err)
	}
	return shared.srv
}

func startServer(ctx context.Context) (*server, error) {
	if err := pinReaper(ctx, os.Getenv, testcontainers.ReadConfig().Config.HubImageNamePrefix); err != nil {
		return nil, err
	}
	ctr, err := runContainer(ctx, func(ctx context.Context) (*tcpostgres.PostgresContainer, error) {
		return tcpostgres.Run(ctx, PostgresImage,
			tcpostgres.WithDatabase("postgres"),
			tcpostgres.WithUsername(superUser),
			tcpostgres.WithPassword(superPassword),
			tcpostgres.BasicWaitStrategies(),
			testcontainers.WithReuseByName(containerName(os.Getenv)),
			// Durability is not needed for a throwaway database; speed is. The lock table is
			// deploy/compose.yml's (MaxLocksPerTransaction).
			testcontainers.WithCmdArgs("-c", "fsync=off", "-c", "synchronous_commit=off",
				"-c", "full_page_writes=off", "-c", "max_connections=500",
				"-c", "max_locks_per_transaction="+strconv.Itoa(MaxLocksPerTransaction)),
		)
	}, nil) // shared by name: never removed between attempts
	if err != nil {
		return nil, fmt.Errorf("start container: %w", err)
	}
	addr, err := reachableAddr(ctx, ctr, "5432/tcp")
	if err != nil {
		return nil, err
	}
	srv := &server{addr: addr, templates: map[string]string{}}
	if srv.admin, err = pgxpool.New(ctx, srv.url(superUser, superPassword, "postgres")); err != nil {
		return nil, fmt.Errorf("connect as superuser: %w", err)
	}
	if err := srv.checkSettings(ctx); err != nil {
		srv.admin.Close()
		return nil, err
	}
	if err := srv.createRoles(ctx); err != nil {
		srv.admin.Close()
		return nil, err
	}
	return srv, nil
}

// MaxLocksPerTransaction is the lock table's size per backend, as deploy/compose.yml sets it for
// production (TestComposeLockTable in server/internal/csvimport pins the two together).
const MaxLocksPerTransaction = 1024

// checkSettings refuses a container started with other server settings than startServer gives: one
// reused by name (without Ryuk, the name is per image) from before a setting changed keeps its old
// ones, which only a new container takes.
func (s *server) checkSettings(ctx context.Context) error {
	var locks string
	if err := s.admin.QueryRow(ctx, "SHOW max_locks_per_transaction").Scan(&locks); err != nil {
		return fmt.Errorf("read the settings: %w", err)
	}
	return lockSettingError(locks, containerName(os.Getenv))
}

// lockSettingError is why a container whose max_locks_per_transaction is locks cannot be used (nil:
// it can).
func lockSettingError(locks, container string) error {
	if locks != strconv.Itoa(MaxLocksPerTransaction) {
		return fmt.Errorf("the test container runs with max_locks_per_transaction %s, not %d: it was started before the setting changed; remove it (docker rm -f %s)",
			locks, MaxLocksPerTransaction, container)
	}
	return nil
}

// ryukDisabled reports whether testcontainers runs without its reaper (TESTCONTAINERS_RYUK_DISABLED).
func ryukDisabled(getenv func(string) string) bool {
	off, _ := strconv.ParseBool(getenv("TESTCONTAINERS_RYUK_DISABLED"))
	return off
}

// pinReaper makes the reaper testcontainers will start the image RyukImage names by digest: it pulls
// that digest (the daemon verifies the content against it) unless present, and tags it with the tag
// testcontainers starts, under hubPrefix (testcontainers' Docker Hub image prefix) when one is set.
// Nothing to do when Ryuk is disabled.
func pinReaper(ctx context.Context, getenv func(string) string, hubPrefix string) error {
	if ryukDisabled(getenv) {
		return nil
	}
	tag, _, _ := strings.Cut(RyukImage, "@")
	// Deprecated, but the only public name of the reaper image testcontainers starts: read so that the
	// pin cannot silently stop applying when testcontainers-go moves to another tag.
	starts := testcontainers.ReaperDefaultImage //nolint:staticcheck // SA1019: see the comment above.
	if tag != starts {
		return fmt.Errorf("testcontainers starts reaper %s, RyukImage pins %s: update RyukImage", starts, tag)
	}
	byDigest, tag := reaperRefs(hubPrefix)
	cli, err := testcontainers.NewDockerClientWithOpts(ctx)
	if err != nil {
		return fmt.Errorf("docker client: %w", err)
	}
	defer func() { _ = cli.Close() }() // a failed close of a finished client leaves nothing to do
	if _, err := cli.ImageInspect(ctx, byDigest); err != nil {
		pull, err := cli.ImagePull(ctx, byDigest, client.ImagePullOptions{})
		if err != nil {
			return fmt.Errorf("pull %s: %w", byDigest, err)
		}
		defer func() { _ = pull.Close() }() // the pull's outcome is Wait's
		if err := pull.Wait(ctx); err != nil {
			return fmt.Errorf("pull %s: %w", byDigest, err)
		}
	}
	if _, err := cli.ImageTag(ctx, client.ImageTagOptions{Source: byDigest, Target: tag}); err != nil {
		return fmt.Errorf("tag %s as %s: %w", byDigest, tag, err)
	}
	return nil
}

// reaperRefs is the pinned reaper by digest and the tag testcontainers starts it by, both under the
// Docker Hub image prefix when one is set: testcontainers prepends the prefix to every Docker Hub image
// it starts (its prependHubRegistry substitutor), the reaper's included.
func reaperRefs(hubPrefix string) (byDigest, tag string) {
	tag, digest, _ := strings.Cut(RyukImage, "@")
	if hubPrefix != "" {
		tag = path.Join(hubPrefix, tag)
	}
	repo := tag[:strings.LastIndex(tag, ":")]
	return repo + "@" + digest, tag
}

// containerName names the shared container. With Ryuk (the default) it is the test run's: the run's
// packages share it and Ryuk removes it when the run ends. Where Ryuk is disabled
// (TESTCONTAINERS_RYUK_DISABLED, as in the agent sandbox) nothing would remove it, so every run reuses
// one container per image instead of leaving one behind each time.
func containerName(getenv func(string) string) string {
	return reuseName("postgres", PostgresImage, getenv)
}

// reachableAddr is the container's published port when this process can reach it, otherwise the
// container's own address on its network: a test process running in a container on the same
// (rootless) daemon reaches published ports only through the network's gateway, which testcontainers
// detects only in Docker containers (/.dockerenv), not in Podman ones.
func reachableAddr(ctx context.Context, ctr testcontainers.Container, port string) (string, error) {
	host, err := ctr.Host(ctx)
	if err != nil {
		return "", fmt.Errorf("container host: %w", err)
	}
	mapped, err := ctr.MappedPort(ctx, port)
	if err != nil {
		return "", fmt.Errorf("container port: %w", err)
	}
	ip, err := ctr.ContainerIP(ctx)
	if err != nil {
		return "", fmt.Errorf("container address: %w", err)
	}
	inner, _, _ := strings.Cut(port, "/")
	return firstDialable(ctx, net.JoinHostPort(host, mapped.Port()), net.JoinHostPort(ip, inner))
}

// firstDialable returns the first address that accepts a TCP connection.
func firstDialable(ctx context.Context, addrs ...string) (string, error) {
	d := net.Dialer{Timeout: 2 * time.Second}
	for _, addr := range addrs {
		conn, err := d.DialContext(ctx, "tcp", addr)
		if err == nil {
			_ = conn.Close() // only the dial mattered
			return addr, nil
		}
	}
	return "", fmt.Errorf("none of %v is reachable from this process", addrs)
}

func (s *server) url(user, password, dbname string) string {
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(user, password),
		Host:     s.addr,
		Path:     "/" + dbname,
		RawQuery: "sslmode=disable",
	}
	return u.String()
}

// createRoles creates the migration owner and the app role as a deployment would: neither is a
// superuser, and the app role is held to row-level security. Roles belong to the cluster, so the test
// run's packages share them; a lock keeps their concurrent first runs apart.
func (s *server) createRoles(ctx context.Context) error {
	return s.locked(ctx, "roles", func(conn *pgxpool.Conn) error {
		if err := ensureRole(ctx, conn, OwnerRole, ownerPassword); err != nil {
			return err
		}
		if err := ensureRole(ctx, conn, store.AppRole, appPassword); err != nil {
			return err
		}
		return ensureQueryRole(ctx, conn)
	})
}

// ensureQueryRole creates the query role (store.QueryRole) unless it exists, and gives it its
// attributes and its grant to the app role (store.QueryRoleStatements), as deploy/compose.yml's db-init
// does.
func ensureQueryRole(ctx context.Context, conn *pgxpool.Conn) error {
	return ensureRoleWith(ctx, conn, store.QueryRole, store.QueryRoleStatements)
}

// ensureRoleWith creates the role (NOLOGIN) unless it exists, then runs the statements, which give it
// what it should have; each must be idempotent.
func ensureRoleWith(ctx context.Context, conn *pgxpool.Conn, name string, stmts []string) error {
	var exists bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT FROM pg_roles WHERE rolname = $1)", name).Scan(&exists); err != nil {
		return fmt.Errorf("look up role %s: %w", name, err)
	}
	if !exists {
		stmts = append([]string{"CREATE ROLE " + pgx.Identifier{name}.Sanitize() + " NOLOGIN"}, stmts...)
	}
	for _, q := range stmts {
		if _, err := conn.Exec(ctx, q); err != nil {
			return fmt.Errorf("role %s: %s: %w", name, q, err)
		}
	}
	return nil
}

// prepareDB does in the database what a deployment's superuser does before the first migration
// (store.SessionFunctionsSQL): the query role may not execute the functions that change a session.
func (s *server) prepareDB(ctx context.Context, name string) error {
	conn, err := pgx.Connect(ctx, s.url(superUser, superPassword, name))
	if err != nil {
		return fmt.Errorf("prepare %s: %w", name, err)
	}
	defer func() { _ = conn.Close(ctx) }() // a failed close of a finished connection leaves nothing to do
	if _, err := conn.Exec(ctx, store.SessionFunctionsSQL); err != nil {
		return fmt.Errorf("prepare %s: %w", name, err)
	}
	return nil
}

// ensureRole creates a login role that is no superuser and is held to row-level security, unless it
// exists already (from another package of the run, or an earlier run in a reused container).
func ensureRole(ctx context.Context, conn *pgxpool.Conn, name, password string) error {
	var exists bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT FROM pg_roles WHERE rolname = $1)", name).Scan(&exists); err != nil {
		return fmt.Errorf("look up role %s: %w", name, err)
	}
	if exists {
		return nil
	}
	// CREATE ROLE takes no bind parameters; the password is a constant of this package.
	sql := fmt.Sprintf("CREATE ROLE %s LOGIN NOSUPERUSER NOBYPASSRLS PASSWORD '%s'", pgx.Identifier{name}.Sanitize(), password)
	if _, err := conn.Exec(ctx, sql); err != nil {
		return fmt.Errorf("create role %s: %w", name, err)
	}
	return nil
}

// locked runs fn holding a session advisory lock named key, on one superuser connection.
func (s *server) locked(ctx context.Context, key string, fn func(*pgxpool.Conn) error) error {
	conn, err := s.admin.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire admin connection: %w", err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock(hashtext($1))", "crm-testutil-"+key); err != nil {
		return fmt.Errorf("lock %s: %w", key, err)
	}
	defer func() {
		// The connection goes back to the pool, so the lock must not stay with it.
		_, _ = conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock(hashtext($1))", "crm-testutil-"+key)
	}()
	return fn(conn)
}

// MigrationHash is the SHA-256 of the embedded migrations, names and contents.
func MigrationHash() (string, error) {
	return templateKey("")
}

// TemplateKey names the template: the SHA-256 of the embedded migrations and of what prepareDB runs
// before them (store.SessionFunctionsSQL), so a change to either builds a new template rather than
// reusing one prepared with the old text in a container kept from an earlier run.
func TemplateKey() (string, error) {
	return templateKey(store.SessionFunctionsSQL)
}

// templateKey is the SHA-256 of the embedded migrations, names and contents, and then of preparation
// when it is not empty.
func templateKey(preparation string) (string, error) {
	names, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		return "", fmt.Errorf("list migrations: %w", err)
	}
	sort.Strings(names)
	h := sha256.New()
	for _, n := range names {
		b, err := fs.ReadFile(migrations.FS, n)
		if err != nil {
			return "", fmt.Errorf("read migration %s: %w", n, err)
		}
		_, _ = fmt.Fprintf(h, "%s\x00%d\x00", n, len(b)) // a hash.Hash never fails to write
		_, _ = h.Write(b)
	}
	if preparation != "" {
		_, _ = fmt.Fprintf(h, "prepare\x00%d\x00%s", len(preparation), preparation) // a hash.Hash never fails to write
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// template returns the template database for the current migrations and preparation, creating and
// migrating it once per key (TemplateKey) in the container (other packages of the run may have done so
// already).
func (s *server) template(ctx context.Context) (string, error) {
	hash, err := TemplateKey()
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if name, ok := s.templates[hash]; ok {
		return name, nil
	}
	name := "tmpl_" + hash[:16]
	err = s.locked(ctx, name, func(conn *pgxpool.Conn) error {
		var exists bool
		if qerr := conn.QueryRow(ctx, "SELECT EXISTS (SELECT FROM pg_database WHERE datname = $1)", name).Scan(&exists); qerr != nil {
			return fmt.Errorf("look up template: %w", qerr)
		}
		if exists {
			return nil
		}
		return s.buildTemplate(ctx, conn, name)
	})
	if err != nil {
		return "", err
	}
	s.templates[hash] = name
	return name, nil
}

// buildTemplate creates the template database name with every migration applied. It is built under
// another name and renamed when complete, so a run that died half-way leaves no template that looks
// finished.
func (s *server) buildTemplate(ctx context.Context, conn *pgxpool.Conn, name string) error {
	building := pgx.Identifier{name + "_building"}.Sanitize()
	for _, q := range []string{
		"DROP DATABASE IF EXISTS " + building + " WITH (FORCE)",
		"CREATE DATABASE " + building + " OWNER " + OwnerRole + " TEMPLATE template0",
	} {
		if _, err := conn.Exec(ctx, q); err != nil {
			return fmt.Errorf("create template: %w", err)
		}
	}
	if err := s.prepareDB(ctx, name+"_building"); err != nil {
		return err
	}
	if _, err := store.Migrate(ctx, s.url(OwnerRole, ownerPassword, name+"_building")); err != nil {
		return fmt.Errorf("migrate template: %w", err)
	}
	final := pgx.Identifier{name}.Sanitize()
	for _, q := range []string{
		"ALTER DATABASE " + building + " RENAME TO " + final,
		"ALTER DATABASE " + final + " WITH IS_TEMPLATE true ALLOW_CONNECTIONS false",
	} {
		if _, err := conn.Exec(ctx, q); err != nil {
			return fmt.Errorf("finish template: %w", err)
		}
	}
	return nil
}

// newDB clones tmpl into a database of the test's own, dropped when the test ends.
func (s *server) newDB(tb testing.TB, tmpl string) *DB {
	tb.Helper()
	ctx := tb.Context()
	name := "t_" + rand.Text()[:20]
	if err := s.createDB(ctx, name, tmpl); err != nil {
		tb.Fatalf("create test database: %v", err)
	}
	tb.Cleanup(func() {
		// The test's context is canceled by now.
		dropCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := s.admin.Exec(dropCtx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)"); err != nil {
			tb.Errorf("drop test database %s: %v", name, err)
		}
	})
	d := &DB{
		Name:     name,
		AppURL:   s.url(store.AppRole, appPassword, name),
		OwnerURL: s.url(OwnerRole, ownerPassword, name),
		srv:      s,
	}
	var err error
	if d.App, err = pgxpool.New(ctx, d.AppURL); err != nil {
		tb.Fatalf("app pool: %v", err)
	}
	tb.Cleanup(d.App.Close)
	if d.Owner, err = pgxpool.New(ctx, d.OwnerURL); err != nil {
		tb.Fatalf("owner pool: %v", err)
	}
	tb.Cleanup(d.Owner.Close)
	return d
}

// createDB creates name from tmpl, retrying while another clone holds the template (Postgres refuses
// a template that other sessions are using).
func (s *server) createDB(ctx context.Context, name, tmpl string) error {
	q := fmt.Sprintf("CREATE DATABASE %s TEMPLATE %s OWNER %s",
		pgx.Identifier{name}.Sanitize(), pgx.Identifier{tmpl}.Sanitize(), OwnerRole)
	for attempt := 0; ; attempt++ {
		_, err := s.admin.Exec(ctx, q)
		var pgErr *pgconn.PgError
		if err == nil || attempt >= 50 || !errors.As(err, &pgErr) || pgErr.Code != "55006" { // object_in_use
			if err != nil {
				return fmt.Errorf("clone %s: %w", tmpl, err)
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("clone %s: %w", tmpl, ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
}
