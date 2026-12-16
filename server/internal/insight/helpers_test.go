package insight_test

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
	"github.com/chaordic-io/crm/server/internal/insight"
	"github.com/chaordic-io/crm/server/internal/proposal"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// The suggested commands work on test_notes, a tenant table of the tests' own, under names the policy
// table gives: deal.move creates a note (propose), deal.update renames one at the expected version
// (propose), note.create creates one (auto), deal.lose works in a business line (propose), deal.win works
// in a business line its input does not name (propose: only the preview finds the line), deal.delete
// is denied to agents, import.upload keeps its input off the event log.

type noteInput struct {
	Text string `json:"text" minLength:"1" maxLength:"20"`
}

type renameInput struct {
	ID   uuid.UUID `json:"id"`
	Text string    `json:"text" minLength:"1"`
}

type lineInput struct {
	BusinessLine uuid.UUID `json:"businessLine"`
}

func (in lineInput) BusinessLines() []uuid.UUID { return []uuid.UUID{in.BusinessLine} }

// hiddenLineInput names a line, but not as a LineScoped input: only the records the command changes
// carry it.
type hiddenLineInput struct {
	Line uuid.UUID `json:"line"`
}

type secretInput struct {
	Content string `json:"content"`
}

func (secretInput) EventArguments() any { return struct{}{} }

type noteOutput struct {
	ID      uuid.UUID `json:"id"`
	Text    string    `json:"text"`
	Version int64     `json:"version"`
}

type emptyOutput struct{}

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

func lineWork(_ context.Context, _ command.Tx, _ *command.Actor, in lineInput) (emptyOutput, []command.EntityRef, error) {
	return emptyOutput{}, []command.EntityRef{command.InLine("line", in.BusinessLine, in.BusinessLine)}, nil
}

func hiddenLineWork(_ context.Context, _ command.Tx, _ *command.Actor, in hiddenLineInput) (emptyOutput, []command.EntityRef, error) {
	return emptyOutput{}, []command.EntityRef{command.InLine("deal", uuid.Must(uuid.NewV7()), in.Line)}, nil
}

func keepSecret(_ context.Context, _ command.Tx, _ *command.Actor, _ secretInput) (emptyOutput, []command.EntityRef, error) {
	return emptyOutput{}, nil, nil
}

const testDDL = `
CREATE TABLE test_notes (
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    id           uuid PRIMARY KEY,
    text         text NOT NULL,
    version      bigint NOT NULL DEFAULT 1
);
CALL app_enable_tenant_rls('test_notes');
GRANT SELECT, INSERT, UPDATE ON test_notes TO crm_app;`

