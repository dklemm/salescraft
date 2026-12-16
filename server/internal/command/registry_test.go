package command_test

import (
	"context"
	"errors"
	"testing"

	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/chaordic-io/crm/server/internal/app"
	"github.com/chaordic-io/crm/server/internal/command"
)

// The permission table of docs/SPEC.md §2: "never" for agents is the denylist, whatever their role.
func TestAllowedFollowsTheRoleTable(t *testing.T) {
	all := []command.Permission{
		command.PermBilling, command.PermMembers, command.PermAgents, command.PermSettings,
		command.PermOutreachRules, command.PermData, command.PermOutreachOverride, command.PermReview,
		command.PermAccount, command.PermOperator, command.PermIngest, command.PermAgentAuth,
	}
	want := map[command.Permission]struct{ owner, admin, member, agent bool }{
		command.PermBilling:          {true, false, false, false},
		command.PermMembers:          {true, true, false, false},
		command.PermAgents:           {true, true, false, false},
		command.PermSettings:         {true, true, false, false},
		command.PermOutreachRules:    {true, true, false, false},
		command.PermData:             {true, true, true, true},
		command.PermOutreachOverride: {true, true, true, false},
		command.PermReview:           {true, true, true, false},
		// A person's own sign-in; agents use API tokens.
		command.PermAccount: {true, true, true, false},
		// Operator commands (crmd admin) are crmd's own: no role holds them.
		command.PermOperator: {false, false, false, false},
		// Recording a product's event is for ingest keys (integrations) only (inbound/01).
		command.PermIngest: {false, false, false, false},
		// An agent's own credentials (oauth.token_issue), whatever its role; never a person's (agents/01).
		command.PermAgentAuth: {false, false, false, true},
	}
	for _, p := range all {
		w := want[p]
		got := struct{ owner, admin, member, agent bool }{
			command.Allowed(&command.Actor{Kind: command.ActorUser, Role: command.RoleOwner}, p),
			command.Allowed(&command.Actor{Kind: command.ActorUser, Role: command.RoleAdmin}, p),
			command.Allowed(&command.Actor{Kind: command.ActorUser, Role: command.RoleMember}, p),
			command.Allowed(&command.Actor{Kind: command.ActorAgent, Role: command.RoleMember}, p),
		}
		if got != w {
			t.Errorf("%s: owner, admin, member, agent = %v, want %v", p, got, w)
		}
		for _, role := range []command.Role{command.RoleOwner, command.RoleAdmin} {
			if command.Allowed(&command.Actor{Kind: command.ActorAgent, Role: role}, p) != w.agent {
				t.Errorf("%s: an agent with role %s escapes the denylist", p, role)
			}
		}
		if !command.Allowed(&command.Actor{Kind: command.ActorSystem}, p) {
			t.Errorf("%s: crmd itself is refused", p)
		}
	}
	if command.Allowed(&command.Actor{Kind: command.ActorSystem}, "unknown") ||
		command.Allowed(&command.Actor{Kind: "robot", Role: command.RoleOwner}, command.PermData) {
		t.Error("an unknown permission or actor kind is allowed")
	}
}

func TestDefineRefusesMistakes(t *testing.T) {
	handler := func(context.Context, command.Tx, *command.Actor, settingsInput) (emptyOutput, []command.EntityRef, error) {
		return emptyOutput{}, nil, nil
	}
	for name, define := range map[string]func(){
		"name without an area": func() { command.Define(command.Info{Name: "rename", Permission: command.PermData}, handler) },
		"upper case name":      func() { command.Define(command.Info{Name: "Workspace.Rename", Permission: command.PermData}, handler) },
		"unknown permission":   func() { command.Define(command.Info{Name: "a.b", Permission: "everything"}, handler) },
		"no handler": func() {
			command.Define[settingsInput, emptyOutput](command.Info{Name: "a.b", Permission: command.PermData}, nil)
		},
		"input not a struct": func() {
			command.Define(command.Info{Name: "a.b", Permission: command.PermData},
				func(context.Context, command.Tx, *command.Actor, string) (emptyOutput, []command.EntityRef, error) {
					return emptyOutput{}, nil, nil
				})
		},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: Define accepted it", name)
				}
			}()
			define()
		}()
	}
}

