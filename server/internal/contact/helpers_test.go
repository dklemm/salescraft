package contact_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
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

// env is a migrated database, a store on it as the app role, a command layer with the workspace,
// custom field and contact commands, and the contacts' reader.
type env struct {
	store  *store.Store
	layer  *command.Layer
	reader *contact.Reader
}

func newEnv(t *testing.T) env {
	t.Helper()
	d := testutil.NewDB(t)
	st := store.New(d.App)
	cmds := append(workspace.Commands(), customfield.Commands()...)
	reg := command.MustRegistry(append(cmds, contact.Commands()...)...)
	return env{store: st, layer: command.NewLayer(st, reg), reader: contact.NewReader(st)}
}

// cast is a workspace and its people, each a member (a user with a membership): an owner and a member
// with all lines.
type cast struct {
	ws            uuid.UUID
	owner, member *command.Actor
}

func (e env) newCast(t fataler) cast {
	t.Helper()
	ws := e.newWorkspace(t)
	return cast{ws: ws, owner: e.member(t, ws, command.RoleOwner), member: e.member(t, ws, command.RoleMember)}
}

// newWorkspace creates a workspace (also inside rapid, which has no testing.TB).
func (e env) newWorkspace(t fataler) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	err := e.store.WithTenant(context.Background(), id, func(q *db.Queries, _ pgx.Tx) error {
		return testutil.CreateWorkspace(context.Background(), q, id)
	})
	if err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	return id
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

// agent is an agent of the workspace with all lines (no membership: agents never own records).
func agent(ws uuid.UUID) *command.Actor {
	return &command.Actor{Kind: command.ActorAgent, ID: uuid.Must(uuid.NewV7()), Workspace: ws, Role: command.RoleMember, Lines: command.AllLines()}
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

// newLine creates a business line as the actor (an owner).
func (e env) newLine(t fataler, a *command.Actor, name string) uuid.UUID {
	t.Helper()
	return mustRun[workspace.BusinessLine](t, e, a, "business_line.create", workspace.CreateBusinessLineInput{Name: name}).ID
}

// newPerson creates a person with the name and addresses.
func (e env) newPerson(t fataler, a *command.Actor, name string, emails ...string) contact.Person {
	t.Helper()
	return mustRun[contact.PersonCreated](t, e, a, "person.create", contact.CreatePersonInput{Name: name, Emails: emails}).Person
}

// newOrganisation creates an organisation with the name and domains.
func (e env) newOrganisation(t fataler, a *command.Actor, name string, domains ...string) contact.Organisation {
	t.Helper()
	return mustRun[contact.OrganisationCreated](t, e, a, "organisation.create", contact.CreateOrganisationInput{Name: name, Domains: domains}).Organisation
}

// person reads a person as the actor sees them.
func (e env) person(t fataler, a *command.Actor, id uuid.UUID) contact.Person {
	t.Helper()
	p, err := e.reader.Person(context.Background(), a, id)
	if err != nil {
		t.Fatalf("read person %s: %v", id, err)
	}
	return p
}

// people lists the people as the actor sees them, every page.
func (e env) people(t fataler, a *command.Actor, f *contact.Filter) []contact.Person {
	t.Helper()
	out, err := e.reader.People(context.Background(), a, f, nil, 1000)
	if err != nil {
		t.Fatalf("list people: %v", err)
	}
	return out
}

// organisations lists the organisations as the actor sees them.
func (e env) organisations(t fataler, a *command.Actor, f *contact.Filter) []contact.Organisation {
	t.Helper()
	out, err := e.reader.Organisations(context.Background(), a, f, nil, 1000)
	if err != nil {
		t.Fatalf("list organisations: %v", err)
	}
	return out
}

// count is the number of rows of a table in the workspace.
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

// lastEvent is the workspace's newest event: its command and entities.
func (e env) lastEvent(t fataler, ws uuid.UUID) (cmd string, entities []command.EntityRef) {
	t.Helper()
	var raw []byte
	err := e.store.WithTenant(context.Background(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), "SELECT command, entities FROM events ORDER BY id DESC LIMIT 1").Scan(&cmd, &raw)
	})
	if err != nil {
		t.Fatalf("read the last event: %v", err)
	}
	if err := json.Unmarshal(raw, &entities); err != nil {
		t.Fatalf("decode the entities: %v", err)
	}
	return cmd, entities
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

func ptr[T any](v T) *T { return &v }
