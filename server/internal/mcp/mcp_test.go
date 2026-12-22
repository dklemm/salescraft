package mcp_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/chaordic-io/crm/server/internal/agent"
	"github.com/chaordic-io/crm/server/internal/app"

	"github.com/chaordic-io/crm/server/internal/capture"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/mcp"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// An agent's tools/list shows only the tools it could run (docs/SPEC.md R-3.13.11; docs/assumptions/
// agents.md#a11): not those of the agent denylist of §2, nor those its policy denies, and it follows a
// change of policy from the next request.
func TestToolListPerAgent(t *testing.T) {
	e := newEnv(t)
	tools := listTools(t, e.client(t, e.host, e.write))
	for _, name := range []string{"deals_list", "deal_move", "person_create", "note_create", "query", "analysis_schema", "history"} {
		if tools[name] == nil {
			t.Errorf("%s is not listed", name)
		}
	}
	// The denylist (settings, members, agents, review, outreach rules and overrides) and a deny default.
	for _, name := range []string{"business_line_create", "invite_create", "agent_create", "agents_list", "proposal_approve", "outreach_verify_country", "ingest_keys_list", "deal_delete"} {
		if tools[name] != nil {
			t.Errorf("%s is listed", name)
		}
	}
	// People's own commands are no tools at all.
	for _, name := range []string{"session_create", "user_set_locale", "outreach_draft_mark_sent"} {
		if tools[name] != nil {
			t.Errorf("%s is listed", name)
		}
	}
	if q := tools["deals_list"]; !q.Annotations.ReadOnlyHint || q.Title != "List the deals" {
		t.Errorf("deals_list: %+v", q.Annotations)
	}
	if c := tools["deal_move"]; c.Annotations.ReadOnlyHint || c.Annotations.DestructiveHint == nil || *c.Annotations.DestructiveHint {
		t.Errorf("deal_move: %+v", c.Annotations)
	}
	if !strings.Contains(tools["deal_move"].Description, "Policy category move (default propose)") {
		t.Errorf("deal_move's description: %q", tools["deal_move"].Description)
	}

	e.setPolicy(t, "deals.list", "deny")
	e.setPolicy(t, "deal.delete", "auto")
	tools = listTools(t, e.client(t, e.host, e.write))
	if tools["deals_list"] != nil {
		t.Error("deals_list is listed though the policy denies it")
	}
	if d := tools["deal_delete"]; d == nil || d.Annotations.DestructiveHint == nil || !*d.Annotations.DestructiveHint {
		t.Errorf("deal_delete with policy auto: %v", d)
	}
}

