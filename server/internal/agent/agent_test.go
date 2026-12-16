package agent_test

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/agent"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/pipeline"
)

// agent.create makes an active agent with the access given, attributed to who created it, with one
// event; its name is unique in the workspace whatever its case, and the same name is free in another
// workspace (docs/SPEC.md R-3.13.3).
func TestCreateAgent(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	a := mustRun[agent.Agent](t, e, c.owner, "agent.create", agent.CreateAgentInput{
		Name: "  Triage ", Description: "Sorts the inbox.\nDaily.", Lines: []uuid.UUID{c.other, c.line, c.line},
	})
	want := []uuid.UUID{c.line, c.other}
	slices.SortFunc(want, func(x, y uuid.UUID) int { return slices.Compare(x[:], y[:]) })
	if a.Name != "Triage" || a.Status != agent.StatusActive || a.AllLines || !slices.Equal(a.BusinessLines, want) || a.Version != 1 {
		t.Errorf("agent %+v", a)
	}
	if a.CreatedBy.Kind != command.ActorUser || a.CreatedBy.ID == nil || *a.CreatedBy.ID != c.owner.ID {
		t.Errorf("created by %+v", a.CreatedBy)
	}
	if n := e.count(t, c.ws, "SELECT count(*) FROM events WHERE command = 'agent.create'"); n != 1 {
		t.Errorf("%d events", n)
	}
	_, err := e.run(c.owner, "agent.create", agent.CreateAgentInput{Name: "TRIAGE", AllLines: true})
	wantError(t, err, agent.ErrNameTaken)
	other := e.newCast(t)
	e.newAgent(t, &other, "Triage")

	all := e.newAgent(t, &c, "Reviewer")
	if !all.AllLines || len(all.BusinessLines) != 0 || all.BusinessLines == nil {
		t.Errorf("an agent with all lines: %+v", all)
	}
}

// The input's rules: a name, a description of at most 1,000 characters without control characters,
// and access that is all lines or a chosen set of lines of the workspace.
func TestCreateAgentRefusesInvalidInput(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	for _, in := range []agent.CreateAgentInput{
		{Name: " ", AllLines: true},
		{Name: "Bad\x00name", AllLines: true},
		{Name: "A", Description: "\x07", AllLines: true},
		{Name: "A"},
		{Name: "A", AllLines: true, Lines: []uuid.UUID{c.line}},
		{Name: "A", Lines: []uuid.UUID{uuid.Nil}},
		{Name: "A", Lines: make([]uuid.UUID, agent.MaxChosenLines+1)},
	} {
		_, err := e.run(c.owner, "agent.create", in)
		wantError(t, err, invalid)
	}
	other := e.newCast(t)
	_, err := e.run(c.owner, "agent.create", agent.CreateAgentInput{Name: "A", Lines: []uuid.UUID{other.line}})
	wantError(t, err, pipeline.ErrBusinessLineNotFound)
}

// Only owners and admins manage agents (permission agents): a member, and an agent whatever its role,
// are 403 forbidden for every agent and token command and query (docs/SPEC.md §2).
func TestOnlyOwnersAndAdminsManageAgents(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	a := e.newAgent(t, &c, "Triage")
	admin := e.newUser(t, c.ws, command.RoleAdmin)
	mustRun[agent.UpdatedAgent](t, e, admin, "agent.update", agent.UpdateAgentInput{AgentID: a.ID, Description: ptr("By an admin")})
	asAgent := &command.Actor{Kind: command.ActorAgent, ID: a.ID, Workspace: c.ws, Role: command.RoleMember, Lines: command.AllLines()}
	for _, actor := range []*command.Actor{c.member, asAgent} {
		for name, in := range map[string]any{
			"agent.create":       agent.CreateAgentInput{Name: "Mine", AllLines: true},
			"agent.update":       agent.UpdateAgentInput{AgentID: a.ID, Name: ptr("Mine")},
			"agent.deactivate":   agent.AgentInput{AgentID: a.ID},
			"agent.reactivate":   agent.AgentInput{AgentID: a.ID},
			"agent.set_policy":   agent.SetPolicyInput{AgentID: a.ID, Command: "deal.delete", Policy: "auto"},
			"agent_token.create": agent.CreateTokenInput{AgentID: a.ID, Name: "Mine", Scopes: []agent.Scope{agent.ScopeRead}},
			"agent_token.revoke": agent.RevokeTokenInput{TokenID: uuid.Must(uuid.NewV7())},
		} {
			_, err := e.run(actor, name, in)
			wantError(t, err, command.ErrForbidden)
		}
		if _, err := e.reader.Agents(t.Context(), actor); !isForbidden(err) {
			t.Errorf("agents.list for %s: %v", actor.Kind, err)
		}
		if _, err := e.reader.Agent(t.Context(), actor, a.ID); !isForbidden(err) {
			t.Errorf("agents.get for %s: %v", actor.Kind, err)
		}
		if _, err := e.reader.Tokens(t.Context(), actor, a.ID); !isForbidden(err) {
			t.Errorf("agent_tokens.list for %s: %v", actor.Kind, err)
		}
	}
}

