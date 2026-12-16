package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chaordic-io/crm/server/internal/agent"
	"github.com/chaordic-io/crm/server/internal/app"
	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/config"
	"github.com/chaordic-io/crm/server/internal/mcp"
	"github.com/chaordic-io/crm/server/internal/proposal"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// agentAdapter runs a command as the agent's token through one of the adapters crmd mounts, answering
// the error code it refused it with ("" when it did not) and whether it became a Proposal.
type agentAdapter func(t *testing.T, addr, host, token, name string, input map[string]any) (code string, proposed bool)

// The adapters crmd serves agents' commands through (docs/SPEC.md R-3.13.2, R-3.12.4, R-3.13.11): add
// one here when crmd mounts it.
var agentAdapters = map[string]agentAdapter{"REST": restCommand, "MCP": mcpCommand}

// Every adapter crmd serve mounts runs agents' commands through the layer with the agents' autonomy
// policy (app.NewLayer, agents/13): a command the agent's policy denies is refused with 403
// agent_policy_denied, and one it proposes becomes a Proposal and does not run, over REST and MCP alike.
func TestServeAppliesTheAgentPolicyOnEveryAdapter(t *testing.T) {
	d := testutil.NewDB(t)
	env := testutil.TestEnv()
	env[config.EnvDatabaseURL] = d.AppURL
	env[config.EnvDatabaseOwner] = d.OwnerURL
	st := store.New(d.App)
	svc := auth.New(&auth.Config{Store: st, Origins: auth.Origins{BaseDomain: env[config.EnvBaseDomain]}, SessionKey: make([]byte, 32)})
	ws, err := workspace.Create(t.Context(), st, svc, workspace.CreateInput{Slug: testutil.WorkspaceSlug(), Name: "Acme", OwnerEmail: "olive@example.com", OwnerName: "Olive"})
	if err != nil {
		t.Fatal(err)
	}
	host := ws.Workspace.Slug + "." + env[config.EnvBaseDomain]
	// The test sets the agent up as crmd itself would, on a layer of its own.
	layer := app.NewLayer(st, app.Commands(nil))
	system := &command.Actor{Kind: command.ActorSystem, Workspace: ws.Workspace.ID}
	runSystem := func(name string, in any) any {
		t.Helper()
		res, runErr := layer.Run(t.Context(), system, name, in, command.Options{})
		if runErr != nil {
			t.Fatalf("%s: %v", name, runErr)
		}
		return res.Output
	}
	ag, _ := runSystem("agent.create", agent.CreateAgentInput{Name: "Triage", AllLines: true}).(agent.Agent)
	token, _ := runSystem("agent_token.create", agent.CreateTokenInput{AgentID: ag.ID, Name: "RW", Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeWrite}}).(agent.CreatedAgentToken)
	setPolicy := func(policy string) {
		runSystem("agent.set_policy", agent.SetPolicyInput{AgentID: ag.ID, Command: "person.create", Policy: policy})
	}

	s := startServe(t, env)
	for name, adapter := range agentAdapters {
		setPolicy("deny")
		if code, proposed := adapter(t, s.addr, host, token.Secret, "person.create", map[string]any{"name": "Jonas " + name}); code != command.ErrAgentPolicyDenied.Code || proposed {
			t.Errorf("%s: a denied command answered %q (proposed %v), want %s", name, code, proposed, command.ErrAgentPolicyDenied.Code)
		}
		setPolicy("propose")
		if code, proposed := adapter(t, s.addr, host, token.Secret, "person.create", map[string]any{"name": "Jonas " + name}); code != "" || !proposed {
			t.Errorf("%s: a proposed command answered %q (proposed %v), want a Proposal", name, code, proposed)
		}
	}
	page, err := proposal.NewReader(st, nil).Proposals(t.Context(), system, &proposal.Filter{Command: "person.create"}, nil, 10)
	if err != nil || len(page.Proposals) != len(agentAdapters) {
		t.Errorf("%d proposals, want one per adapter (%d): %v", len(page.Proposals), len(agentAdapters), err)
	}
	setPolicy("auto")
	people := restQuery(t, s.addr, host, token.Secret, "/v1/people")
	if list, _ := people["people"].([]any); len(list) != 0 {
		t.Errorf("a proposed or denied command ran: people %v", people)
	}

	s.stop()
	if code := <-s.done; code != 0 {
		t.Errorf("exit code %d; stderr %s", code, s.stderr.String())
	}
	for _, l := range lines(t, s.stdout.String()) {
		if l.Level == "ERROR" {
			t.Errorf("unexpected error log: %+v", l)
		}
	}
}

