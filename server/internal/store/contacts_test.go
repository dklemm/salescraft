package store_test

import (
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The constraints of migration 7 that only the database enforces (docs/SPEC.md §3.3, §4.4): a
// relationship has exactly one subject and at most one in use per subject and line, a merged record is
// deleted, a person has at most one main organisation, emails and domains are stored normalised and
// in distinct positions, countries are upper-case codes, creators are actor kinds, and removing a
// member leaves their records unowned.
func TestContactConstraints(t *testing.T) {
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
	line := newID(t)
	mustExec("INSERT INTO business_lines (workspace_id, id, name, colour, default_currency) VALUES ($1, $2, 'Consulting', 'teal', 'CHF')", ws, line)

	const insertPerson = "INSERT INTO people (workspace_id, id, name, country, owner_id, created_by_kind) VALUES ($1, $2, $3, $4, $5, $6)"
	const insertOrg = "INSERT INTO organisations (workspace_id, id, name, country, owner_id, created_by_kind) VALUES ($1, $2, $3, $4, $5, $6)"
	for _, insert := range []string{insertPerson, insertOrg} {
		wantCode(t, execIn(t, s, ws, insert, ws, newID(t), "A", "de", nil, "user"), "23514", "a lower-case country")
		wantCode(t, execIn(t, s, ws, insert, ws, newID(t), "A", "DEU", nil, "user"), "23514", "a three-letter country")
		wantCode(t, execIn(t, s, ws, insert, ws, newID(t), "A", "", nil, "robot"), "23514", "an unknown creator kind")
	}
	anna, acme, beta := newID(t), newID(t), newID(t)
	mustExec(insertPerson, ws, anna, "Anna", "CH", user, "agent")
	mustExec(insertOrg, ws, acme, "Acme", "", user, "system")
	mustExec(insertOrg, ws, beta, "Beta", "DE", nil, "user")

	// A merged record is deleted.
	merged := newID(t)
	mustExec(insertPerson, ws, merged, "Anna twice", "", nil, "user")
	wantCode(t, execIn(t, s, ws, "UPDATE people SET merged_into = $1 WHERE id = $2", anna, merged), "23514", "a merged person not deleted")
	mustExec("UPDATE people SET merged_into = $1, deleted_at = now() WHERE id = $2", anna, merged)
	wantCode(t, execIn(t, s, ws, "UPDATE organisations SET merged_into = $1 WHERE id = $2", acme, beta), "23514", "a merged organisation not deleted")

	// Emails: lower-case, trimmed, with a local part; one position each.
	const insertEmail = "INSERT INTO person_emails (workspace_id, person_id, email, position) VALUES ($1, $2, $3, $4)"
	for _, c := range []struct{ what, email string }{
		{"an upper-case email", "Anna@example.com"},
		{"a padded email", " anna@example.com"},
		{"an email without a local part", "@example.com"},
		{"an email without an @", "anna.example.com"},
	} {
		wantCode(t, execIn(t, s, ws, insertEmail, ws, anna, c.email, 1), "23514", c.what)
	}
	mustExec(insertEmail, ws, anna, "anna@example.com", 1)
	wantCode(t, execIn(t, s, ws, insertEmail, ws, anna, "anna@work.example", 1), "23505", "two emails at one position")
	wantCode(t, execIn(t, s, ws, insertEmail, ws, merged, "anna@example.com", 1), "23505", "an email another person has")

	// Domains: lower-case A-labels; one position each.
	const insertDomain = "INSERT INTO organisation_domains (workspace_id, organisation_id, domain, position) VALUES ($1, $2, $3, $4)"
	for _, c := range []struct{ what, domain string }{
		{"an upper-case domain", "Acme.example"},
		{"a domain with a path", "acme.example/about"},
		{"a Unicode domain (not its A-label)", "zürich.example"},
	} {
		wantCode(t, execIn(t, s, ws, insertDomain, ws, acme, c.domain, 1), "23514", c.what)
	}
	mustExec(insertDomain, ws, acme, "acme.example", 1)
	mustExec(insertDomain, ws, acme, "xn--zrich-kva.example", 2)
	wantCode(t, execIn(t, s, ws, insertDomain, ws, acme, "acme.test", 2), "23505", "two domains at one position")
	wantCode(t, execIn(t, s, ws, insertDomain, ws, beta, "acme.example", 1), "23505", "a domain another organisation has")

	// At most one main organisation.
	const insertLink = "INSERT INTO person_organisations (workspace_id, person_id, organisation_id, is_primary) VALUES ($1, $2, $3, $4)"
	mustExec(insertLink, ws, anna, acme, true)
	wantCode(t, execIn(t, s, ws, insertLink, ws, anna, beta, true), "23505", "a second main organisation")
	mustExec(insertLink, ws, anna, beta, false)

	// A relationship has exactly one subject, and a subject one relationship in use per line.
	const insertRel = `INSERT INTO relationships (workspace_id, id, business_line_id, person_id, organisation_id, status, contact_basis, owner_id, created_by_kind)
		VALUES ($1, $2, $3, $4, $5, 'prospect', 'cold', $6, 'user')`
	wantCode(t, execIn(t, s, ws, insertRel, ws, newID(t), line, anna, acme, user), "23514", "a relationship with two subjects")
	wantCode(t, execIn(t, s, ws, insertRel, ws, newID(t), line, nil, nil, user), "23514", "a relationship with no subject")
	for _, subject := range []struct {
		what        string
		person, org any
	}{
		{"person", anna, nil},
		{"organisation", nil, acme},
	} {
		first := newID(t)
		mustExec(insertRel, ws, first, line, subject.person, subject.org, user)
		wantCode(t, execIn(t, s, ws, insertRel, ws, newID(t), line, subject.person, subject.org, nil), "23505", "a second relationship in use of the "+subject.what)
		mustExec("UPDATE relationships SET deleted_at = now() WHERE id = $1", first)
		mustExec(insertRel, ws, newID(t), line, subject.person, subject.org, user) // the deleted one no longer holds the line
	}

	// Removing the member leaves their people, organisations and relationships unowned.
	mustExec("DELETE FROM memberships WHERE workspace_id = $1 AND user_id = $2", ws, user)
	for _, table := range []string{"people", "organisations", "relationships"} {
		var owned int
		err := s.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()+" WHERE owner_id IS NOT NULL").Scan(&owned)
		})
		if err != nil || owned != 0 {
			t.Errorf("%s: %d still owned after the member left (%v)", table, owned, err)
		}
	}
}
