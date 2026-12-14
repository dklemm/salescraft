package store_test

import (
	"testing"
)

// The constraints of migration 6 that only the database enforces (docs/SPEC.md §3.8): entity types,
// the eleven types, the key's form, fields of one line only for line records, options only on select
// fields, keys never taken twice within an entity type (archived fields included), labels unique
// among the fields in use of one entity type and scope, positions unique within a scope, workspace-wide
// fields included (NULLS NOT DISTINCT).
func TestCustomFieldConstraints(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	line := newID(t)
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if err := execIn(t, s, ws, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	mustExec("INSERT INTO business_lines (workspace_id, id, name, colour, default_currency) VALUES ($1, $2, 'Consulting', 'teal', 'CHF')", ws, line)

	const insert = `INSERT INTO custom_field_defs (workspace_id, id, entity_type, business_line_id, key, label, type, options, position)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`
	field := func(entity string, lineID any, key, label, typ, options string, position int) error {
		return execIn(t, s, ws, insert, ws, newID(t), entity, lineID, key, label, typ, options, position)
	}
	for _, c := range []struct {
		what                     string
		entity                   string
		line                     any
		key, label, typ, options string
		position                 int
	}{
		{"an unknown entity type", "invoice", nil, "a", "A", "text", "[]", 1},
		{"an unknown type", "deal", nil, "a", "A", "percent", "[]", 1},
		{"a key with a capital", "deal", nil, "Budget", "A", "text", "[]", 1},
		{"a key starting with a digit", "deal", nil, "1st", "A", "text", "[]", 1},
		{"a key of 64 characters", "deal", nil, "a123456789012345678901234567890123456789012345678901234567890123", "A", "text", "[]", 1},
		{"a blank label", "deal", nil, "a", " ", "text", "[]", 1},
		{"a person field of one line", "person", line, "a", "A", "text", "[]", 1},
		{"an organisation field of one line", "organisation", line, "a", "A", "text", "[]", 1},
		{"options on a text field", "deal", nil, "a", "A", "text", `[{"key":"x","label":"X"}]`, 1},
		{"options that are not a list", "deal", nil, "a", "A", "single_select", `{}`, 1},
		{"position 0", "deal", nil, "a", "A", "text", "[]", 0},
	} {
		wantCode(t, field(c.entity, c.line, c.key, c.label, c.typ, c.options, c.position), "23514", c.what)
	}

	if err := field("deal", nil, "budget", "Budget", "money", "[]", 1); err != nil {
		t.Fatal(err)
	}
	wantCode(t, field("deal", nil, "other", "Other", "text", "[]", 1), "23505", "a second workspace-wide deal field at position 1")
	wantCode(t, field("deal", line, "budget", "Line budget", "money", "[]", 1), "23505", "a deal key taken by a workspace-wide field")
	wantCode(t, field("deal", nil, "budget2", "BUDGET", "money", "[]", 2), "23505", "a case-only duplicate label in the same scope")
	if err := field("deal", line, "line_budget", "Budget", "money", "[]", 1); err != nil {
		t.Errorf("the same label and position in a line's scope: %v", err)
	}
	if err := field("person", nil, "budget", "Budget", "money", "[]", 1); err != nil {
		t.Errorf("the same key for another entity type: %v", err)
	}
	mustExec("UPDATE custom_field_defs SET archived_at = now() WHERE workspace_id = $1 AND entity_type = 'deal' AND key = 'budget'", ws)
	if err := field("deal", nil, "budget3", "Budget", "money", "[]", 2); err != nil {
		t.Errorf("the label of an archived field: %v", err)
	}
	wantCode(t, field("deal", nil, "budget", "Budget again", "money", "[]", 3), "23505", "the key of an archived field")
	wantCode(t, field("deal", newID(t), "elsewhere", "Elsewhere", "text", "[]", 1), "23503", "a line that does not exist")
}
