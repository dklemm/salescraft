package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.yaml.in/yaml/v3"

	"github.com/chaordic-io/crm/server/internal/agent"
	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// agentServer is crmd's API with two workspaces; the first has an agent with a read-and-write token
// and a read-only token, on a clock the test moves.
type agentServer struct {
	url, host, other string
	ws               uuid.UUID
	agentID          uuid.UUID
	write, read      string
	layer            *command.Layer
	system           *command.Actor
	st               *store.Store
	owner            uuid.UUID
	f                fixture
	// metrics reads what crmd's telemetry counted (crm_outreach_decisions_total, …).
	metrics *sdkmetric.ManualReader

	mu    sync.Mutex
	clock time.Time
}

func newAgentServer(t *testing.T) *agentServer {
	t.Helper()
	d := testutil.NewDB(t)
	st := store.New(d.App)
	svc := auth.New(&auth.Config{Store: st, Origins: auth.Origins{BaseDomain: "crm.test"}, SessionKey: make([]byte, 32)})
	create := func(name string) workspace.CreateOutput {
		out, err := workspace.Create(t.Context(), st, svc, workspace.CreateInput{Slug: testutil.WorkspaceSlug(), Name: name, OwnerEmail: "olive@example.com", OwnerName: "Olive"})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	a, b := create("Acme"), create("Beta")
	s := &agentServer{host: a.Workspace.Slug + ".crm.test", other: b.Workspace.Slug + ".crm.test", ws: a.Workspace.ID, clock: time.Now(), st: st, owner: a.Owner.ID}
	// The server crmd serves (MountCRM): its layer applies the agents' policy, which these tests check.
	s.f = newFixture(t)
	s.metrics = sdkmetric.NewManualReader()
	s.f.app.tel.MeterProvider = sdkmetric.NewMeterProvider(sdkmetric.WithReader(s.metrics))
	s.layer = s.f.app.MountCRM(st, svc, WithStore(st), WithClock(s.now))
	s.system = &command.Actor{Kind: command.ActorSystem, Workspace: a.Workspace.ID}
	ag := runAs[agent.Agent](t, s, "agent.create", agent.CreateAgentInput{Name: "Triage", AllLines: true})
	s.agentID = ag.ID
	s.write = runAs[agent.CreatedAgentToken](t, s, "agent_token.create", agent.CreateTokenInput{AgentID: ag.ID, Name: "RW", Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeWrite}}).Secret
	s.read = runAs[agent.CreatedAgentToken](t, s, "agent_token.create", agent.CreateTokenInput{AgentID: ag.ID, Name: "RO", Scopes: []agent.Scope{agent.ScopeRead}}).Secret

	s.url = s.f.server(t).URL
	return s
}

func runAs[Out any](t *testing.T, s *agentServer, name string, in any) Out {
	t.Helper()
	res, err := s.layer.Run(t.Context(), s.system, name, in, command.Options{})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	out, ok := res.Output.(Out)
	if !ok {
		t.Fatalf("%s: output %T", name, res.Output)
	}
	return out
}

func (s *agentServer) now() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clock
}

func (s *agentServer) advance(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock = s.clock.Add(d)
}

// send makes the request on the host with the bearer token, answering the status, the headers and the
// decoded body.
func (s *agentServer) send(t *testing.T, method, path, host, token, body string) (status int, hdr http.Header, answer map[string]any) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, s.url+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = host
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, resp.Header, out
}

func (s *agentServer) command(t *testing.T, token, name, body string) (status int, answer map[string]any) {
	t.Helper()
	status, _, out := s.send(t, http.MethodPost, "/v1/commands/"+name, s.host, token, body)
	return status, out
}

