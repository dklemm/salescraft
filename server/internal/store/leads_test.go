package store_test

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The constraints of migration 16 that only the database enforces (docs/SPEC.md §3.5, R-3.5.1 to
// R-3.5.5): a lead names a person or an organisation; its status ties its fields (converted names its
// deal, disqualified its reason, a note only when disqualified); a score with who set it, 0 to 100; a
// PQL score exactly with matched rules; its target pipeline, product and deal of its own line; one
// lead in use per person and product; a title of 1 to 200 characters without surrounding spaces; a
// note of at most 1000 characters without surrounding spaces; at most 50 tags; consent and custom
// values that are objects; an owner who leaves the workspace leaves the lead unowned.
func TestLeadConstraints(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	line, other, anna, pipe, otherPipe, stage, dealID, product := newID(t), newID(t), newID(t), newID(t), newID(t), newID(t), newID(t), newID(t)
	otherStage, otherDeal := newID(t), newID(t)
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
	const insertPipeline = "INSERT INTO pipelines (workspace_id, id, business_line_id, name, motion_type, position) VALUES ($1, $2, $3, $4, 'generic', 1)"
	mustExec(insertPipeline, ws, pipe, line, "Sales")
	mustExec(insertPipeline, ws, otherPipe, other, "Sales")
	mustExec("INSERT INTO stages (workspace_id, id, pipeline_id, name, position, win_probability) VALUES ($1, $2, $3, 'New', 1, 10)", ws, stage, pipe)
	mustExec("INSERT INTO stages (workspace_id, id, pipeline_id, name, position, win_probability) VALUES ($1, $2, $3, 'New', 1, 10)", ws, otherStage, otherPipe)
	const insertDeal = `INSERT INTO deals (workspace_id, id, business_line_id, pipeline_id, stage_id, motion_type, title, currency, rank, created_by_kind)
		VALUES ($1, $2, $3, $4, $5, 'generic', 'Deal', 'EUR', 'i', 'user')`
	mustExec(insertDeal, ws, dealID, line, pipe, stage)
	mustExec(insertDeal, ws, otherDeal, other, otherPipe, otherStage)
	mustExec("INSERT INTO products (workspace_id, id, business_line_id, name) VALUES ($1, $2, $3, 'App')", ws, product, other)

	insert := func(cols string, vals ...any) error {
		t.Helper()
		ph := make([]string, len(vals))
		for i := range vals {
			ph[i] = "$" + strconv.Itoa(4+i)
		}
		sql := "INSERT INTO leads (workspace_id, id, business_line_id, title, source, created_by_kind" + cols + ") VALUES ($1, $2, $3, 'Lead', 'manual', 'user'"
		if len(vals) > 0 {
			sql += ", " + strings.Join(ph, ", ")
		}
		return execIn(t, s, ws, sql+")", append([]any{ws, newID(t), line}, vals...)...)
	}
	if err := insert(", person_id", anna); err != nil {
		t.Fatalf("a lead: %v", err)
	}
	for name, c := range map[string]struct {
		cols string
		vals []any
		code string
	}{
		"no person and no organisation":    {"", nil, "23514"},
		"converted without its deal":       {", person_id, status", []any{anna, "converted"}, "23514"},
		"a deal without converted":         {", person_id, converted_deal_id", []any{anna, dealID}, "23514"},
		"disqualified without a reason":    {", person_id, status", []any{anna, "disqualified"}, "23514"},
		"a reason without disqualified":    {", person_id, disqualify_reason", []any{anna, "spam"}, "23514"},
		"a note without disqualified":      {", person_id, disqualify_note", []any{anna, "note"}, "23514"},
		"a reason that is none":            {", person_id, status, disqualify_reason", []any{anna, "disqualified", "bored"}, "23514"},
		"a status that is none":            {", person_id, status", []any{anna, "won"}, "23514"},
		"a score without who set it":       {", person_id, score", []any{anna, 50}, "23514"},
		"a score of 101":                   {", person_id, score, score_by_kind", []any{anna, 101, "user"}, "23514"},
		"a PQL score without rules":        {", person_id, pql_score", []any{anna, 50}, "23514"},
		"rules without a PQL score":        {", person_id, pql_rule_ids", []any{anna, []uuid.UUID{newID(t)}}, "23514"},
		"another line's target pipeline":   {", person_id, target_pipeline_id", []any{anna, otherPipe}, "23503"},
		"another line's product":           {", person_id, product_id", []any{anna, product}, "23503"},
		"an attribution beyond 4 KiB":      {", person_id, attribution", []any{anna, `{"pageUrl": "` + strings.Repeat("u", 4100) + `"}`}, "23514"},
		"an attribution that is no object": {", person_id, attribution", []any{anna, `[]`}, "23514"},
		"another line's converted deal":    {", person_id, status, converted_deal_id", []any{anna, "converted", otherDeal}, "23503"},
		"who set a score without a score":  {", person_id, score_by_id", []any{anna, newID(t)}, "23514"},
		"a padded note":                    {", person_id, status, disqualify_reason, disqualify_note", []any{anna, "disqualified", "spam", " Bot"}, "23514"},
		"a note of 1001 characters":        {", person_id, status, disqualify_reason, disqualify_note", []any{anna, "disqualified", "spam", strings.Repeat("n", 1001)}, "23514"},
		"51 tags":                          {", person_id, tags", []any{anna, make([]string, 51)}, "23514"},
		"a consent that is no object":      {", person_id, consent", []any{anna, `[]`}, "23514"},
		"custom values that are no object": {", person_id, custom", []any{anna, `[]`}, "23514"},
	} {
		wantCode(t, insert(c.cols, c.vals...), c.code, name)
	}
	const titled = "INSERT INTO leads (workspace_id, id, business_line_id, title, source, person_id, created_by_kind) VALUES ($1, $2, $3, $4, $5, $6, 'user')"
	wantCode(t, execIn(t, s, ws, titled, ws, newID(t), line, " Lead", "manual", anna), "23514", "a padded title")
	wantCode(t, execIn(t, s, ws, titled, ws, newID(t), line, strings.Repeat("t", 201), "manual", anna), "23514", "a title of 201 characters")
	wantCode(t, execIn(t, s, ws, titled, ws, newID(t), line, "Lead", "fax", anna), "23514", "a source that is none")
	mustExec(titled, ws, newID(t), line, strings.Repeat("t", 200), "api", anna)
	if err := insert(", person_id, status, converted_deal_id, target_pipeline_id", anna, "converted", dealID, pipe); err != nil {
		t.Errorf("a converted lead: %v", err)
	}
	if err := insert(", person_id, status, disqualify_reason, disqualify_note, score, score_by_kind", anna, "disqualified", "spam", "Bot", 0, "agent"); err != nil {
		t.Errorf("a disqualified, scored lead: %v", err)
	}
	if err := insert(", person_id, status, disqualify_reason, disqualify_note, tags", anna, "disqualified", "other", strings.Repeat("n", 1000), make([]string, 50)); err != nil {
		t.Errorf("a note of 1000 characters and 50 tags: %v", err)
	}

	// An owner who leaves the workspace leaves the lead unowned.
	user, err := insertUserID(t, s)
	if err != nil {
		t.Fatal(err)
	}
	mustExec("INSERT INTO memberships (workspace_id, id, user_id, role, all_lines) VALUES ($1, $2, $3, 'member', true)", ws, newID(t), user)
	owned := newID(t)
	mustExec("INSERT INTO leads (workspace_id, id, business_line_id, title, source, person_id, owner_id, created_by_kind) VALUES ($1, $2, $3, 'Lead', 'manual', $4, $5, 'user')", ws, owned, line, anna, user)
	mustExec("DELETE FROM memberships WHERE workspace_id = $1 AND user_id = $2", ws, user)
	var owner *uuid.UUID
	err = s.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT owner_id FROM leads WHERE id = $1", owned).Scan(&owner)
	})
	if err != nil || owner != nil {
		t.Errorf("the lead's owner after the member left: %v (%v)", owner, err)
	}

	productLead := "INSERT INTO leads (workspace_id, id, business_line_id, title, source, person_id, product_id, deleted_at, created_by_kind) VALUES ($1, $2, $3, 'Lead', 'ingest', $4, $5, $6, 'system')"
	mustExec(productLead, ws, newID(t), other, anna, product, nil)
	wantCode(t, execIn(t, s, ws, productLead, ws, newID(t), other, anna, product, nil), "23505", "a second lead in use of the person and product")
	mustExec(productLead, ws, newID(t), other, anna, product, "2026-01-01T00:00:00Z") // a deleted one may sit beside it
}

