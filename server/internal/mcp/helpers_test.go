package mcp_test

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/chaordic-io/crm/server/internal/agent"
	"github.com/chaordic-io/crm/server/internal/app"
	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/mcp"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/telemetry"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// env is crmd as it serves (app.MountCRM) with two workspaces; the first has the agent Triage with a
// read-and-write token and a read-only one.
type env struct {
	url, host, other string
	ws               uuid.UUID
	layer            *command.Layer
	system           *command.Actor
	agentID          uuid.UUID
	write, read      string
	logs             *testutil.Logs
	spans            *tracetest.SpanRecorder
	metrics          *sdkmetric.ManualReader
}

func newEnv(t *testing.T, opts ...app.Option) *env {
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

	spans := tracetest.NewSpanRecorder()
	tp := telemetry.NewTracerProvider(sdktrace.WithSpanProcessor(spans))
	t.Cleanup(func() { _ = tp.Shutdown(t.Context()) })
	tel, err := telemetry.Setup(t.Context(), "", "test")
	if err != nil {
		t.Fatal(err)
	}
	metrics := sdkmetric.NewManualReader()
	tel.TracerProvider, tel.MeterProvider = tp, sdkmetric.NewMeterProvider(sdkmetric.WithReader(metrics))
	_, logs := testutil.CaptureLogs(t)
	cfg := testutil.Config(t, nil)
	server := app.New(&cfg, slog.New(telemetry.WithTraceIDs(logs.Handler())), tel)
	layer := server.MountCRM(st, svc, append([]app.Option{app.WithStore(st)}, opts...)...)
	srv := httptest.NewServer(server.Handler())
	t.Cleanup(srv.Close)

	e := &env{
		url: srv.URL, host: a.Workspace.Slug + ".crm.test", other: b.Workspace.Slug + ".crm.test", ws: a.Workspace.ID,
		layer: layer, system: &command.Actor{Kind: command.ActorSystem, Workspace: a.Workspace.ID},
		logs: logs, spans: spans, metrics: metrics,
	}
	ag := run[agent.Agent](t, e, "agent.create", agent.CreateAgentInput{Name: "Triage", AllLines: true})
	e.agentID = ag.ID
	e.write = run[agent.CreatedAgentToken](t, e, "agent_token.create", agent.CreateTokenInput{AgentID: ag.ID, Name: "RW", Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeWrite}}).Secret
	e.read = run[agent.CreatedAgentToken](t, e, "agent_token.create", agent.CreateTokenInput{AgentID: ag.ID, Name: "RO", Scopes: []agent.Scope{agent.ScopeRead}}).Secret
	return e
}

// run runs a command as crmd itself in the first workspace.
func run[Out any](t *testing.T, e *env, name string, in any) Out {
	t.Helper()
	res, err := e.layer.Run(t.Context(), e.system, name, in, command.Options{})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	out, ok := res.Output.(Out)
	if !ok {
		t.Fatalf("%s: output %T", name, res.Output)
	}
	return out
}

// setPolicy sets the agent's policy for a command or query (or "default").
func (e *env) setPolicy(t *testing.T, name, policy string) {
	t.Helper()
	run[agent.UpdatedAgent](t, e, "agent.set_policy", agent.SetPolicyInput{AgentID: e.agentID, Command: name, Policy: policy})
}

// bearer sends every request to the host with the token.
type bearer struct{ host, token string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Host = b.host
	if b.token != "" {
		r.Header.Set("Authorization", "Bearer "+b.token)
	}
	return http.DefaultTransport.RoundTrip(r)
}

// client is an MCP client of the SDK connected to the host's /mcp with the token.
func (e *env) client(t *testing.T, host, token string) *sdk.ClientSession {
	t.Helper()
	c := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := c.Connect(t.Context(), &sdk.StreamableClientTransport{
		Endpoint: e.url + mcp.Path, HTTPClient: &http.Client{Transport: bearer{host, token}}, DisableStandaloneSSE: true, MaxRetries: -1,
	}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// names is the tools' names.
func names(tools []*sdk.Tool) map[string]*sdk.Tool {
	out := map[string]*sdk.Tool{}
	for _, tool := range tools {
		out[tool.Name] = tool
	}
	return out
}

// listTools is the session's tools/list, by name.
func listTools(t *testing.T, cs *sdk.ClientSession) map[string]*sdk.Tool {
	t.Helper()
	res, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	return names(res.Tools)
}

// call calls the tool with the arguments, failing the test on a protocol error.
func call(t *testing.T, cs *sdk.ClientSession, tool string, args any) *sdk.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(t.Context(), &sdk.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	return res
}

// data is the JSON a result's text carries after the notice, decoded: what an agent reads.
func data(t *testing.T, res *sdk.CallToolResult) map[string]any {
	t.Helper()
	if len(res.Content) != 1 {
		t.Fatalf("%d contents", len(res.Content))
	}
	text, ok := res.Content[0].(*sdk.TextContent)
	if !ok {
		t.Fatalf("content %T", res.Content[0])
	}
	body, ok := strings.CutPrefix(text.Text, mcp.Notice+"\n```json\n")
	body, closed := strings.CutSuffix(body, "\n```")
	if !ok || !closed {
		t.Fatalf("the text is not the notice and fenced JSON: %q", text.Text)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("the fenced JSON: %v: %q", err, body)
	}
	return out
}

// structured is the result's structured content as plain JSON values.
func structured(t *testing.T, res *sdk.CallToolResult) map[string]any {
	t.Helper()
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// agentCalls are the counts of crm_agent_calls_total by tool/outcome.
func (e *env) agentCalls(t *testing.T) map[string]int64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := e.metrics.Collect(t.Context(), &rm); err != nil {
		t.Fatal(err)
	}
	out := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			sum, ok := m.Data.(metricdata.Sum[int64])
			if m.Name != "crm_agent_calls_total" || !ok {
				continue
			}
			for _, p := range sum.DataPoints {
				tool, _ := p.Attributes.Value("tool_or_command")
				outcome, _ := p.Attributes.Value("outcome")
				out[tool.AsString()+"/"+outcome.AsString()] += p.Value
			}
		}
	}
	return out
}
