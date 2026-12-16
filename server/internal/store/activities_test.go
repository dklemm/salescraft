package store_test

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The constraints of migration 9 that only the database enforces (docs/SPEC.md §3.7, §4.4): an
// activity is due on a day or at a time, exactly one; activities and notes are linked to a record, and
// one linked to a deal holds the deal's line and no other; an activity is done by someone exactly when
// it is done; a type's key is never a built-in one; and removing a member leaves their activities
// unassigned.
func TestActivityConstraints(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if err := execIn(t, s, ws, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	user, err := insertUserID(t, s)
	if err != nil {
		t.Fatal(err)
	}
	mustExec("INSERT INTO memberships (workspace_id, id, user_id, role, all_lines) VALUES ($1, $2, $3, 'member', true)", ws, newID(t), user)
	line, otherLine, pipe, stage, deal, person := newID(t), newID(t), newID(t), newID(t), newID(t), newID(t)
	for i, l := range []any{line, otherLine} {
		mustExec("INSERT INTO business_lines (workspace_id, id, name, colour, default_currency) VALUES ($1, $2, $3, 'teal', 'EUR')", ws, l, []string{"A", "B"}[i])
	}
	mustExec("INSERT INTO pipelines (workspace_id, id, business_line_id, name, motion_type, position) VALUES ($1, $2, $3, 'P', 'generic', 1)", ws, pipe, line)
	mustExec("INSERT INTO stages (workspace_id, id, pipeline_id, name, position, win_probability) VALUES ($1, $2, $3, 'S', 1, 10)", ws, stage, pipe)
	mustExec(`INSERT INTO deals (workspace_id, id, business_line_id, pipeline_id, stage_id, motion_type, title, currency, rank, created_by_kind)
		VALUES ($1, $2, $3, $4, $5, 'generic', 'Deal', 'EUR', 'i', 'user')`, ws, deal, line, pipe, stage)
	mustExec("INSERT INTO people (workspace_id, id, name, created_by_kind) VALUES ($1, $2, 'Anna', 'user')", ws, person)

	const insertActivity = `INSERT INTO activities (workspace_id, id, type, subject, due_date, due_at, deal_id, person_id, business_line_id, assignee_id, created_by_kind)
		VALUES ($1, $2, 'call', 'Call', $3, $4, $5, $6, $7, $8, 'user')`
	const checkViolation, fkViolation = "23514", "23503"
	wantConstraint(t, execIn(t, s, ws, insertActivity, ws, newID(t), "2030-01-01", "2030-01-01T10:00:00Z", nil, person, nil, nil), "activities_due", "both a day and a time")
	wantCode(t, execIn(t, s, ws, insertActivity, ws, newID(t), nil, nil, nil, person, nil, nil), "23502", "neither a day nor a time (due_key, NOT NULL)")
	wantConstraint(t, execIn(t, s, ws, insertActivity, ws, newID(t), "2030-01-01", nil, nil, nil, nil, nil), "activities_linked", "linked to nothing")
	wantConstraint(t, execIn(t, s, ws, insertActivity, ws, newID(t), "2030-01-01", nil, deal, nil, nil, nil), "activities_line", "a deal without its line")
	wantConstraint(t, execIn(t, s, ws, insertActivity, ws, newID(t), "2030-01-01", nil, nil, person, line, nil), "activities_line", "a line without a deal")
	wantCode(t, execIn(t, s, ws, insertActivity, ws, newID(t), "2030-01-01", nil, deal, nil, otherLine, nil), fkViolation, "a deal with another line")
	activity := newID(t)
	mustExec(insertActivity, ws, activity, "2030-01-01", nil, deal, person, line, user)

	for _, c := range []struct{ what, set string }{
		{"done by nobody", "done_at = now()"},
		{"done by someone, not done", "done_by_kind = 'user'"},
		{"an unknown type key", "type = 'Big call'"},
		{"a padded subject", "subject = ' Call'"},
		{"a duration over a day", "duration_minutes = 1441"},
	} {
		wantCode(t, execIn(t, s, ws, "UPDATE activities SET "+c.set+" WHERE id = $1", activity), checkViolation, c.what)
	}
	mustExec("UPDATE activities SET done_at = now(), done_by_kind = 'user', done_by_id = $2 WHERE id = $1", activity, user)

	const insertNote = `INSERT INTO notes (workspace_id, id, body, deal_id, person_id, business_line_id, author_kind) VALUES ($1, $2, $3, $4, $5, $6, 'user')`
	wantConstraint(t, execIn(t, s, ws, insertNote, ws, newID(t), "x", nil, nil, nil), "notes_linked", "a note about nothing")
	wantConstraint(t, execIn(t, s, ws, insertNote, ws, newID(t), "x", deal, nil, nil), "notes_line", "a note of a deal without its line")
	wantCode(t, execIn(t, s, ws, insertNote, ws, newID(t), " \n", nil, person, nil), checkViolation, "a blank note")
	mustExec(insertNote, ws, newID(t), "x", deal, person, line)

	wantCode(t, execIn(t, s, ws, "INSERT INTO activity_types (workspace_id, id, key, label) VALUES ($1, $2, 'call', 'Ring')", ws, newID(t)), checkViolation, "a built-in key")
	wantCode(t, execIn(t, s, ws, "INSERT INTO activity_types (workspace_id, id, key, label, icon) VALUES ($1, $2, 'demo', 'Demo', 'Big')", ws, newID(t)), checkViolation, "an icon that is no name")

	// Removing the member leaves their activities unassigned.
	mustExec("DELETE FROM memberships WHERE workspace_id = $1 AND user_id = $2", ws, user)
	var assigned int
	err = s.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT count(*) FROM activities WHERE assignee_id IS NOT NULL").Scan(&assigned)
	})
	if err != nil || assigned != 0 {
		t.Errorf("%d activities still assigned after the member left (%v)", assigned, err)
	}
}

