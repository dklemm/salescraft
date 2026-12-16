package report_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/app"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/report"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// fataler is what the helpers need of a *testing.T, *testing.B or *rapid.T.
type fataler interface {
	Helper()
	Fatalf(format string, args ...any)
}

// env is a migrated database, a store on it as the app role, a command layer with the server's
// commands, the reports' reader and the deals' reader (for the board).
type env struct {
	db      *testutil.DB
	store   *store.Store
	layer   *command.Layer
	reports *report.Reader
	deals   *deal.Reader
}

func newEnv(tb testing.TB) env {
	tb.Helper()
	d := testutil.NewDB(tb)
	st := store.New(d.App)
	return env{db: d, store: st, layer: command.NewLayer(st, app.Commands(nil)), reports: report.NewReader(st), deals: deal.NewReader(st)}
}

// cast is a workspace with an owner (all lines).
type cast struct {
	ws    uuid.UUID
	owner *command.Actor
}

func (e env) newCast(t fataler) cast {
	t.Helper()
	ws := uuid.Must(uuid.NewV7())
	err := e.store.WithTenant(context.Background(), ws, func(q *db.Queries, _ pgx.Tx) error {
		return testutil.CreateWorkspace(context.Background(), q, ws)
	})
	if err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	return cast{ws: ws, owner: e.member(t, ws, "Olive", command.RoleOwner)}
}