// clock is the layer's and the commands' clock.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// env is a migrated database with the test table, a layer with the insight, proposal and test
// commands under the agents' policy, and a workspace with an agent.
type env struct {
	store  *store.Store
	layer  *command.Layer
	reader *insight.Reader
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
	var reg *command.Registry
	cmds := append(insight.Commands(func() *command.Registry { return reg }, c.Now), proposal.Commands(c.Now)...)
	cmds = append(cmds,
		command.Define(command.Info{Name: "deal.move", Permission: command.PermData, Summary: "Create a note"}, createNote),
		command.Define(command.Info{Name: "note.create", Permission: command.PermData, Summary: "Create a note"}, createNote),
		command.Define(command.Info{Name: "deal.update", Permission: command.PermData, Summary: "Rename a note"}, renameNote),
		command.Define(command.Info{Name: "deal.lose", Permission: command.PermData, Summary: "Work in a line"}, lineWork),
		command.Define(command.Info{Name: "deal.win", Permission: command.PermData, Summary: "Work in a line the input does not name"}, hiddenLineWork),
		command.Define(command.Info{Name: "deal.delete", Permission: command.PermData, Summary: "Denied to agents"}, createNote),
		command.Define(command.Info{Name: "import.upload", Permission: command.PermData, Summary: "Keeps its input off the log"}, keepSecret),
		command.Define(command.Info{Name: "workspace.rename", Permission: command.PermSettings, Summary: "Not data"}, createNote),
	)
	reg = command.MustRegistry(cmds...)
	layer := command.NewLayer(st, reg, command.WithClock(c.Now), command.WithChecks(command.PolicyChecks()...))
	e := &env{store: st, layer: layer, reader: insight.NewReader(st), clock: c}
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

// newAgent stores an agent of the given lines (none: every line) and returns its actor, under the
// default policy.
func (e *env) newAgent(t tb, name string, lines ...uuid.UUID) *command.Actor {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	e.tx(t, func(q *db.Queries, _ pgx.Tx) error {
		ctx := context.Background()
		if _, err := q.CreateAgent(ctx, db.CreateAgentParams{WorkspaceID: e.ws, ID: id, Name: name, AllLines: len(lines) == 0, CreatedByKind: "system"}); err != nil {
			return err
		}
		if len(lines) == 0 {
			return nil
		}
		return q.InsertAgentLines(ctx, db.InsertAgentLinesParams{WorkspaceID: e.ws, AgentID: id, Lines: lines})
	})
	access := command.AllLines()
	if len(lines) > 0 {
		access = command.OnlyLines(lines...)
	}
	return &command.Actor{
		Kind: command.ActorAgent, ID: id, Workspace: e.ws, Role: command.RoleMember, Lines: access,
		Policy: &command.AgentPolicy{Agent: name},
	}
}

// setPolicy stores the agent's override for the command.
func (e *env) setPolicy(t tb, agent *command.Actor, name string, p command.Policy) {
	t.Helper()
	e.tx(t, func(q *db.Queries, _ pgx.Tx) error {
		return q.UpsertAgentPolicy(context.Background(), db.UpsertAgentPolicyParams{WorkspaceID: e.ws, AgentID: agent.ID, Command: name, Policy: string(p)})
	})
}

// setStatus deactivates or reactivates the agent.
func (e *env) setStatus(t tb, agent *command.Actor, status string) {
	t.Helper()
	e.tx(t, func(q *db.Queries, _ pgx.Tx) error {
		_, err := q.SetAgentStatus(context.Background(), db.SetAgentStatusParams{WorkspaceID: e.ws, ID: agent.ID, Status: status})
		return err
	})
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

// suggest is a suggestion of the command with the input.
func suggest(t tb, name string, in any) insight.Suggestion {
	t.Helper()
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	return insight.Suggestion{Command: name, Input: raw}
}

// workspaceInsight is an insight about the workspace with the suggestions.
func workspaceInsight(suggestions ...insight.Suggestion) *insight.CreateInsightInput {
	return &insight.CreateInsightInput{
		Title: "Weekly pipeline review", Body: "## Stalled\n\nThree deals have not moved.", ScopeType: insight.ScopeWorkspace,
		Severity: insight.SeverityWarning, Suggestions: suggestions,
	}
}

// post runs insight.create as the agent and returns the insight.
func (e *env) post(t tb, agent *command.Actor, in *insight.CreateInsightInput) insight.Insight {
	t.Helper()
	res, err := e.layer.Run(context.Background(), agent, "insight.create", *in, command.Options{})
	if err != nil {
		t.Fatalf("insight.create: %v", err)
	}
	return output[insight.Insight](t, res)
}

// output is the run's output, of the type the command answers.
func output[T any](t tb, res command.Result) T {
	t.Helper()
	out, ok := res.Output.(T)
	if !ok {
		t.Fatalf("output %T", res.Output)
	}
	return out
}

func (e *env) accept(by *command.Actor, id uuid.UUID) (command.Result, error) {
	return e.layer.Run(context.Background(), by, "insight.accept", insight.DecideInsightInput{InsightID: id}, command.Options{})
}

func (e *env) dismiss(by *command.Actor, id uuid.UUID, opts command.Options) (command.Result, error) {
	return e.layer.Run(context.Background(), by, "insight.dismiss", insight.DecideInsightInput{InsightID: id}, opts)
}

// notes is the number of test notes in the workspace: the suggested commands that ran.
func (e *env) notes(t tb) int {
	t.Helper()
	var n int
	e.tx(t, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), "SELECT count(*) FROM test_notes").Scan(&n)
	})
	return n
}

// count is the number of rows of a table of the workspace.
func (e *env) count(t tb, table string) int {
	t.Helper()
	var n int
	e.tx(t, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()).Scan(&n)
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

// tb is what the helpers need of a *testing.T or a *rapid.T.
type tb interface {
	Helper()
	Fatal(args ...any)
	Fatalf(format string, args ...any)
}
