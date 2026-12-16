package command_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
)

// The agents' autonomy policy in the command layer (docs/SPEC.md §3.13, R-3.13.1, R-3.13.2;
// docs/proposals/agents.md §3.1, step 01): every data command and query has a category, each category a
// default; an agent's overrides are data on its actor; deny refuses, propose asks a person first, auto
// runs.

// policed is a data command of the given name that writes a test note, so a refusal is seen to write
// nothing.
func policed(name string) *command.Def[noteInput, noteOutput] {
	return command.Define(command.Info{Name: name, Permission: command.PermData, Summary: "A command under the policy"}, createNoteHandler)
}

// createNoteHandler is test.create_note's handler, for commands of other names.
func createNoteHandler(ctx context.Context, tx command.Tx, _ *command.Actor, in noteInput) (noteOutput, []command.EntityRef, error) {
	id := uuid.Must(uuid.NewV7())
	if _, err := tx.SQL.Exec(ctx, "INSERT INTO test_notes (workspace_id, id, text) VALUES (app_current_workspace(), $1, $2)", id, in.Text); err != nil {
		return noteOutput{}, nil, err
	}
	return noteOutput{ID: id, Text: in.Text, Version: 1}, []command.EntityRef{{Type: "note", ID: id}}, nil
}

// agentAuthCommand needs PermAgentAuth, as oauth.token_issue will (agents/10).
var agentAuthCommand = command.Define(command.Info{Name: "test.token_issue", Permission: command.PermAgentAuth, Summary: "Issue my tokens"},
	func(context.Context, command.Tx, *command.Actor, settingsInput) (emptyOutput, []command.EntityRef, error) {
		return emptyOutput{}, nil, nil
	})

// policyLayer is a layer whose chain ends with the autonomy policy, over commands named like the
// server's, so their defaults apply.
func policyLayer(e env) *command.Layer {
	reg := command.MustRegistry(policed("note.create"), policed("deal.move"), policed("deal.delete"),
		policed("person.update"), policed("test.unlisted"), changeSettings, agentAuthCommand)
	return command.NewLayer(e.store, reg, command.WithChecks(command.PolicyChecks()...))
}

func withPolicy(a *command.Actor, name string, overrides map[string]command.Policy) *command.Actor {
	a.Policy = &command.AgentPolicy{Agent: name, Overrides: overrides}
	return a
}

// The defaults of docs/SPEC.md §3.13: reads, notes, activities, lead creation and enrichment auto;
// stage moves, value changes, won/lost, conversions, merges propose; deletes deny. Anything without an
// entry proposes (the safe side).
func TestPolicyDefaults(t *testing.T) {
	for name, want := range map[string]command.Policy{
		"deals.list": command.PolicyAuto, "people.get": command.PolicyAuto, "pipeline.snapshot": command.PolicyAuto,
		"note.create": command.PolicyAuto, "activity.create": command.PolicyAuto, "activity.complete": command.PolicyAuto,
		"lead.create": command.PolicyAuto, "person.update": command.PolicyAuto, "lead.set_score": command.PolicyAuto,
		"deal.move": command.PolicyPropose, "deal.update": command.PolicyPropose, "deal.win": command.PolicyPropose,
		"deal.lose": command.PolicyPropose, "lead.convert": command.PolicyPropose, "person.merge": command.PolicyPropose,
		"organisation.merge": command.PolicyPropose,
		"deal.delete":        command.PolicyDeny, "person.delete": command.PolicyDeny, "note.delete": command.PolicyDeny,
		"test.unlisted": command.PolicyPropose,
	} {
		if got := command.DefaultPolicy(name); got != want {
			t.Errorf("default policy of %s = %s, want %s", name, got, want)
		}
	}
	if command.CategoryOf("test.unlisted") != command.CategoryOther {
		t.Error("a command without an entry is not of the category other")
	}
	if len(command.Categories) != 12 {
		t.Errorf("%d categories, want the 12 of docs/proposals/agents.md §3.1", len(command.Categories))
	}
	for _, c := range command.Categories {
		if !c.Default().Valid() {
			t.Errorf("category %s has no default", c)
		}
	}
	if command.Category("nonsense").Default() != command.PolicyPropose {
		t.Error("an unknown category does not take the safe side")
	}
	// Proposing a read means nothing: no read defaults to propose.
	for name, c := range command.PolicyTable() {
		if c == command.CategoryRead && command.DefaultPolicy(name) == command.PolicyPropose {
			t.Errorf("the read %s defaults to propose", name)
		}
		if !slices.Contains(command.Categories, c) || command.CategoryOf(name) != c {
			t.Errorf("%s: category %s, not one of the categories", name, c)
		}
	}
	table := command.PolicyTable()
	table["deal.move"] = command.CategoryRead
	if command.CategoryOf("deal.move") != command.CategoryMove {
		t.Error("PolicyTable is not a copy")
	}
}

