package store

import (
	"context"

	"github.com/pressly/goose/v3"
)

// MigrateTo applies the migrations up to and including version, as Migrate does, for the tests of
// what a migration does to the data that exists before it.
func MigrateTo(ctx context.Context, ownerURL string, version int64) ([]int64, error) {
	return migrate(ownerURL, func(p *goose.Provider) ([]*goose.MigrationResult, error) { return p.UpTo(ctx, version) })
}

// HeldToRLS is heldToRLS, exposed to the package's external tests.
var HeldToRLS = heldToRLS