// member is a new user, named name, with a membership of the workspace: the role, and all lines unless
// lines are given (a member's chosen set).
func (e env) member(t fataler, ws uuid.UUID, name string, role command.Role, lines ...uuid.UUID) *command.Actor {
	t.Helper()
	ctx := context.Background()
	a := &command.Actor{Kind: command.ActorUser, ID: uuid.Must(uuid.NewV7()), Workspace: ws, Role: role, Lines: command.AllLines()}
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
	err = e.store.WithTenant(ctx, ws, func(q *db.Queries, _ pgx.Tx) error {
		m, cerr := q.CreateMembership(ctx, db.CreateMembershipParams{
			WorkspaceID: ws, ID: uuid.Must(uuid.NewV7()), UserID: a.ID, Role: string(role), AllLines: len(lines) == 0,
		})
		if cerr != nil || len(lines) == 0 {
			return cerr
		}
		return q.InsertMembershipLines(ctx, db.InsertMembershipLinesParams{WorkspaceID: ws, MembershipID: m.ID, Lines: lines})
	})
	if err != nil {
		t.Fatalf("insert membership: %v", err)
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

// must runs a command that must succeed.
func (e env) must(t fataler, a *command.Actor, name string, in any, version ...int64) {
	t.Helper()
	if _, err := e.run(a, name, in, version...); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}

// newLine creates a business line in the currency, with a first pipeline from the template, and
// answers the line and the pipeline.
func (e env) newLine(t fataler, a *command.Actor, name, currency string, template pipeline.Template) (uuid.UUID, pipeline.Pipeline) {
	t.Helper()
	l := mustRun[workspace.BusinessLine](t, e, a, "business_line.create", workspace.CreateBusinessLineInput{
		Name: name, DefaultCurrency: money.Code(currency), PipelineTemplate: template,
	})
	return l.ID, e.pipelines(t, a, l.ID)[0]
}

// newPipeline creates another pipeline in the line from the template.
func (e env) newPipeline(t fataler, a *command.Actor, line uuid.UUID, name string, template pipeline.Template) pipeline.Pipeline {
	t.Helper()
	p := mustRun[pipeline.Pipeline](t, e, a, "pipeline.create", pipeline.CreatePipelineInput{BusinessLineID: line, Name: name, Template: template})
	ps := e.pipelines(t, a, line)
	for i := range ps {
		if ps[i].ID == p.ID {
			return ps[i]
		}
	}
	t.Fatalf("the new pipeline %s is not listed", p.ID)
	return pipeline.Pipeline{}
}

// pipelines are the line's pipelines, with their stages.
func (e env) pipelines(t fataler, a *command.Actor, line uuid.UUID) []pipeline.Pipeline {
	t.Helper()
	ps, err := pipeline.NewReader(e.store).Pipelines(context.Background(), a, pipeline.Filter{BusinessLine: line, Archived: true})
	if err != nil || len(ps) == 0 {
		t.Fatalf("the line's pipelines: %v %v", ps, err)
	}
	return ps
}

// lostReason is the workspace's first lost reason.
func (e env) lostReason(t fataler, a *command.Actor) uuid.UUID {
	t.Helper()
	reasons, err := pipeline.NewReader(e.store).LostReasons(context.Background(), a, false)
	if err != nil || len(reasons) == 0 {
		t.Fatalf("lost reasons: %v %v", reasons, err)
	}
	return reasons[0].ID
}

// pipelineReport reads the pipeline report as the actor, which must succeed.
func (e env) pipelineReport(t fataler, a *command.Actor, in *report.PipelineInput) report.PipelineReport {
	t.Helper()
	r, err := e.reports.Pipeline(context.Background(), a, in)
	if err != nil {
		t.Fatalf("pipeline report %+v: %v", in, err)
	}
	return r
}

// wantError fails the test unless err is the expected outcome want.
func wantError(t fataler, err error, want *command.Error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want %s", err, want.Code)
	}
}

func i64(v int64) *int64 { return &v }

// lockDeals holds an exclusive lock on the deals table, from another connection, until the function
// it answers is called: every report waits on it.
func (e env) lockDeals(t *testing.T) func() {
	t.Helper()
	lock, err := e.db.Owner.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = lock.Exec(t.Context(), "LOCK TABLE deals IN ACCESS EXCLUSIVE MODE"); err != nil {
		_ = lock.Rollback(context.Background())
		t.Fatal(err)
	}
	return func() { _ = lock.Rollback(context.Background()) }
}

// isolation is two workspaces, a and b, each with a line of its own holding one deal: a's of 10, b's
// of 1,000 minor units.
type isolation struct {
	a, b         cast
	mine, theirs uuid.UUID
	// foreign are filters naming b's line, pipeline and owner, and the refusal each must get in a.
	foreign []foreignFilter
}

type foreignFilter struct {
	in   report.FilterInput
	want *command.Error
}

func (e env) newIsolation(t *testing.T) isolation {
	t.Helper()
	iso := isolation{a: e.newCast(t), b: e.newCast(t)}
	_, pa := e.newLine(t, iso.a.owner, "Mine", "EUR", pipeline.TemplateGeneric)
	lb, pb := e.newLine(t, iso.b.owner, "Theirs", "EUR", pipeline.TemplateGeneric)
	iso.mine = mustRun[deal.Deal](t, e, iso.a.owner, "deal.create", deal.CreateDealInput{PipelineID: pa.ID, Title: "Mine", Motion: deal.Motion{AmountMinor: i64(10)}}).ID
	iso.theirs = mustRun[deal.Deal](t, e, iso.b.owner, "deal.create", deal.CreateDealInput{PipelineID: pb.ID, Title: "Theirs", Motion: deal.Motion{AmountMinor: i64(1000)}}).ID
	iso.foreign = []foreignFilter{
		{report.FilterInput{BusinessLine: lb}, pipeline.ErrBusinessLineNotFound},
		{report.FilterInput{Pipeline: pb.ID}, pipeline.ErrPipelineNotFound},
		{report.FilterInput{Owner: iso.b.owner.ID}, report.ErrMemberNotFound},
	}
	return iso
}

// refusesForeign checks that a report read in a with a filter naming b's line, pipeline or owner is
// not found, as if it did not exist.
func (iso *isolation) refusesForeign(t *testing.T, read func(report.FilterInput) error) {
	t.Helper()
	for _, c := range iso.foreign {
		wantError(t, read(c.in), c.want)
	}
}
