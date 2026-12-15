package capture_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/activity"
	"github.com/chaordic-io/crm/server/internal/capture"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/lead"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// env is a migrated database, a store on it as the app role, a command layer with every command a
// capture needs, the capture authenticator and the readers.
type env struct {
	store  *store.Store
	layer  *command.Layer
	auth   *capture.Authenticator
	tokens *capture.Reader
	leads  *lead.Reader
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
	cmds = append(cmds, capture.Commands()...)
	return env{
		store: st, layer: command.NewLayer(st, command.MustRegistry(cmds...)), auth: capture.NewAuthenticator(st, nil),
		tokens: capture.NewReader(st), leads: lead.NewReader(st),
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

func (e env) newCast(t *testing.T) cast {
	t.Helper()
	ws := uuid.Must(uuid.NewV7())
	err := e.store.WithTenant(t.Context(), ws, func(q *db.Queries, _ pgx.Tx) error {
		return testutil.CreateWorkspace(t.Context(), q, ws)
	})
	if err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	c := cast{ws: ws, owner: e.newMember(t, ws, command.RoleOwner)}
	c.line, c.pipeline = e.newLine(t, c.owner, "Inbound")
	c.other, c.otherPipes = e.newLine(t, c.owner, "Outbound")
	c.member = e.newMember(t, ws, command.RoleMember, c.line)
	c.agent = &command.Actor{Kind: command.ActorAgent, ID: uuid.Must(uuid.NewV7()), Workspace: ws, Role: command.RoleMember, Lines: command.AllLines()}
	return c
}

// memberEmail is the email address of a member newMember made.
func memberEmail(a *command.Actor) string { return a.ID.String() + "@example.com" }

// newMember is a new user with a membership of the workspace: the role, and all lines unless lines
// are given.
func (e env) newMember(t *testing.T, ws uuid.UUID, role command.Role, lines ...uuid.UUID) *command.Actor {
	t.Helper()
	ctx := t.Context()
	a := &command.Actor{Kind: command.ActorUser, ID: uuid.Must(uuid.NewV7()), Workspace: ws, Role: role, Lines: command.AllLines()}
	if len(lines) > 0 {
		a.Lines = command.OnlyLines(lines...)
	}
	err := e.store.WithGlobal(ctx, func(q *db.Queries, _ pgx.Tx) error {
		_, err := q.InsertUserIfNew(ctx, db.InsertUserIfNewParams{ID: a.ID, Email: memberEmail(a), Name: "User " + a.ID.String()[:8], Locale: "en-US"})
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
func (e env) newLine(t *testing.T, a *command.Actor, name string) (uuid.UUID, pipeline.Pipeline) {
	t.Helper()
	l := mustRun[workspace.BusinessLine](t, e, a, "business_line.create", workspace.CreateBusinessLineInput{
		Name: name, DefaultCurrency: money.Code("EUR"), PipelineTemplate: pipeline.TemplateGeneric,
	})
	ps, err := pipeline.NewReader(e.store).Pipelines(t.Context(), a, pipeline.Filter{BusinessLine: l.ID})
	if err != nil || len(ps) != 1 {
		t.Fatalf("the line's pipeline: %v %v", ps, err)
	}
	return l.ID, ps[0]
}

// newToken creates a capture token of the line, as the owner, and answers it with the integration
// actor it authenticates as.
func (e env) newToken(t *testing.T, c *cast, line uuid.UUID, allowDeals bool) (capture.CreatedCaptureToken, *command.Actor) {
	t.Helper()
	tok := mustRun[capture.CreatedCaptureToken](t, e, c.owner, "capture_token.create", capture.CreateCaptureTokenInput{
		Name: "Signup form", BusinessLineID: line, AllowDeals: allowDeals,
	})
	actor, err := e.auth.Verify(t.Context(), c.ws, tok.Secret)
	if err != nil {
		t.Fatalf("verify the new token: %v", err)
	}
	return tok, &actor
}

// run runs a command with the options.
func (e env) run(a *command.Actor, name string, in any, opts ...command.Options) (command.Result, error) {
	var o command.Options
	if len(opts) > 0 {
		o = opts[0]
	}
	return e.layer.Run(context.Background(), a, name, in, o)
}

// mustRun runs a command that must succeed and returns its output.
func mustRun[Out any](t *testing.T, e env, a *command.Actor, name string, in any, opts ...command.Options) Out {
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

// query runs SQL in the workspace as the app role and scans its one row.
func (e env) query(t *testing.T, ws uuid.UUID, sql string, args []any, into ...any) {
	t.Helper()
	err := e.store.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), sql, args...).Scan(into...)
	})
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// count is the number of rows the SQL counts in the workspace.
func (e env) count(t *testing.T, ws uuid.UUID, sql string, args ...any) int {
	t.Helper()
	var n int
	e.query(t, ws, sql, args, &n)
	return n
}

// basis is the contact basis of the person's (or organisation's) relationship with the line.
func (e env) basis(t *testing.T, ws, line uuid.UUID, column string, id uuid.UUID) contact.Basis {
	t.Helper()
	var b string
	e.query(t, ws, "SELECT contact_basis FROM relationships WHERE business_line_id = $1 AND "+column+" = $2 AND deleted_at IS NULL", []any{line, id}, &b)
	return contact.Basis(b)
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

func ref[T any](v T) *T { return &v }
