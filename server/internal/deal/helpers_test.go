package deal_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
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

// env is a migrated database, a store on it as the app role, a command layer with every command the
// deals need (stage.delete moving deals with deal.MoveStageDeals), and the deals' reader.
type env struct {
	store  *store.Store
	layer  *command.Layer
	reader *deal.Reader
}

func newEnv(tb testing.TB) env {
	tb.Helper()
	d := testutil.NewDB(tb)
	st := store.New(d.App)
	cmds := workspace.Commands()
	cmds = append(cmds, pipeline.Commands(deal.MoveStageDeals)...)
	cmds = append(cmds, customfield.Commands()...)
	cmds = append(cmds, contact.Commands()...)
	cmds = append(cmds, deal.Commands()...)
	return env{store: st, layer: command.NewLayer(st, command.MustRegistry(cmds...)), reader: deal.NewReader(st)}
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
	return cast{ws: ws, owner: e.member(t, ws, command.RoleOwner)}
}

// member is a new user with a membership of the workspace: the role, and all lines unless lines are
// given (a member's chosen set).
func (e env) member(t fataler, ws uuid.UUID, role command.Role, lines ...uuid.UUID) *command.Actor {
	t.Helper()
	ctx := context.Background()
	a := &command.Actor{Kind: command.ActorUser, ID: uuid.Must(uuid.NewV7()), Workspace: ws, Role: role, Lines: command.AllLines()}
	if len(lines) > 0 {
		a.Lines = command.OnlyLines(lines...)
	}
	err := e.store.WithGlobal(ctx, func(q *db.Queries, _ pgx.Tx) error {
		_, err := q.InsertUserIfNew(ctx, db.InsertUserIfNewParams{ID: a.ID, Email: a.ID.String() + "@example.com", Locale: "en-US"})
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
func (e env) must(t fataler, a *command.Actor, name string, in any) {
	t.Helper()
	if _, err := e.run(a, name, in); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}

// newLine creates a business line in the currency, with a first pipeline from the template, as the
// actor (an owner), and answers the line and the pipeline.
func (e env) newLine(t fataler, a *command.Actor, name, currency string, template pipeline.Template) (uuid.UUID, pipeline.Pipeline) {
	t.Helper()
	l := mustRun[workspace.BusinessLine](t, e, a, "business_line.create", workspace.CreateBusinessLineInput{
		Name: name, DefaultCurrency: money.Code(currency), PipelineTemplate: template,
	})
	ps, err := pipeline.NewReader(e.store).Pipelines(context.Background(), a, pipeline.Filter{BusinessLine: l.ID})
	if err != nil || len(ps) != 1 {
		t.Fatalf("the line's pipeline: %v %v", ps, err)
	}
	return l.ID, ps[0]
}

// newDeal creates a deal in the pipeline's first stage, as the actor.
func (e env) newDeal(t fataler, a *command.Actor, p *pipeline.Pipeline, title string, m *deal.Motion) deal.Deal {
	t.Helper()
	return mustRun[deal.Deal](t, e, a, "deal.create", deal.CreateDealInput{PipelineID: p.ID, Title: title, Motion: *m})
}

// deal reads a deal as the actor sees it.
func (e env) deal(t fataler, a *command.Actor, id uuid.UUID) deal.Deal {
	t.Helper()
	d, err := e.reader.Deal(context.Background(), a, id)
	if err != nil {
		t.Fatalf("read deal %s: %v", id, err)
	}
	return d
}

// deals lists the deals as the actor sees them.
func (e env) deals(t fataler, a *command.Actor, f *deal.Filter) []deal.Deal {
	t.Helper()
	out, err := e.reader.Deals(context.Background(), a, f, nil, 1000)
	if err != nil {
		t.Fatalf("list deals: %v", err)
	}
	return out
}

// board reads a pipeline's board as the actor sees it.
func (e env) board(t fataler, a *command.Actor, p uuid.UUID, f *deal.BoardFilter) deal.Board {
	t.Helper()
	b, err := e.reader.Board(context.Background(), a, p, f, nil, 1000)
	if err != nil {
		t.Fatalf("board: %v", err)
	}
	return b
}

// stageChanges are the stages the deal entered, oldest first, as (from, to) pairs (from nil on create).
func (e env) stageChanges(t fataler, ws, d uuid.UUID) []db.DealStageChange {
	t.Helper()
	var out []db.DealStageChange
	err := e.store.WithTenant(context.Background(), ws, func(q *db.Queries, _ pgx.Tx) error {
		var err error
		out, err = q.ListStageChanges(context.Background(), db.ListStageChangesParams{WorkspaceID: ws, DealID: d})
		return err
	})
	if err != nil {
		t.Fatalf("stage changes: %v", err)
	}
	return out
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
