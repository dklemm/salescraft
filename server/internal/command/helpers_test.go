package command_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// The test-only commands work on test_notes, a tenant table of the tests' own (testNotesDDL); no
// placeholder command ships with the server.

type noteInput struct {
	Text string `json:"text" minLength:"1" maxLength:"200"`
}

type noteOutput struct {
	ID      uuid.UUID `json:"id"`
	Text    string    `json:"text"`
	Version int64     `json:"version"`
}

// failText makes test.create_note fail after it has written its note.
const failText = "fail"

var errHandlerFailed = errors.New("the handler failed")

var createNote = command.Define(command.Info{Name: "test.create_note", Permission: command.PermData, Summary: "Create a note"},
	func(ctx context.Context, tx command.Tx, _ *command.Actor, in noteInput) (noteOutput, []command.EntityRef, error) {
		id := uuid.Must(uuid.NewV7())
		if _, err := tx.SQL.Exec(ctx, "INSERT INTO test_notes (workspace_id, id, text) VALUES (app_current_workspace(), $1, $2)", id, in.Text); err != nil {
			return noteOutput{}, nil, err
		}
		if in.Text == failText {
			return noteOutput{}, nil, errHandlerFailed
		}
		return noteOutput{ID: id, Text: in.Text, Version: 1}, []command.EntityRef{{Type: "note", ID: id}}, nil
	})

type renameInput struct {
	ID   uuid.UUID `json:"id"`
	Text string    `json:"text" minLength:"1"`
}

// renameNote updates a note at the expected version (command.Options.ExpectedVersion), or at any
// version when none is given.
var renameNote = command.Define(command.Info{Name: "test.rename_note", Permission: command.PermData, Summary: "Rename a note"}, renameHandler)

func renameHandler(ctx context.Context, tx command.Tx, _ *command.Actor, in renameInput) (noteOutput, []command.EntityRef, error) {
	expected, ok := tx.ExpectedVersion()
	var version int64
	err := tx.SQL.QueryRow(ctx, "SELECT version FROM test_notes WHERE id = $1", in.ID).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return noteOutput{}, nil, command.NotFound("note_not_found", "no such note")
	}
	if err != nil {
		return noteOutput{}, nil, err
	}
	if !ok {
		expected = version
	}
	tag, err := tx.SQL.Exec(ctx, "UPDATE test_notes SET text = $1, version = version + 1 WHERE id = $2 AND version = $3", in.Text, in.ID, expected)
	if checkErr := command.CheckVersion(tag.RowsAffected(), err); checkErr != nil {
		return noteOutput{}, nil, checkErr
	}
	return noteOutput{ID: in.ID, Text: in.Text, Version: expected + 1}, []command.EntityRef{{Type: "note", ID: in.ID}}, nil
}

type settingsInput struct {
	Name string `json:"name"`
}

type emptyOutput struct{}

var changeSettings = command.Define(command.Info{Name: "test.change_settings", Permission: command.PermSettings, Summary: "Change a setting"},
	func(context.Context, command.Tx, *command.Actor, settingsInput) (emptyOutput, []command.EntityRef, error) {
		return emptyOutput{}, nil, nil
	})

type lineInput struct {
	BusinessLine uuid.UUID `json:"businessLine"`
}

func (in lineInput) BusinessLines() []uuid.UUID { return []uuid.UUID{in.BusinessLine} }

var lineCommand = command.Define(command.Info{Name: "test.line_work", Permission: command.PermData, Summary: "Work in a business line"},
	func(context.Context, command.Tx, *command.Actor, lineInput) (emptyOutput, []command.EntityRef, error) {
		return emptyOutput{}, nil, nil
	})

// secretInput keeps its secret out of the event log.
type secretInput struct {
	Login  string `json:"login"`
	Secret string `json:"secret"`
}

func (in secretInput) EventArguments() any { return map[string]string{"login": in.Login} }

// Validate refuses a login with spaces.
func (in secretInput) Validate() error {
	if strings.ContainsRune(in.Login, ' ') {
		return errors.New("a login has no spaces")
	}
	if in.Login == "" {
		return command.Invalid("login_required", "a login is required")
	}
	return nil
}

var setSecret = command.Define(command.Info{Name: "test.set_secret", Permission: command.PermData, Summary: "Set a secret"},
	func(context.Context, command.Tx, *command.Actor, secretInput) (emptyOutput, []command.EntityRef, error) {
		return emptyOutput{}, nil, nil
	})