func isForbidden(err error) bool { return errors.Is(err, command.ErrForbidden) }

// agent.update changes what it is given under If-Match, answers what changed, and changes nothing
// (no new version) when nothing differs; a changed access replaces the chosen lines.
func TestUpdateAgent(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	a := e.newAgent(t, &c, "Triage")
	e.newAgent(t, &c, "Reviewer")
	stale := a.Version
	u := mustRun[agent.UpdatedAgent](t, e, c.owner, "agent.update", agent.UpdateAgentInput{AgentID: a.ID, Name: ptr(" Sorter "), Lines: []uuid.UUID{c.line}},
		command.Options{ExpectedVersion: &stale})
	if u.Name != "Sorter" || u.AllLines || !slices.Equal(u.BusinessLines, []uuid.UUID{c.line}) || u.Version != stale+1 || len(u.Changes) != 3 {
		t.Errorf("updated %+v", u)
	}
	_, err := e.run(c.owner, "agent.update", agent.UpdateAgentInput{AgentID: a.ID, Description: ptr("x")}, command.Options{ExpectedVersion: &stale})
	wantError(t, err, command.ErrConflict)
	same := mustRun[agent.UpdatedAgent](t, e, c.owner, "agent.update", agent.UpdateAgentInput{AgentID: a.ID, Name: ptr("Sorter")})
	if len(same.Changes) != 0 || same.Version != u.Version {
		t.Errorf("an update that changes nothing: %+v", same)
	}
	back := mustRun[agent.UpdatedAgent](t, e, c.owner, "agent.update", agent.UpdateAgentInput{AgentID: a.ID, AllLines: ptr(true)})
	if !back.AllLines || len(back.BusinessLines) != 0 || e.count(t, c.ws, "SELECT count(*) FROM agent_lines WHERE agent_id = $1", a.ID) != 0 {
		t.Errorf("back to all lines: %+v", back)
	}
	// The switch back records businessLines as an empty list, never null, as the agent itself is.
	i := slices.IndexFunc(back.Changes, func(ch command.Change) bool { return ch.Field == "businessLines" })
	if i < 0 {
		t.Fatalf("no businessLines change in %+v", back.Changes)
	}
	if to, merr := json.Marshal(back.Changes[i].To); merr != nil || string(to) != "[]" {
		t.Errorf("businessLines changed to %s (%v), want []", to, merr)
	}
	if n := e.count(t, c.ws, `SELECT count(*) FROM events, jsonb_array_elements(result->'changes') ch
		WHERE command = 'agent.update' AND ch->>'field' = 'businessLines' AND ch->'to' = '[]'::jsonb`); n != 1 {
		t.Errorf("%d agent.update events record businessLines as [], want 1", n)
	}
	_, err = e.run(c.owner, "agent.update", agent.UpdateAgentInput{AgentID: a.ID, Name: ptr("reviewer")})
	wantError(t, err, agent.ErrNameTaken)
	_, err = e.run(c.owner, "agent.update", agent.UpdateAgentInput{AgentID: a.ID, AllLines: ptr(false)})
	wantError(t, err, invalid)
	_, err = e.run(c.owner, "agent.update", agent.UpdateAgentInput{AgentID: uuid.Must(uuid.NewV7()), Name: ptr("x")})
	wantError(t, err, agent.ErrAgentNotFound)
}

// Deactivating and reactivating flip the status (If-Match), each an event; doing it twice changes
// nothing the second time (docs/SPEC.md R-3.13.4).
func TestDeactivateAndReactivate(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	a := e.newAgent(t, &c, "Triage")
	d := mustRun[agent.UpdatedAgent](t, e, c.owner, "agent.deactivate", agent.AgentInput{AgentID: a.ID})
	if d.Status != agent.StatusDeactivated || len(d.Changes) != 1 {
		t.Errorf("deactivated %+v", d)
	}
	if again := mustRun[agent.UpdatedAgent](t, e, c.owner, "agent.deactivate", agent.AgentInput{AgentID: a.ID}); len(again.Changes) != 0 || again.Version != d.Version {
		t.Errorf("deactivated twice %+v", again)
	}
	stale := a.Version
	_, err := e.run(c.owner, "agent.reactivate", agent.AgentInput{AgentID: a.ID}, command.Options{ExpectedVersion: &stale})
	wantError(t, err, command.ErrConflict)
	if r := mustRun[agent.UpdatedAgent](t, e, c.owner, "agent.reactivate", agent.AgentInput{AgentID: a.ID}); r.Status != agent.StatusActive {
		t.Errorf("reactivated %+v", r)
	}
}

