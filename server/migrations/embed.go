// Package migrations holds the database migrations (goose SQL files, numbered 1..n without gaps,
// forward only), embedded into crmd. They run as the migration owner on `crmd serve` start and by
// `crmd admin migrate` (docs/SPEC.md §4.4).
package migrations

import "embed"

// FS holds the migration files.
//
//go:embed *.sql
var FS embed.FS
