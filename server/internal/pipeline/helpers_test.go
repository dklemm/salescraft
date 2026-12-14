package pipeline_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// fataler is what the helpers need of a *testing.T or a *rapid.T.
type fataler interface {
	Helper()
	Fatalf(format string, args ...any)
}

// env is a migrated database, a store on it as the app role, a command layer with the catalogue and
// workspace commands, and the catalogue's reader. moved records the stage moves stage.delete asked
// the deals mover for.
type env struct {
	db     *testutil.DB
	store  *store.Store
	layer  *command.Layer
	reader *pipeline.Reader
	moved  *[][2]uuid.UUID
}

func newEnv(t *testing.T) env {
	t.Helper()
	d := testutil.NewDB(t)
	st := store.New(d.App)
	moved := &[][2]uuid.UUID{}
	mover := func(_ context.Context, _ command.Tx, _ *command.Actor, from, to uuid.UUID) error {
		*moved = append(*moved, [2]uuid.UUID{from, to})
		return nil
	}
	reg := command.MustRegistry(append(workspace.Commands(), pipeline.Commands(mover)...)...)
	return env{db: d, store: st, layer: command.NewLayer(st, reg), reader: pipeline.NewReader(st), moved: moved}
}

// cast is a workspace and its people: an owner (a user whose locale is the workspace's default), an
// admin, a member with all lines.
type cast struct {
	ws                   uuid.UUID
	owner, admin, member *command.Actor
}

func (e env) newCast(t *testing.T) cast {
	t.Helper()
	ws := testutil.NewWorkspace(t, e.store)
	return cast{ws: ws, owner: actor(ws, command.RoleOwner), admin: actor(ws, command.RoleAdmin), member: actor(ws, command.RoleMember)}
}

// actor is a person with the role and every line; no user row exists, so texts are in the
// workspace's default locale.
func actor(ws uuid.UUID, role command.Role) *command.Actor {
	return &command.Actor{Kind: command.ActorUser, ID: uuid.Must(uuid.NewV7()), Workspace: ws, Role: role, Lines: command.AllLines()}
}

// restricted is a member with only the lines given.
func restricted(ws uuid.UUID, lines ...uuid.UUID) *command.Actor {
	a := actor(ws, command.RoleMember)
	a.Lines = command.OnlyLines(lines...)
	return a
}

// userWithLocale is an owner who is a user with this locale.
func (e env) userWithLocale(t *testing.T, ws uuid.UUID, locale string) *command.Actor {
	t.Helper()
	a := actor(ws, command.RoleOwner)
	err := e.store.WithGlobal(t.Context(), func(q *db.Queries, _ pgx.Tx) error {
		_, err := q.InsertUserIfNew(t.Context(), db.InsertUserIfNewParams{ID: a.ID, Email: a.ID.String() + "@example.com", Locale: locale})
		return err
	})
	if err != nil {
		t.Fatalf("insert user: %v", err)
	}
	return a
}

// run runs a command, at the expected version when one is given.
func (e env) run(a *command.Actor, name string, in any, version ...int64) (command.Result, error) {
	var opts command.Options
	if len(version) > 0 {
		opts.ExpectedVersion = &version[0]
	}
	return e.layer.Run(context.Background(), a, name, in, opts)
}

// mustRun runs a command that must succeed and returns its output.
func mustRun[Out any](t fataler, e env, a *command.Actor, name string, in any, version ...int64) Out {
	t.Helper()
	res, err := e.run(a, name, in, version...)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	out, ok := res.Output.(Out)
	if !ok {
		t.Fatalf("%s: output %T", name, res.Output)
	}
	return out
}

// newLine creates a business line as the actor.
func (e env) newLine(t fataler, a *command.Actor, name string) uuid.UUID {
	t.Helper()
	return mustRun[workspace.BusinessLine](t, e, a, "business_line.create", workspace.CreateBusinessLineInput{Name: name}).ID
}

// newPipeline creates a pipeline from the template in the line.
func (e env) newPipeline(t fataler, a *command.Actor, line uuid.UUID, name string, tmpl pipeline.Template) pipeline.Pipeline {
	t.Helper()
	in := pipeline.CreatePipelineInput{BusinessLineID: line, Name: name, Template: tmpl}
	if tmpl == pipeline.TemplateEmpty {
		in.MotionType = pipeline.MotionGeneric
	}
	return mustRun[pipeline.Pipeline](t, e, a, "pipeline.create", in)
}

// pipeline reads a pipeline of the line, with its stages, as the actor sees it now.
func (e env) pipeline(t fataler, a *command.Actor, line, id uuid.UUID) pipeline.Pipeline {
	t.Helper()
	ps, err := e.reader.Pipelines(context.Background(), a, pipeline.Filter{BusinessLine: line, Archived: true})
	if err != nil {
		t.Fatalf("read the pipelines: %v", err)
	}
	for i := range ps {
		if ps[i].ID == id {
			return ps[i]
		}
	}
	t.Fatalf("pipeline %s not found", id)
	return pipeline.Pipeline{}
}

// wantError fails the test unless err is the expected outcome want.
func wantError(t fataler, err error, want *command.Error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want %s", err, want.Code)
	}
}

// invalid is any invalid_input refusal.
var invalid = command.Invalid(command.CodeInvalidInput, "")

// count returns the number of rows of a table in the workspace.
func (e env) count(t fataler, ws uuid.UUID, table string) int {
	t.Helper()
	var n int
	err := e.store.WithTenant(context.Background(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()).Scan(&n)
	})
	if err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

// names are the stages' names, in order.
func names(stages []pipeline.Stage) []string {
	out := make([]string, len(stages))
	for i, s := range stages {
		out[i] = s.Name
	}
	return out
}

// ids are the stages' ids, in order.
func ids(stages []pipeline.Stage) []uuid.UUID {
	out := make([]uuid.UUID, len(stages))
	for i, s := range stages {
		out[i] = s.ID
	}
	return out
}
