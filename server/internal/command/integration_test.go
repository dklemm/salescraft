package command_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// Integration principals (docs/SPEC.md §3.12; docs/proposals/inbound.md §3, step 01): capture tokens
// and ingest keys run commands as the actor kind `integration`, with no role, one business line and a
// scope of command names.

// ingestLine is a test command that needs PermIngest, as ingest.record will.
var ingestLine = command.Define(command.Info{Name: "test.ingest", Permission: command.PermIngest, Summary: "Record a product event"},
	func(context.Context, command.Tx, *command.Actor, lineInput) (emptyOutput, []command.EntityRef, error) {
		return emptyOutput{}, nil, nil
	})

func integration(workspace, line uuid.UUID, scope ...string) *command.Actor {
	return &command.Actor{
		Kind: command.ActorIntegration, ID: uuid.Must(uuid.NewV7()), Workspace: workspace,
		Lines: command.OnlyLines(line), Scope: scope,
	}
}

func integrationLayer(e env) *command.Layer {
	return command.NewLayer(e.store, command.MustRegistry(createNote, changeSettings, lineCommand, ingestLine))
}

// An integration holds data and ingest only; ingest is held by no role and no agent, only by an
// integration and crmd itself.
func TestIntegrationPermissions(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		p := rapid.SampledFrom([]command.Permission{
			command.PermBilling, command.PermMembers, command.PermAgents, command.PermSettings,
			command.PermOutreachRules, command.PermData, command.PermOutreachOverride, command.PermReview,
			command.PermAccount, command.PermOperator, command.PermIngest, "unknown",
		}).Draw(t, "permission")
		want := p == command.PermData || p == command.PermIngest
		if got := command.Allowed(&command.Actor{Kind: command.ActorIntegration}, p); got != want {
			t.Fatalf("integration, %s: allowed = %v, want %v", p, got, want)
		}
	})
	for _, role := range command.Roles {
		for _, kind := range []command.ActorKind{command.ActorUser, command.ActorAgent} {
			if command.Allowed(&command.Actor{Kind: kind, Role: role}, command.PermIngest) {
				t.Errorf("a %s %s holds ingest", role, kind)
			}
		}
	}
	if !command.Allowed(&command.Actor{Kind: command.ActorSystem}, command.PermIngest) {
		t.Error("crmd itself does not hold ingest")
	}
}

// An integration never has all lines: it works in its one line only.
func TestIntegrationLineAccess(t *testing.T) {
	ws, line, other := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	a := integration(ws, line, "test.line_work")
	if a.HasAllLines() || !a.CanAccessLine(line) || a.CanAccessLine(other) {
		t.Errorf("integration of %s: all lines %v, its line %v, another %v", line, a.HasAllLines(), a.CanAccessLine(line), a.CanAccessLine(other))
	}
	// Even a role or all lines set by mistake (which the layer refuses as a bug) grants no other line.
	a.Role, a.Lines = command.RoleOwner, command.AllLines()
	if a.HasAllLines() {
		t.Error("an integration with a role has all lines")
	}
}

// The IntegrationScope check refuses an integration any command outside its scope, naming the command
// and never the token; other actors pass it whatever the command.
func TestIntegrationScopeCheck(t *testing.T) {
	ws, line := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	rapid.Check(t, func(t *rapid.T) {
		names := rapid.SliceOfNDistinct(rapid.StringMatching(`[a-z]{1,4}\.[a-z]{1,4}`), 1, 6, rapid.ID).Draw(t, "names")
		scope := names[:rapid.IntRange(1, len(names)).Draw(t, "scoped")]
		name := rapid.SampledFrom(names).Draw(t, "command")
		a := integration(ws, line, scope...)
		err := command.IntegrationScope(context.Background(), a, command.Info{Name: name}, nil)
		if slices.Contains(scope, name) {
			if err != nil {
				t.Fatalf("%s in scope %v: %v", name, scope, err)
			}
			return
		}
		if !errors.Is(err, command.ErrForbidden) {
			t.Fatalf("%s outside scope %v: %v, want forbidden", name, scope, err)
		}
		if !strings.Contains(err.Error(), name) || strings.Contains(err.Error(), a.ID.String()) {
			t.Fatalf("detail %q: want the command named, the integration not", err)
		}
		for _, other := range []*command.Actor{user(ws, command.RoleMember), agent(ws, command.RoleMember), {Kind: command.ActorSystem, Workspace: ws}} {
			if err := command.IntegrationScope(context.Background(), other, command.Info{Name: name}, nil); err != nil {
				t.Fatalf("%s: %v, want no scope check", other.Kind, err)
			}
		}
	})
	if !slices.ContainsFunc(command.DefaultChecks(), func(c command.Check) bool {
		return c(context.Background(), integration(ws, line, "a.b"), command.Info{Name: "c.d", Permission: command.PermData}, nil) != nil
	}) {
		t.Error("the default checks let an integration run a command outside its scope")
	}
}

