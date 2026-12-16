package command_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The propose path (docs/SPEC.md R-3.12.4; docs/proposals/agents.md §3.1, §5, step 03): an agent's
// command its policy proposes is validated and checked as if it ran, run in a savepoint that is rolled
// back for its preview, and stored as a pending Proposal with the one event proposal.create; nothing
// else is written.

// proposing is a layer over commands named like the server's proposed ones (their default is propose):
// deal.move writes a note, deal.update renames one at the expected version, deal.win validates its
// input, deal.lose names a business line.
func proposing(e env, opts ...command.LayerOption) *command.Layer {
	reg := command.MustRegistry(
		policed("deal.move"),
		command.Define(command.Info{Name: "deal.update", Permission: command.PermData, Summary: "Rename"}, renameHandler),
		command.Define(command.Info{Name: "deal.win", Permission: command.PermData, Summary: "Validate"},
			func(context.Context, command.Tx, *command.Actor, secretInput) (emptyOutput, []command.EntityRef, error) {
				return emptyOutput{}, nil, nil
			}),
		command.Define(command.Info{Name: "deal.lose", Permission: command.PermData, Summary: "Work in a line"},
			func(_ context.Context, _ command.Tx, _ *command.Actor, in twoLines) (emptyOutput, []command.EntityRef, error) {
				return emptyOutput{}, []command.EntityRef{command.InLine("deal", uuid.Must(uuid.NewV7()), in.Record), command.InLine("line", in.Input, in.Input)}, nil
			}),
	)
	return command.NewLayer(e.store, reg, append([]command.LayerOption{command.WithClock(e.clock.Now), command.WithChecks(command.PolicyChecks()...)}, opts...)...)
}

// newNote creates a note as a person and returns its id.
func (e env) newNote(t *testing.T, ws uuid.UUID, text string) uuid.UUID {
	t.Helper()
	res, err := e.layer.Run(t.Context(), user(ws, command.RoleMember), "test.create_note", noteInput{Text: text}, command.Options{})
	if err != nil {
		t.Fatal(err)
	}
	out, ok := res.Output.(noteOutput)
	if !ok {
		t.Fatalf("output %T", res.Output)
	}
	return out.ID
}

func proposalOf(t *testing.T, res command.Result, err error) command.Proposal {
	t.Helper()
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	p, ok := res.Output.(command.Proposal)
	if !ok || !res.Proposed {
		t.Fatalf("result %+v, want a proposal", res)
	}
	return p
}

// A proposed command writes the proposal and its one event, attributed to the agent, and nothing else;
// the proposal keeps the command, its input, the version, the rationale and the preview.
func TestProposeWritesTheProposalAndItsEventOnly(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	layer := proposing(e)
	bot := e.newAgent(t, ws, "Triage")
	note := e.newNote(t, ws, "before")
	before := e.count(t, ws, "events")

	version := int64(1)
	res, err := layer.Run(t.Context(), bot, "deal.update", renameInput{ID: note, Text: "after"},
		command.Options{ExpectedVersion: &version, Rationale: "Signed the NDA"})
	p := proposalOf(t, res, err)
	switch {
	case p.Command != "deal.update" || p.AgentID != bot.ID || p.AgentName != "Triage" || p.Rationale != "Signed the NDA":
		t.Errorf("proposal %+v", p)
	case p.Status != command.ProposalPending || p.ExpectedVersion == nil || *p.ExpectedVersion != 1:
		t.Errorf("status %s, version %v", p.Status, p.ExpectedVersion)
	case !p.CreatedAt.Equal(e.clock.now) || !p.ExpiresAt.Equal(e.clock.now.Add(7*24*time.Hour)):
		t.Errorf("created %v, expires %v; want the layer's clock and 7 days later", p.CreatedAt, p.ExpiresAt)
	case !jsonEqual(t, p.Input, renameInput{ID: note, Text: "after"}):
		t.Errorf("input %s", p.Input)
	case !jsonEqual(t, p.Preview.Result, noteOutput{ID: note, Text: "after", Version: 2}):
		t.Errorf("preview %s, want what the command answers", p.Preview.Result)
	case len(p.Preview.Entities) != 1 || p.Preview.Entities[0].ID != note:
		t.Errorf("preview entities %+v", p.Preview.Entities)
	case p.DecidedBy != nil || p.EventID != nil || len(p.BusinessLines) != 0:
		t.Errorf("a new proposal %+v", p)
	}
	var text string
	var noteVersion int64
	err = e.store.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT text, version FROM test_notes WHERE id = $1", note).Scan(&text, &noteVersion)
	})
	if err != nil || text != "before" || noteVersion != 1 {
		t.Errorf("the note is %q at %d (%v); the preview must roll back", text, noteVersion, err)
	}
	events := e.events(t, ws)[before:]
	if len(events) != 1 {
		t.Fatalf("%d events, want proposal.create only", len(events))
	}
	ev := events[0]
	if ev.Command != command.EventProposalCreate || ev.ActorKind != "agent" || ev.ActorID != bot.ID || ev.ApprovedBy != nil || ev.ID != res.EventID {
		t.Errorf("event %s by %s %s", ev.Command, ev.ActorKind, ev.ActorID)
	}
	var refs []command.EntityRef
	if err := json.Unmarshal(ev.Entities, &refs); err != nil || len(refs) != 2 || refs[0] != (command.EntityRef{Type: "proposal", ID: p.ID}) || refs[1].ID != note {
		t.Errorf("event entities %s", ev.Entities)
	}
	var args map[string]any
	if err := json.Unmarshal(ev.Arguments, &args); err != nil || args["command"] != "deal.update" || args["rationale"] != "Signed the NDA" {
		t.Errorf("event arguments %s", ev.Arguments)
	}
	if !jsonEqual(t, ev.Result, p) {
		t.Errorf("event result %s, want the proposal", ev.Result)
	}
}

