package store_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// notNullViolation is SQLSTATE 23502: a NOT NULL column left without a value.
const notNullViolation = "23502"

// The constraints of migration 5 that only the database enforces (docs/SPEC.md §4.4): line colours
// and currency codes, motion types, win probabilities 0-100, rotting thresholds 1-365 or none,
// positions unique within their list, names unique among the records in use, and rows that never
// point into another workspace.
func TestCatalogueConstraints(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	line, pipeline := newID(t), newID(t)
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if err := execIn(t, s, ws, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	const insertLine = "INSERT INTO business_lines (workspace_id, id, name, colour, default_currency) VALUES ($1, $2, $3, $4, $5)"
	wantCode(t, execIn(t, s, ws, insertLine, ws, newID(t), "A", "purple", "EUR"), "23514", "a colour that is not a line colour")
	wantCode(t, execIn(t, s, ws, insertLine, ws, newID(t), "A", "indigo", "eur"), "23514", "a lower-case currency")
	mustExec(insertLine, ws, line, "Consulting", "teal", "CHF")

	const insertPipeline = "INSERT INTO pipelines (workspace_id, id, business_line_id, name, motion_type, position) VALUES ($1, $2, $3, $4, $5, $6)"
	wantCode(t, execIn(t, s, ws, insertPipeline, ws, newID(t), line, "P", "retail", 1), "23514", "an unknown motion type")
	mustExec(insertPipeline, ws, pipeline, line, "Projects", "consulting", 1)
	wantCode(t, execIn(t, s, ws, insertPipeline, ws, newID(t), line, "Other", "generic", 1), "23505", "a second pipeline at position 1")
	wantCode(t, execIn(t, s, ws, insertPipeline, ws, newID(t), line, "PROJECTS", "generic", 2), "23505", "a case-only duplicate pipeline name")
	mustExec("UPDATE pipelines SET archived_at = now() WHERE id = $1", pipeline)
	mustExec(insertPipeline, ws, newID(t), line, "Projects", "generic", 2) // the archived one no longer holds the name

	const insertStage = "INSERT INTO stages (workspace_id, id, pipeline_id, name, position, win_probability, rotting_days) VALUES ($1, $2, $3, $4, $5, $6, $7)"
	for _, c := range []struct {
		what        string
		probability int
		rotting     any
	}{
		{"a win probability of 101", 101, nil},
		{"a negative win probability", -1, nil},
		{"a rotting threshold of 0 days", 50, 0},
		{"a rotting threshold of 366 days", 50, 366},
	} {
		wantCode(t, execIn(t, s, ws, insertStage, ws, newID(t), pipeline, "S", 1, c.probability, c.rotting), "23514", c.what)
	}
	a, b := newID(t), newID(t)
	mustExec(insertStage, ws, a, pipeline, "Lead in", 1, 0, nil)
	mustExec(insertStage, ws, b, pipeline, "Won soon", 2, 100, 365)
	wantCode(t, execIn(t, s, ws, insertStage, ws, newID(t), pipeline, "LEAD IN", 3, 10, nil), "23505", "a case-only duplicate stage name")
	// Positions are checked at the end of the statement: one statement may swap them.
	mustExec("UPDATE stages SET position = 3 - position WHERE pipeline_id = $1", pipeline)
	wantCode(t, execIn(t, s, ws, "UPDATE stages SET position = 1 WHERE pipeline_id = $1", pipeline), "23505", "two stages at one position")

	const insertReason = "INSERT INTO lost_reasons (workspace_id, id, label, position) VALUES ($1, $2, $3, $4)"
	mustExec(insertReason, ws, newID(t), "Price", 1)
	wantCode(t, execIn(t, s, ws, insertReason, ws, newID(t), "price", 2), "23505", "a case-only duplicate lost reason")
	wantCode(t, execIn(t, s, ws, insertReason, ws, newID(t), " Timing", 2), "23514", "a padded lost reason")

	// Another workspace's rows cannot be named: its line, its pipeline.
	other := newWorkspace(t, s)
	wantCode(t, execIn(t, s, other, insertPipeline, other, newID(t), line, "Theirs", "generic", 1), "23503", "a pipeline in another workspace's line")
	wantCode(t, execIn(t, s, other, insertStage, other, newID(t), pipeline, "Theirs", 1, 10, nil), "23503", "a stage in another workspace's pipeline")
	err := execIn(t, s, other, "INSERT INTO products (workspace_id, id, business_line_id, name) VALUES ($1, $2, $3, 'X')", other, newID(t), line)
	wantCode(t, err, "23503", "a product in another workspace's line")
	if !store.ForeignKeyViolation(err, "") || !store.ForeignKeyViolation(err, "products_workspace_id_business_line_id_fkey") || store.ForeignKeyViolation(err, "stages_pipeline_fkey") {
		t.Errorf("ForeignKeyViolation does not recognise %v", err)
	}
}

func TestConstraintViolations(t *testing.T) {
	unique := &pgconn.PgError{Code: "23505", ConstraintName: "products_name"}
	wrapped := errors.Join(errors.New("context"), unique)
	if !store.UniqueViolation(wrapped, "products_name") || store.UniqueViolation(wrapped, "pipelines_name") || store.UniqueViolation(errors.New("x"), "products_name") {
		t.Error("UniqueViolation misreads its errors")
	}
	if store.ForeignKeyViolation(unique, "") || store.ForeignKeyViolation(nil, "") {
		t.Error("ForeignKeyViolation matches a unique violation or nil")
	}
	check := fmt.Errorf("insert: %w", &pgconn.PgError{Code: "23514", ConstraintName: "signals_properties_check"})
	if !store.CheckViolation(check, "signals_properties_check") || store.CheckViolation(check, "signals_type_check") ||
		store.CheckViolation(unique, "products_name") || store.CheckViolation(nil, "signals_properties_check") {
		t.Error("CheckViolation misreads its errors")
	}
	for code, want := range map[string]bool{"22P02": true, "22P05": true, "22021": true, "22003": true, "22001": false, "23514": false} {
		if got := store.InvalidValue(fmt.Errorf("insert: %w", &pgconn.PgError{Code: code})); got != want {
			t.Errorf("InvalidValue(%s) = %v, want %v", code, got, want)
		}
	}
	if store.InvalidValue(nil) || store.InvalidValue(errors.New("22P05")) {
		t.Error("InvalidValue matches an error that is not Postgres's")
	}
}

// Transient is true exactly for a deadlock or a serialization failure, however deeply wrapped.
func TestTransient(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		code := rapid.OneOf(rapid.SampledFrom([]string{"40P01", "40001", "40000", "23505", "55P03"}), rapid.StringMatching(`[0-9A-Z]{5}`)).Draw(t, "code")
		var err error = &pgconn.PgError{Code: code}
		for range rapid.IntRange(0, 3).Draw(t, "wraps") {
			err = fmt.Errorf("context: %w", err)
		}
		if got, want := store.Transient(err), code == "40P01" || code == "40001"; got != want {
			t.Fatalf("Transient(%s) = %v, want %v", code, got, want)
		}
	})
	if store.Transient(nil) || store.Transient(errors.New("40P01")) {
		t.Error("Transient matches an error that is not Postgres's")
	}
}

