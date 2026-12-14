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

// Migrate applies every pending migration, forward only, connected as the migration owner at
// ownerURL. A session lock lets several crmd processes start at once: one migrates, the others wait
// and then find nothing to do. It returns the versions it applied (none when the database is current).
func Migrate(ctx context.Context, ownerURL string) ([]int64, error) {
	return migrate(ownerURL, func(p *goose.Provider) ([]*goose.MigrationResult, error) { return p.Up(ctx) })
}

// migrate applies migrations with up, under Migrate's lock.
func migrate(ownerURL string, up func(*goose.Provider) ([]*goose.MigrationResult, error)) ([]int64, error) {
	cfg, err := pgx.ParseConfig(ownerURL)
	if err != nil {
		// The parse error can quote the URL, password included.
		return nil, errors.New("store: the migration owner's database URL is not a valid connection string")
	}
	sqlDB := stdlib.OpenDB(*cfg)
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
