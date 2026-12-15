package search_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/lead"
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

// env is a migrated database, a command layer with what search finds (people, organisations, deals,
// leads) and the search's reader.
type env struct {
	// owner is the database's owner, for what the app role may not do (ANALYZE after a bulk load).
	owner  *pgxpool.Pool
	store  *store.Store
	layer  *command.Layer
	reader *search.Reader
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
	cmds = append(cmds, lead.Commands()...)
	return env{owner: d.Owner, store: st, layer: command.NewLayer(st, command.MustRegistry(cmds...)), reader: search.NewReader(st)}
}

// newWorkspace creates a workspace and its owner (all lines).
func (e env) newWorkspace(t fataler) (uuid.UUID, *command.Actor) {
	t.Helper()
	ws := uuid.Must(uuid.NewV7())
	err := e.store.WithTenant(context.Background(), ws, func(q *db.Queries, _ pgx.Tx) error {
		return testutil.CreateWorkspace(context.Background(), q, ws)
	})
	if err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	return ws, e.member(t, ws, command.RoleOwner)
}

// member is a new user with a membership of the workspace: the role, and all lines unless lines are
// given.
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

// mustRun runs a command that must succeed and returns its output.
func mustRun[Out any](t fataler, e env, a *command.Actor, name string, in any) Out {
	t.Helper()
	res, err := e.layer.Run(context.Background(), a, name, in, command.Options{})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	out, ok := res.Output.(Out)
	if !ok {
		t.Fatalf("%s: output %T", name, res.Output)
	}
	return out
}

// lineWithPipeline creates a business line with a generic pipeline, answering both.
func (e env) lineWithPipeline(t fataler, a *command.Actor, name string) (line, pipe uuid.UUID) {
	t.Helper()
	l := mustRun[workspace.BusinessLine](t, e, a, "business_line.create", workspace.CreateBusinessLineInput{Name: name, PipelineTemplate: pipeline.TemplateGeneric})
	ps, err := pipeline.NewReader(e.store).Pipelines(context.Background(), a, pipeline.Filter{BusinessLine: l.ID})
	if err != nil || len(ps) != 1 {
		t.Fatalf("the line's pipeline: %v %v", ps, err)
	}
	return l.ID, ps[0].ID
}

// find searches as the actor; the search must succeed.
func (e env) find(t fataler, a *command.Actor, q string) *search.Results {
	t.Helper()
	r, err := e.reader.Search(context.Background(), a, q)
	if err != nil {
		t.Fatalf("search %q: %v", q, err)
	}
	return &r
}

func personIDs(r *search.Results) []uuid.UUID {
	out := make([]uuid.UUID, len(r.People))
	for i, p := range r.People {
		out[i] = p.ID
	}
	return out
}

func organisationIDs(r *search.Results) []uuid.UUID {
	out := make([]uuid.UUID, len(r.Organisations))
	for i, o := range r.Organisations {
		out[i] = o.ID
	}
	return out
}

func dealIDs(r *search.Results) []uuid.UUID {
	out := make([]uuid.UUID, len(r.Deals))
	for i, d := range r.Deals {
		out[i] = d.ID
	}
	return out
}