func testRegistry() *command.Registry {
	return command.MustRegistry(createNote, renameNote, changeSettings, lineCommand, setSecret)
}

const testNotesDDL = `
CREATE TABLE test_notes (
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    id           uuid PRIMARY KEY,
    text         text NOT NULL,
    version      bigint NOT NULL DEFAULT 1
);
CALL app_enable_tenant_rls('test_notes');
GRANT SELECT, INSERT, UPDATE ON test_notes TO crm_app;`

// env is a migrated database with test_notes, a store on it as the app role, and a layer with the
// test commands.
type env struct {
	db    *testutil.DB
	store *store.Store
	layer *command.Layer
	clock *clock
}

// clock is a settable clock for idempotency expiry.
type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

func newEnv(t *testing.T, opts ...command.LayerOption) env {
	t.Helper()
	d := testutil.NewDB(t)
	if _, err := d.Owner.Exec(t.Context(), testNotesDDL); err != nil {
		t.Fatalf("create test_notes: %v", err)
	}
	st := store.New(d.App)
	c := &clock{now: time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)}
	opts = append([]command.LayerOption{command.WithClock(c.Now)}, opts...)
	return env{db: d, store: st, layer: command.NewLayer(st, testRegistry(), opts...), clock: c}
}

// newWorkspace creates a workspace and returns its id.
func (e env) newWorkspace(t *testing.T) uuid.UUID {
	t.Helper()
	return testutil.NewWorkspace(t, e.store)
}

// fataler is what count needs of a *testing.T or a *rapid.T.
type fataler interface {
	Helper()
	Fatalf(format string, args ...any)
}

// count returns the number of rows of a table in the workspace.
func (e env) count(t fataler, workspace uuid.UUID, table string) int {
	t.Helper()
	var n int
	err := e.store.WithTenant(context.Background(), workspace, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()).Scan(&n)
	})
	if err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

// events returns the workspace's events, oldest first.
func (e env) events(t *testing.T, workspace uuid.UUID) []db.Event {
	t.Helper()
	var events []db.Event
	err := e.store.WithTenant(t.Context(), workspace, func(_ *db.Queries, tx pgx.Tx) error {
		rows, err := tx.Query(t.Context(), `SELECT workspace_id, id, actor_kind, actor_id, approved_by, command,
			arguments, entities, result, occurred_at FROM events ORDER BY id`)
		if err != nil {
			return err
		}
		events, err = pgx.CollectRows(rows, pgx.RowToStructByPos[db.Event])
		return err
	})
	if err != nil {
		t.Fatalf("read events: %v", err)
	}
	return events
}

func user(workspace uuid.UUID, role command.Role) *command.Actor {
	return &command.Actor{Kind: command.ActorUser, ID: uuid.Must(uuid.NewV7()), Workspace: workspace, Role: role, Lines: command.AllLines()}
}

func agent(workspace uuid.UUID, role command.Role) *command.Actor {
	a := user(workspace, role)
	a.Kind = command.ActorAgent
	return a
}

// newAgent stores an agent named name in the workspace and returns its actor, with the default policy:
// an agent a Proposal can name.
func (e env) newAgent(t fataler, workspace uuid.UUID, name string) *command.Actor {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	err := e.store.WithTenant(context.Background(), workspace, func(q *db.Queries, _ pgx.Tx) error {
		_, err := q.CreateAgent(context.Background(), db.CreateAgentParams{WorkspaceID: workspace, ID: id, Name: name, AllLines: true, CreatedByKind: "system"})
		return err
	})
	if err != nil {
		t.Fatalf("create agent %s: %v", name, err)
	}
	return &command.Actor{
		Kind: command.ActorAgent, ID: id, Workspace: workspace, Role: command.RoleMember, Lines: command.AllLines(),
		Policy: &command.AgentPolicy{Agent: name},
	}
}

// wantError fails the test unless err is the expected outcome want.
func wantError(t fataler, err error, want *command.Error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want %s", err, want.Code)
	}
}

// jsonEqual reports whether two JSON documents hold the same value.
func jsonEqual(t *testing.T, got []byte, want any) bool {
	t.Helper()
	wantJSON, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Equal(normalJSON(t, got), normalJSON(t, wantJSON))
}

// normalJSON re-encodes a JSON document with sorted keys and no spaces.
func normalJSON(t *testing.T, doc []byte) []byte {
	t.Helper()
	var v any
	if err := json.Unmarshal(doc, &v); err != nil {
		t.Fatalf("decode %s: %v", doc, err)
	}
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