// A call of each kind goes through REST's handling for the agent (R-3.13.11): a query, an auto command,
// a proposed command, one the policy denies and one the outreach rules deny; every result is marked as
// data, and its structured content matches the tool's output schema.
func TestCallKinds(t *testing.T) {
	e := newEnv(t)
	line := run[workspace.BusinessLine](t, e, "business_line.create", workspace.CreateBusinessLineInput{Name: "Consulting"}).ID
	cs := e.client(t, e.host, e.write)
	tools := listTools(t, cs)

	res := call(t, cs, "business_lines_list", map[string]any{})
	if lines, _ := structured(t, res)["businessLines"].([]any); res.IsError || len(lines) != 1 {
		t.Fatalf("business_lines_list: %v", res.StructuredContent)
	}
	if got := data(t, res); got["businessLines"] == nil {
		t.Errorf("the text's data: %v", got)
	}
	conforms(t, tools["business_lines_list"], res)

	res = call(t, cs, "person_create", map[string]any{"name": "Jonas", "country": "DE", "idempotencyKey": "jonas-1"})
	person := structured(t, res)
	if by, _ := person["createdBy"].(map[string]any); res.IsError || by["kind"] != "agent" || by["id"] != e.agentID.String() {
		t.Fatalf("person_create: %v", person)
	}
	conforms(t, tools["person_create"], res)
	again := call(t, cs, "person_create", map[string]any{"name": "Jonas", "country": "DE", "idempotencyKey": "jonas-1"})
	if again.IsError || again.Meta["idempotentReplayed"] != true || structured(t, again)["id"] != person["id"] {
		t.Errorf("the retry under the same key: %v %v", again.Meta, again.StructuredContent)
	}
	other := run[contact.PersonCreated](t, e, "person.create", contact.CreatePersonInput{Name: "Jonas M."}).ID

	res = call(t, cs, "person_merge", map[string]any{"survivorId": person["id"], "mergedId": other, "rationale": "The same Jonas, twice"})
	proposed := structured(t, res)
	proposal, _ := proposed["proposal"].(map[string]any)
	if res.IsError || proposed["status"] != mcp.StatusPendingApproval || proposal["command"] != "person.merge" || proposal["rationale"] != "The same Jonas, twice" {
		t.Fatalf("person_merge: %v", proposed)
	}
	conforms(t, tools["person_merge"], res)

	e.setPolicy(t, "note.create", "deny")
	res = call(t, cs, "note_create", map[string]any{"body": "Hello", "personId": person["id"]})
	if p := data(t, res); !res.IsError || res.StructuredContent != nil || p["code"] != "agent_policy_denied" ||
		p["detail"] != "note.create is denied for agent Triage (policy)" || p["traceId"] == nil {
		t.Errorf("note_create denied: %v", p)
	}

	res = call(t, cs, "touch_log", map[string]any{"businessLineId": line, "channel": "email", "personId": person["id"], "summary": "Hello"})
	if p := data(t, res); !res.IsError || p["code"] != "outreach_denied" || p["rule"] != "DACH-cold-email" ||
		p["detail"] != "denied: cold email to DE (rule DACH-cold-email)" || p["country"] != "DE" || p["overridable"] != true {
		t.Errorf("touch_log to DE: %v", p)
	}

	calls := e.agentCalls(t)
	if calls["person.create/ok"] != 2 || calls["person.merge/proposed"] != 1 || calls["note.create/refused"] != 1 || calls["touch.log/refused"] != 1 {
		t.Errorf("crm_agent_calls_total = %v", calls)
	}
	var spanNames []string
	for _, s := range e.spans.Ended() {
		spanNames = append(spanNames, s.Name())
	}
	for _, want := range []string{"mcp tools/list", "mcp tools/call", "mcp tool person_create", "command person.create"} {
		if !strings.Contains(strings.Join(spanNames, "|"), want) {
			t.Errorf("no span %q in %v", want, spanNames)
		}
	}
	// Below each tool's span is its REST request's, with the route and status; below a command's, the
	// command's (R-3.13.11 Observability).
	byName := map[string][]sdktrace.ReadOnlySpan{}
	for _, s := range e.spans.Ended() {
		byName[s.Name()] = append(byName[s.Name()], s)
	}
	below := func(child, parent string) sdktrace.ReadOnlySpan {
		for _, c := range byName[child] {
			for _, p := range byName[parent] {
				if c.Parent().SpanID() == p.SpanContext().SpanID() {
					return c
				}
			}
		}
		t.Errorf("no span %q below %q in %v", child, parent, spanNames)
		return nil
	}
	for tool, route := range map[string]string{"business_lines_list": "GET /v1/business-lines", "person_create": "POST /v1/commands/person.create"} {
		rest := below(route, "mcp tool "+tool)
		if rest == nil {
			continue
		}
		attrs := map[string]string{}
		for _, kv := range rest.Attributes() {
			attrs[string(kv.Key)] = kv.Value.String()
		}
		if attrs["http.response.status_code"] != "200" || attrs["http.route"] == "" {
			t.Errorf("%s: %v", route, attrs)
		}
	}
	below("command person.create", "POST /v1/commands/person.create")
}

