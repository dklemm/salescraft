package analysis_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/analysis"
	"github.com/chaordic-io/crm/server/internal/app"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/money"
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

// env is a migrated database, a store on it as the app role, and a command layer with the server's
// commands that dates the runs of crmd itself (the system actor) at its clock, so a test builds a
// history in time.
type env struct {
	db    *testutil.DB
	store *store.Store
	layer *command.Layer
	at    time.Time
}

func newEnv(tb testing.TB) *env {
	tb.Helper()
	d := testutil.NewDB(tb)
	st := store.New(d.App)
	e := &env{db: d, store: st}
	e.layer = command.NewLayer(st, app.Commands(nil), command.WithDatedClock(func() time.Time { return e.at }))
	return e
}

// reader is the analysis reader at the moment now.
func (e *env) reader(now time.Time) *analysis.Reader {
	return analysis.NewReader(e.store, analysis.WithClock(func() time.Time { return now }))
}

// ws is a workspace with an owner (all lines) and crmd itself, which runs the dated commands.
type ws struct {
	id    uuid.UUID
	owner *command.Actor
	sys   *command.Actor
}

func (e *env) newWorkspace(t fataler) ws {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	err := e.store.WithTenant(context.Background(), id, func(q *db.Queries, _ pgx.Tx) error {
		return testutil.CreateWorkspace(context.Background(), q, id)
	})
	if err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	return ws{id: id, owner: e.member(t, id, "Olive", command.RoleOwner), sys: &command.Actor{Kind: command.ActorSystem, Workspace: id}}
}

// member is a new user, named name, with a membership of the workspace: the role, and all lines unless
// lines are given.
func (e *env) member(t fataler, workspaceID uuid.UUID, name string, role command.Role, lines ...uuid.UUID) *command.Actor {
	t.Helper()
	ctx := context.Background()
	a := &command.Actor{Kind: command.ActorUser, ID: uuid.Must(uuid.NewV7()), Workspace: workspaceID, Role: role, Lines: command.AllLines()}
	if len(lines) > 0 {
		a.Lines = command.OnlyLines(lines...)
	}
	err := e.store.WithGlobal(ctx, func(q *db.Queries, _ pgx.Tx) error {
		_, err := q.InsertUserIfNew(ctx, db.InsertUserIfNewParams{ID: a.ID, Email: a.ID.String() + "@example.com", Name: name, Locale: "en-US"})
		return err
	})
	if err != nil {
		t.Fatalf("insert user: %v", err)
	}
	err = e.store.WithTenant(ctx, workspaceID, func(q *db.Queries, _ pgx.Tx) error {
		m, cerr := q.CreateMembership(ctx, db.CreateMembershipParams{
			WorkspaceID: workspaceID, ID: uuid.Must(uuid.NewV7()), UserID: a.ID, Role: string(role), AllLines: len(lines) == 0,
		})
		if cerr != nil || len(lines) == 0 {
			return cerr
		}
		return q.InsertMembershipLines(ctx, db.InsertMembershipLinesParams{WorkspaceID: workspaceID, MembershipID: m.ID, Lines: lines})
	})
	if err != nil {
		t.Fatalf("insert membership: %v", err)
	}
	return a
}

// run runs the command as the actor, dated at when the actor is crmd itself, which must succeed, and
// answers its output.
func (e *env) run(t fataler, a *command.Actor, at time.Time, name string, in any) any {
	t.Helper()
	e.at = at
	res, err := e.layer.Run(context.Background(), a, name, in, command.Options{})
	if err != nil {
		t.Fatalf("%s at %s: %v", name, at, err)
	}
	return res.Output
}

// out is the command's output as an Out.
func out[Out any](t fataler, v any) Out {
	t.Helper()
	o, ok := v.(Out)
	if !ok {
		t.Fatalf("output %T, want %T", v, o)
	}
	return o
}

// newLine creates a business line in EUR with a consulting pipeline (rotting thresholds 14, 14, 21,
// 14, 7 days) and answers the line and the pipeline.
func (e *env) newLine(t fataler, w ws, name string) (uuid.UUID, pipeline.Pipeline) {
	t.Helper()
	l := out[workspace.BusinessLine](t, e.run(t, w.owner, time.Now(), "business_line.create", workspace.CreateBusinessLineInput{
		Name: name, DefaultCurrency: money.Code("EUR"), PipelineTemplate: pipeline.TemplateConsulting,
	}))
	ps, err := pipeline.NewReader(e.store).Pipelines(context.Background(), w.owner, pipeline.Filter{BusinessLine: l.ID, Archived: true})
	if err != nil || len(ps) == 0 {
		t.Fatalf("the line's pipelines: %v %v", ps, err)
	}
	return l.ID, ps[0]
}

// newDeal creates a deal, dated at, in the stage (1-based) of the pipeline, owned by owner.
func (e *env) newDeal(t fataler, w ws, at time.Time, p *pipeline.Pipeline, stage int, owner uuid.UUID, opts ...func(*deal.CreateDealInput)) deal.Deal {
	t.Helper()
	in := deal.CreateDealInput{PipelineID: p.ID, StageID: &p.Stages[stage-1].ID, Title: "Deal", OwnerID: &owner}
	for _, o := range opts {
		o(&in)
	}
	return out[deal.Deal](t, e.run(t, w.sys, at, "deal.create", in))
}

// move moves the deal to the stage (1-based) of the pipeline, dated at.
func (e *env) move(t fataler, w ws, at time.Time, id uuid.UUID, p *pipeline.Pipeline, stage int) {
	t.Helper()
	e.run(t, w.sys, at, "deal.move", deal.MoveDealInput{DealID: id, StageID: p.Stages[stage-1].ID})
}

// wantError fails the test unless err is the expected outcome want.
func wantError(t fataler, err error, want *command.Error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want %s", err, want.Code)
	}
}

// utc is a moment of 2026 in UTC.
func utc(month time.Month, day, hour int) time.Time {
	return time.Date(2026, month, day, hour, 0, 0, 0, time.UTC)
}
