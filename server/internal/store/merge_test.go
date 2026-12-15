package store_test

import "testing"

// Migration 11 (docs/SPEC.md "Merge (migration 11)"): the app role may change only the owner and the
// position of an email address, a phone number or a domain, which is all a merge changes of them; the
// address, number, label and domain themselves stay as entered.
func TestMergeColumnGrants(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if err := execIn(t, s, ws, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	anna, bert, acme, beta := newID(t), newID(t), newID(t), newID(t)
	const insertPerson = "INSERT INTO people (workspace_id, id, name, created_by_kind) VALUES ($1, $2, $3, 'user')"
	const insertOrg = "INSERT INTO organisations (workspace_id, id, name, created_by_kind) VALUES ($1, $2, $3, 'user')"
	mustExec(insertPerson, ws, anna, "Anna")
	mustExec(insertPerson, ws, bert, "Bert")
	mustExec(insertOrg, ws, acme, "Acme")
	mustExec(insertOrg, ws, beta, "Beta")
	mustExec("INSERT INTO person_emails (workspace_id, person_id, email, position) VALUES ($1, $2, 'anna@example.com', 1)", ws, anna)
	mustExec("INSERT INTO person_phones (workspace_id, person_id, position, label, number) VALUES ($1, $2, 1, 'work', '+41 44 668 18 00')", ws, anna)
	mustExec("INSERT INTO organisation_domains (workspace_id, organisation_id, domain, position) VALUES ($1, $2, 'acme.example', 1)", ws, acme)

	for _, c := range []struct{ what, sql string }{
		{"an email address", "UPDATE person_emails SET email = 'other@example.com'"},
		{"a phone number", "UPDATE person_phones SET number = '+41 44 000 00 00'"},
		{"a phone's label", "UPDATE person_phones SET label = 'home'"},
		{"a domain", "UPDATE organisation_domains SET domain = 'other.example'"},
		{"an email's workspace", "UPDATE person_emails SET workspace_id = workspace_id"},
	} {
		wantCode(t, execIn(t, s, ws, c.sql), insufficientPrivilege, "changing "+c.what)
	}
	// What a merge changes: the owner and the position.
	mustExec("UPDATE person_emails SET person_id = $1, position = 2 WHERE person_id = $2", bert, anna)
	mustExec("UPDATE person_phones SET person_id = $1, position = 2 WHERE person_id = $2", bert, anna)
	mustExec("UPDATE organisation_domains SET organisation_id = $1, position = 2 WHERE organisation_id = $2", beta, acme)
}