// restCommand is POST /v1/commands/<name> with the agent's token.
func restCommand(t *testing.T, addr, host, token, name string, input map[string]any) (code string, proposed bool) {
	t.Helper()
	body, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	status, out := restRequest(t, http.MethodPost, addr, host, token, "/v1/commands/"+name, string(body))
	if status == http.StatusAccepted {
		_, ok := out["proposal"].(map[string]any)
		return "", ok
	}
	c, _ := out["code"].(string)
	return c, false
}

// restQuery is GET path with the agent's token, failing the test unless it answers 200.
func restQuery(t *testing.T, addr, host, token, path string) map[string]any {
	t.Helper()
	status, out := restRequest(t, http.MethodGet, addr, host, token, path, "")
	if status != http.StatusOK {
		t.Fatalf("GET %s: %d %v", path, status, out)
	}
	return out
}

func restRequest(t *testing.T, method, addr, host, token, path, body string) (status int, answer map[string]any) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, "http://"+addr+path, strings.NewReader(body))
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
	_ = json.NewDecoder(resp.Body).Decode(&out) // a body that is no JSON leaves the answer empty
	return resp.StatusCode, out
}

// bearerTransport sends every request to the host with the agent's token.
type bearerTransport struct{ host, token string }

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Host = b.host
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

// mcpCommand calls the command's tool at /mcp with the agent's token, as an MCP client of the SDK.
func mcpCommand(t *testing.T, addr, host, token, name string, input map[string]any) (code string, proposed bool) {
	t.Helper()
	c := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := c.Connect(t.Context(), &sdk.StreamableClientTransport{
		Endpoint: "http://" + addr + mcp.Path, HTTPClient: &http.Client{Transport: bearerTransport{host, token}}, DisableStandaloneSSE: true, MaxRetries: -1,
	}, nil)
	if err != nil {
		t.Fatalf("connect to MCP: %v", err)
	}
	defer func() { _ = cs.Close() }()
	res, err := cs.CallTool(t.Context(), &sdk.CallToolParams{Name: strings.ReplaceAll(name, ".", "_"), Arguments: input})
	if err != nil {
		t.Fatalf("call %s: %v", name, err)
	}
	if !res.IsError {
		raw, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		var answer struct {
			Status   string          `json:"status"`
			Proposal json.RawMessage `json:"proposal"`
		}
		_ = json.Unmarshal(raw, &answer) // an answer that is no proposal leaves it empty
		return "", answer.Status == mcp.StatusPendingApproval && len(answer.Proposal) > 0
	}
	if len(res.Content) != 1 {
		t.Fatalf("%s: %d contents", name, len(res.Content))
	}
	text, ok := res.Content[0].(*sdk.TextContent)
	if !ok {
		t.Fatalf("%s: content %T", name, res.Content[0])
	}
	body, _ := strings.CutPrefix(text.Text, mcp.Notice+"\n```json\n")
	body, _ = strings.CutSuffix(body, "\n```")
	var problem struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal([]byte(body), &problem); err != nil {
		t.Fatalf("%s: the refusal %q: %v", name, text.Text, err)
	}
	return problem.Code, false
}