func TestPolicies(t *testing.T) {
	want := []command.Policy{"auto", "propose", "deny"}
	if len(command.Policies) != len(want) {
		t.Fatalf("Policies = %v, want %v", command.Policies, want)
	}
	for i, p := range want {
		if command.Policies[i] != p || !p.Valid() {
			t.Errorf("policy %q: listed %q, valid %v", p, command.Policies[i], p.Valid())
		}
	}
	if command.Policy("default").Valid() || command.Policy("").Valid() {
		t.Error("a policy that is none is valid")
	}
}

// An agent's policy is its override, else the default; a nil policy is the defaults.
func TestAgentPolicyFor(t *testing.T) {
	names := []string{"note.create", "deal.move", "deal.delete", "deals.list", "test.unlisted"}
	rapid.Check(t, func(t *rapid.T) {
		overrides := rapid.MapOf(rapid.SampledFrom(names), rapid.SampledFrom(command.Policies)).Draw(t, "overrides")
		p := &command.AgentPolicy{Agent: "Triage", Overrides: overrides}
		for _, name := range names {
			want := command.DefaultPolicy(name)
			if o, ok := overrides[name]; ok {
				want = o
			}
			if got := p.For(name); got != want {
				t.Fatalf("For(%s) = %s, want %s", name, got, want)
			}
		}
	})
	var none *command.AgentPolicy
	if none.For("deal.move") != command.PolicyPropose || none.For("note.create") != command.PolicyAuto {
		t.Error("a nil policy is not the defaults")
	}
}

// R-3.13.2, through the layer's default chain: auto runs, attributed to the agent; deny is 403
// agent_policy_denied naming the command and the agent; propose becomes a Proposal (R-3.12.4) and runs
// nothing; a refusal writes nothing.
func TestAutonomyPolicyInTheLayer(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	layer := policyLayer(e)
	bot := e.newAgent(t, ws, "Triage")

	if _, err := layer.Run(t.Context(), bot, "note.create", noteInput{Text: "auto"}, command.Options{}); err != nil {
		t.Fatalf("an auto command: %v", err)
	}
	_, err := layer.Run(t.Context(), bot, "deal.delete", noteInput{Text: "deny"}, command.Options{})
	wantError(t, err, command.ErrAgentPolicyDenied)
	denied, _ := errors.AsType[*command.Error](err)
	if denied == nil || denied.Kind != command.KindForbidden || denied.Detail != "deal.delete is denied for agent Triage (policy)" {
		t.Errorf("denial %+v", denied)
	}
	for _, name := range []string{"deal.move", "test.unlisted"} {
		res, perr := layer.Run(t.Context(), bot, name, noteInput{Text: "propose"}, command.Options{})
		if perr != nil || !res.Proposed {
			t.Errorf("%s at propose: %+v, %v; want a proposal", name, res, perr)
		}
	}
	if n, ev, p := e.count(t, ws, "test_notes"), e.count(t, ws, "events"), e.count(t, ws, "proposals"); n != 1 || ev != 3 || p != 2 {
		t.Errorf("%d notes, %d events, %d proposals; want the auto command's note and event, and a proposal with its event each", n, ev, p)
	}

	// Overrides are data: they change what runs.
	tuned := withPolicy(e.newAgent(t, ws, "Closer"), "Closer", map[string]command.Policy{
		"deal.move": command.PolicyAuto, "note.create": command.PolicyDeny, "deal.delete": command.PolicyPropose,
	})
	if _, err = layer.Run(t.Context(), tuned, "deal.move", noteInput{Text: "moved"}, command.Options{}); err != nil {
		t.Errorf("deal.move set to auto: %v", err)
	}
	_, err = layer.Run(t.Context(), tuned, "note.create", noteInput{Text: "x"}, command.Options{})
	wantError(t, err, command.ErrAgentPolicyDenied)
	if res, derr := layer.Run(t.Context(), tuned, "deal.delete", noteInput{Text: "x"}, command.Options{}); derr != nil || !res.Proposed {
		t.Errorf("deal.delete set to propose: %+v, %v", res, derr)
	}

	// An agent without a policy read has the defaults, and is named generically.
	_, err = layer.Run(t.Context(), agent(ws, command.RoleMember), "deal.delete", noteInput{Text: "x"}, command.Options{})
	if denied, _ = errors.AsType[*command.Error](err); denied == nil || !strings.Contains(denied.Detail, "for this agent") {
		t.Errorf("denial without a name: %v", err)
	}
}

