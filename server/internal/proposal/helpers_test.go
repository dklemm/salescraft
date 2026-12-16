package proposal_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/proposal"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// The proposed commands work on test_notes, a tenant table of the tests' own, under names the policy
// table proposes by default: deal.move creates a note, deal.update renames one at the expected
// version, deal.lose works in a business line. A note whose text is "blocked" is refused by the
// tests' in-transaction check, standing in for the outreach rules (R-3.12.1).

type noteInput struct {
	Text string `json:"text" minLength:"1"`
}

type renameInput struct {
	ID   uuid.UUID `json:"id"`
	Text string    `json:"text" minLength:"1"`
}

type lineInput struct {
	BusinessLine uuid.UUID `json:"businessLine"`
}

func (in lineInput) BusinessLines() []uuid.UUID { return []uuid.UUID{in.BusinessLine} }

type noteOutput struct {
	ID      uuid.UUID `json:"id"`
	Text    string    `json:"text"`
	Version int64     `json:"version"`
}

func createNote(ctx context.Context, tx command.Tx, _ *command.Actor, in noteInput) (noteOutput, []command.EntityRef, error) {
	id := uuid.Must(uuid.NewV7())
	if _, err := tx.SQL.Exec(ctx, "INSERT INTO test_notes (workspace_id, id, text) VALUES (app_current_workspace(), $1, $2)", id, in.Text); err != nil {
		return noteOutput{}, nil, err
	}
	return noteOutput{ID: id, Text: in.Text, Version: 1}, []command.EntityRef{{Type: "note", ID: id}}, nil
}

func renameNote(ctx context.Context, tx command.Tx, _ *command.Actor, in renameInput) (noteOutput, []command.EntityRef, error) {
	var version int64
	err := tx.SQL.QueryRow(ctx, "SELECT version FROM test_notes WHERE id = $1 FOR UPDATE", in.ID).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return noteOutput{}, nil, command.NotFound("note_not_found", "no such note")
	}
	if err != nil {
		return noteOutput{}, nil, err
	}
	expected, ok := tx.ExpectedVersion()
	if !ok {
		expected = version
	}
	tag, err := tx.SQL.Exec(ctx, "UPDATE test_notes SET text = $1, version = version + 1 WHERE id = $2 AND version = $3", in.Text, in.ID, expected)
	if verr := command.CheckVersion(tag.RowsAffected(), err); verr != nil {
		return noteOutput{}, nil, verr
	}
	return noteOutput{ID: in.ID, Text: in.Text, Version: expected + 1}, []command.EntityRef{{Type: "note", ID: in.ID}}, nil
}

type emptyOutput struct{}

func lineWork(_ context.Context, _ command.Tx, _ *command.Actor, in lineInput) (emptyOutput, []command.EntityRef, error) {
	return emptyOutput{}, []command.EntityRef{command.InLine("line", in.BusinessLine, in.BusinessLine)}, nil
}

// errBlocked is the tests' stand-in for an outreach denial.
var errBlocked = &command.Error{Kind: command.KindForbidden, Code: "outreach_denied", Detail: "blocked"}

// blockedCheck refuses a note whose text is blocked in test_blocks: a fact read in the transaction.
func blockedCheck(ctx context.Context, tx command.Tx, _ *command.Actor, _ command.Info, in any) error {
	var text string
	switch v := in.(type) {
	case noteInput:
		text = v.Text
	case renameInput:
		text = v.Text
	default:
		return nil
	}
	var blocked bool
	if err := tx.SQL.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM test_blocks WHERE text = $1)", text).Scan(&blocked); err != nil {
		return err
	}
	if blocked {
		return errBlocked
	}
	return nil
}

const testDDL = `
CREATE TABLE test_notes (
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    id           uuid PRIMARY KEY,
    text         text NOT NULL,
    version      bigint NOT NULL DEFAULT 1
);
CALL app_enable_tenant_rls('test_notes');
GRANT SELECT, INSERT, UPDATE ON test_notes TO crm_app;
CREATE TABLE test_blocks (
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    text         text NOT NULL
);
CALL app_enable_tenant_rls('test_blocks');
GRANT SELECT, INSERT ON test_blocks TO crm_app;`

// clock is the layer's and the proposals' clock, which a test moves.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// env is a migrated database with the test tables, a layer with the proposal commands and the test
// commands on one clock, and a workspace with an agent.
type env struct {
	db     *testutil.DB
	store  *store.Store
	layer  *command.Layer
	reader *proposal.Reader
	clock  *clock
	ws     uuid.UUID
	bot    *command.Actor
}

func newEnv(t *testing.T) *env {
	t.Helper()
	d := testutil.NewDB(t)
	if _, err := d.Owner.Exec(t.Context(), testDDL); err != nil {
		t.Fatalf("create the test tables: %v", err)
	}
	st := store.New(d.App)
	c := &clock{now: time.Now().Truncate(time.Microsecond)}
	cmds := append(proposal.Commands(c.Now),
		command.Define(command.Info{Name: "deal.move", Permission: command.PermData, Summary: "Create a note"}, createNote),
		command.Define(command.Info{Name: "deal.update", Permission: command.PermData, Summary: "Rename a note"}, renameNote),
		command.Define(command.Info{Name: "deal.lose", Permission: command.PermData, Summary: "Work in a line"}, lineWork),
		command.Define(command.Info{Name: "deal.delete", Permission: command.PermData, Summary: "Denied to agents"}, createNote),
	)
	layer := command.NewLayer(st, command.MustRegistry(cmds...), command.WithClock(c.Now), command.WithTxChecks(blockedCheck), command.WithChecks(command.PolicyChecks()...))
	e := &env{db: d, store: st, layer: layer, reader: proposal.NewReader(st, c.Now), clock: c}
	e.ws = testutil.NewWorkspace(t, st)
	e.bot = e.newAgent(t, "Triage")
	return e
}