// conforms fails the test when the result's structured content breaks the tool's output schema.
func conforms(t *testing.T, tool *sdk.Tool, res *sdk.CallToolResult) {
	t.Helper()
	raw, err := json.Marshal(tool.OutputSchema)
	if err != nil {
		t.Fatal(err)
	}
	var schema jsonschema.Schema
	if err = json.Unmarshal(raw, &schema); err != nil {
		t.Fatalf("%s's output schema: %v", tool.Name, err)
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		t.Fatalf("%s's output schema: %v", tool.Name, err)
	}
	if err := resolved.Validate(structured(t, res)); err != nil {
		t.Errorf("%s's result breaks its output schema: %v", tool.Name, err)
	}
}

// Arguments that break the tool's schema are 422 invalid_input with every reason at the argument (or at
// the arguments, for one missing), as REST answers, whether the tool refuses them itself or REST does.
func TestInvalidArguments(t *testing.T) {
	e := newEnv(t)
	cs := e.client(t, e.host, e.write)
	for _, c := range []struct {
		tool     string
		args     map[string]any
		location string
	}{
		{"person_create", map[string]any{}, "arguments: expected required property name"},
		{"person_create", map[string]any{"name": "Ada", "extra": 1}, "arguments.extra"},
		{"person_create", map[string]any{"name": "Ada", "idempotencyKey": 3}, "arguments.idempotencyKey"},
		{"deals_list", map[string]any{"colour": "red"}, "arguments.colour"},
		{"deals_list", map[string]any{"limit": 0}, "arguments.limit"},
		{"deals_list", map[string]any{"tag": map[string]any{"a": 1}}, "arguments.tag"},
		{"deals_get", map[string]any{}, "arguments.id"},
		{"deals_get", map[string]any{"id": "not-a-uuid"}, "arguments.id"},
	} {
		res := call(t, cs, c.tool, c.args)
		p := data(t, res)
		errs, _ := p["errors"].([]any)
		var locations []string
		for _, fe := range errs {
			m, _ := fe.(map[string]any)
			loc, _ := m["location"].(string)
			msg, _ := m["message"].(string)
			locations = append(locations, loc+": "+msg)
		}
		if !res.IsError || p["code"] != "invalid_input" || p["status"] != 422.0 || !strings.Contains(strings.Join(locations, " "), c.location) {
			t.Errorf("%s %v: %v", c.tool, c.args, p)
		}
	}
	// A record the agent may not see is REST's 404, quietly.
	res := call(t, cs, "deals_get", map[string]any{"id": uuid.NewString()})
	if p := data(t, res); !res.IsError || p["code"] != "deal_not_found" {
		t.Errorf("deals_get of no deal: %v", p)
	}
}

