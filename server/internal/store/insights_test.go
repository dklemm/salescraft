package store_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

const insertInsight = `INSERT INTO insights (workspace_id, id, agent_id, title, body, scope_type, scope_id, business_lines,
	severity, suggestions, status, decided_by, decided_at)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8::uuid[], $9, $10::jsonb, $11, $12, $13)`

// insightRow is a row of insights: a valid new insight about the workspace unless a test changes it.
type insightRow struct {
	id, agent              uuid.UUID
	title, body, scopeType string
	scopeID                *uuid.UUID
	lines                  []*uuid.UUID
	severity, suggestions  string
	status                 string
	decidedBy              *uuid.UUID
	decidedAt              *string
}

func (r *insightRow) args(ws uuid.UUID) []any {
	return []any{
		ws, r.id, r.agent, r.title, r.body, r.scopeType, r.scopeID, r.lines, r.severity, r.suggestions,
		r.status, r.decidedBy, r.decidedAt,
	}
}

// The constraints of migration 26 that only the database enforces (docs/SPEC.md R-3.13.8): a title that
// is not blank and at most 200 characters, a body of at most 50,000, a known scope with a record
// exactly when it is not the workspace, no NULL line, a known severity and status, at most 20
// suggestions in an array, new exactly when undecided; an app role that may set only the decision
// columns, deletes none, and never re-points a proposal at another insight.
func TestInsightConstraints(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	agentID, line, person, record := newID(t), newID(t), newID(t), newID(t)
	in := func(sql string, args ...any) error { return execIn(t, s, ws, sql, args...) }
	must := func(sql string, args ...any) {
		t.Helper()
		if err := in(sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	must("INSERT INTO agents (workspace_id, id, name, all_lines, created_by_kind) VALUES ($1, $2, 'Triage', true, 'user')", ws, agentID)
	now := "2026-12-16T10:00:00Z"
	valid := func() insightRow {
		return insightRow{
			id: newID(t), agent: agentID, title: "Pipeline review", scopeType: "workspace", lines: []*uuid.UUID{&line},
			severity: "info", suggestions: "[]", status: "new",
		}
	}
	twentyOne := "[" + strings.TrimSuffix(strings.Repeat("{},", 21), ",") + "]"
	for what, c := range map[string]struct {
		change     func(*insightRow)
		constraint string
	}{
		"a blank title":               {func(r *insightRow) { r.title = "  " }, "insights_title_check"},
		"a title of 201 characters":   {func(r *insightRow) { r.title = strings.Repeat("t", 201) }, "insights_title_check"},
		"a body of 50,001 characters": {func(r *insightRow) { r.body = strings.Repeat("b", 50001) }, "insights_body_check"},
		"an unknown scope":            {func(r *insightRow) { r.scopeType, r.scopeID = "product", &record }, "insights_scope_type_check"},
		"the workspace with a record": {func(r *insightRow) { r.scopeID = &record }, "insights_check"},
		"a deal without its record":   {func(r *insightRow) { r.scopeType = "deal" }, "insights_check"},
		"a NULL line":                 {func(r *insightRow) { r.lines = []*uuid.UUID{&line, nil} }, "insights_business_lines_check"},
		"an unknown severity":         {func(r *insightRow) { r.severity = "urgent" }, "insights_severity_check"},
		"suggestions in an object":    {func(r *insightRow) { r.suggestions = "{}" }, "insights_suggestions_check"},
		"21 suggestions":              {func(r *insightRow) { r.suggestions = twentyOne }, "insights_suggestions_check"},
		"an unknown status":           {func(r *insightRow) { r.status, r.decidedBy, r.decidedAt = "archived", &person, &now }, "insights_status_check"},
		"new with a decider":          {func(r *insightRow) { r.decidedBy = &person }, "insights_check1"},
		"accepted without a decision": {func(r *insightRow) { r.status = "accepted" }, "insights_check1"},
		"dismissed without its time":  {func(r *insightRow) { r.status, r.decidedBy = "dismissed", &person }, "insights_check2"},
	} {
		r := valid()
		c.change(&r)
		wantCheck(t, in(insertInsight, r.args(ws)...), c.constraint, what)
	}
	wantCode(t, in(insertInsight, func() []any { r := valid(); r.agent = newID(t); return r.args(ws) }()...), "23503", "an insight of an agent that is not there")

	// What the constraints let through: a new one about the workspace, one about a record, a dismissed one.
	fresh := valid()
	must(insertInsight, fresh.args(ws)...)
	about := valid()
	about.scopeType, about.scopeID, about.title = "deal", &record, strings.Repeat("t", 200)
	must(insertInsight, about.args(ws)...)
	dismissed := valid()
	dismissed.status, dismissed.decidedBy, dismissed.decidedAt = "dismissed", &person, &now
	must(insertInsight, dismissed.args(ws)...)

	// A proposal names the insight it came from, which exists in the workspace.
	const proposalOf = `INSERT INTO proposals (workspace_id, id, agent_id, command, input, business_lines, preview, created_at, expires_at, insight_id)
		VALUES ($1, $2, $3, 'deal.move', '{}', '{}', '{"result":{},"entities":[]}', now(), now() + interval '7 days', $4)`
	proposal := newID(t)
	must(proposalOf, ws, proposal, agentID, fresh.id)
	wantCode(t, in(proposalOf, ws, newID(t), agentID, newID(t)), "23503", "a proposal of an insight that is not there")

	// The app role decides an insight (its decision columns and version), and changes nothing the agent
	// wrote; it deletes none, and never moves a proposal to another insight.
	must("UPDATE insights SET status = 'accepted', decided_by = $2, decided_at = now(), version = version + 1 WHERE id = $1", fresh.id, person)
	for _, sql := range []string{
		"UPDATE insights SET title = 'Other' WHERE id = $1",
		"UPDATE insights SET body = 'Other' WHERE id = $1",
		"UPDATE insights SET suggestions = '[]' WHERE id = $1",
		"UPDATE insights SET agent_id = agent_id WHERE id = $1",
		"UPDATE insights SET business_lines = '{}' WHERE id = $1",
		"UPDATE insights SET scope_type = 'workspace', scope_id = NULL WHERE id = $1",
		"UPDATE insights SET severity = 'critical' WHERE id = $1",
		"UPDATE insights SET created_at = now() WHERE id = $1",
		"DELETE FROM insights WHERE id = $1",
	} {
		wantCode(t, in(sql, fresh.id), insufficientPrivilege, sql)
	}
	wantCode(t, in("UPDATE proposals SET insight_id = $2 WHERE id = $1", proposal, about.id), insufficientPrivilege, "re-pointing a proposal")

	// A merge moves an insight about the merged record to the survivor (R-3.3.8; assumed 2026-12-16,
	// not confirmed; docs/assumptions/agents.md): the app role may change scope_id, never to none for
	// a record's scope.
	must("UPDATE insights SET scope_id = $2, version = version + 1 WHERE id = $1", about.id, newID(t))
	wantCode(t, in("UPDATE insights SET scope_id = NULL WHERE id = $1", about.id), "23514", "a record's insight about nothing")
}
