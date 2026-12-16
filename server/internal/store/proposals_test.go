package store_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/chaordic-io/crm/server/internal/store/db"
)

// proposalRow is a row of proposals, every column set: a valid pending proposal unless a test changes it.
type proposalRow struct {
	id, agent               uuid.UUID
	command, input, preview string
	expectedVersion         *int64
	rationale               string
	lines                   []*uuid.UUID
	status                  string
	createdAt, expiresAt    time.Time
	decidedBy               *uuid.UUID
	decidedAt               *time.Time
	rejectReason            *string
	event                   *uuid.UUID
}

const insertProposal = `INSERT INTO proposals (workspace_id, id, agent_id, command, input, expected_version, rationale,
	business_lines, preview, status, created_at, expires_at, decided_by, decided_at, reject_reason, event_id)
	VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7, $8::uuid[], $9::jsonb, $10, $11, $12, $13, $14, $15, $16)`

func (r *proposalRow) args(ws uuid.UUID) []any {
	return []any{
		ws, r.id, r.agent, r.command, r.input, r.expectedVersion, r.rationale, r.lines, r.preview,
		r.status, r.createdAt, r.expiresAt, r.decidedBy, r.decidedAt, r.rejectReason, r.event,
	}
}

// wantCheck fails the test unless err is a CHECK violation (23514) of the named constraint.
func wantCheck(t *testing.T, err error, constraint, what string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" || pgErr.ConstraintName != constraint {
		t.Errorf("%s: got %v, want a violation of %s", what, err, constraint)
	}
}