// An agent's token runs commands and reads queries over REST as its agent, with no session and no
// CSRF token: what its policy lets run runs (the event names the agent), what it denies is refused (what
// it proposes becomes a Proposal, TestAgentProposalOverREST), what the agent column of the roles table denies is forbidden whatever the policy, and a
// read-only token runs no command (docs/SPEC.md §2, R-3.13.2, R-3.13.5).
func TestAgentTokenOverREST(t *testing.T) {
	s := newAgentServer(t)
	status, out := s.command(t, s.write, "person.create", `{"name":"Ada Lovelace"}`)
	if status != http.StatusOK || out["name"] != "Ada Lovelace" {
		t.Fatalf("person.create: %d %v", status, out)
	}
	if by, _ := out["createdBy"].(map[string]any); by["kind"] != "agent" || by["id"] != s.agentID.String() {
		t.Errorf("created by %v", out["createdBy"])
	}
	if status, out = s.command(t, s.write, "deal.delete", `{"dealId":"`+uuid.NewString()+`"}`); status != http.StatusForbidden || out["code"] != "agent_policy_denied" ||
		out["detail"] != "deal.delete is denied for agent Triage (policy)" {
		t.Errorf("deal.delete: %d %v", status, out)
	}
	// A proposed command is refused as it would be if it ran: no proposal of a deal that does not exist.
	if status, out = s.command(t, s.write, "deal.move", `{"dealId":"`+uuid.NewString()+`","stageId":"`+uuid.NewString()+`"}`); status != http.StatusNotFound || out["code"] != "stage_not_found" {
		t.Errorf("deal.move: %d %v", status, out)
	}
	if status, out = s.command(t, s.write, "agent.create", `{"name":"Mine","allLines":true}`); status != http.StatusForbidden || out["code"] != "forbidden" {
		t.Errorf("agent.create by an agent: %d %v", status, out)
	}
	if status, out = s.command(t, s.read, "person.create", `{"name":"Bo"}`); status != http.StatusForbidden || out["code"] != "insufficient_scope" {
		t.Errorf("a command with a read-only token: %d %v", status, out)
	}
	for _, token := range []string{s.read, s.write} {
		if status, _, out = s.send(t, http.MethodGet, "/v1/people", s.host, token, ""); status != http.StatusOK {
			t.Errorf("people.list: %d %v", status, out)
		} else if people, _ := out["people"].([]any); len(people) != 1 {
			t.Errorf("people.list: %d %v", status, out)
		}
	}
	if status, _, out = s.send(t, http.MethodGet, "/v1/agents", s.host, s.read, ""); status != http.StatusForbidden || out["code"] != "forbidden" {
		t.Errorf("agents.list by an agent: %d %v", status, out)
	}
	if status, _, out = s.send(t, http.MethodGet, "/v1/people", s.other, s.read, ""); status != http.StatusUnauthorized {
		t.Errorf("on another workspace's host: %d %v", status, out)
	}

	runAs[agent.UpdatedAgent](t, s, "agent.set_policy", agent.SetPolicyInput{AgentID: s.agentID, Command: "people.list", Policy: "deny"})
	if status, _, out = s.send(t, http.MethodGet, "/v1/people", s.host, s.read, ""); status != http.StatusForbidden || out["code"] != "agent_policy_denied" {
		t.Errorf("a denied query: %d %v", status, out)
	}
	runAs[agent.UpdatedAgent](t, s, "agent.set_policy", agent.SetPolicyInput{AgentID: s.agentID, Command: "deal.delete", Policy: "auto"})
	if status, out = s.command(t, s.write, "deal.delete", `{"dealId":"`+uuid.NewString()+`"}`); status != http.StatusNotFound {
		t.Errorf("deal.delete once the policy allows it: %d %v", status, out)
	}

	runAs[agent.UpdatedAgent](t, s, "agent.deactivate", agent.AgentInput{AgentID: s.agentID})
	if status, out = s.command(t, s.write, "person.create", `{"name":"Cy"}`); status != http.StatusUnauthorized || out["code"] != "unauthenticated" {
		t.Errorf("a deactivated agent: %d %v", status, out)
	}
	if len(s.f.logs.Records()) != 0 {
		t.Errorf("logged %v", s.f.logs.Records())
	}
	_, _, body := s.send(t, http.MethodGet, "/v1/people", s.host, s.write, "")
	if body["code"] != "unauthenticated" {
		t.Errorf("the deactivated agent read: %v", body)
	}
	for _, r := range s.f.logs.Records() {
		if strings.Contains(fmt.Sprint(r), s.write) {
			t.Errorf("the token reached a log line: %v", r)
		}
	}
}

