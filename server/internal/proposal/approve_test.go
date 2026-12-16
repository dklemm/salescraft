package proposal_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/proposal"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// proposal.approve (docs/SPEC.md R-3.12.5; docs/proposals/agents.md §3.1, §5, step 03): in one
// transaction it locks the proposal, runs the proposed command as its agent as it is now with the
// person as approver, every check again but the policy, at the version the agent read, and writes that
// command's event: the approval's only one.

// Approving runs the command as the agent, approved by the person: one event, the command's, naming
// the proposal; the proposal is approved with that event.
func TestApproveRunsTheCommandAsTheAgentInOneEvent(t *testing.T) {
	e := newEnv(t)
	p := e.propose(t, e.bot, "deal.move", noteInput{Text: "moved"}, command.Options{Rationale: "the NDA is signed"})
	before := len(e.events(t))
	olive := e.person(command.RoleMember)

	res, err := approve(e, olive, p.ID, command.Options{})
	if err != nil {
		t.Fatal(err)
	}
	out, ok := res.Output.(proposal.Approved)
	if !ok || res.Proposed {
		t.Fatalf("output %+v", res)
	}
	switch got := out.Proposal; {
	case got.Status != command.ProposalApproved || got.DecidedBy == nil || *got.DecidedBy != olive.ID:
		t.Errorf("proposal %+v, want approved by Olive", got)
	case got.EventID == nil || *got.EventID != res.EventID || got.DecidedAt == nil || !got.DecidedAt.Equal(e.clock.Now()):
		t.Errorf("proposal event %v (run %v), decided %v", got.EventID, res.EventID, got.DecidedAt)
	}
	var note noteOutput
	if err := json.Unmarshal(out.Result, &note); err != nil || note.Text != "moved" {
		t.Errorf("result %s", out.Result)
	}
	if n := e.notes(t); n != 1 {
		t.Errorf("%d notes, want the approved command's", n)
	}
	events := e.events(t)[before:]
	if len(events) != 1 {
		t.Fatalf("%d events, want the command's only", len(events))
	}
	ev := events[0]
	if ev.Command != "deal.move" || ev.ActorKind != "agent" || ev.ActorID != e.bot.ID || ev.ApprovedBy == nil || *ev.ApprovedBy != olive.ID || ev.ID != res.EventID {
		t.Errorf("event %s by %s %s approved by %v", ev.Command, ev.ActorKind, ev.ActorID, ev.ApprovedBy)
	}
	var refs []command.EntityRef
	if err := json.Unmarshal(ev.Entities, &refs); err != nil || len(refs) != 2 || refs[0].ID != note.ID || refs[1] != (command.EntityRef{Type: "proposal", ID: p.ID}) {
		t.Errorf("event entities %s, want the note and the proposal", ev.Entities)
	}
	if !jsonEqual(t, ev.Result, note) {
		t.Errorf("event result %s, want the command's", ev.Result)
	}
}

// What would refuse the command now refuses the approval, writing nothing: an in-transaction check
// (the outreach rules), a record changed since it was proposed, the agent's line access narrowed
// since; and a proposal decided, expired, of a deactivated agent, or of a line the person may not work
// in cannot be approved.
func TestApproveChecksAgain(t *testing.T) {
	e := newEnv(t)
	olive := e.person(command.RoleMember)

	// An outreach denial since the proposal was made.
	blocked := e.propose(t, e.bot, "deal.move", noteInput{Text: "spam"}, command.Options{})
	e.tx(t, func(_ *db.Queries, tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), "INSERT INTO test_blocks (workspace_id, text) VALUES (app_current_workspace(), 'spam')")
		return err
	})
	_, err := approve(e, olive, blocked.ID, command.Options{})
	wantError(t, err, errBlocked)

	// A record changed since: the version the agent read is checked.
	res, err := e.layer.Run(t.Context(), olive, "deal.move", noteInput{Text: "note"}, command.Options{})
	if err != nil {
		t.Fatal(err)
	}
	created, ok := res.Output.(noteOutput)
	if !ok {
		t.Fatalf("output %T", res.Output)
	}
	note := created.ID
	v1 := int64(1)
	stale := e.propose(t, e.bot, "deal.update", renameInput{ID: note, Text: "agent's"}, command.Options{ExpectedVersion: &v1})
	if _, err = e.layer.Run(t.Context(), olive, "deal.update", renameInput{ID: note, Text: "Olive's"}, command.Options{}); err != nil {
		t.Fatal(err)
	}
	_, err = approve(e, olive, stale.ID, command.Options{})
	wantError(t, err, command.ErrConflict)

	// The agent's line access narrowed since.
	line := e.newLine(t)
	narrowed := e.newAgent(t, "Narrow")
	lined := e.propose(t, narrowed, "deal.lose", lineInput{BusinessLine: line}, command.Options{})
	e.tx(t, func(q *db.Queries, _ pgx.Tx) error {
		_, uerr := q.UpdateAgent(context.Background(), db.UpdateAgentParams{WorkspaceID: e.ws, ID: narrowed.ID, Name: "Narrow", AllLines: false})
		return uerr
	})
	_, err = approve(e, olive, lined.ID, command.Options{})
	wantError(t, err, command.ErrLineForbidden)

	// A person of another line does not see it.
	_, err = approve(e, e.person(command.RoleMember, e.newLine(t)), lined.ID, command.Options{})
	wantError(t, err, proposal.ErrNotFound)

	// A deactivated agent.
	gone := e.newAgent(t, "Gone")
	deactivated := e.propose(t, gone, "deal.move", noteInput{Text: "x"}, command.Options{})
	e.tx(t, func(q *db.Queries, _ pgx.Tx) error {
		_, serr := q.SetAgentStatus(context.Background(), db.SetAgentStatusParams{WorkspaceID: e.ws, ID: gone.ID, Status: "deactivated"})
		return serr
	})
	_, err = approve(e, olive, deactivated.ID, command.Options{})
	wantError(t, err, proposal.ErrAgentDeactivated)

	// Unknown.
	_, err = approve(e, olive, uuid.Must(uuid.NewV7()), command.Options{})
	wantError(t, err, proposal.ErrNotFound)

	events := len(e.events(t))
	for _, p := range []command.Proposal{blocked, stale, lined, deactivated} {
		got, rerr := e.reader.Proposal(t.Context(), e.person(command.RoleOwner), p.ID)
		if rerr != nil || got.Status != command.ProposalPending {
			t.Errorf("%s after a refused approval: %s, %v", p.Command, got.Status, rerr)
		}
	}

	// Expired: from 7 days after it was made.
	e.clock.advance(command.ProposalTTL)
	_, err = approve(e, olive, deactivated.ID, command.Options{})
	wantError(t, err, proposal.ErrExpired)
	if n := len(e.events(t)); n != events {
		t.Errorf("%d events after refusals, want %d", n, events)
	}
}

