package store_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// A dormant customer's deals are reached through the indexes on their subject (deals_organisation for
// an organisation's, deal_people_person for those a person is on) and their activities through
// activities_deal, never by walking every deal of the line for each relationship (docs/SPEC.md
// R-3.13.9: stale_records within its statement timeout at the sizes the CRM is built for; review
// finding server-store performance, 2026-12-16). The plans checked are those of the statement as pgx
// prepared it, custom and generic, over a line of the size the CRM is built for (5,000 open deals and
// 15,000 closed, 2,000 customer relationships, an activity on each deal), its statistics analysed.
func TestDormantCustomersReachDealsThroughTheirIndexes(t *testing.T) {
	s, d := newStore(t)
	ws := newWorkspace(t, s)
	seedDormancy(t, s, d, ws)
	cutoff := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	run := func(q *db.Queries) error {
		_, err := q.AnalysisDormantCustomers(t.Context(), db.AnalysisDormantCustomersParams{
			Cutoff: cutoff, RowLimit: 101, WorkspaceID: ws, AllLines: true, Lines: nil,
		})
		return err
	}
	for _, mode := range []string{"auto", "force_generic_plan"} {
		plan := explainPrepared(t, s, ws, mode, run, "'%FROM relationships r%'", "statement LIKE '%deal_people dp%'",
			fmt.Sprintf("'2026-06-01 00:00:00+00', 101, '%s', true, '{}', NULL, NULL", ws))
		for _, index := range []string{"deals_organisation", "deal_people_person", "activities_deal"} {
			if !strings.Contains(plan, " using "+index+" ") {
				t.Errorf("%s: the plan does not use %s:\n%s", mode, index, plan)
			}
		}
		if strings.Contains(plan, "deals_line") || strings.Contains(plan, "SubPlan") {
			t.Errorf("%s: the plan walks the line's deals:\n%s", mode, plan)
		}
	}
}

// seedDormancy fills the workspace with one line of 20,000 deals (5,000 open), half of an
// organisation and half with a person on them, an activity on each, and a customer relationship with
// each of 1,000 organisations and 1,000 people; then analyses the tables, as autovacuum would.
func seedDormancy(t *testing.T, s *store.Store, d *testutil.DB, ws uuid.UUID) {
	t.Helper()
	line, pipe, stage := newID(t), newID(t), newID(t)
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if err := execIn(t, s, ws, sql, args...); err != nil {
			t.Fatalf("seed: %v\n%s", err, sql)
		}
	}
	mustExec("INSERT INTO business_lines (workspace_id, id, name, colour, default_currency) VALUES ($1, $2, 'Line', 'teal', 'EUR')", ws, line)
	mustExec("INSERT INTO pipelines (workspace_id, id, business_line_id, name, motion_type, position) VALUES ($1, $2, $3, 'Pipeline', 'generic', 1)", ws, pipe, line)
	mustExec("INSERT INTO stages (workspace_id, id, pipeline_id, name, position, win_probability) VALUES ($1, $2, $3, 'Stage', 1, 10)", ws, stage, pipe)
	mustExec("INSERT INTO organisations (workspace_id, id, name, created_by_kind) SELECT $1, uuidv7(), 'Org ' || g, 'user' FROM generate_series(1, 1000) g", ws)
	mustExec("INSERT INTO people (workspace_id, id, name, created_by_kind) SELECT $1, uuidv7(), 'Person ' || g, 'user' FROM generate_series(1, 1000) g", ws)
	for _, subject := range []string{"organisation", "person"} {
		mustExec(`INSERT INTO relationships (workspace_id, id, business_line_id, `+subject+`_id, status, contact_basis, created_by_kind)
			SELECT $1, uuidv7(), $2, id, 'customer', 'existing_customer', 'user' FROM `+map[string]string{"organisation": "organisations", "person": "people"}[subject]+` WHERE workspace_id = $1`, ws, line)
	}
	mustExec(`INSERT INTO deals (workspace_id, id, business_line_id, pipeline_id, stage_id, motion_type, title, organisation_id, status, won_at, currency, rank, created_by_kind)
		SELECT $1, uuidv7(), $2, $3, $4, 'generic', 'Deal ' || g, CASE WHEN g % 2 = 1 THEN o.ids[1 + g % 1000] END,
		       CASE WHEN g % 4 = 0 THEN 'open' ELSE 'won' END, CASE WHEN g % 4 = 0 THEN NULL ELSE now() END, 'EUR', 'a', 'user'
		FROM generate_series(1, 20000) g, (SELECT array_agg(id) AS ids FROM organisations WHERE workspace_id = $1) o`, ws, line, pipe, stage)
	mustExec(`INSERT INTO deal_people (workspace_id, deal_id, person_id, role)
		SELECT $1, d.id, p.ids[1 + (row_number() OVER (ORDER BY d.id))::int % 1000], 'other'
		FROM deals d, (SELECT array_agg(id) AS ids FROM people WHERE workspace_id = $1) p
		WHERE d.workspace_id = $1 AND d.organisation_id IS NULL`, ws)
	mustExec(`INSERT INTO activities (workspace_id, id, type, subject, due_date, deal_id, business_line_id, created_by_kind)
		SELECT $1, uuidv7(), 'call', 'Call', current_date, id, $2, 'user' FROM deals WHERE workspace_id = $1`, ws, line)
	if _, err := d.Owner.Exec(t.Context(), "ANALYZE organisations, people, relationships, deals, deal_people, activities"); err != nil {
		t.Fatal(err)
	}
}