// Migration 5 gives the business lines that exist before it the colour indigo and the currency EUR,
// leaves them in use, and then drops both defaults so every line created after it names its own
// (docs/SPEC.md §4.4).
func TestBusinessLineBackfill(t *testing.T) {
	d := testutil.NewEmptyDB(t)
	if _, err := store.MigrateTo(t.Context(), d.OwnerURL, 4); err != nil {
		t.Fatalf("migrate to 4: %v", err)
	}
	s := store.New(d.App)
	ws, _ := newEarlyWorkspace(t, s)
	line := newID(t)
	if err := execIn(t, s, ws, `INSERT INTO business_lines (workspace_id, id, name) VALUES ($1, $2, 'Advisory')`, ws, line); err != nil {
		t.Fatalf("a line under migration 4: %v", err)
	}
	if _, err := store.Migrate(t.Context(), d.OwnerURL); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	var (
		colour, currency string
		archived         *time.Time
	)
	err := d.Superuser(t).QueryRow(t.Context(), `SELECT colour, default_currency, archived_at FROM business_lines WHERE id = $1`, line).
		Scan(&colour, &currency, &archived)
	if err != nil {
		t.Fatal(err)
	}
	if colour != "indigo" || currency != "EUR" || archived != nil {
		t.Errorf("backfilled line: colour %q, currency %q, archived %v; want indigo, EUR, in use", colour, currency, archived)
	}
	err = execIn(t, s, ws, `INSERT INTO business_lines (workspace_id, id, name, default_currency) VALUES ($1, $2, 'Sales', 'CHF')`, ws, newID(t))
	wantCode(t, err, notNullViolation, "a line without a colour after migration 5")
	err = execIn(t, s, ws, `INSERT INTO business_lines (workspace_id, id, name, colour) VALUES ($1, $2, 'Sales', 'blue')`, ws, newID(t))
	wantCode(t, err, notNullViolation, "a line without a currency after migration 5")
}
