package store_test

import (
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The constraints of migration 8 that only the database enforces (docs/SPEC.md §3.4, §4.4): a deal's
// stage is of its pipeline and its pipeline of its line; only the motion fields of its motion type
// (and of a consulting deal's fee type) are set; status and its times agree; amounts are not negative;
// ranks are keys; the stage history is append-only; and removing a member leaves their deals unowned.
func TestDealConstraints(t *testing.T) {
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
	line, otherLine := newID(t), newID(t)
	for i, l := range []any{line, otherLine} {
		mustExec("INSERT INTO business_lines (workspace_id, id, name, colour, default_currency) VALUES ($1, $2, $3, 'teal', 'EUR')", ws, l, []string{"A", "B"}[i])
	}
	consulting, otherPipeline := newID(t), newID(t)
	mustExec("INSERT INTO pipelines (workspace_id, id, business_line_id, name, motion_type, position) VALUES ($1, $2, $3, 'P', 'consulting', 1)", ws, consulting, line)
	mustExec("INSERT INTO pipelines (workspace_id, id, business_line_id, name, motion_type, position) VALUES ($1, $2, $3, 'Q', 'consulting', 1)", ws, otherPipeline, otherLine)
	stage, otherStage := newID(t), newID(t)
	mustExec("INSERT INTO stages (workspace_id, id, pipeline_id, name, position, win_probability) VALUES ($1, $2, $3, 'S', 1, 10)", ws, stage, consulting)
	mustExec("INSERT INTO stages (workspace_id, id, pipeline_id, name, position, win_probability) VALUES ($1, $2, $3, 'S', 1, 10)", ws, otherStage, otherPipeline)

	const insertDeal = `INSERT INTO deals (workspace_id, id, business_line_id, pipeline_id, stage_id, motion_type, title, currency, rank, owner_id, created_by_kind)
		VALUES ($1, $2, $3, $4, $5, 'consulting', 'Deal', 'EUR', $6, $7, 'user')`
	wantCode(t, execIn(t, s, ws, insertDeal, ws, newID(t), line, consulting, otherStage, "i", nil), "23503", "a stage of another pipeline")
	wantCode(t, execIn(t, s, ws, insertDeal, ws, newID(t), line, otherPipeline, otherStage, "i", nil), "23503", "a pipeline of another line")
	for _, rank := range []string{"", "a0", "A", "a-b", "123456789012345678901234567890123"} {
		wantCode(t, execIn(t, s, ws, insertDeal, ws, newID(t), line, consulting, stage, rank, nil), "23514", "the rank "+rank)
	}
	deal := newID(t)
	mustExec(insertDeal, ws, deal, line, consulting, stage, "i", user)

	const checkViolation, outOfRange = "23514", "22003"
	for _, c := range []struct{ what, set, code string }{
		{"a SaaS field on a consulting deal", "mrr_minor = 1", checkViolation},
		{"a generic field on a consulting deal", "amount_minor = 1", checkViolation},
		{"a fixed fee without its fee type", "fixed_fee_minor = 1", checkViolation},
		{"a rate on a retainer", "fee_type = 'retainer', rate_minor = 1", checkViolation},
		{"an unknown fee type", "fee_type = 'hourly'", checkViolation},
		{"a negative fee", "fee_type = 'fixed', fixed_fee_minor = -1", checkViolation},
		{"a negative value", "value_minor = -1", checkViolation},
		{"won without when", "status = 'won'", checkViolation},
		{"lost without a reason", "status = 'lost', lost_at = now()", checkViolation},
		{"open with a time won", "won_at = now()", checkViolation},
		{"a lowercase currency", "currency = 'eur'", checkViolation},
		{"a padded title", "title = ' Deal'", checkViolation},
		{"too many units", "fee_type = 'time_and_materials', estimated_units = 1234567890123", outOfRange},
	} {
		wantCode(t, execIn(t, s, ws, "UPDATE deals SET "+c.set+" WHERE id = $1", deal), c.code, c.what)
	}
	mustExec("UPDATE deals SET fee_type = 'time_and_materials', rate_minor = 1000, rate_unit = 'day', estimated_units = 2.5 WHERE id = $1", deal)

	// A deal of another motion type holds no consulting field, each of them refused by
	// deals_consulting_fields; a SaaS trial does not end before it starts (deals_trial).
	saas, saasStage, saasDeal := newID(t), newID(t), newID(t)
	mustExec("INSERT INTO pipelines (workspace_id, id, business_line_id, name, motion_type, position) VALUES ($1, $2, $3, 'R', 'saas_sales', 2)", ws, saas, line)
	mustExec("INSERT INTO stages (workspace_id, id, pipeline_id, name, position, win_probability) VALUES ($1, $2, $3, 'S', 1, 10)", ws, saasStage, saas)
	mustExec(`INSERT INTO deals (workspace_id, id, business_line_id, pipeline_id, stage_id, motion_type, title, currency, rank, created_by_kind)
		VALUES ($1, $2, $3, $4, $5, 'saas_sales', 'SaaS', 'EUR', 'i', 'user')`, ws, saasDeal, line, saas, saasStage)
	for _, set := range []string{
		"fee_type = 'fixed'", "fee_type = 'fixed', fixed_fee_minor = 1", "fee_type = 'time_and_materials', rate_minor = 1",
		"fee_type = 'time_and_materials', rate_unit = 'day'", "fee_type = 'time_and_materials', estimated_units = 1",
		"fee_type = 'retainer', monthly_fee_minor = 1", "fee_type = 'retainer', retainer_months = 1", "expected_start = now()",
	} {
		wantConstraint(t, execIn(t, s, ws, "UPDATE deals SET "+set+" WHERE id = $1", saasDeal), "deals_consulting_fields", set)
	}
	wantConstraint(t, execIn(t, s, ws, "UPDATE deals SET trial_start = '2027-02-01', trial_end = '2027-01-01' WHERE id = $1", saasDeal), "deals_trial", "a trial ending before it starts")
	mustExec("UPDATE deals SET trial_start = '2027-02-01', trial_end = '2027-02-01' WHERE id = $1", saasDeal)

	// A person's role in a deal is one of the roles.
	person := newID(t)
	mustExec("INSERT INTO people (workspace_id, id, name, created_by_kind) VALUES ($1, $2, 'Anna', 'user')", ws, person)
	wantCode(t, execIn(t, s, ws, "INSERT INTO deal_people (workspace_id, deal_id, person_id, role) VALUES ($1, $2, $3, 'sponsor')", ws, deal, person), "23514", "an unknown role")

	// The stage history is append-only, and a change names two different stages.
	const insertChange = "INSERT INTO deal_stage_changes (workspace_id, id, deal_id, from_stage_id, to_stage_id, actor_kind) VALUES ($1, $2, $3, $4, $5, 'user')"
	wantCode(t, execIn(t, s, ws, insertChange, ws, newID(t), deal, stage, stage), "23514", "a change to the same stage")
	mustExec(insertChange, ws, newID(t), deal, nil, stage)
	wantCode(t, execIn(t, s, ws, "UPDATE deal_stage_changes SET to_stage_id = $1", otherStage), insufficientPrivilege, "changing the stage history")
	wantCode(t, execIn(t, s, ws, "DELETE FROM deal_stage_changes"), insufficientPrivilege, "deleting the stage history")

	// Removing the member leaves their deals unowned.
	mustExec("DELETE FROM memberships WHERE workspace_id = $1 AND user_id = $2", ws, user)
	var owned int
	err = s.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT count(*) FROM deals WHERE owner_id IS NOT NULL").Scan(&owned)
	})
	if err != nil || owned != 0 {
		t.Errorf("%d deals still owned after the member left (%v)", owned, err)
	}
}
