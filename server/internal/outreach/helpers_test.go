package outreach_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/outreach"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// env is a migrated database, a store on it as the app role, a command layer with the commands the
// outreach rules meet (the workspace's, the catalogue's, contacts and the rules' own) and the reader.
type env struct {
	store  *store.Store
	layer  *command.Layer
	reader *outreach.Reader
}

func newEnv(tb testing.TB) *env {
	tb.Helper()
	d := testutil.NewDB(tb)
	st := store.New(d.App)
	cmds := workspace.Commands()
	cmds = append(cmds, pipeline.Commands(deal.MoveStageDeals)...)
	cmds = append(cmds, contact.Commands()...)
	cmds = append(cmds, outreach.Commands()...)
	return &env{store: st, layer: command.NewLayer(st, command.MustRegistry(cmds...)), reader: outreach.NewReader(st)}
}

// cast is a workspace with an owner, an admin, two business lines and a member of the first only.
type cast struct {
	ws     uuid.UUID
	owner  *command.Actor
	admin  *command.Actor
	member *command.Actor
	line   uuid.UUID
	other  uuid.UUID
}

func (e *env) newCast(tb testing.TB) *cast {
	tb.Helper()
	ws := testutil.NewWorkspace(tb, e.store)
	c := &cast{ws: ws, owner: e.newUser(tb, ws, command.RoleOwner)}
	c.admin = e.newUser(tb, ws, command.RoleAdmin)
	c.line = mustRun[workspace.BusinessLine](tb, e, c.owner, "business_line.create", workspace.CreateBusinessLineInput{Name: "Consulting"}).ID
	c.other = mustRun[workspace.BusinessLine](tb, e, c.owner, "business_line.create", workspace.CreateBusinessLineInput{Name: "SaaS"}).ID
	c.member = e.newUser(tb, ws, command.RoleMember, c.line)
	return c
}

// agentOf is an agent of the workspace with all lines and the policy (nil: the defaults).
func (c *cast) agentOf(policy *command.AgentPolicy) *command.Actor {
	return &command.Actor{Kind: command.ActorAgent, ID: uuid.Must(uuid.NewV7()), Workspace: c.ws, Role: command.RoleMember, Lines: command.AllLines(), Policy: policy}
}

// newUser is a new user with a membership of the workspace: the role, all lines unless lines are given.
func (e *env) newUser(tb testing.TB, ws uuid.UUID, role command.Role, lines ...uuid.UUID) *command.Actor {
	tb.Helper()
	ctx := context.Background()
	a := &command.Actor{Kind: command.ActorUser, ID: uuid.Must(uuid.NewV7()), Workspace: ws, Role: role, Lines: command.AllLines()}
	if len(lines) > 0 {
		a.Lines = command.OnlyLines(lines...)
	}
	err := e.store.WithGlobal(ctx, func(q *db.Queries, _ pgx.Tx) error {
		_, err := q.InsertUserIfNew(ctx, db.InsertUserIfNewParams{ID: a.ID, Email: a.ID.String() + "@example.com", Name: "User", Locale: "en-US"})
		return err
	})
	if err != nil {
		tb.Fatalf("insert user: %v", err)
	}
	err = e.store.WithTenant(ctx, ws, func(q *db.Queries, _ pgx.Tx) error {
		m, cerr := q.CreateMembership(ctx, db.CreateMembershipParams{WorkspaceID: ws, ID: uuid.Must(uuid.NewV7()), UserID: a.ID, Role: string(role), AllLines: len(lines) == 0})
		if cerr != nil || len(lines) == 0 {
			return cerr
		}
		return q.InsertMembershipLines(ctx, db.InsertMembershipLinesParams{WorkspaceID: ws, MembershipID: m.ID, Lines: lines})
	})
	if err != nil {
		tb.Fatalf("insert membership: %v", err)
	}
	return a
}

func (e *env) run(a *command.Actor, name string, in any) (command.Result, error) {
	return e.layer.Run(context.Background(), a, name, in, command.Options{})
}