// tx runs fn in a transaction of the workspace.
func (e *env) tx(t tb, fn func(q *db.Queries, tx pgx.Tx) error) {
	t.Helper()
	if err := e.store.WithTenant(context.Background(), e.ws, fn); err != nil {
		t.Fatal(err)
	}
}

// newAgent stores an agent of every line and returns its actor, under the default policy.
func (e *env) newAgent(t tb, name string) *command.Actor {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	e.tx(t, func(q *db.Queries, _ pgx.Tx) error {
		_, err := q.CreateAgent(context.Background(), db.CreateAgentParams{WorkspaceID: e.ws, ID: id, Name: name, AllLines: true, CreatedByKind: "system"})
		return err
	})
	return &command.Actor{
		Kind: command.ActorAgent, ID: id, Workspace: e.ws, Role: command.RoleMember, Lines: command.AllLines(),
		Policy: &command.AgentPolicy{Agent: name},
	}
}

// newLine stores a business line and returns its id.
func (e *env) newLine(t tb) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	e.tx(t, func(q *db.Queries, _ pgx.Tx) error {
		_, err := q.CreateBusinessLine(context.Background(), db.CreateBusinessLineParams{
			WorkspaceID: e.ws, ID: id, Name: "Line " + id.String(), Colour: "indigo", DefaultCurrency: "EUR",
		})
		return err
	})
	return id
}

// person is a person of the workspace with the role, in every line or the given ones.
func (e *env) person(role command.Role, lines ...uuid.UUID) *command.Actor {
	access := command.AllLines()
	if len(lines) > 0 {
		access = command.OnlyLines(lines...)
	}
	return &command.Actor{Kind: command.ActorUser, ID: uuid.Must(uuid.NewV7()), Workspace: e.ws, Role: role, Lines: access}
}

// propose runs the command as the agent and returns the proposal it became.
func (e *env) propose(t tb, agent *command.Actor, name string, in any, opts command.Options) command.Proposal {
	t.Helper()
	res, err := e.layer.Run(context.Background(), agent, name, in, opts)
	if err != nil {
		t.Fatalf("propose %s: %v", name, err)
	}
	p, ok := res.Output.(command.Proposal)
	if !ok || !res.Proposed {
		t.Fatalf("propose %s: %+v, want a proposal", name, res)
	}
	return p
}

// notes is the number of test notes in the workspace: the proposed commands that ran.
func (e *env) notes(t tb) int {
	t.Helper()
	var n int
	e.tx(t, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), "SELECT count(*) FROM test_notes").Scan(&n)
	})
	return n
}

// events are the workspace's events, oldest first.
func (e *env) events(t tb) []db.Event {
	t.Helper()
	var events []db.Event
	e.tx(t, func(_ *db.Queries, tx pgx.Tx) error {
		rows, err := tx.Query(context.Background(), `SELECT workspace_id, id, actor_kind, actor_id, approved_by, command,
			arguments, entities, result, occurred_at FROM events ORDER BY id`)
		if err != nil {
			return err
		}
		events, err = pgx.CollectRows(rows, pgx.RowToStructByPos[db.Event])
		return err
	})
	return events
}

// wantError fails the test unless err is the expected outcome want.
func wantError(t tb, err error, want *command.Error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want %s", err, want.Code)
	}
}

func approve(e *env, by *command.Actor, id uuid.UUID, opts command.Options) (command.Result, error) {
	return e.layer.Run(context.Background(), by, "proposal.approve", proposal.ApproveInput{ProposalID: id}, opts)
}

// tb is what the helpers need of a *testing.T or a *rapid.T.
type tb interface {
	Helper()
	Fatal(args ...any)
	Fatalf(format string, args ...any)
}

// insert stores a proposal of the input (encoded) by the bot straight into the table, as the propose
// path does, and returns its id.
func (e *env) insert(t tb, input any) uuid.UUID {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	return e.insertRaw(t, raw)
}

// insertRaw stores a proposal of the JSON input by the bot and returns its id.
func (e *env) insertRaw(t tb, raw []byte) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	now := e.clock.Now()
	e.tx(t, func(q *db.Queries, _ pgx.Tx) error {
		return q.InsertProposal(context.Background(), db.InsertProposalParams{
			WorkspaceID: e.ws, ID: id, AgentID: e.bot.ID, Command: "deal.move", Input: raw, BusinessLines: []uuid.UUID{},
			Preview: []byte(`{"result": {}, "entities": []}`), CreatedAt: now, ExpiresAt: now.Add(command.ProposalTTL),
		})
	})
	e.clock.advance(time.Microsecond)
	return id
}