func TestRegistry(t *testing.T) {
	if _, err := command.NewRegistry(createNote, changeSettings, createNote); !errors.Is(err, command.ErrDuplicateCommand) {
		t.Errorf("duplicate names: %v, want ErrDuplicateCommand", err)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("MustRegistry accepted duplicate names")
			}
		}()
		command.MustRegistry(createNote, createNote)
	}()

	reg := testRegistry()
	var names []string
	for _, c := range reg.All() {
		names = append(names, c.Info().Name)
	}
	want := []string{"test.change_settings", "test.create_note", "test.line_work", "test.rename_note", "test.set_secret"}
	if len(names) != len(want) {
		t.Fatalf("All() = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Errorf("All() = %v, want %v (by name)", names, want)
		}
	}
	if c, ok := reg.Lookup("test.create_note"); !ok || c.InputType().Name() != "noteInput" || c.OutputType().Name() != "noteOutput" {
		t.Errorf("Lookup(test.create_note) = %v, %v", c, ok)
	}
	if _, ok := reg.Lookup("test.none"); ok {
		t.Error("Lookup found a command that does not exist")
	}
}

func TestErrors(t *testing.T) {
	e := command.ErrForbidden.WithDetail("not you")
	if !errors.Is(e, command.ErrForbidden) || errors.Is(e, command.ErrLineForbidden) || e.Error() != "forbidden: not you" {
		t.Errorf("%v: Is and Error do not follow kind and code", e)
	}
	if command.ErrForbidden.Detail == "not you" {
		t.Error("WithDetail changed the shared error")
	}
	if got := (&command.Error{Kind: command.KindInvalid, Code: "bare"}).Error(); got != "bare" {
		t.Errorf("Error() without detail = %q", got)
	}
	if errors.Is(errors.New("forbidden"), command.ErrForbidden) {
		t.Error("a plain error matches")
	}
}

func TestRunsAreTraced(t *testing.T) {
	spans := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans))
	t.Cleanup(func() { _ = tp.Shutdown(context.WithoutCancel(t.Context())) })
	e := newEnv(t, command.WithTracerProvider(tp))
	ws := e.newWorkspace(t)
	if e.layer.Registry() == nil {
		t.Fatal("no registry")
	}

	if _, err := e.layer.Run(t.Context(), user(ws, command.RoleMember), "test.create_note", noteInput{Text: "a"}, command.Options{}); err != nil {
		t.Fatal(err)
	}
	_, _ = e.layer.Run(t.Context(), user(ws, command.RoleMember), "test.change_settings", settingsInput{}, command.Options{})
	_, _ = e.layer.Run(t.Context(), user(ws, command.RoleMember), "test.create_note", noteInput{Text: failText}, command.Options{})

	ended := spans.Ended()
	if len(ended) != 3 {
		t.Fatalf("%d spans, want 3", len(ended))
	}
	if ended[0].Name() != "command test.create_note" || ended[0].Status().Code == codes.Error {
		t.Errorf("success span %s, status %v", ended[0].Name(), ended[0].Status())
	}
	// A refusal is an expected outcome: its code is recorded, the span is not an error.
	refused := ended[1]
	var code string
	for _, a := range refused.Attributes() {
		if a.Key == "command.error_code" {
			code = a.Value.AsString()
		}
	}
	if code != "forbidden" || refused.Status().Code == codes.Error {
		t.Errorf("refusal span: code %q, status %v", code, refused.Status())
	}
	if ended[2].Status().Code != codes.Error {
		t.Errorf("failure span status %v, want an error", ended[2].Status())
	}
}

// The policy table (docs/proposals/agents.md §3.1) is complete and has no strays: every data command of
// the server's registry and every query has an entry, every entry names one of them, and a query's is
// the category read. A new data command or query without a deliberate category fails here rather than
// falling to the safe default unnoticed.
func TestPolicyTableCoversTheServer(t *testing.T) {
	table := command.PolicyTable()
	known := map[string]bool{}
	for _, c := range app.Commands(nil).All() {
		info := c.Info()
		if info.Permission != command.PermData {
			if _, listed := table[info.Name]; listed {
				t.Errorf("%s needs %q, which no agent's policy governs: remove it from the policy table", info.Name, info.Permission)
			}
			continue
		}
		known[info.Name] = true
		cat, listed := table[info.Name]
		switch {
		case !listed:
			t.Errorf("the data command %s has no category in the policy table (policy.go)", info.Name)
		case cat == command.CategoryRead:
			t.Errorf("the command %s is in the category read", info.Name)
		}
	}
	for _, q := range app.Queries(nil, nil) {
		known[q.ID] = true
		if cat, listed := table[q.ID]; !listed || cat != command.CategoryRead {
			t.Errorf("the query %s: category %q, want read", q.ID, cat)
		}
	}
	for name := range table {
		if !known[name] {
			t.Errorf("the policy table names %s, which is no data command and no query of the server", name)
		}
	}
}