// tb is what mustRun needs of a test: *testing.T, or *rapid.T inside a property.
type tb interface {
	Helper()
	Fatalf(format string, args ...any)
}

// mustRun runs a command that must succeed and returns its output.
func mustRun[Out any](t tb, e *env, a *command.Actor, name string, in any) Out {
	t.Helper()
	res, err := e.run(a, name, in)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	out, ok := res.Output.(Out)
	if !ok {
		t.Fatalf("%s: output %T", name, res.Output)
	}
	return out
}

// wantCode fails unless err is the expected outcome with this code.
func wantCode(t tb, err error, code string) {
	t.Helper()
	var ce *command.Error
	if !errors.As(err, &ce) || ce.Code != code {
		t.Fatalf("got %v, want %s", err, code)
	}
}

// person creates a person with the country ("" for none) and the email addresses.
func (e *env) person(t tb, c *cast, country string, emails ...string) uuid.UUID {
	t.Helper()
	return mustRun[contact.PersonCreated](t, e, c.owner, "person.create", contact.CreatePersonInput{Name: "Anna", Country: country, Emails: emails}).ID
}

// organisation creates an organisation with the country ("" for none) and the web domains.
func (e *env) organisation(t tb, c *cast, country string, domains ...string) uuid.UUID {
	t.Helper()
	return mustRun[contact.OrganisationCreated](t, e, c.owner, "organisation.create", contact.CreateOrganisationInput{Name: "Acme", Country: country, Domains: domains}).ID
}

// link links the person to the organisation.
func (e *env) link(t tb, c *cast, person, org uuid.UUID) {
	t.Helper()
	mustRun[contact.UpdatedPerson](t, e, c.owner, "person.link_organisation", contact.LinkOrganisationInput{PersonID: person, OrganisationID: org})
}

// relate gives the person (or, with org true, the organisation) a relationship with the line.
func (e *env) relate(t tb, c *cast, line, id uuid.UUID, org bool, basis contact.Basis, status contact.Status) {
	t.Helper()
	in := contact.CreateRelationshipInput{BusinessLineID: line, ContactBasis: basis, Status: status}
	if org {
		in.OrganisationID = &id
	} else {
		in.PersonID = &id
	}
	mustRun[contact.Relationship](t, e, c.owner, "relationship.create", in)
}

// check decides on the outreach to the target, in a transaction of the cast's workspace.
func (e *env) check(t tb, c *cast, target command.OutreachTarget) outreach.Decision {
	t.Helper()
	var d outreach.Decision
	err := e.store.WithTenant(context.Background(), c.ws, func(q *db.Queries, _ pgx.Tx) error {
		var err error
		d, err = outreach.Check(context.Background(), q, c.ws, &target)
		return err
	})
	if err != nil {
		t.Fatalf("check %+v: %v", target, err)
	}
	return d
}

// toPerson is an outreach to the person by the line on the channel.
func toPerson(line, person uuid.UUID, ch command.Channel) command.OutreachTarget {
	return command.OutreachTarget{BusinessLine: line, Person: &person, Channel: ch}
}

// toOrganisation is an outreach to the organisation by the line on the channel.
func toOrganisation(line, org uuid.UUID, ch command.Channel) command.OutreachTarget {
	return command.OutreachTarget{BusinessLine: line, Organisation: &org, Channel: ch}
}

// countryTLDs are the seeded TLDs and the countries they hint at ("" for none), read as the app role.
func (e *env) countryTLDs(t tb, c *cast) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := e.store.WithTenant(context.Background(), c.ws, func(_ *db.Queries, tx pgx.Tx) error {
		rows, err := tx.Query(context.Background(), "SELECT tld, coalesce(country, '') FROM country_tlds")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var tld, country string
			if err := rows.Scan(&tld, &country); err != nil {
				return err
			}
			out[tld] = country
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatalf("read the TLDs: %v", err)
	}
	return out
}
