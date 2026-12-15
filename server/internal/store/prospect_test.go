package store_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The constraints of migration 14 that only the database enforces (docs/SPEC.md §3.11, R-3.11.1 to
// R-3.11.4): a list's name unique in its line whatever its case and a channel of §3.14; a member who
// is exactly one of a person and an organisation, once per list, with a reason exactly when excluded;
// an activity's direction outbound or inbound; the lengths of a name (100), a description (2000) and a
// reason (500, not blank, no surrounding spaces).
func TestProspectListConstraints(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	line, other, list, anna, acme := newID(t), newID(t), newID(t), newID(t), newID(t)
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if err := execIn(t, s, ws, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	const insertLine = "INSERT INTO business_lines (workspace_id, id, name, colour, default_currency) VALUES ($1, $2, $3, 'teal', 'EUR')"
	mustExec(insertLine, ws, line, "Line")
	mustExec(insertLine, ws, other, "Other")
	mustExec("INSERT INTO people (workspace_id, id, name, created_by_kind) VALUES ($1, $2, 'Anna', 'user')", ws, anna)
	mustExec("INSERT INTO organisations (workspace_id, id, name, created_by_kind) VALUES ($1, $2, 'Acme', 'user')", ws, acme)

	const insertList = "INSERT INTO prospect_lists (workspace_id, id, business_line_id, name, channel, created_by_kind) VALUES ($1, $2, $3, $4, $5, 'user')"
	mustExec(insertList, ws, list, line, "Zurich CFOs", "email")
	wantCode(t, execIn(t, s, ws, insertList, ws, newID(t), line, "zurich cfos", "email"), "23505", "a name taken in the line, in another case")
	mustExec(insertList, ws, newID(t), other, "Zurich CFOs", "phone") // another line
	wantCode(t, execIn(t, s, ws, insertList, ws, newID(t), line, "Fax", "fax"), "23514", "a channel that is none")
	wantCode(t, execIn(t, s, ws, insertList, ws, newID(t), line, " Padded", "email"), "23514", "a name with surrounding spaces")
	wantCode(t, execIn(t, s, ws, insertList, ws, newID(t), newID(t), "No line", "email"), "23503", "a line that is not there")
	mustExec(insertList, ws, newID(t), line, strings.Repeat("n", 100), "email")
	wantCode(t, execIn(t, s, ws, insertList, ws, newID(t), line, strings.Repeat("m", 101), "email"), "23514", "a name of 101 characters")
	const insertDescribed = "INSERT INTO prospect_lists (workspace_id, id, business_line_id, name, description, channel, created_by_kind) VALUES ($1, $2, $3, $4, $5, 'email', 'user')"
	mustExec(insertDescribed, ws, newID(t), line, "Described", strings.Repeat("d", 2000))
	wantCode(t, execIn(t, s, ws, insertDescribed, ws, newID(t), line, "Too long", strings.Repeat("d", 2001)), "23514", "a description of 2001 characters")

	const insertMember = "INSERT INTO prospect_list_members (workspace_id, id, list_id, person_id, organisation_id, status, excluded_reason, added_by_kind) VALUES ($1, $2, $3, $4, $5, $6, $7, 'user')"
	none := (*string)(nil)
	reason := "Asked us not to"
	wantCode(t, execIn(t, s, ws, insertMember, ws, newID(t), list, anna, acme, "to_contact", none), "23514", "a person and an organisation")
	wantCode(t, execIn(t, s, ws, insertMember, ws, newID(t), list, nil, nil, "to_contact", none), "23514", "neither")
	wantCode(t, execIn(t, s, ws, insertMember, ws, newID(t), list, anna, nil, "excluded", none), "23514", "excluded without a reason")
	wantCode(t, execIn(t, s, ws, insertMember, ws, newID(t), list, anna, nil, "replied", &reason), "23514", "a reason without excluded")
	wantCode(t, execIn(t, s, ws, insertMember, ws, newID(t), list, anna, nil, "bounced", none), "23514", "a status that is none")
	for name, bad := range map[string]string{"a blank reason": "  ", "a padded reason": " x", "a reason of 501 characters": strings.Repeat("r", 501)} {
		wantCode(t, execIn(t, s, ws, insertMember, ws, newID(t), list, anna, nil, "excluded", &bad), "23514", name)
	}
	longest := strings.Repeat("r", 500)
	mustExec(insertMember, ws, newID(t), list, anna, nil, "excluded", &longest)
	mustExec("DELETE FROM prospect_list_members WHERE list_id = $1 AND person_id = $2", list, anna)
	mustExec(insertMember, ws, newID(t), list, anna, nil, "excluded", &reason)
	mustExec(insertMember, ws, newID(t), list, nil, acme, "to_contact", none)
	wantCode(t, execIn(t, s, ws, insertMember, ws, newID(t), list, anna, nil, "to_contact", none), "23505", "a person twice on a list")
	wantCode(t, execIn(t, s, ws, insertMember, ws, newID(t), list, nil, acme, "to_contact", none), "23505", "an organisation twice on a list")
	mustExec("DELETE FROM prospect_list_members WHERE list_id = $1 AND organisation_id = $2", list, acme) // removing a member
	wantCode(t, execIn(t, s, ws, "DELETE FROM prospect_lists WHERE id = $1", list), insufficientPrivilege, "deleting a list")

	const insertActivity = "INSERT INTO activities (workspace_id, id, type, subject, due_at, person_id, created_by_kind, direction) VALUES ($1, $2, 'email', 'Hello', now(), $3, 'user', $4)"
	mustExec(insertActivity, ws, newID(t), anna, "outbound")
	mustExec(insertActivity, ws, newID(t), anna, nil)
	wantCode(t, execIn(t, s, ws, insertActivity, ws, newID(t), anna, "sideways"), "23514", "a direction that is none")
}

// A page of a list's members, of one status or of all, is read through the index that holds what it
// filters by, in the order the page wants, not by walking every member of the list (docs/SPEC.md
// R-3.11.5; review finding server-store performance, 2026-12-15). The plans checked are those of the
// statements the endpoint runs: the generated queries, as pgx prepared them, with a cursor, and also
// as the generic plan Postgres switches a prepared statement to after a few executions.
func TestProspectListMembersPagesUseTheirIndex(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	list, afterID := newID(t), newID(t)
	afterAt := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name, index, args, statement string
		run                          func(*db.Queries) error
	}{
		{
			"of one status", "prospect_list_members_list_status", "'%s', '%s', 'replied', '2026-12-15 09:00:00+00', '%s', 51", "statement LIKE '%m.status = $3%'",
			func(q *db.Queries) error {
				_, err := q.ListProspectListMembersOfStatus(t.Context(), db.ListProspectListMembersOfStatusParams{
					WorkspaceID: ws, ListID: list, Status: "replied", AfterAt: afterAt, AfterID: afterID, RowLimit: 51,
				})
				return err
			},
		},
		{
			"of all", "prospect_list_members_list", "'%s', '%s', '2026-12-15 09:00:00+00', '%s', 51", "statement NOT LIKE '%m.status =%'",
			func(q *db.Queries) error {
				_, err := q.ListProspectListMembers(t.Context(), db.ListProspectListMembersParams{
					WorkspaceID: ws, ListID: list, AfterAt: afterAt, AfterID: afterID, RowLimit: 51,
				})
				return err
			},
		},
	} {
		for _, mode := range []string{"auto", "force_generic_plan"} {
			plan := explainPrepared(t, s, ws, mode, c.run, "'%FROM prospect_list_members m%'", c.statement, fmt.Sprintf(c.args, ws, list, afterID))
			if !strings.Contains(plan, "Index Cond") || strings.Contains(plan, "Sort") ||
				!regexp.MustCompile(`Index Scan using `+c.index+` `).MatchString(plan) {
				t.Errorf("a page %s (%s): the plan does not page through %s:\n%s", c.name, mode, c.index, plan)
			}
		}
	}
}

// explainPrepared runs a generated query in a tenant transaction, so pgx prepares it, and answers the
// plan of that prepared statement (the one whose text has from, a LIKE pattern such as
// '%FROM leads l%', and matches the condition statement) executed with args (SQL literals) under the
// plan_cache_mode given.
func explainPrepared(t *testing.T, s *store.Store, ws uuid.UUID, mode string, run func(*db.Queries) error, from, statement, args string) string {
	t.Helper()
	var plan strings.Builder
	err := s.WithTenant(t.Context(), ws, func(q *db.Queries, tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "SET LOCAL enable_seqscan = off"); err != nil { // an empty table is read whole otherwise
			return err
		}
		if _, err := tx.Exec(t.Context(), "SELECT set_config('plan_cache_mode', $1, true)", mode); err != nil {
			return err
		}
		if err := run(q); err != nil {
			return err
		}
		var name string
		if err := tx.QueryRow(t.Context(), "SELECT name FROM pg_prepared_statements WHERE statement LIKE "+from+" AND statement NOT LIKE '%pg_prepared%' AND "+statement).Scan(&name); err != nil {
			return fmt.Errorf("find the prepared statement: %w", err)
		}
		rows, err := tx.Query(t.Context(), "EXPLAIN EXECUTE "+pgx.Identifier{name}.Sanitize()+"("+args+")")
		if err != nil {
			return err
		}
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				return err
			}
			plan.WriteString(line + "\n")
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	return plan.String()
}