// The constraints of migration 24 that only the database enforces (docs/SPEC.md R-3.12.4, R-3.12.5,
// R-3.13.7): a proposal's command name, its input and preview objects, no NULL line, a version of at
// least 0, its rationale and reason lengths, its status, an expiry after its creation; pending exactly
// when undecided, approved exactly when it names its event, a reason only on a rejection; and an app
// role that may set only the decision columns, so the command a person approves is the one they
// reviewed, and deletes no proposal.
func TestProposalConstraints(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	agentID, line, person := newID(t), newID(t), newID(t)
	in := func(sql string, args ...any) error { return execIn(t, s, ws, sql, args...) }
	must := func(sql string, args ...any) {
		t.Helper()
		if err := in(sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	must("INSERT INTO agents (workspace_id, id, name, all_lines, created_by_kind) VALUES ($1, $2, 'Triage', true, 'user')", ws, agentID)
	var event uuid.UUID
	err := s.WithTenant(t.Context(), ws, func(q *db.Queries, _ pgx.Tx) error {
		var ierr error
		event, ierr = insertEvent(t.Context(), q, ws)
		return ierr
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Microsecond)
	valid := func() proposalRow {
		return proposalRow{
			id: newID(t), agent: agentID, command: "deal.move", input: `{"dealId":"x"}`, preview: `{"result":{},"entities":[]}`,
			lines: []*uuid.UUID{&line}, status: "pending", createdAt: now, expiresAt: now.Add(7 * 24 * time.Hour),
		}
	}
	negative, reason, blank, long := int64(-1), "Not yet", "   ", strings.Repeat("r", 1001)
	for what, c := range map[string]struct {
		change     func(*proposalRow)
		constraint string
	}{
		"a command with capitals":        {func(r *proposalRow) { r.command = "Deal.move" }, "proposals_command_check"},
		"a command of one part":          {func(r *proposalRow) { r.command = "deal" }, "proposals_command_check"},
		"a command of 101 characters":    {func(r *proposalRow) { r.command = "a." + strings.Repeat("b", 99) }, "proposals_command_check"},
		"an input that is an array":      {func(r *proposalRow) { r.input = `[]` }, "proposals_input_check"},
		"an input that is a string":      {func(r *proposalRow) { r.input = `"x"` }, "proposals_input_check"},
		"a preview that is null":         {func(r *proposalRow) { r.preview = `null` }, "proposals_preview_check"},
		"a negative version":             {func(r *proposalRow) { r.expectedVersion = &negative }, "proposals_expected_version_check"},
		"a rationale of 2001 characters": {func(r *proposalRow) { r.rationale = strings.Repeat("r", 2001) }, "proposals_rationale_check"},
		"a NULL line":                    {func(r *proposalRow) { r.lines = []*uuid.UUID{&line, nil} }, "proposals_business_lines_check"},
		"an unknown status":              {func(r *proposalRow) { r.status, r.decidedBy, r.decidedAt = "withdrawn", &person, &now }, "proposals_status_check"},
		"a stored expired status":        {func(r *proposalRow) { r.status, r.decidedBy, r.decidedAt = "expired", &person, &now }, "proposals_status_check"},
		"an expiry at its creation":      {func(r *proposalRow) { r.expiresAt = r.createdAt }, "proposals_check"},
		"an expiry before its creation":  {func(r *proposalRow) { r.expiresAt = r.createdAt.Add(-time.Second) }, "proposals_check"},
		"pending with a decision time":   {func(r *proposalRow) { r.decidedAt = &now }, "proposals_check1"},
		"pending with a decider":         {func(r *proposalRow) { r.decidedBy = &person }, "proposals_check1"},
		"rejected without a decision":    {func(r *proposalRow) { r.status = "rejected" }, "proposals_check1"},
		"approved without its event":     {func(r *proposalRow) { r.status, r.decidedBy, r.decidedAt = "approved", &person, &now }, "proposals_check2"},
		"pending naming an event":        {func(r *proposalRow) { r.event = &event }, "proposals_check2"},
		"a reason on an approved one": {func(r *proposalRow) {
			r.status, r.decidedBy, r.decidedAt, r.event, r.rejectReason = "approved", &person, &now, &event, &reason
		}, "proposals_check3"},
		"a reason on a pending one": {func(r *proposalRow) { r.rejectReason = &reason }, "proposals_check3"},
		"a blank reason": {func(r *proposalRow) {
			r.status, r.decidedBy, r.decidedAt, r.rejectReason = "rejected", &person, &now, &blank
		}, "proposals_reject_reason_check"},
		"a reason of 1001 characters": {func(r *proposalRow) {
			r.status, r.decidedBy, r.decidedAt, r.rejectReason = "rejected", &person, &now, &long
		}, "proposals_reject_reason_check"},
	} {
		r := valid()
		c.change(&r)
		wantCheck(t, in(insertProposal, r.args(ws)...), c.constraint, what)
	}
	wantCode(t, in(insertProposal, func() []any { r := valid(); r.agent = newID(t); return r.args(ws) }()...), "23503", "a proposal of an agent that is not there")

	// What the constraints let through: a pending one, a rejected one with or without a reason, an
	// approved one naming its event.
	pending := valid()
	must(insertProposal, pending.args(ws)...)
	rejected := valid()
	maxReason := strings.Repeat("r", 1000)
	rejected.status, rejected.decidedBy, rejected.decidedAt, rejected.rejectReason = "rejected", &person, &now, &maxReason
	must(insertProposal, rejected.args(ws)...)
	approved := valid()
	approved.status, approved.decidedBy, approved.decidedAt, approved.event = "approved", &person, &now, &event
	must(insertProposal, approved.args(ws)...)

	// The app role decides a proposal (its decision columns), and changes nothing of what was
	// proposed: the command run on approval is the one the person reviewed. It deletes none.
	must("UPDATE proposals SET status = 'rejected', decided_by = $2, decided_at = now(), reject_reason = 'No' WHERE id = $1", pending.id, person)
	must("UPDATE proposals SET status = 'approved', reject_reason = NULL, event_id = $2 WHERE id = $1", pending.id, event)
	for _, sql := range []string{
		"UPDATE proposals SET command = 'deal.delete' WHERE id = $1",
		`UPDATE proposals SET input = '{"dealId":"y"}' WHERE id = $1`,
		"UPDATE proposals SET agent_id = agent_id WHERE id = $1",
		"UPDATE proposals SET business_lines = '{}' WHERE id = $1",
		`UPDATE proposals SET preview = '{}' WHERE id = $1`,
		"UPDATE proposals SET expected_version = 3 WHERE id = $1",
		"UPDATE proposals SET expires_at = expires_at + interval '1 year' WHERE id = $1",
		"UPDATE proposals SET rationale = 'other' WHERE id = $1",
		"UPDATE proposals SET created_at = now() WHERE id = $1",
		"DELETE FROM proposals WHERE id = $1",
	} {
		wantCode(t, in(sql, approved.id), insufficientPrivilege, sql)
	}
}
