package prospect_test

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
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/prospect"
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
// lists and touches need, and the readers.
type env struct {
	store      *store.Store
	layer      *command.Layer
	reader     *prospect.Reader
	activities *activity.Reader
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
	cmds = append(cmds, prospect.Commands()...)
	return env{
		store: st, layer: command.NewLayer(st, command.MustRegistry(cmds...)),
		reader: prospect.NewReader(st), activities: activity.NewReader(st),
	}
}

// cast is a workspace with an owner (all lines), two business lines, and a member restricted to the
// first.
type cast struct {
	ws     uuid.UUID
	owner  *command.Actor
	line   uuid.UUID
	other  uuid.UUID
	member *command.Actor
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
	c.line = e.newLine(t, c.owner, "Partners")
	c.other = e.newLine(t, c.owner, "Products")
	c.member = e.newMember(t, ws, command.RoleMember, c.line)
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

// newLine creates a business line, as an owner.
func (e env) newLine(t fataler, a *command.Actor, name string) uuid.UUID {
	t.Helper()
	return mustRun[workspace.BusinessLine](t, e, a, "business_line.create", workspace.CreateBusinessLineInput{
		Name: name, DefaultCurrency: money.Code("EUR"), PipelineTemplate: pipeline.TemplateGeneric,
	}).ID
}

// newPerson creates a person of the name, as the actor.
func (e env) newPerson(t fataler, a *command.Actor, name string) uuid.UUID {
	t.Helper()
	return mustRun[contact.PersonCreated](t, e, a, "person.create", contact.CreatePersonInput{Name: name}).ID
}

// newOrganisation creates an organisation of the name, as the actor.
func (e env) newOrganisation(t fataler, a *command.Actor, name string) uuid.UUID {
	t.Helper()
	return mustRun[contact.OrganisationCreated](t, e, a, "organisation.create", contact.CreateOrganisationInput{Name: name}).ID
}

// newList creates a list of the line worked on the channel, as the actor.
func (e env) newList(t fataler, a *command.Actor, line uuid.UUID, name string, channel command.Channel) prospect.ProspectList {
	t.Helper()
	return mustRun[prospect.ProspectList](t, e, a, "prospect_list.create", prospect.CreateListInput{BusinessLineID: line, Name: name, Channel: channel})
}

// add adds the people to the list, as the actor.
func (e env) add(t fataler, a *command.Actor, l *prospect.ProspectList, people ...uuid.UUID) prospect.AddedProspectListMembers {
	t.Helper()
	return mustRun[prospect.AddedProspectListMembers](t, e, a, "prospect_list.add_members", prospect.AddMembersInput{
		ListID: l.ID, BusinessLineID: l.BusinessLineID, Channel: l.Channel, PersonIDs: people,
	})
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

// query runs SQL in the workspace as the app role and scans its one row.
func (e env) query(t *testing.T, ws uuid.UUID, sql string, args []any, into ...any) {
	t.Helper()
	err := e.store.WithTenant(context.Background(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), sql, args...).Scan(into...)
	})
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// eventCount is the number of events of the command in the workspace.
func (e env) eventCount(t *testing.T, ws uuid.UUID, name string) int {
	t.Helper()
	var n int
	e.query(t, ws, "SELECT count(*) FROM events WHERE command = $1", []any{name}, &n)
	return n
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
