package store_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

// The constraints of migration 19 that only the database enforces (docs/SPEC.md R-3.10.8): a rule's
// name, score and bounded array of conditions; its product of its own line; and an app role that may
// change what pql_rule.update and pql_rule.delete change, never a rule's product or line, and never
// delete one, so a lead keeps naming the rules its last evaluation matched.
func TestPQLRuleConstraints(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	line, other, product, rule := newID(t), newID(t), newID(t), newID(t)
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if err := execIn(t, s, ws, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	for _, l := range []uuid.UUID{line, other} {
		mustExec("INSERT INTO business_lines (workspace_id, id, name, colour, default_currency) VALUES ($1, $2, $3, 'teal', 'EUR')", ws, l, "Line "+l.String())
	}
	mustExec("INSERT INTO products (workspace_id, id, business_line_id, name) VALUES ($1, $2, $3, 'App')", ws, product, line)

	const insert = "INSERT INTO pql_rules (workspace_id, id, business_line_id, product_id, name, score, conditions, created_by_kind) VALUES ($1, $2, $3, $4, $5, $6, $7, 'system')"
	one := `[{"kind":"event","type":"signup"}]`
	eleven := "[" + strings.TrimSuffix(strings.Repeat(`{"kind":"event","type":"signup"},`, 11), ",") + "]"
	long := `[{"kind":"event","type":"` + strings.Repeat("a", 9000) + `"}]`
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), line, product, " R", 10, one), "23514", "a name with surrounding spaces")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), line, product, strings.Repeat("r", 101), 10, one), "23514", "a name of 101 characters")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), line, product, "R", 0, one), "23514", "a score of 0")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), line, product, "R", 101, one), "23514", "a score of 101")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), line, product, "R", 10, `[]`), "23514", "no conditions")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), line, product, "R", 10, eleven), "23514", "eleven conditions")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), line, product, "R", 10, `{"kind":"event"}`), "23514", "conditions that are no array")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), line, product, "R", 10, long), "23514", "conditions over 8 KiB")
	wantCode(t, execIn(t, s, ws, insert, ws, uuid.New(), line, product, "R", 10, one), "23514", "a version 4 id")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), other, product, "R", 10, one), "23503", "a product of another line")
	mustExec(insert, ws, rule, line, product, "R", 10, one)

	mustExec("UPDATE pql_rules SET name = 'S', score = 20, conditions = $2, active = false, version = 2, updated_at = now(), deleted_at = now() WHERE id = $1", rule, one)
	for _, sql := range []string{
		"UPDATE pql_rules SET product_id = $2 WHERE id = $1",
		"UPDATE pql_rules SET business_line_id = $2 WHERE id = $1",
		"UPDATE pql_rules SET created_at = now() WHERE id = $1 AND $2::uuid IS NOT NULL",
	} {
		wantCode(t, execIn(t, s, ws, sql, rule, other), insufficientPrivilege, sql)
	}
	wantCode(t, execIn(t, s, ws, "DELETE FROM pql_rules WHERE id = $1", rule), insufficientPrivilege, "deleting a rule")
}