// The policy governs agents' data commands only: people, crmd itself, an approved Proposal's run and
// an agent's own credentials (PermAgentAuth) pass it; the denylist still refuses an agent what is
// never theirs, before the policy is asked.
func TestAutonomyPolicyScope(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	layer := policyLayer(e)
	denyAll := map[string]command.Policy{"deal.delete": command.PolicyDeny, "deal.move": command.PolicyDeny}

	for name, actor := range map[string]*command.Actor{
		"a member":        user(ws, command.RoleMember),
		"crmd":            {Kind: command.ActorSystem, Workspace: ws},
		"an approved run": approved(withPolicy(agent(ws, command.RoleMember), "Triage", denyAll)),
	} {
		for _, cmd := range []string{"deal.delete", "deal.move"} {
			if _, err := layer.Run(t.Context(), actor, cmd, noteInput{Text: name}, command.Options{}); err != nil {
				t.Errorf("%s runs %s: %v", name, cmd, err)
			}
		}
	}
	bot := withPolicy(agent(ws, command.RoleMember), "Triage", map[string]command.Policy{"test.token_issue": command.PolicyDeny})
	if _, err := layer.Run(t.Context(), bot, "test.token_issue", settingsInput{}, command.Options{}); err != nil {
		t.Errorf("an agent's own credentials: %v", err)
	}
	_, err := layer.Run(t.Context(), user(ws, command.RoleOwner), "test.token_issue", settingsInput{}, command.Options{})
	wantError(t, err, command.ErrForbidden)
	_, err = layer.Run(t.Context(), withPolicy(agent(ws, command.RoleOwner), "Triage", map[string]command.Policy{"test.change_settings": command.PolicyAuto}),
		"test.change_settings", settingsInput{}, command.Options{})
	wantError(t, err, command.ErrForbidden)
}

func approved(a *command.Actor) *command.Actor {
	by := uuid.Must(uuid.NewV7())
	a.ApprovedBy = &by
	return a
}

// For every policy an agent can have, the layer does what the policy says, whatever the command.
func TestAutonomyPolicyProperty(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	layer := policyLayer(e)
	names := []string{"note.create", "deal.move", "deal.delete", "person.update", "test.unlisted"}
	stored := e.newAgent(t, ws, "Triage")
	rapid.Check(t, func(rt *rapid.T) {
		overrides := rapid.MapOf(rapid.SampledFrom(names), rapid.SampledFrom(command.Policies)).Draw(rt, "overrides")
		copied := *stored
		bot := withPolicy(&copied, "Triage", overrides)
		name := rapid.SampledFrom(names).Draw(rt, "command")
		events, notes, proposals := e.count(rt, ws, "events"), e.count(rt, ws, "test_notes"), e.count(rt, ws, "proposals")
		res, err := layer.Run(context.Background(), bot, name, noteInput{Text: "p"}, command.Options{})
		events, notes = e.count(rt, ws, "events")-events, e.count(rt, ws, "test_notes")-notes
		proposals = e.count(rt, ws, "proposals") - proposals
		switch bot.Policy.For(name) {
		case command.PolicyAuto:
			if err != nil || res.Proposed || events != 1 || notes != 1 || proposals != 0 {
				rt.Fatalf("%s at auto: %v, %d events, %d notes, %d proposals", name, err, events, notes, proposals)
			}
		case command.PolicyPropose:
			if err != nil || !res.Proposed || events != 1 || notes != 0 || proposals != 1 {
				rt.Fatalf("%s at propose: %v, %d events, %d notes, %d proposals", name, err, events, notes, proposals)
			}
		case command.PolicyDeny:
			if !errors.Is(err, command.ErrAgentPolicyDenied) || events != 0 || notes != 0 || proposals != 0 {
				rt.Fatalf("%s at deny: %v, %d events, %d notes, %d proposals", name, err, events, notes, proposals)
			}
		}
	})
}