// A page of the inbox, the workspace's leads or a line's, in use or with the deleted ones too, reads
// leads_inbox_order in the list's order and stops at its limit, rather than sorting every lead
// (docs/SPEC.md R-3.5.6; review finding server-store performance, 2026-12-15). The plans checked are
// those of the generated ListLeads as pgx prepared it, with a cursor, also as the generic plan.
func TestLeadInboxPagesUseTheirIndex(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	line, afterID := newID(t), newID(t)
	afterAt := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name    string
		deleted bool
		line    *uuid.UUID
	}{
		{"of the workspace", false, nil},
		{"with the deleted ones", true, nil},
		{"of a line", false, &line},
	} {
		run := func(q *db.Queries) error {
			_, err := q.ListLeads(t.Context(), db.ListLeadsParams{
				WorkspaceID: ws, AllLines: true, IncludeDeleted: c.deleted, BusinessLineID: c.line,
				AfterAt: &afterAt, AfterID: &afterID, RowLimit: 51,
			})
			return err
		}
		lineArg := "NULL"
		if c.line != nil {
			lineArg = "'" + c.line.String() + "'"
		}
		args := fmt.Sprintf("'%s', true, '{}', %t, %s, NULL, NULL, NULL, NULL, NULL, NULL, NULL, '2026-12-15 09:00:00+00', false, '%s', 51",
			ws, c.deleted, lineArg, afterID)
		for _, mode := range []string{"auto", "force_generic_plan"} {
			plan := explainPrepared(t, s, ws, mode, run, "'%FROM leads l%'", "statement LIKE '%ORDER BY%'", args)
			if !strings.Contains(plan, "Index Cond") || strings.Contains(plan, "Sort") ||
				!regexp.MustCompile(`Index Scan using leads_inbox_order `).MatchString(plan) {
				t.Errorf("a page %s (%s): the plan does not page through leads_inbox_order:\n%s", c.name, mode, plan)
			}
		}
	}
}