// activities.type names an activity_types key (or a built-in one), so both columns check the key by
// the one function that holds the rule: a later change to it is one CREATE OR REPLACE FUNCTION.
func TestActivityTypeKeyRuleIsOne(t *testing.T) {
	s, _ := newStore(t)
	defs := map[string]string{}
	err := s.WithGlobal(t.Context(), func(_ *db.Queries, tx pgx.Tx) error {
		rows, err := tx.Query(t.Context(), `
			SELECT conname, pg_get_constraintdef(oid) FROM pg_constraint
			WHERE conname IN ('activity_types_key_check', 'activities_type_check')`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var name, def string
			if err := rows.Scan(&name, &def); err != nil {
				return err
			}
			defs[name] = def
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := "CHECK (app_type_key_ok(type))"; defs["activities_type_check"] != want {
		t.Errorf("activities_type_check is %q, want %q", defs["activities_type_check"], want)
	}
	if def := defs["activity_types_key_check"]; !strings.HasPrefix(def, "CHECK ((app_type_key_ok(key) AND") {
		t.Errorf("activity_types_key_check is %q, want it to call app_type_key_ok(key)", def)
	}
}

// The constraints of migration 22 (docs/SPEC.md R-3.7.2, R-3.7.5): an activity or a note linked to a
// lead holds the lead's line and no other, with the deal's when it has one too, and a lead is a link
// of its own.
func TestLeadLinkConstraints(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if err := execIn(t, s, ws, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	line, otherLine, pipe, stage, deal, person, lead := newID(t), newID(t), newID(t), newID(t), newID(t), newID(t), newID(t)
	for i, l := range []any{line, otherLine} {
		mustExec("INSERT INTO business_lines (workspace_id, id, name, colour, default_currency) VALUES ($1, $2, $3, 'teal', 'EUR')", ws, l, []string{"A", "B"}[i])
	}
	mustExec("INSERT INTO pipelines (workspace_id, id, business_line_id, name, motion_type, position) VALUES ($1, $2, $3, 'P', 'generic', 1)", ws, pipe, otherLine)
	mustExec("INSERT INTO stages (workspace_id, id, pipeline_id, name, position, win_probability) VALUES ($1, $2, $3, 'S', 1, 10)", ws, stage, pipe)
	mustExec(`INSERT INTO deals (workspace_id, id, business_line_id, pipeline_id, stage_id, motion_type, title, currency, rank, created_by_kind)
		VALUES ($1, $2, $3, $4, $5, 'generic', 'Deal', 'EUR', 'i', 'user')`, ws, deal, otherLine, pipe, stage)
	mustExec("INSERT INTO people (workspace_id, id, name, created_by_kind) VALUES ($1, $2, 'Anna', 'user')", ws, person)
	mustExec("INSERT INTO leads (workspace_id, id, business_line_id, title, source, person_id, created_by_kind) VALUES ($1, $2, $3, 'Lead', 'manual', $4, 'user')",
		ws, lead, line, person)

	const insertActivity = `INSERT INTO activities (workspace_id, id, type, subject, due_date, deal_id, lead_id, business_line_id, created_by_kind)
		VALUES ($1, $2, 'call', 'Call', '2030-01-01', $3, $4, $5, 'user')`
	const fkViolation = "23503"
	wantConstraint(t, execIn(t, s, ws, insertActivity, ws, newID(t), nil, lead, nil), "activities_line", "a lead without its line")
	wantCode(t, execIn(t, s, ws, insertActivity, ws, newID(t), nil, lead, otherLine), fkViolation, "a lead with another line")
	wantCode(t, execIn(t, s, ws, insertActivity, ws, newID(t), deal, lead, otherLine), fkViolation, "a deal and a lead of different lines")
	mustExec(insertActivity, ws, newID(t), nil, lead, line)

	const insertNote = `INSERT INTO notes (workspace_id, id, body, deal_id, lead_id, business_line_id, author_kind) VALUES ($1, $2, 'x', $3, $4, $5, 'user')`
	wantConstraint(t, execIn(t, s, ws, insertNote, ws, newID(t), nil, lead, nil), "notes_line", "a note of a lead without its line")
	wantCode(t, execIn(t, s, ws, insertNote, ws, newID(t), nil, lead, otherLine), fkViolation, "a note of a lead with another line")
	mustExec(insertNote, ws, newID(t), nil, lead, line)
}