// Through the layer: an integration runs the commands of its scope in its line, as itself in the event
// and under its own idempotency keys; everything else is refused and writes nothing.
func TestIntegrationRunsItsScope(t *testing.T) {
	e := newEnv(t)
	layer := integrationLayer(e)
	ws := e.newWorkspace(t)
	line, other := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	token := integration(ws, line, "test.line_work", "test.ingest", "test.change_settings")

	res, err := layer.Run(t.Context(), token, "test.line_work", lineInput{BusinessLine: line}, command.Options{IdempotencyKey: "form-1"})
	if err != nil {
		t.Fatalf("in scope, in its line: %v", err)
	}
	replay, err := layer.Run(t.Context(), token, "test.line_work", lineInput{BusinessLine: line}, command.Options{IdempotencyKey: "form-1"})
	if err != nil || !replay.Replayed || replay.EventID != res.EventID {
		t.Fatalf("replay = %+v, %v; want the first run's result", replay, err)
	}
	if _, err = layer.Run(t.Context(), token, "test.ingest", lineInput{BusinessLine: line}, command.Options{}); err != nil {
		t.Fatalf("ingest in scope: %v", err)
	}

	for _, c := range []struct {
		name, command string
		in            any
		want          *command.Error
		detail        string
	}{
		{"outside its scope", "test.create_note", noteInput{Text: "a"}, command.ErrForbidden, "this integration may not run test.create_note"},
		{"another line", "test.line_work", lineInput{BusinessLine: other}, command.ErrLineForbidden, ""},
		{"a permission it lacks, though scoped", "test.change_settings", settingsInput{}, command.ErrForbidden, "an integration"},
	} {
		_, err = layer.Run(t.Context(), token, c.command, c.in, command.Options{})
		wantError(t, err, c.want)
		if c.detail != "" && !strings.Contains(err.Error(), c.detail) {
			t.Errorf("%s: %v, want the detail to say %q", c.name, err, c.detail)
		}
		if strings.Contains(err.Error(), token.ID.String()) {
			t.Errorf("%s: %v names the integration", c.name, err)
		}
	}
	// Ingest is for integrations (and crmd itself): people and agents are refused whatever their role.
	for _, a := range []*command.Actor{user(ws, command.RoleOwner), agent(ws, command.RoleOwner)} {
		_, err = layer.Run(t.Context(), a, "test.ingest", lineInput{BusinessLine: line}, command.Options{})
		wantError(t, err, command.ErrForbidden)
	}

	events := e.events(t, ws)
	if len(events) != 2 {
		t.Fatalf("%d events, want one per successful run (2)", len(events))
	}
	for _, ev := range events {
		if ev.ActorKind != "integration" || ev.ActorID != token.ID || ev.ApprovedBy != nil {
			t.Errorf("event %s: actor %s %s, approved by %v; want the integration", ev.Command, ev.ActorKind, ev.ActorID, ev.ApprovedBy)
		}
	}
	var keyKind string
	err = e.store.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT actor_kind FROM idempotency_keys WHERE actor_id = $1 AND key = 'form-1'", token.ID).Scan(&keyKind)
	})
	if err != nil || keyKind != "integration" {
		t.Errorf("idempotency key kind %q, %v; want integration", keyKind, err)
	}
}