// Queries: an agent's denied query is refused, everything else passes (a read is never proposed).
func TestQueryPolicy(t *testing.T) {
	ws := uuid.Must(uuid.NewV7())
	bot := withPolicy(agent(ws, command.RoleMember), "Triage", map[string]command.Policy{"people.list": command.PolicyDeny})
	err := command.QueryPolicy(bot, "people.list")
	wantError(t, err, command.ErrAgentPolicyDenied)
	if !strings.Contains(err.Error(), "people.list is denied for agent Triage (policy)") {
		t.Errorf("detail: %v", err)
	}
	for name, a := range map[string]*command.Actor{"another query": bot, "a person": user(ws, command.RoleMember)} {
		q := "people.list"
		if name == "another query" {
			q = "deals.list"
		}
		if err := command.QueryPolicy(a, q); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// R-3.13.2 for queries: an actor the command path refuses as a bug of its adapter is refused by
// QueryPolicy as a bug too (no *Error, no expected outcome), never let through as allowed.
func TestQueryPolicyInvalidPoliciesAreBugs(t *testing.T) {
	ws := uuid.Must(uuid.NewV7())
	person := user(ws, command.RoleMember)
	person.Policy = &command.AgentPolicy{}
	for name, actor := range map[string]*command.Actor{
		"a person with a policy": person,
		"an unknown policy":      withPolicy(agent(ws, command.RoleMember), "Triage", map[string]command.Policy{"people.list": "Deny"}),
		"a proposed read":        withPolicy(agent(ws, command.RoleMember), "Triage", map[string]command.Policy{"deals.list": command.PolicyPropose}),
	} {
		err := command.QueryPolicy(actor, "people.list")
		if err == nil {
			t.Errorf("%s: passed", name)
		} else if _, expected := errors.AsType[*command.Error](err); expected {
			t.Errorf("%s: %v is an expected outcome, want a bug", name, err)
		}
	}
}

// A policy on anything but an agent, a policy that is none, or a proposed read is a bug of the
// adapter that read it: refused as no expected outcome, nothing written.
func TestInvalidPoliciesAreBugs(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	layer := policyLayer(e)
	person := user(ws, command.RoleMember)
	person.Policy = &command.AgentPolicy{}
	for name, actor := range map[string]*command.Actor{
		"a person with a policy": person,
		"an unknown policy":      withPolicy(agent(ws, command.RoleMember), "Triage", map[string]command.Policy{"note.create": "maybe"}),
		"a proposed read":        withPolicy(agent(ws, command.RoleMember), "Triage", map[string]command.Policy{"deals.list": command.PolicyPropose}),
	} {
		_, err := layer.Run(t.Context(), actor, "note.create", noteInput{Text: "x"}, command.Options{})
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

// A check or handler that changes the actor's policy changes neither the caller's nor the next check's.
func TestPolicyIsTheRunsOwnCopy(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	meddle := func(_ context.Context, actor *command.Actor, _ command.Info, _ any) error {
		actor.Policy.Overrides["deal.delete"] = command.PolicyAuto
		return nil
	}
	reg := command.MustRegistry(policed("deal.delete"))
	layer := command.NewLayer(e.store, reg, command.WithChecks(append([]command.Check{meddle}, command.PolicyChecks()...)...))
	bot := withPolicy(agent(ws, command.RoleMember), "Triage", map[string]command.Policy{"deal.delete": command.PolicyDeny})
	_, err := layer.Run(t.Context(), bot, "deal.delete", noteInput{Text: "x"}, command.Options{})
	wantError(t, err, command.ErrAgentPolicyDenied)
	if bot.Policy.Overrides["deal.delete"] != command.PolicyDeny {
		t.Error("the caller's policy changed")
	}
}

// R-3.12.3, Options.Rationale: an agent's reason, at most 2,000 characters of UTF-8 text, else 422
// invalid_rationale before anything runs.
func TestRationale(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	bot := agent(ws, command.RoleMember)
	for name, ok := range map[string]bool{
		"":                              true,
		"Stage moved: signed NDA":       true,
		strings.Repeat("ß", 2000):       true,
		strings.Repeat("a", 2001):       false,
		"broken \xff utf-8":             false,
		strings.Repeat("ß", 2000) + "x": false,
	} {
		_, err := e.layer.Run(t.Context(), bot, "test.create_note", noteInput{Text: "r"}, command.Options{Rationale: name})
		switch {
		case ok && err != nil:
			t.Errorf("rationale of %d bytes: %v", len(name), err)
		case !ok:
			wantError(t, err, command.ErrInvalidRationale)
		}
	}
	if n := e.count(t, ws, "events"); n != 3 {
		t.Errorf("%d events, want one per accepted rationale", n)
	}
}

// Property: AgentPolicyFrom, which every adapter builds an agent's policy from its stored overrides
// with, keeps exactly the overrides that govern something (a known command or query, a policy, no
// proposed read) at their stored value, so whatever is stored never makes the agent's actor invalid.
func TestAgentPolicyFromProperty(t *testing.T) {
	table := command.PolicyTable()
	names := make([]string, 0, len(table))
	for name := range table {
		names = append(names, name)
	}
	slices.Sort(names)
	ws := uuid.Must(uuid.NewV7())
	rapid.Check(t, func(rt *rapid.T) {
		name := rapid.OneOf(rapid.SampledFrom(names), rapid.StringMatching(`[a-z_]{1,12}\.[a-z_]{1,12}`))
		policy := rapid.OneOf(rapid.SampledFrom(command.Policies), rapid.Map(rapid.StringMatching(`[a-zA-Z]{0,8}`), func(s string) command.Policy { return command.Policy(s) }))
		stored := rapid.MapOf(name, policy).Draw(rt, "stored")
		got := command.AgentPolicyFrom("Triage", stored)
		if got.Agent != "Triage" {
			rt.Fatalf("agent %q", got.Agent)
		}
		for n, p := range stored {
			category, known := table[n]
			governs := known && p.Valid() && (p != command.PolicyPropose || category != command.CategoryRead)
			kept, ok := got.Overrides[n]
			if ok != governs || (ok && kept != p) {
				rt.Fatalf("%s=%q: kept %v (%q), want kept %v", n, p, ok, kept, governs)
			}
		}
		if len(got.Overrides) > len(stored) {
			rt.Fatalf("overrides %v from %v", got.Overrides, stored)
		}
		actor := agent(ws, command.RoleMember)
		actor.Policy = got
		if err := command.QueryPolicy(actor, "people.list"); err != nil {
			if _, expected := errors.AsType[*command.Error](err); !expected {
				rt.Fatalf("the actor is invalid: %v", err)
			}
		}
	})
}

// LineAccessOf is every line when all is set, else exactly the lines given.
func TestLineAccessOf(t *testing.T) {
	line, other := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	if a := command.LineAccessOf(true, []uuid.UUID{line}); !a.All || !a.Allows(other) {
		t.Errorf("all lines: %+v", a)
	}
	if a := command.LineAccessOf(false, []uuid.UUID{line}); a.All || !a.Allows(line) || a.Allows(other) {
		t.Errorf("only a line: %+v", a)
	}
	if a := command.LineAccessOf(false, nil); a.All || a.Allows(line) {
		t.Errorf("no line: %+v", a)
	}
}