// The proposed command is refused as it would be if it ran: invalid input, a stale version, a record
// that does not exist, an in-transaction check; a refusal writes nothing, no proposal either.
func TestProposeRefusesWhatWouldFail(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	refuse := func(_ context.Context, _ command.Tx, _ *command.Actor, _ command.Info, in any) error {
		if n, ok := in.(noteInput); ok && n.Text == "refused" {
			return &command.Error{Kind: command.KindForbidden, Code: "test_refused"}
		}
		return nil
	}
	layer := proposing(e, command.WithTxChecks(refuse))
	bot := e.newAgent(t, ws, "Triage")
	note := e.newNote(t, ws, "x")
	before := e.count(t, ws, "events")
	stale := int64(7)
	for name, run := range map[string]struct {
		cmd  string
		in   any
		opts command.Options
		want *command.Error
	}{
		"invalid input":    {"deal.win", secretInput{Login: "a b"}, command.Options{}, command.Invalid(command.CodeInvalidInput, "")},
		"its own refusal":  {"deal.win", secretInput{}, command.Options{}, command.Invalid("login_required", "")},
		"a stale version":  {"deal.update", renameInput{ID: note, Text: "y"}, command.Options{ExpectedVersion: &stale}, command.ErrConflict},
		"no such record":   {"deal.update", renameInput{ID: uuid.Must(uuid.NewV7()), Text: "y"}, command.Options{}, command.NotFound("note_not_found", "")},
		"an in-tx check":   {"deal.move", noteInput{Text: "refused"}, command.Options{}, &command.Error{Kind: command.KindForbidden, Code: "test_refused"}},
		"a long rationale": {"deal.move", noteInput{Text: "x"}, command.Options{Rationale: strings.Repeat("r", 2001)}, command.ErrInvalidRationale},
		// Postgres stores no NUL in text: refused before the store refuses it as a failure (a 500).
		"a NUL in the rationale":     {"deal.move", noteInput{Text: "x"}, command.Options{Rationale: "signed\x00"}, command.ErrInvalidRationale},
		"a control in the rationale": {"deal.move", noteInput{Text: "x"}, command.Options{Rationale: "bell\a"}, command.ErrInvalidRationale},
		// An input kept off the event log never waits in a proposal (deal.win's keeps its secret off).
		"an input kept off the log": {"deal.win", secretInput{Login: "ann", Secret: "hunter2"}, command.Options{}, command.ErrProposeInstead},
		"a line not its own":        {"deal.lose", twoLines{Input: uuid.Must(uuid.NewV7())}, command.Options{}, command.ErrLineForbidden},
	} {
		actor := bot
		if name == "a line not its own" {
			restricted := *bot
			restricted.Lines = command.OnlyLines(uuid.Must(uuid.NewV7()))
			actor = &restricted
		}
		_, err := layer.Run(t.Context(), actor, run.cmd, run.in, run.opts)
		if !errors.Is(err, run.want) {
			t.Errorf("%s: %v, want %s", name, err, run.want.Code)
		}
	}
	if ev, p, n := e.count(t, ws, "events")-before, e.count(t, ws, "proposals"), e.count(t, ws, "test_notes"); ev != 0 || p != 0 || n != 1 {
		t.Errorf("%d events, %d proposals, %d notes after refusals", ev, p, n)
	}
}

// A retry under the idempotency key answers the same proposal, replayed, without a second one.
func TestProposeIsIdempotent(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	layer := proposing(e)
	bot := e.newAgent(t, ws, "Triage")
	opts := command.Options{IdempotencyKey: "move-1", Rationale: "why"}
	res, err := layer.Run(t.Context(), bot, "deal.move", noteInput{Text: "x"}, opts)
	first := proposalOf(t, res, err)
	res, err = layer.Run(t.Context(), bot, "deal.move", noteInput{Text: "x"}, opts)
	again := proposalOf(t, res, err)
	if !res.Replayed || again.ID != first.ID || !jsonEqual(t, mustJSON(t, again), first) {
		t.Errorf("retry %+v, want the first proposal replayed", res)
	}
	_, err = layer.Run(t.Context(), bot, "deal.move", noteInput{Text: "other"}, opts)
	wantError(t, err, command.ErrIdempotencyKeyReused)
	if p, ev := e.count(t, ws, "proposals"), e.count(t, ws, "events"); p != 1 || ev != 1 {
		t.Errorf("%d proposals, %d events; want one of each", p, ev)
	}
}