// An integration actor that is not what an adapter should build (no id, a role, not exactly one line,
// no scope, an approver) is a bug, never an expected outcome; so is a scope on any other actor.
func TestInvalidIntegrationActorsAreBugs(t *testing.T) {
	e := newEnv(t)
	layer := integrationLayer(e)
	ws := e.newWorkspace(t)
	line := uuid.Must(uuid.NewV7())
	approver := uuid.Must(uuid.NewV7())
	valid := integration(ws, line, "test.line_work")
	for name, mutate := range map[string]func(a *command.Actor){
		"no id":         func(a *command.Actor) { a.ID = uuid.Nil },
		"a role":        func(a *command.Actor) { a.Role = command.RoleMember },
		"all lines":     func(a *command.Actor) { a.Lines = command.AllLines() },
		"no line":       func(a *command.Actor) { a.Lines = command.OnlyLines() },
		"two lines":     func(a *command.Actor) { a.Lines = command.OnlyLines(line, uuid.Must(uuid.NewV7())) },
		"the nil line":  func(a *command.Actor) { a.Lines = command.OnlyLines(uuid.Nil) },
		"no scope":      func(a *command.Actor) { a.Scope = nil },
		"an empty name": func(a *command.Actor) { a.Scope = []string{"test.line_work", ""} },
		"an approver":   func(a *command.Actor) { a.ApprovedBy = &approver },
		"no workspace":  func(a *command.Actor) { a.Workspace = uuid.Nil },
		"user scoped":   func(a *command.Actor) { *a = *user(ws, command.RoleOwner); a.Scope = []string{"test.line_work"} },
		"agent scoped":  func(a *command.Actor) { *a = *agent(ws, command.RoleMember); a.Scope = []string{"test.line_work"} },
		"system scoped": func(a *command.Actor) {
			*a = command.Actor{Kind: command.ActorSystem, Workspace: ws, Scope: []string{"test.line_work"}}
		},
	} {
		a := *valid
		a.Lines.Lines = slices.Clone(valid.Lines.Lines)
		mutate(&a)
		_, err := layer.Run(t.Context(), &a, "test.line_work", lineInput{BusinessLine: line}, command.Options{})
		if err == nil {
			t.Errorf("%s: ran", name)
		} else if _, expected := errors.AsType[*command.Error](err); expected {
			t.Errorf("%s: %v is an expected outcome, want a bug", name, err)
		}
	}
	if n := e.count(t, ws, "events"); n != 0 {
		t.Errorf("%d events, want 0", n)
	}
}

// The scope is the run's own copy, like the rest of the actor: a check or handler that changes it
// changes neither the caller's actor nor what later checks see.
func TestIntegrationScopeIsCopied(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	line := uuid.Must(uuid.NewV7())
	widen := func(_ context.Context, actor *command.Actor, _ command.Info, _ any) error {
		actor.Scope[0] = "test.create_note"
		return nil
	}
	meddle := command.Define(command.Info{Name: "test.meddle", Permission: command.PermData},
		func(_ context.Context, _ command.Tx, actor *command.Actor, _ lineInput) (emptyOutput, []command.EntityRef, error) {
			actor.Scope[0] = "test.create_note"
			return emptyOutput{}, nil, nil
		})
	layer := command.NewLayer(e.store, command.MustRegistry(meddle, createNote),
		command.WithChecks(widen, command.RolePermission, command.IntegrationScope, command.BusinessLineAccess))
	a := integration(ws, line, "test.meddle")

	if _, err := layer.Run(t.Context(), a, "test.meddle", lineInput{BusinessLine: line}, command.Options{}); err != nil {
		t.Fatal(err)
	}
	if a.Scope[0] != "test.meddle" {
		t.Errorf("the caller's scope changed: %v", a.Scope)
	}
	_, err := layer.Run(t.Context(), a, "test.create_note", noteInput{Text: "a"}, command.Options{})
	wantError(t, err, command.ErrForbidden)
}

// The kinds of actor in Go are the kinds the database accepts (app_actor_kind_ok, which the CHECKs on
// events and idempotency_keys use since migration 12), and nothing else.
func TestActorKindsMatchTheDatabase(t *testing.T) {
	e := newEnv(t)
	ok := func(kind string) bool {
		t.Helper()
		var got bool
		if err := e.db.App.QueryRow(t.Context(), "SELECT app_actor_kind_ok($1)", kind).Scan(&got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	for _, k := range command.ActorKinds {
		if !ok(string(k)) {
			t.Errorf("the database refuses the actor kind %q", k)
		}
	}
	for _, k := range []string{"", "robot", "User", "integrations", "token"} {
		if ok(k) {
			t.Errorf("the database accepts %q, which is no actor kind", k)
		}
	}
}
