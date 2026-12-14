package workspace_test

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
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

// env is a migrated database, a store on it as the app role, a command layer with the workspace
// commands (and any extra ones) and the workspace queries.
type env struct {
	db     *testutil.DB
	store  *store.Store
	layer  *command.Layer
	reader *workspace.Reader
}

func newEnv(t *testing.T, extra ...command.Command) env {
	t.Helper()
	d := testutil.NewDB(t)
	st := store.New(d.App)
	reg := command.MustRegistry(append(workspace.Commands(), extra...)...)
	return env{db: d, store: st, layer: command.NewLayer(st, reg), reader: workspace.NewReader(st)}
}

// links issues a recognisable set-password link.
type links struct{}

func (links) SetPasswordLink(_ context.Context, _ command.Tx, w *workspace.Workspace, u *workspace.User) (string, error) {
	return "https://" + w.Slug + ".crm.test/set-password#" + u.ID.String(), nil
}

// newWorkspace creates a workspace with its owner through the operator command and returns it with
// the owner's actor.
func (e env) newWorkspace(t fataler) (workspace.CreateOutput, *command.Actor) {
	t.Helper()
	out, err := workspace.Create(context.Background(), e.store, links{}, workspace.CreateInput{
		Slug: testutil.WorkspaceSlug(), Name: "Acme", OwnerEmail: newEmail(), OwnerName: "Olive Owner",
	})
	if err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	return out, e.actorFor(t, out.Workspace.ID, out.Owner.ID)
}

// newEmail is an email address unique for the test run.
func newEmail() string { return "u-" + strings.ToLower(rand.Text()[:12]) + "@example.com" }

// actorFor is the user's actor in the workspace, as an adapter would build it.
func (e env) actorFor(t fataler, ws, userID uuid.UUID) *command.Actor {
	t.Helper()
	a, err := workspace.ActorFor(context.Background(), e.store, ws, userID)
	if err != nil {
		t.Fatalf("actor for %s: %v", userID, err)
	}
	return a
}

// member is a membership added by addMember, with its actor.
type member struct {
	membership uuid.UUID
	user       uuid.UUID
	actor      *command.Actor
}

// addMember adds a new user to the workspace with the role and the access (all lines when lines is
// nil), as accepting an invite will (task foundation/05), and returns the membership.
func (e env) addMember(t fataler, ws uuid.UUID, role command.Role, lines []uuid.UUID) member {
	t.Helper()
	ctx := context.Background()
	m := member{membership: uuid.Must(uuid.NewV7()), user: uuid.Must(uuid.NewV7())}
	err := e.store.WithTenant(ctx, ws, func(q *db.Queries, _ pgx.Tx) error {
		if _, err := q.InsertUserIfNew(ctx, db.InsertUserIfNewParams{ID: m.user, Email: newEmail(), Locale: "en-US"}); err != nil {
			return err
		}
		if _, err := q.CreateMembership(ctx, db.CreateMembershipParams{WorkspaceID: ws, ID: m.membership, UserID: m.user, Role: string(role), AllLines: lines == nil}); err != nil {
			return err
		}
		if lines == nil {
			return nil
		}
		return q.InsertMembershipLines(ctx, db.InsertMembershipLinesParams{WorkspaceID: ws, MembershipID: m.membership, Lines: lines})
	})
	if err != nil {
		t.Fatalf("add member: %v", err)
	}
	m.actor = e.actorFor(t, ws, m.user)
	return m
}

// asAgent is the actor as an agent with the same role and lines.
func asAgent(a *command.Actor) *command.Actor {
	c := *a
	c.Kind = command.ActorAgent
	c.ID = uuid.Must(uuid.NewV7())
	return &c
}

// run runs a command, at the expected version when one is given.
func (e env) run(actor *command.Actor, name string, in any, version ...int64) (command.Result, error) {
	var opts command.Options
	if len(version) > 0 {
		opts.ExpectedVersion = &version[0]
	}
	return e.layer.Run(context.Background(), actor, name, in, opts)
}

// mustRun runs a command that must succeed, at the expected version when one is given, and returns
// its output.
func mustRun[Out any](t fataler, e env, actor *command.Actor, name string, in any, version ...int64) Out {
	t.Helper()
	res, err := e.run(actor, name, in, version...)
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
func (e env) newLine(t fataler, actor *command.Actor, name string) uuid.UUID {
	t.Helper()
	return mustRun[workspace.BusinessLine](t, e, actor, "business_line.create", workspace.CreateBusinessLineInput{Name: name}).ID
}

// wantError fails the test unless err is the expected outcome want.
func wantError(t fataler, err error, want *command.Error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want %s", err, want.Code)
	}
}

// events returns the commands of the workspace's events, oldest first.
func (e env) events(t fataler, ws uuid.UUID) []db.Event {
	t.Helper()
	var events []db.Event
	err := e.store.WithTenant(context.Background(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		rows, err := tx.Query(context.Background(), `SELECT workspace_id, id, actor_kind, actor_id, approved_by, command,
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

// membership returns the membership as the members query shows it, and whether it exists.
func (e env) membership(t fataler, actor *command.Actor, id uuid.UUID) (workspace.Member, bool) {
	t.Helper()
	members, err := e.reader.Members(context.Background(), actor)
	if err != nil {
		t.Fatalf("members: %v", err)
	}
	for i := range members {
		if members[i].ID == id {
			return members[i], true
		}
	}
	return workspace.Member{}, false
}