// A proposal belongs to the lines its input names and those of the records it changes, each once; the
// event's lines are those of its entities.
func TestProposalLines(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	layer := proposing(e)
	bot := e.newAgent(t, ws, "Triage")
	lines := e.newLines(t, ws, 2)
	res, err := layer.Run(t.Context(), bot, "deal.lose", twoLines{Input: lines[0], Record: lines[1]}, command.Options{})
	p := proposalOf(t, res, err)
	if len(p.BusinessLines) != 2 || !slices.Contains(p.BusinessLines, lines[0]) || !slices.Contains(p.BusinessLines, lines[1]) || len(p.Preview.Entities) != 2 {
		t.Errorf("lines %v, entities %+v; want the input's line and the deal's", p.BusinessLines, p.Preview.Entities)
	}
	var n int
	err = e.store.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT count(*) FROM event_lines").Scan(&n)
	})
	if err != nil || n != 2 {
		t.Errorf("%d event lines (%v), want 2", n, err)
	}
}

// Only an agent's run under propose becomes a proposal: people, and the approved run of an agent's
// proposal, run the same command at once.
func TestOnlyAgentsPropose(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	layer := proposing(e)
	for name, actor := range map[string]*command.Actor{
		"a member": user(ws, command.RoleMember),
		"approved": approved(e.newAgent(t, ws, "Triage")),
	} {
		res, err := layer.Run(t.Context(), actor, "deal.move", noteInput{Text: name}, command.Options{})
		if err != nil || res.Proposed {
			t.Errorf("%s: %+v, %v; want a run", name, res, err)
		}
	}
	if p, n := e.count(t, ws, "proposals"), e.count(t, ws, "test_notes"); p != 0 || n != 2 {
		t.Errorf("%d proposals, %d notes", p, n)
	}
}

// A proposal reads as expired from its expiry on, whatever it was stored as pending; a decided one
// keeps its status.
func TestProposalExpiresOnRead(t *testing.T) {
	created := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	rapid.Check(t, func(rt *rapid.T) {
		status := rapid.SampledFrom([]command.ProposalStatus{command.ProposalPending, command.ProposalApproved, command.ProposalRejected}).Draw(rt, "status")
		after := time.Duration(rapid.Int64Range(-int64(time.Hour), int64(30*24*time.Hour)).Draw(rt, "after"))
		row := db.Proposal{
			ID: uuid.Must(uuid.NewV7()), Status: string(status), Input: []byte(`{}`), Preview: []byte(`{"result":{},"entities":null}`),
			CreatedAt: created, ExpiresAt: created.Add(command.ProposalTTL),
		}
		p, err := command.ProposalOf(&row, "Triage", created.Add(after))
		if err != nil {
			rt.Fatal(err)
		}
		want := status
		if status == command.ProposalPending && after >= command.ProposalTTL {
			want = command.ProposalExpired
		}
		if p.Status != want || p.Preview.Entities == nil || p.BusinessLines == nil {
			rt.Fatalf("%s after %v: %s, want %s", status, after, p.Status, want)
		}
	})
}

// The lines of a proposal are sorted and each once, whatever the order and repeats of what names them.
func TestProposalLinesProperty(t *testing.T) {
	pool := []uuid.UUID{uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Nil}
	rapid.Check(t, func(rt *rapid.T) {
		input := rapid.SliceOf(rapid.SampledFrom(pool)).Draw(rt, "input")
		records := rapid.SliceOf(rapid.SampledFrom(pool)).Draw(rt, "records")
		refs := make([]command.EntityRef, 0, len(records))
		for _, l := range records {
			refs = append(refs, command.InLine("deal", uuid.Must(uuid.NewV7()), l))
		}
		got := command.ProposalLines(multiLine(input), refs)
		want := map[uuid.UUID]bool{}
		for _, l := range slices.Concat(input, records) {
			if l != uuid.Nil {
				want[l] = true
			}
		}
		if len(got) != len(want) || !slices.IsSortedFunc(got, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) }) {
			rt.Fatalf("lines %v from %v and %v", got, input, records)
		}
		for _, l := range got {
			if !want[l] {
				rt.Fatalf("line %s named by nothing", l)
			}
		}
	})
}

// twoLines names the line Input; the command changes a record of the line Record.
type twoLines struct {
	Input  uuid.UUID `json:"input"`
	Record uuid.UUID `json:"record"`
}

func (in twoLines) BusinessLines() []uuid.UUID { return []uuid.UUID{in.Input} }

type multiLine []uuid.UUID

func (m multiLine) BusinessLines() []uuid.UUID { return m }

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