// Approving is for people with the review permission: an agent may not approve, not even its own.
func TestOnlyPeopleApprove(t *testing.T) {
	e := newEnv(t)
	p := e.propose(t, e.bot, "deal.move", noteInput{Text: "x"}, command.Options{})
	_, err := approve(e, e.bot, p.ID, command.Options{})
	wantError(t, err, command.ErrForbidden)
	_, err = e.layer.Run(t.Context(), e.bot, "proposal.reject", proposal.RejectInput{ProposalID: p.ID}, command.Options{})
	wantError(t, err, command.ErrForbidden)
}

// A decided proposal is decided once: approving or rejecting it again is 409 proposal_not_pending; a
// retry of the approval under its idempotency key answers the first result, without a second run.
func TestApproveOnce(t *testing.T) {
	e := newEnv(t)
	olive := e.person(command.RoleAdmin)
	p := e.propose(t, e.bot, "deal.move", noteInput{Text: "x"}, command.Options{})
	opts := command.Options{IdempotencyKey: "approve-1"}
	first, err := approve(e, olive, p.ID, opts)
	if err != nil {
		t.Fatal(err)
	}
	again, err := approve(e, olive, p.ID, opts)
	if err != nil || !again.Replayed || again.EventID != first.EventID {
		t.Errorf("retry %+v, %v; want the first result replayed", again, err)
	}
	if out, ok := again.Output.(proposal.Approved); !ok || out.Proposal.Status != command.ProposalApproved {
		t.Errorf("replayed output %+v", again.Output)
	}
	_, err = approve(e, olive, p.ID, command.Options{})
	wantError(t, err, proposal.ErrNotPending)
	_, err = e.layer.Run(t.Context(), olive, "proposal.reject", proposal.RejectInput{ProposalID: p.ID}, command.Options{})
	wantError(t, err, proposal.ErrNotPending)
	if n := e.notes(t); n != 1 {
		t.Errorf("%d notes, want the one run", n)
	}
}

// Two people approving one proposal at once: exactly one runs it, the other is 409
// proposal_not_pending, however the two interleave.
func TestConcurrentApprovalsOneWins(t *testing.T) {
	e := newEnv(t)
	rapid.Check(t, func(rt *rapid.T) {
		p := e.propose(rt, e.bot, "deal.move", noteInput{Text: "race"}, command.Options{})
		delay := time.Duration(rapid.IntRange(0, 3000).Draw(rt, "delay")) * time.Microsecond
		notes := e.notes(rt)
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i := range 2 {
			wg.Go(func() {
				if i == 1 {
					time.Sleep(delay)
				}
				_, errs[i] = approve(e, e.person(command.RoleMember), p.ID, command.Options{})
			})
		}
		wg.Wait()
		won, lost := 0, 0
		for _, err := range errs {
			switch {
			case err == nil:
				won++
			case errors.Is(err, proposal.ErrNotPending):
				lost++
			default:
				rt.Fatalf("approval: %v", err)
			}
		}
		if won != 1 || lost != 1 || e.notes(rt)-notes != 1 {
			rt.Fatalf("%d won, %d lost, %d notes; want one run", won, lost, e.notes(rt)-notes)
		}
	})
}

// The approved run skips the agent's policy (the person decided), and is still the agent's: a policy
// that denies the command since does not refuse the approval.
func TestApproveSkipsThePolicy(t *testing.T) {
	e := newEnv(t)
	tuned := *e.bot
	tuned.Policy = &command.AgentPolicy{Agent: "Triage", Overrides: map[string]command.Policy{"deal.delete": command.PolicyPropose}}
	p := e.propose(t, &tuned, "deal.delete", noteInput{Text: "x"}, command.Options{})
	if _, err := approve(e, e.person(command.RoleMember), p.ID, command.Options{}); err != nil {
		t.Errorf("approving a proposal whose command the defaults deny: %v", err)
	}
}

// jsonEqual reports whether a JSON document holds the value want.
func jsonEqual(t *testing.T, got []byte, want any) bool {
	t.Helper()
	wantJSON, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var a, b any
	if json.Unmarshal(got, &a) != nil || json.Unmarshal(wantJSON, &b) != nil {
		return false
	}
	return reflect.DeepEqual(a, b)
}
