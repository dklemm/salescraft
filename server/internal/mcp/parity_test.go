package mcp_test

import (
	"encoding/json"
	"log/slog"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"go.yaml.in/yaml/v3"

	"github.com/chaordic-io/crm/server/internal/app"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/mcp"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// committed is the API contract as committed (`make gen` writes it).
func committed(t *testing.T) []byte {
	t.Helper()
	spec, err := os.ReadFile("../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

// catalogue is the MCP server of crmd's commands and queries with the schemas of spec.
func catalogue(t *testing.T, spec []byte) *mcp.Server {
	t.Helper()
	_, logs := testutil.CaptureLogs(t)
	srv, err := mcp.New(&mcp.Config{Registry: app.Commands(nil), Queries: app.Queries(nil, nil), OpenAPI: spec, Logger: slog.New(logs.Handler())})
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

// Every command and query of the API contract is an MCP tool, or excluded with its reason: what REST
// offers, MCP offers (E11; docs/SPEC.md R-3.13.11, §0 "checked by a parity test"). The tools' schemas
// are the contract's.
func TestParityWithTheContract(t *testing.T) {
	spec := committed(t)
	var doc struct {
		Paths map[string]map[string]struct {
			OperationID string `yaml:"operationId"`
		} `yaml:"paths"`
	}
	if err := yaml.Unmarshal(spec, &doc); err != nil {
		t.Fatal(err)
	}
	operations := map[string]bool{}
	for _, methods := range doc.Paths {
		for _, op := range methods {
			operations[op.OperationID] = true
		}
	}
	srv := catalogue(t, spec)
	tools := map[string]*mcp.Tool{}
	for _, tool := range srv.Tools() {
		tools[tool.Operation] = tool
	}
	excluded := mcp.Excluded(app.Commands(nil))
	for op := range operations {
		_, isTool := tools[op]
		reason, isExcluded := excluded[op]
		switch {
		case isTool && isExcluded:
			t.Errorf("%s is a tool and excluded (%s)", op, reason)
		case !isTool && !isExcluded:
			t.Errorf("%s reaches REST but not MCP, and is not excluded", op)
		case isExcluded && reason == "":
			t.Errorf("%s is excluded without a reason", op)
		}
	}
	for op := range excluded {
		if !operations[op] {
			t.Errorf("the exclusion of %s names no operation of the contract", op)
		}
	}
	for op := range tools {
		if !operations[op] {
			t.Errorf("the tool of %s is no operation of the contract", op)
		}
	}

	// The tools crmd builds from its live registry have exactly the schemas of the committed contract,
	// read from the JSON document crmd builds them from (httpapi.SpecJSON) and from the YAML one.
	for name, spec := range map[string]func(*command.Registry, ...httpapi.Query) ([]byte, error){"json": httpapi.SpecJSON, "yaml": httpapi.Spec} {
		live, err := spec(app.Commands(nil), app.Queries(nil, nil)...)
		if err != nil {
			t.Fatal(err)
		}
		fromLive := catalogue(t, live).Tools()
		if len(fromLive) != len(tools) {
			t.Fatalf("%s: %d tools from the live registry, %d from the contract", name, len(fromLive), len(tools))
		}
		for _, tool := range fromLive {
			c := tools[tool.Operation]
			if c == nil || !sameJSON(t, tool.SDK.InputSchema, c.SDK.InputSchema) || !sameJSON(t, tool.SDK.OutputSchema, c.SDK.OutputSchema) {
				t.Errorf("%s: %s: the schemas differ from the contract's", name, tool.Operation)
			}
		}
	}
}

// A command tool's input is the command's body schema with its headers as arguments, a query tool's
// its parameters, each as the contract gives them.
func TestSchemasAreTheContracts(t *testing.T) {
	spec := committed(t)
	var doc map[string]any
	if err := yaml.Unmarshal(spec, &doc); err != nil {
		t.Fatal(err)
	}
	schemas := asMap(t, asMap(t, doc["components"])["schemas"])
	byOp := map[string]*mcp.Tool{}
	for _, tool := range catalogue(t, spec).Tools() {
		byOp[tool.Operation] = tool
	}

	move := asMap(t, byOp["deal.move"].SDK.InputSchema)
	props := asMap(t, move["properties"])
	want := asMap(t, asMap(t, schemas["MoveDealInput"])["properties"])
	for _, extra := range []string{mcp.ArgRationale, mcp.ArgIdempotencyKey, mcp.ArgIfMatch} {
		if props[extra] == nil {
			t.Errorf("deal_move takes no %s", extra)
		}
		delete(props, extra)
	}
	if !sameJSON(t, props, want) || move["additionalProperties"] != false {
		t.Errorf("deal_move's input: %v, the contract's %v", props, want)
	}
	if defs, _ := move["$defs"].(map[string]any); defs["MoveDealInput"] != nil {
		t.Errorf("deal_move's $defs: %v", slices.Sorted(maps.Keys(defs)))
	}

	list := asMap(t, byOp["deals.list"].SDK.InputSchema)
	params := asMap(t, list["properties"])
	if params["tag"] == nil || asMap(t, params["tag"])["type"] != "array" || params["limit"] == nil || len(params) != 12 {
		t.Errorf("deals_list's arguments: %v", slices.Sorted(maps.Keys(params)))
	}
	get := asMap(t, byOp["deals.get"].SDK.InputSchema)
	if !sameJSON(t, get["required"], []any{"id"}) {
		t.Errorf("deals_get requires %v", get["required"])
	}

	out := asMap(t, byOp["deal.move"].SDK.OutputSchema)
	anyOf, _ := out["anyOf"].([]any)
	if out["type"] != "object" || len(anyOf) != 2 || asMap(t, anyOf[0])["$ref"] != "#/$defs/UpdatedDeal" {
		t.Errorf("deal_move's output: %v", out)
	}
	// The same schema, its references to the contract's components made references to the tool's $defs.
	contract, err := json.Marshal(schemas["UpdatedDeal"])
	if err != nil {
		t.Fatal(err)
	}
	var local any
	if err := json.Unmarshal([]byte(strings.ReplaceAll(string(contract), "#/components/schemas/", "#/$defs/")), &local); err != nil {
		t.Fatal(err)
	}
	if !sameJSON(t, asMap(t, out["$defs"])["UpdatedDeal"], local) {
		t.Error("deal_move's answer is not the contract's UpdatedDeal")
	}
}

// The agent denylist of §2 is exactly the set of tools no agent's tool list can show, whatever its
// policy and line access: an agent allowed every command and query by its policy sees all others.
func TestDenylistIsWhatNoAgentSees(t *testing.T) {
	srv := catalogue(t, committed(t))
	never := map[command.Permission]bool{ // the "never" column of docs/SPEC.md §2 that tools may need
		command.PermBilling: true, command.PermMembers: true, command.PermAgents: true, command.PermSettings: true,
		command.PermOutreachRules: true, command.PermOutreachOverride: true, command.PermReview: true,
	}
	overrides := map[string]command.Policy{}
	for name := range command.PolicyTable() {
		overrides[name] = command.PolicyAuto
	}
	agent := &command.Actor{
		Kind: command.ActorAgent, ID: uuid.New(), Workspace: uuid.New(), Role: command.RoleMember,
		Lines: command.OnlyLines(uuid.New()), Policy: command.AgentPolicyFrom("Everything", overrides),
	}
	shown := names(srv.ToolsFor(agent))
	defaults := names(srv.ToolsFor(&command.Actor{Kind: command.ActorAgent, ID: uuid.New(), Workspace: uuid.New(), Role: command.RoleMember, Lines: command.AllLines()}))
	for _, tool := range srv.Tools() {
		if hidden := shown[tool.SDK.Name] == nil; hidden != never[tool.Permission] {
			t.Errorf("%s (permission %s): hidden from every agent %v", tool.SDK.Name, tool.Permission, hidden)
		}
		denied := tool.Category != "" && tool.Category.Default() == command.PolicyDeny
		if hidden := defaults[tool.SDK.Name] == nil; hidden != (never[tool.Permission] || denied) {
			t.Errorf("%s: hidden from an agent with the defaults %v", tool.SDK.Name, hidden)
		}
	}
}

func asMap(t *testing.T, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("%T is no object", v)
	}
	return m
}

// sameJSON reports whether a and b encode the same JSON value.
func sameJSON(t *testing.T, a, b any) bool {
	t.Helper()
	norm := func(v any) any {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var out any
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	return reflect.DeepEqual(norm(a), norm(b))
}
