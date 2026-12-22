package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"github.com/chaordic-io/crm/server/migrations"
)

// QueryToolSetting is the session setting migration 28 reads: 'off' when the deployment runs without
// the query tool (WithoutQueryTool).
const QueryToolSetting = "crm.query_tool"

// MigrateOption changes how Migrate runs.
type MigrateOption func(*migrateOptions)

type migrateOptions struct{ queryToolOff bool }

// WithoutQueryTool migrates a database whose query role was not made safe by a superuser (a managed
// Postgres has none): migration 28 takes a query role that may still call the session functions, and
// still refuses one that is missing or misconfigured. The deployment then runs without the query tool
// (docs/SPEC.md §4.4, CRM_QUERY_TOOL=off); ReadAnalytics still refuses an unsafe role.
func WithoutQueryTool() MigrateOption {
	return func(o *migrateOptions) { o.queryToolOff = true }
}

// Migrate applies every pending migration, forward only, connected as the migration owner at
// ownerURL. A session lock lets several crmd processes start at once: one migrates, the others wait
// and then find nothing to do. It returns the versions it applied (none when the database is current).
func Migrate(ctx context.Context, ownerURL string, opts ...MigrateOption) ([]int64, error) {
	return migrate(ownerURL, func(p *goose.Provider) ([]*goose.MigrationResult, error) { return p.Up(ctx) }, opts...)
}

// migrate applies migrations with up, under Migrate's lock.
func migrate(ownerURL string, up func(*goose.Provider) ([]*goose.MigrationResult, error), opts ...MigrateOption) ([]int64, error) {
	var mo migrateOptions
	for _, o := range opts {
		o(&mo)
	}
	cfg, err := pgx.ParseConfig(ownerURL)
	if err != nil {
		// The parse error can quote the URL, password included.
		return nil, errors.New("store: the migration owner's database URL is not a valid connection string")
	}
	var connOpts []stdlib.OptionOpenDB
	if mo.queryToolOff {
		// Set after connecting, not in the startup packet: connection poolers refuse startup
		// parameters they don't know.
		connOpts = append(connOpts, stdlib.OptionAfterConnect(func(ctx context.Context, conn *pgx.Conn) error {
			_, serr := conn.Exec(ctx, "SET "+QueryToolSetting+" = 'off'")
			return serr //nolint:wrapcheck // wrapped by the caller, as every failed connection is
		}))
	}
	sqlDB := stdlib.OpenDB(*cfg, connOpts...)
	defer func() { _ = sqlDB.Close() }() // a failed close of a finished pool leaves nothing to do

	// A waiting start checks the lock every second (goose's default is every 5 s), for up to the same
	// 5 minutes in all.
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockTimeout(1, 300))
	if err != nil {
		return nil, fmt.Errorf("store: migration lock: %w", err)
	}
	p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS, goose.WithSessionLocker(locker))
	if err != nil {
		return nil, fmt.Errorf("store: migrations: %w", err)
	}
	results, err := up(p)
	if err != nil {
		return nil, fmt.Errorf("store: migrate: %w", err)
	}
	applied := make([]int64, 0, len(results))
	for _, r := range results {
		applied = append(applied, r.Source.Version)
	}
	return applied, nil
}
