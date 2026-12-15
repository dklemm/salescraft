package lead_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/activity"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/lead"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/search"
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

// env is a migrated database, a store on it as the app role, a command layer with every command leads
// need, and the readers.
type env struct {
	store      *store.Store
	layer      *command.Layer
	reader     *lead.Reader
	activities *activity.Reader
	search     *search.Reader
}

func newEnv(t *testing.T) env {
	t.Helper()
	d := testutil.NewDB(t)
	st := store.New(d.App)
	cmds := workspace.Commands()
	cmds = append(cmds, pipeline.Commands(deal.MoveStageDeals)...)
	cmds = append(cmds, customfield.Commands()...)
	cmds = append(cmds, contact.Commands()...)
	cmds = append(cmds, deal.Commands()...)
	cmds = append(cmds, activity.Commands()...)
	cmds = append(cmds, lead.Commands()...)
	return env{
		store: st, layer: command.NewLayer(st, command.MustRegistry(cmds...)),
		reader: lead.NewReader(st), activities: activity.NewReader(st), search: search.NewReader(st),
	}
}

// cast is a workspace with an owner (all lines), two business lines (each with the generic template's
// pipeline), a member restricted to the first and an agent with all lines.
type cast struct {
	ws         uuid.UUID
	owner      *command.Actor
	line       uuid.UUID
	pipeline   pipeline.Pipeline
	other      uuid.UUID
	otherPipes pipeline.Pipeline
	member     *command.Actor
	agent      *command.Actor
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
	c := cast{ws: ws, owner: e.newMember(t, ws, command.RoleOwner)}
	c.line, c.pipeline = e.newLine(t, c.owner, "Partners")
	c.other, c.otherPipes = e.newLine(t, c.owner, "Products")
	c.member = e.newMember(t, ws, command.RoleMember, c.line)
	c.agent = &command.Actor{Kind: command.ActorAgent, ID: uuid.Must(uuid.NewV7()), Workspace: ws, Role: command.RoleMember, Lines: command.AllLines()}
	return c
}

// newMember is a new user with a membership of the workspace: the role, and all lines unless lines
// are given.
func (e env) newMember(t fataler, ws uuid.UUID, role command.Role, lines ...uuid.UUID) *command.Actor {
	t.Helper()
	ctx := context.Background()
	a := &command.Actor{Kind: command.ActorUser, ID: uuid.Must(uuid.NewV7()), Workspace: ws, Role: role, Lines: command.AllLines()}
	if len(lines) > 0 {
		a.Lines = command.OnlyLines(lines...)
	}
	err := e.store.WithGlobal(ctx, func(q *db.Queries, _ pgx.Tx) error {
		_, err := q.InsertUserIfNew(ctx, db.InsertUserIfNewParams{ID: a.ID, Email: a.ID.String() + "@example.com", Name: "User " + a.ID.String()[:8], Locale: "en-US"})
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

// newLine creates a business line with the generic template's pipeline, as an owner.
func (e env) newLine(t fataler, a *command.Actor, name string) (uuid.UUID, pipeline.Pipeline) {
	t.Helper()
	l := mustRun[workspace.BusinessLine](t, e, a, "business_line.create", workspace.CreateBusinessLineInput{
		Name: name, DefaultCurrency: money.Code("EUR"), PipelineTemplate: pipeline.TemplateGeneric,
	})
	ps, err := pipeline.NewReader(e.store).Pipelines(context.Background(), a, pipeline.Filter{BusinessLine: l.ID})
	if err != nil || len(ps) != 1 {
		t.Fatalf("the line's pipeline: %v %v", ps, err)
	}
	return l.ID, ps[0]
}

// newPerson creates a person of the name, as the actor.
func (e env) newPerson(t fataler, a *command.Actor, name string, emails ...string) uuid.UUID {
	t.Helper()
	return mustRun[contact.PersonCreated](t, e, a, "person.create", contact.CreatePersonInput{Name: name, Emails: emails}).ID
}

// newOrganisation creates an organisation of the name, as the actor.
func (e env) newOrganisation(t fataler, a *command.Actor, name string) uuid.UUID {
	t.Helper()
	return mustRun[contact.OrganisationCreated](t, e, a, "organisation.create", contact.CreateOrganisationInput{Name: name}).ID
}

// newLead creates a lead of the person in the line, as the actor.
func (e env) newLead(t fataler, a *command.Actor, line, person uuid.UUID, title string) lead.Lead {
	t.Helper()
	return mustRun[lead.Lead](t, e, a, "lead.create", lead.CreateLeadInput{BusinessLineID: line, PersonID: &person, Title: title})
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

// exec runs SQL in the workspace as the app role (what no command writes yet: PQL flags, step 08).
func (e env) exec(t fataler, ws uuid.UUID, sql string, args ...any) {
	t.Helper()
	err := e.store.WithTenant(context.Background(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), sql, args...)
		return err
	})
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// query runs SQL in the workspace as the app role and scans its one row.
func (e env) query(t fataler, ws uuid.UUID, sql string, args []any, into ...any) {
	t.Helper()
	err := e.store.WithTenant(context.Background(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), sql, args...).Scan(into...)
	})
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// eventCount is the number of events of the command in the workspace.
func (e env) eventCount(t fataler, ws uuid.UUID, name string) int {
	t.Helper()
	var n int
	e.query(t, ws, "SELECT count(*) FROM events WHERE command = $1", []any{name}, &n)
	return n
}

// list lists the leads the filter keeps, first page of 200, as the actor.
func (e env) list(t fataler, a *command.Actor, f *lead.Filter) []lead.Lead {
	t.Helper()
	out, err := e.reader.Leads(context.Background(), a, f, nil, 200)
	if err != nil {
		t.Fatalf("leads: %v", err)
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

func ref[T any](v T) *T { return &v }