// Only an agent's API token of the workspace opens /mcp; anything else is 401 problem+json with
// WWW-Authenticate, which since agents/10 points to the protected resource metadata (docs/SPEC.md
// R-3.13.11, R-3.13.15; it was a bare "Bearer" before OAuth was built): error="invalid_token" when a
// token was sent. A read-only token lists tools and reads, but runs no command.
func TestAuthentication(t *testing.T) {
	e := newEnv(t)
	line := run[workspace.BusinessLine](t, e, "business_line.create", workspace.CreateBusinessLineInput{Name: "Consulting"}).ID
	captureToken := run[capture.CreatedCaptureToken](t, e, "capture_token.create", capture.CreateCaptureTokenInput{Name: "Form", BusinessLineID: line}).Secret
	initialize := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`
	for name, c := range map[string]struct{ host, token string }{
		"no token":                       {e.host, ""},
		"a malformed token":              {e.host, "crm_at_x"},
		"a capture token":                {e.host, captureToken},
		"the token on another workspace": {e.other, e.write},
	} {
		resp := post(t, e.url+mcp.Path, c.host, c.token, initialize)
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		want := `Bearer resource_metadata="https://` + c.host + `/.well-known/oauth-protected-resource/mcp", scope="crm:read crm:write"`
		if c.token != "" {
			want = `Bearer error="invalid_token", ` + strings.TrimPrefix(want, "Bearer ")
		}
		if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("WWW-Authenticate") != want ||
			resp.Header.Get("Content-Type") != "application/problem+json" || !strings.Contains(string(body), `"code":"unauthenticated"`) {
			t.Errorf("%s: %d %v %s", name, resp.StatusCode, resp.Header, body)
		}
	}

	cs := e.client(t, e.host, e.read)
	if tools := listTools(t, cs); tools["deals_list"] == nil {
		t.Error("the read-only token lists no deals_list")
	}
	if res := call(t, cs, "deals_list", map[string]any{}); res.IsError {
		t.Errorf("deals_list with a read-only token: %v", data(t, res))
	}
	if res := call(t, cs, "person_create", map[string]any{"name": "Ada"}); !res.IsError || data(t, res)["code"] != "insufficient_scope" {
		t.Errorf("person_create with a read-only token: %v", data(t, res))
	}
}

func post(t *testing.T, url, host, token, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = host
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

// /mcp answers what is no JSON-RPC request as problem+json with a code and the trace id, like every
// HTTP error of the API: a GET is 405 method_not_allowed (R-3.13.11).
func TestGetIsProblem(t *testing.T) {
	e := newEnv(t)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, e.url+mcp.Path, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = e.host
	req.Header.Set("Authorization", "Bearer "+e.write)
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var p map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&p); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusMethodNotAllowed || resp.Header.Get("Content-Type") != "application/problem+json" ||
		resp.Header.Get("Allow") != "POST" || p["code"] != "method_not_allowed" || p["status"] != 405.0 || p["traceId"] == nil {
		t.Errorf("GET /mcp: %d %v %v", resp.StatusCode, resp.Header, p)
	}
}

// Each MCP request counts against a bucket of its own per agent at the reads' rate: up to ReadBurst at
// once, then 429 too_many_attempts with Retry-After (R-3.13.11; docs/assumptions/agents.md#a68). The
// clock stands still, so the bucket does not refill during the test.
func TestRateBucket(t *testing.T) {
	now := time.Now()
	e := newEnv(t, app.WithClock(func() time.Time { return now }))
	ping := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	for i := range agent.ReadBurst {
		resp := post(t, e.url+mcp.Path, e.host, e.read, ping)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("request %d of the burst: %d", i+1, resp.StatusCode)
		}
	}
	resp := post(t, e.url+mcp.Path, e.host, e.read, ping)
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") == "" ||
		resp.Header.Get("Content-Type") != "application/problem+json" || !strings.Contains(string(body), `"code":"too_many_attempts"`) {
		t.Errorf("over the burst: %d %v %s", resp.StatusCode, resp.Header, body)
	}
	// The bucket is MCP's own: the agent's queries over REST still run.
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, e.url+"/v1/business-lines", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = e.host
	req.Header.Set("Authorization", "Bearer "+e.read)
	rest, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = rest.Body.Close()
	if rest.StatusCode != http.StatusOK {
		t.Errorf("a REST query after MCP's bucket ran out: %d", rest.StatusCode)
	}
}

// Without the query tool (CRM_QUERY_TOOL=off; docs/SPEC.md R-3.13.10;
// docs/decisions/2026-12-20-the-query-tool-can-be-switched-off-for-a-postgres-without-a-.md): no tool
// query and no route for it, while the other analysis tools stay.
func TestWithoutTheQueryTool(t *testing.T) {
	e := newEnv(t, app.WithoutQueryTool())
	tools := listTools(t, e.client(t, e.host, e.write))
	if tools["query"] != nil {
		t.Error("query is listed")
	}
	for _, name := range []string{"analysis_schema", "history", "stale_records", "deals_list"} {
		if tools[name] == nil {
			t.Errorf("%s is not listed", name)
		}
	}
	get := func(path string) int {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, e.url+path, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = e.host
		req.Header.Set("Authorization", "Bearer "+e.write)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	if code := get("/v1/analysis/query?sql=SELECT+1"); code != http.StatusNotFound {
		t.Errorf("GET /v1/analysis/query = %d, want 404", code)
	}
	if code := get("/v1/analysis/schema"); code != http.StatusOK {
		t.Errorf("GET /v1/analysis/schema = %d, want 200", code)
	}
}
