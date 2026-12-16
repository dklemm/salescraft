package agent_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/agent"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// env is a migrated database, a store on it as the app role, a command layer with the workspace and
// agent commands, the agent authenticator on a clock the test moves, and the reader.
type env struct {
	store  *store.Store
	layer  *command.Layer
	auth   *agent.Authenticator
	reader *agent.Reader

	mu    sync.Mutex
	clock time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	d := testutil.NewDB(t)
	st := store.New(d.App)
	cmds := workspace.Commands()
	cmds = append(cmds, pipeline.Commands(deal.MoveStageDeals)...)
	cmds = append(cmds, agent.Commands()...)
	e := &env{store: st, layer: command.NewLayer(st, command.MustRegistry(cmds...)), reader: agent.NewReader(st), clock: time.Now()}
	e.auth = agent.NewAuthenticator(st, e.now)
	return e
}

func (e *env) now() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.clock
}

func (e *env) advance(d time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.clock = e.clock.Add(d)
}

// cast is a workspace with an owner, two business lines, and a member with the first only.
type cast struct {
	ws     uuid.UUID
	owner  *command.Actor
	member *command.Actor
	line   uuid.UUID
	other  uuid.UUID
}

func (e *env) newCast(t *testing.T) cast {
	t.Helper()
	ws := testutil.NewWorkspace(t, e.store)
	c := cast{ws: ws, owner: e.newUser(t, ws, command.RoleOwner)}
	c.line = mustRun[workspace.BusinessLine](t, e, c.owner, "business_line.create", workspace.CreateBusinessLineInput{Name: "Consulting"}).ID
	c.other = mustRun[workspace.BusinessLine](t, e, c.owner, "business_line.create", workspace.CreateBusinessLineInput{Name: "SaaS"}).ID
	c.member = e.newUser(t, ws, command.RoleMember, c.line)
	return c
}

// newUser is a new user with a membership of the workspace: the role, all lines unless lines are given.
func (e *env) newUser(t *testing.T, ws uuid.UUID, role command.Role, lines ...uuid.UUID) *command.Actor {
	t.Helper()
	ctx := t.Context()
	a := &command.Actor{Kind: command.ActorUser, ID: uuid.Must(uuid.NewV7()), Workspace: ws, Role: role, Lines: command.AllLines()}
	if len(lines) > 0 {
		a.Lines = command.OnlyLines(lines...)
	}
	err := e.store.WithGlobal(ctx, func(q *db.Queries, _ pgx.Tx) error {
		_, err := q.InsertUserIfNew(ctx, db.InsertUserIfNewParams{ID: a.ID, Email: a.ID.String() + "@example.com", Name: "User", Locale: "en-US"})
		return err
	})
	if err != nil {
		t.Fatalf("insert user: %v", err)
	}
	err = e.store.WithTenant(ctx, ws, func(q *db.Queries, _ pgx.Tx) error {
		m, cerr := q.CreateMembership(ctx, db.CreateMembershipParams{WorkspaceID: ws, ID: uuid.Must(uuid.NewV7()), UserID: a.ID, Role: string(role), AllLines: len(lines) == 0})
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

// newAgent creates an agent with all lines, as the owner.
func (e *env) newAgent(t *testing.T, c *cast, name string) agent.Agent {
	t.Helper()
	return mustRun[agent.Agent](t, e, c.owner, "agent.create", agent.CreateAgentInput{Name: name, AllLines: true})
}

// newToken creates a token of the agent with the scopes, as the owner.
func (e *env) newToken(t *testing.T, c *cast, agentID uuid.UUID, scopes ...agent.Scope) agent.CreatedAgentToken {
	t.Helper()
	return mustRun[agent.CreatedAgentToken](t, e, c.owner, "agent_token.create", agent.CreateTokenInput{AgentID: agentID, Name: "CI", Scopes: scopes})
}

func (e *env) run(a *command.Actor, name string, in any, opts ...command.Options) (command.Result, error) {
	var o command.Options
	if len(opts) > 0 {
		o = opts[0]
	}
	return e.layer.Run(context.Background(), a, name, in, o)
}

// tb is what mustRun needs of a test: *testing.T, or *rapid.T inside a property, so that a failure in
// a property is shrunk and reported with its draws.
type tb interface {
	Helper()
	Fatalf(format string, args ...any)
}

// mustRun runs a command that must succeed and returns its output.
func mustRun[Out any](t tb, e *env, a *command.Actor, name string, in any, opts ...command.Options) Out {
	t.Helper()
	res, err := e.run(a, name, in, opts...)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	out, ok := res.Output.(Out)
	if !ok {
		t.Fatalf("%s: output %T", name, res.Output)
	}
	return out
}

// count is the number of rows the SQL counts in the workspace.
func (e *env) count(t *testing.T, ws uuid.UUID, sql string, args ...any) int {
	t.Helper()
	var n int
	err := e.store.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), sql, args...).Scan(&n)
	})
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// wantError fails the test unless err is the expected outcome want.
func wantError(t *testing.T, err error, want *command.Error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want %s", err, want.Code)
	}
}

// invalid is any invalid_input refusal.
var invalid = command.Invalid(command.CodeInvalidInput, "")

func ptr[T any](v T) *T { return &v }