// agent.set_policy keeps an override per command or query and removes it with default; the policy
// grid of agents.get shows every data command and query with its default and the policy that applies
// (docs/SPEC.md R-3.13.2, R-3.13.3).
func TestSetPolicyAndTheGrid(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	a := e.newAgent(t, &c, "Triage")
	set := func(name, policy string) agent.UpdatedAgent {
		return mustRun[agent.UpdatedAgent](t, e, c.owner, "agent.set_policy", agent.SetPolicyInput{AgentID: a.ID, Command: name, Policy: policy})
	}
	u := set("deal.move", "auto")
	if len(u.Changes) != 1 || u.Changes[0].Field != "policy.deal.move" || u.Changes[0].From != "default" || u.Changes[0].To != "auto" || u.Version != a.Version+1 {
		t.Errorf("set deal.move %+v", u)
	}
	set("deals.list", "deny")
	if again := set("deal.move", "auto"); len(again.Changes) != 0 || again.Version != u.Version+1 {
		t.Errorf("set again %+v", again)
	}
	d, err := e.reader.Agent(t.Context(), c.owner, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	entry := func(name string) agent.PolicyEntry {
		i := slices.IndexFunc(d.Policy, func(p agent.PolicyEntry) bool { return p.Name == name })
		if i < 0 {
			t.Fatalf("%s is not in the grid", name)
		}
		return d.Policy[i]
	}
	if m := entry("deal.move"); m.Kind != "command" || m.Category != command.CategoryMove || m.Default != command.PolicyPropose || m.Override != command.PolicyAuto || m.Policy != command.PolicyAuto {
		t.Errorf("deal.move %+v", m)
	}
	if l := entry("deals.list"); l.Kind != "query" || l.Policy != command.PolicyDeny {
		t.Errorf("deals.list %+v", l)
	}
	if del := entry("deal.delete"); del.Override != "" || del.Policy != command.PolicyDeny {
		t.Errorf("deal.delete %+v", del)
	}
	if r := set("deal.move", "default"); len(r.Changes) != 1 || r.Changes[0].To != "default" {
		t.Errorf("reset %+v", r)
	}
	if n := e.count(t, c.ws, "SELECT count(*) FROM agent_policies WHERE agent_id = $1", a.ID); n != 1 {
		t.Errorf("%d overrides kept, want deals.list's only", n)
	}
	for _, in := range []agent.SetPolicyInput{
		{AgentID: a.ID, Command: "deals.list", Policy: "propose"},
		{AgentID: a.ID, Command: "agent.create", Policy: "auto"},
		{AgentID: a.ID, Command: "no.such", Policy: "auto"},
		{AgentID: a.ID, Command: "deal.move", Policy: "sometimes"},
	} {
		_, rerr := e.run(c.owner, "agent.set_policy", in)
		wantError(t, rerr, invalid)
	}
	_, err = e.reader.Agent(t.Context(), c.owner, uuid.Must(uuid.NewV7()))
	wantError(t, err, agent.ErrAgentNotFound)
}

// agents.list answers every agent of the workspace by name, deactivated ones too, each with its
// chosen lines; another workspace's agents never.
func TestListAgents(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	e.newAgent(t, &c, "zeta")
	limited := mustRun[agent.Agent](t, e, c.owner, "agent.create", agent.CreateAgentInput{Name: "Alpha", Lines: []uuid.UUID{c.line}})
	mustRun[agent.UpdatedAgent](t, e, c.owner, "agent.deactivate", agent.AgentInput{AgentID: limited.ID})
	other := e.newCast(t)
	e.newAgent(t, &other, "Other")
	list, err := e.reader.Agents(t.Context(), c.owner)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Name != "Alpha" || list[1].Name != "zeta" || list[0].Status != agent.StatusDeactivated ||
		!slices.Equal(list[0].BusinessLines, []uuid.UUID{c.line}) || len(list[1].BusinessLines) != 0 {
		t.Errorf("agents %+v", list)
	}
}

// The grid holds every name of the policy table exactly once, ordered by category as the grid shows
// them, then by name; for any overrides, each row's policy is its override, else its default, and a
// row is a query exactly when its category is read.
func TestGridProperty(t *testing.T) {
	table := command.PolicyTable()
	names := make([]string, 0, len(table))
	for n := range table {
		names = append(names, n)
	}
	slices.Sort(names)
	rapid.Check(t, func(t *rapid.T) {
		overrides := map[string]command.Policy{}
		for range rapid.IntRange(0, 20).Draw(t, "n") {
			name := rapid.SampledFrom(names).Draw(t, "name")
			overrides[name] = rapid.SampledFrom(command.Policies).Draw(t, "policy")
		}
		grid := agent.Grid(overrides)
		if len(grid) != len(table) {
			t.Fatalf("%d rows for %d names", len(grid), len(table))
		}
		seen := map[string]bool{}
		for i, row := range grid {
			if seen[row.Name] || table[row.Name] != row.Category || row.Default != row.Category.Default() {
				t.Fatalf("row %+v", row)
			}
			seen[row.Name] = true
			want := row.Default
			if o, ok := overrides[row.Name]; ok {
				want = o
			}
			if row.Policy != want || row.Override != overrides[row.Name] || (row.Kind == "query") != (row.Category == command.CategoryRead) {
				t.Fatalf("row %+v with override %q", row, overrides[row.Name])
			}
			if i > 0 {
				prev := grid[i-1]
				pc, rc := slices.Index(command.Categories, prev.Category), slices.Index(command.Categories, row.Category)
				if pc > rc || (pc == rc && prev.Name >= row.Name) {
					t.Fatalf("%s before %s", prev.Name, row.Name)
				}
			}
		}
	})
}

// SetPolicyInput.Validate accepts exactly the names of the policy table with a policy or default, and
// refuses propose for a read.
func TestSetPolicyValidateProperty(t *testing.T) {
	table := command.PolicyTable()
	rapid.Check(t, func(t *rapid.T) {
		name := rapid.OneOf(rapid.SampledFrom(keys(table)), rapid.StringMatching(`[a-z_.]{1,20}`)).Draw(t, "name")
		policy := rapid.SampledFrom([]string{"auto", "propose", "deny", "default", "", "AUTO"}).Draw(t, "policy")
		err := agent.SetPolicyInput{Command: name, Policy: policy}.Validate()
		category, known := table[name]
		valid := policy == "default" || command.Policy(policy).Valid()
		want := known && valid && (policy != "propose" || category != command.CategoryRead)
		if (err == nil) != want {
			t.Fatalf("Validate(%q, %q) = %v", name, policy, err)
		}
	})
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// Each agent and token command writes its one event, naming the agent, the token commands too, so
// the agent's history holds its token changes (docs/SPEC.md R-3.13.3).
func TestEachCommandWritesOneEventNamingTheAgent(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	a := e.newAgent(t, &c, "Triage")
	tok := e.newToken(t, &c, a.ID, agent.ScopeRead)
	mustRun[agent.UpdatedAgent](t, e, c.owner, "agent.update", agent.UpdateAgentInput{AgentID: a.ID, Name: ptr("Sorter")})
	mustRun[agent.UpdatedAgent](t, e, c.owner, "agent.set_policy", agent.SetPolicyInput{AgentID: a.ID, Command: "deal.move", Policy: "auto"})
	mustRun[agent.AgentToken](t, e, c.owner, "agent_token.revoke", agent.RevokeTokenInput{TokenID: tok.ID})
	mustRun[agent.UpdatedAgent](t, e, c.owner, "agent.deactivate", agent.AgentInput{AgentID: a.ID})
	mustRun[agent.UpdatedAgent](t, e, c.owner, "agent.reactivate", agent.AgentInput{AgentID: a.ID})
	ref := `[{"type":"agent","id":"` + a.ID.String() + `"}]`
	for _, name := range []string{
		"agent.create", "agent.update", "agent.deactivate", "agent.reactivate", "agent.set_policy", "agent_token.create", "agent_token.revoke",
	} {
		if n := e.count(t, c.ws, "SELECT count(*) FROM events WHERE command = $1", name); n != 1 {
			t.Errorf("%s: %d events, want 1", name, n)
		}
		if n := e.count(t, c.ws, "SELECT count(*) FROM events WHERE command = $1 AND entities @> $2::jsonb", name, ref); n != 1 {
			t.Errorf("%s: its event does not name the agent", name)
		}
	}
}