// One agent may run 30 commands at once and 120 a minute, whichever of its tokens it uses, and read
// apart from that; over it, 429 too_many_attempts with Retry-After, quietly (docs/SPEC.md R-3.13.6).
func TestAgentRateLimits(t *testing.T) {
	s := newAgentServer(t)
	second := runAs[agent.CreatedAgentToken](t, s, "agent_token.create", agent.CreateTokenInput{
		AgentID: s.agentID, Name: "RW 2", Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeWrite},
	}).Secret
	for i := range agent.CommandBurst {
		token := s.write
		if i%2 == 1 {
			token = second
		}
		// A token refused for its scope verifies as no one: it uses none of the agent's commands.
		if status, out := s.command(t, s.read, "agent.create", `{"name":"x","allLines":true}`); status != http.StatusForbidden || out["code"] != "insufficient_scope" {
			t.Fatalf("read-only %d: %d %v", i, status, out)
		}
		if status, out := s.command(t, token, "agent.create", `{"name":"x","allLines":true}`); status != http.StatusForbidden || out["code"] != "forbidden" {
			t.Fatalf("command %d: %d %v", i, status, out)
		}
	}
	status, hdr, out := s.send(t, http.MethodPost, "/v1/commands/agent.create", s.host, s.write, `{"name":"x","allLines":true}`)
	if status != http.StatusTooManyRequests || out["code"] != "too_many_attempts" || hdr.Get("Retry-After") != "1" {
		t.Errorf("over the burst: %d %v %v", status, hdr.Get("Retry-After"), out)
	}
	if status, _, out = s.send(t, http.MethodGet, "/v1/business-lines", s.host, s.write, ""); status != http.StatusOK {
		t.Errorf("a read while commands are limited: %d %v", status, out)
	}
	s.advance(time.Second)
	if status, out = s.command(t, s.write, "agent.create", `{"name":"x","allLines":true}`); status != http.StatusForbidden {
		t.Errorf("a second later: %d %v", status, out)
	}
	// Reads have their own, larger rate (R-3.13.6): once it has filled again, ReadBurst reads across
	// the agent's tokens succeed, and the next one is 429 until it refills.
	s.advance(time.Minute)
	for i := range agent.ReadBurst {
		token := []string{s.write, second, s.read}[i%3]
		if status, _, out = s.send(t, http.MethodGet, "/v1/business-lines", s.host, token, ""); status != http.StatusOK {
			t.Fatalf("read %d: %d %v", i, status, out)
		}
	}
	status, hdr, out = s.send(t, http.MethodGet, "/v1/business-lines", s.host, s.read, "")
	if status != http.StatusTooManyRequests || out["code"] != "too_many_attempts" || hdr.Get("Retry-After") == "" {
		t.Errorf("over the read burst: %d %q %v", status, hdr.Get("Retry-After"), out)
	}
	s.advance(time.Second)
	if status, _, out = s.send(t, http.MethodGet, "/v1/business-lines", s.host, s.write, ""); status != http.StatusOK {
		t.Errorf("a read a second later: %d %v", status, out)
	}
	if len(s.f.logs.Records()) != 0 {
		t.Errorf("logged %v", s.f.logs.Records())
	}
}

// Every command's and query's 401 and 403 name what an agent's token gets: the deactivated agent's
// 401, and the 403s agent_policy_denied and (commands) insufficient_scope, as the server returns them;
// every data command an agent may propose answers a proposal with 202 (docs/SPEC.md §5.3, R-3.12.4;
// not outreach_draft.mark_sent, people only, R-3.11.6).
func TestOpenAPINamesTheAgentRefusals(t *testing.T) {
	raw, err := OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]struct {
			Permission string                `yaml:"x-permission"`
			Security   []map[string][]string `yaml:"security"`
			Responses  map[string]struct {
				Description string `yaml:"description"`
			} `yaml:"responses"`
		} `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	takesBearer := func(sec []map[string][]string) bool {
		return slices.ContainsFunc(sec, func(s map[string][]string) bool { _, ok := s[httpapi.SecurityBearer]; return ok })
	}
	commandCodes := []string{command.ErrAgentPolicyDenied.Code, agent.ErrInsufficientScope.Code}
	registry := Commands(nil)
	commands, queries := 0, 0
	for path, ops := range doc.Paths {
		var codes []string
		var op string
		switch {
		case strings.HasPrefix(path, httpapi.CommandPathPrefix):
			op, codes = "post", commandCodes
		case strings.HasPrefix(path, httpapi.QueryPathPrefix):
			op, codes = "get", []string{command.ErrAgentPolicyDenied.Code}
		default:
			continue
		}
		res, ok := ops[op]
		if !ok || !takesBearer(res.Security) {
			continue
		}
		if op == "post" {
			commands++
		} else {
			queries++
		}
		// A command only people run is no Proposal: docs/SPEC.md R-3.11.6 says an agent's
		// outreach_draft.mark_sent is 403 forbidden, so it offers no 202 (command.Proposable).
		proposable := res.Permission == string(command.PermData)
		if c, found := registry.Lookup(strings.TrimPrefix(path, httpapi.CommandPathPrefix)); op == "post" && found {
			proposable = command.Proposable(c)
		}
		if _, accepted := res.Responses["202"]; op == "post" && accepted != proposable {
			t.Errorf("%s %s (permission %s): a 202 %v, want one for the data commands an agent may propose only", op, path, res.Permission, accepted)
		}
		if d := res.Responses["401"].Description; !strings.Contains(d, "deactivated agent") {
			t.Errorf("%s %s: 401 %q does not name the deactivated agent", op, path, d)
		}
		for _, code := range codes {
			if d := res.Responses["403"].Description; !strings.Contains(d, code) {
				t.Errorf("%s %s: 403 %q does not name %s", op, path, d, code)
			}
		}
	}
	if commands == 0 || queries == 0 {
		t.Errorf("%d commands and %d queries in the contract", commands, queries)
	}
}
