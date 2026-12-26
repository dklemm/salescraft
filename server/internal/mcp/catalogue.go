package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.yaml.in/yaml/v3"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
)

// Kind is what a tool runs: a command or a query.
type Kind string

// The kinds of tool.
const (
	KindCommand Kind = "command"
	KindQuery   Kind = "query"
)

// The arguments a command tool takes besides its input: the twins of the REST headers
// (docs/SPEC.md R-3.13.11).
const (
	ArgRationale      = "rationale"
	ArgIdempotencyKey = "idempotencyKey"
	ArgIfMatch        = "ifMatch"
)

// StatusPendingApproval is the status of a command an agent's policy turned into a Proposal.
const StatusPendingApproval = "pending_approval"

// Tool is one tool of the catalogue: a command or a query of the API, by its operation.
type Tool struct {
	// Operation is the command's or query's name, the operation id in api/openapi.yaml.
	Operation string
	Kind      Kind
	// Permission is the row of docs/SPEC.md §2 it needs ("" for a query every member may read).
	Permission command.Permission
	// Category is its row of the policy table (R-3.13.1), for a data command or a query.
	Category command.Category
	// SDK is the tool as tools/list shows it.
	SDK *sdk.Tool

	method, path string
	// params are a query's parameters by name: "path" or "query".
	params map[string]string
	// rationale and ifMatch say whether the command takes those arguments (its CRM-Rationale and
	// If-Match headers).
	rationale, ifMatch bool
}

// toolName is a command's or query's tool name: its dots as underscores (deal.move: deal_move).
func toolName(operation string) string { return strings.ReplaceAll(operation, ".", "_") }

// validName is what a tool name of ours looks like.
var validName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,127}$`)

// The operations of the API that are no tool, besides the commands excludedCommand leaves out: each
// with its reason (docs/SPEC.md R-3.13.11).
var excludedOperations = map[string]string{
	"auth.login":                  "sign-in: people only (§2, permission account)",
	"auth.logout":                 "sign-out: people only (§2, permission account)",
	"auth.me":                     "the signed-in person's session: people only (§2, permission account)",
	"auth.accept_invite":          "accepting an invite: people only (§2, permission account)",
	"auth.set_password":           "setting a password: people only (§2, permission account)",
	"auth.request_password_reset": "a password reset: people only (§2, permission account)",
	"auth.methods":                "how to sign in: people only (§2, permission account)",
	"auth.oidc_start":             "signing in with the workspace's provider: people only (§2, permission account)",
	"auth.oidc_callback":          "the provider's redirect back to the browser: people only (§2, permission account)",
	"client_errors.report":        "the web app's own failure reports, not a CRM action",
	"ingest.events":               "products' signed events (R-3.10.3): no adapter but the ingest endpoint",
}

// excludedCommand is the reason a command of the API is no tool, or "": a person's own account and an
// agent's own credentials are no CRM action, and only a person runs a people-only command.
func excludedCommand(c command.Command) string {
	switch {
	case c.Info().Permission == command.PermAccount:
		return "a person's own account: people only (§2, permission account)"
	case c.Info().Permission == command.PermAgentAuth:
		return "an agent's own credentials, exchanged at the OAuth token endpoint (§2, permission agent_auth)"
	case command.IsPeopleOnly(c):
		return "people only: the CRM and agents send nothing (command.PeopleOnly)"
	}
	return ""
}

// Excluded is every operation of the API's OpenAPI document for reg that is no tool, with its reason:
// what the parity test allows besides the tools.
func Excluded(reg *command.Registry) map[string]string {
	out := maps.Clone(excludedOperations)
	for _, c := range reg.All() {
		if !httpapi.Exposed(c) {
			continue
		}
		if why := excludedCommand(c); why != "" {
			out[c.Info().Name] = why
		}
	}
	return out
}

// document is what the catalogue reads of the OpenAPI document: its operations and its schemas.
type document struct {
	Paths      map[string]map[string]*operation `json:"paths"`
	Components struct {
		Schemas map[string]any `json:"schemas"`
	} `json:"components"`

	byID map[string]*located
}

type operation struct {
	OperationID string      `json:"operationId"`
	Summary     string      `json:"summary"`
	Description string      `json:"description"`
	Parameters  []parameter `json:"parameters"`
	RequestBody *struct {
		Content map[string]struct {
			Schema map[string]any `json:"schema"`
		} `json:"content"`
	} `json:"requestBody"`
	Responses map[string]struct {
		Content map[string]struct {
			Schema map[string]any `json:"schema"`
		} `json:"content"`
	} `json:"responses"`
}

type parameter struct {
	Name        string         `json:"name"`
	In          string         `json:"in"`
	Required    bool           `json:"required"`
	Description string         `json:"description"`
	Schema      map[string]any `json:"schema"`
}

type located struct {
	*operation
	method, path string
}

// parseDocument reads the OpenAPI document (YAML), its schemas as JSON values.
func parseDocument(spec []byte) (*document, error) {
	asJSON := spec
	if !json.Valid(spec) { // YAML (api/openapi.yaml, httpapi.Spec): converted once
		var raw any
		if err := yaml.Unmarshal(spec, &raw); err != nil {
			return nil, fmt.Errorf("mcp: read the OpenAPI document: %w", err)
		}
		var err error
		if asJSON, err = json.Marshal(raw); err != nil {
			return nil, fmt.Errorf("mcp: read the OpenAPI document: %w", err)
		}
	}
	d := &document{}
	if err := json.Unmarshal(asJSON, d); err != nil {
		return nil, fmt.Errorf("mcp: read the OpenAPI document: %w", err)
	}
	d.byID = map[string]*located{}
	for path, methods := range d.Paths {
		for method, op := range methods {
			d.byID[op.OperationID] = &located{operation: op, method: strings.ToUpper(method), path: path}
		}
	}
	return d, nil
}

const (
	componentRef = "#/components/schemas/"
	localRef     = "#/$defs/"
)

// schemas localises the document's schemas into one tool schema: each reference to a component
// becomes one to the tool's own $defs, which holds every component the schema reaches.
type schemas struct {
	doc  *document
	defs map[string]any
}

func (d *document) schemas() *schemas { return &schemas{doc: d, defs: map[string]any{}} }

// localise is a deep copy of v with its component references made local, each component reached
// added to the $defs.
func (s *schemas) localise(v any) (any, error) {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			if ref, ok := e.(string); ok && k == "$ref" {
				local, err := s.ref(ref)
				if err != nil {
					return nil, err
				}
				out[k] = local
				continue
			}
			c, err := s.localise(e)
			if err != nil {
				return nil, err
			}
			out[k] = c
		}
		return out, nil
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			c, err := s.localise(e)
			if err != nil {
				return nil, err
			}
			out[i] = c
		}
		return out, nil
	default:
		return v, nil
	}
}

// ref is the local reference of a component, the component added to the $defs.
func (s *schemas) ref(ref string) (string, error) {
	name, ok := strings.CutPrefix(ref, componentRef)
	if !ok {
		return "", fmt.Errorf("mcp: a reference outside the components: %s", ref)
	}
	if _, done := s.defs[name]; done {
		return localRef + name, nil
	}
	c, ok := s.doc.Components.Schemas[name]
	if !ok {
		return "", fmt.Errorf("mcp: no schema %s", name)
	}
	s.defs[name] = true // reached: a cycle back to it ends here
	local, err := s.localise(c)
	if err != nil {
		return "", err
	}
	s.defs[name] = local
	return localRef + name, nil
}

// object is the component a reference names, localised, as the root of a tool's schema: an object.
func (s *schemas) object(schema map[string]any) (map[string]any, error) {
	ref, _ := schema["$ref"].(string)
	name, ok := strings.CutPrefix(ref, componentRef)
	if !ok {
		return nil, fmt.Errorf("mcp: the schema %v names no component", schema)
	}
	c, ok := s.doc.Components.Schemas[name]
	if !ok {
		return nil, fmt.Errorf("mcp: no schema %s", name)
	}
	local, err := s.localise(c)
	if err != nil {
		return nil, err
	}
	root, ok := local.(map[string]any)
	if !ok || root["type"] != "object" {
		return nil, fmt.Errorf("mcp: the schema %s is no object", name)
	}
	return root, nil
}

// withDefs sets the $defs of a root schema, if it reached any.
func (s *schemas) withDefs(root map[string]any) map[string]any {
	if len(s.defs) > 0 {
		root["$defs"] = s.defs
	}
	return root
}

// properties is the properties of an object schema, made if it has none.
func properties(root map[string]any) map[string]any {
	p, ok := root["properties"].(map[string]any)
	if !ok {
		p = map[string]any{}
		root["properties"] = p
	}
	return p
}

// catalogue builds every tool: one per command of reg that REST exposes and is not excluded, and one
// per query, each with its schemas from the OpenAPI document.
func catalogue(reg *command.Registry, queries []httpapi.Query, spec []byte) ([]*Tool, error) {
	doc, err := parseDocument(spec)
	if err != nil {
		return nil, err
	}
	var tools []*Tool
	for _, c := range reg.All() {
		if !httpapi.Exposed(c) || excludedCommand(c) != "" {
			continue
		}
		t, err := doc.commandTool(c)
		if err != nil {
			return nil, err
		}
		tools = append(tools, t)
	}
	for i := range queries {
		t, err := doc.queryTool(&queries[i])
		if err != nil {
			return nil, err
		}
		tools = append(tools, t)
	}
	seen := map[string]string{}
	for _, t := range tools {
		if !validName.MatchString(t.SDK.Name) {
			return nil, fmt.Errorf("mcp: %s makes the tool name %q", t.Operation, t.SDK.Name)
		}
		if other, taken := seen[t.SDK.Name]; taken {
			return nil, fmt.Errorf("mcp: %s and %s make the same tool name %s", other, t.Operation, t.SDK.Name)
		}
		seen[t.SDK.Name] = t.Operation
	}
	slices.SortFunc(tools, func(a, b *Tool) int { return strings.Compare(a.SDK.Name, b.SDK.Name) })
	return tools, nil
}

func (d *document) operation(id, method string) (*located, error) {
	op, ok := d.byID[id]
	if !ok || op.method != method {
		return nil, fmt.Errorf("mcp: the OpenAPI document has no %s operation %s", method, id)
	}
	return op, nil
}

// commandTool is a command's tool: its input's properties and the arguments of its headers.
func (d *document) commandTool(c command.Command) (*Tool, error) {
	info := c.Info()
	op, err := d.operation(info.Name, http.MethodPost)
	if err != nil {
		return nil, err
	}
	t := &Tool{Operation: info.Name, Kind: KindCommand, Permission: info.Permission, method: op.method, path: op.path}
	if info.Permission == command.PermData {
		t.Category = command.CategoryOf(info.Name)
	}
	for _, p := range op.Parameters {
		switch p.Name {
		case httpapi.HeaderRationale:
			t.rationale = true
		case httpapi.HeaderIfMatch:
			t.ifMatch = true
		}
	}
	if op.RequestBody == nil {
		return nil, fmt.Errorf("mcp: the command %s takes no body", info.Name)
	}
	body, ok := op.RequestBody.Content["application/json"]
	if !ok {
		return nil, fmt.Errorf("mcp: the command %s takes no JSON body", info.Name)
	}
	in := d.schemas()
	root, err := in.object(body.Schema)
	if err != nil {
		return nil, fmt.Errorf("mcp: %s: %w", info.Name, err)
	}
	props := properties(root)
	extras := map[string]any{
		ArgIdempotencyKey: map[string]any{
			"type": "string", "minLength": 1, "maxLength": 255,
			"description": "Retrying with the same key and arguments within 24 hours returns the first result without running the command again.",
		},
	}
	if t.ifMatch {
		extras[ArgIfMatch] = map[string]any{
			"type": "integer", "minimum": 0,
			"description": "The version of the record you read; the command fails with version_conflict if it has changed since.",
		}
	}
	if t.rationale {
		extras[ArgRationale] = map[string]any{
			"type": "string", "maxLength": 2000,
			"description": "Your reason for the command, kept on the Proposal it becomes when your policy needs a person's approval.",
		}
	}
	for name, schema := range extras {
		if _, taken := props[name]; taken {
			return nil, fmt.Errorf("mcp: the input of %s has a field %s, an argument of every command tool", info.Name, name)
		}
		props[name] = schema
	}
	out, err := d.outputSchema(op, command.Proposable(c))
	if err != nil {
		return nil, fmt.Errorf("mcp: %s: %w", info.Name, err)
	}
	t.SDK = &sdk.Tool{
		Name: toolName(info.Name), Title: info.Summary,
		Description:  describe(info.Summary, info.Description, t),
		InputSchema:  in.withDefs(root),
		OutputSchema: out,
		Annotations: &sdk.ToolAnnotations{
			Title: info.Summary, DestructiveHint: new(t.Category == command.CategoryDelete), OpenWorldHint: new(false),
		},
	}
	return t, nil
}

// queryTool is a query's tool: one argument per path and query parameter.
func (d *document) queryTool(q *httpapi.Query) (*Tool, error) {
	op, err := d.operation(q.ID, http.MethodGet)
	if err != nil {
		return nil, err
	}
	t := &Tool{
		Operation: q.ID, Kind: KindQuery, Permission: q.Permission, Category: command.CategoryOf(q.ID),
		method: op.method, path: op.path, params: map[string]string{},
	}
	in := d.schemas()
	props := map[string]any{}
	required := []any{}
	for _, p := range op.Parameters {
		if _, taken := t.params[p.Name]; taken {
			return nil, fmt.Errorf("mcp: the query %s has two parameters %s", q.ID, p.Name)
		}
		t.params[p.Name] = p.In
		s, lerr := in.localise(p.Schema)
		if lerr != nil {
			return nil, fmt.Errorf("mcp: %s: %w", q.ID, lerr)
		}
		schema, _ := s.(map[string]any)
		if _, ok := schema["description"]; !ok && p.Description != "" {
			schema["description"] = p.Description
		}
		props[p.Name] = schema
		if p.Required {
			required = append(required, p.Name)
		}
	}
	root := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		root["required"] = required
	}
	out, err := d.outputSchema(op, false)
	if err != nil {
		return nil, fmt.Errorf("mcp: %s: %w", q.ID, err)
	}
	t.SDK = &sdk.Tool{
		Name: toolName(q.ID), Title: q.Summary,
		Description:  describe(q.Summary, q.Description, t),
		InputSchema:  in.withDefs(root),
		OutputSchema: out,
		Annotations:  &sdk.ToolAnnotations{Title: q.Summary, ReadOnlyHint: true, OpenWorldHint: new(false)},
	}
	return t, nil
}

var errNo200 = errors.New("no JSON answer of status 200")

// outputSchema is the schema of a tool's structured result: the operation's 200 answer, or, for a
// command an agent's policy may turn into a Proposal, either that or the pending Proposal.
func (d *document) outputSchema(op *located, proposable bool) (map[string]any, error) {
	ok200, found := op.Responses["200"].Content["application/json"]
	if !found {
		return nil, errNo200
	}
	out := d.schemas()
	if !proposable {
		root, err := out.object(ok200.Schema)
		if err != nil {
			return nil, err
		}
		return out.withDefs(root), nil
	}
	ref, _ := ok200.Schema["$ref"].(string)
	answer, err := out.ref(ref)
	if err != nil {
		return nil, err
	}
	proposed, err := out.object(map[string]any{"$ref": componentRef + "Proposed"})
	if err != nil {
		return nil, err
	}
	pending := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"proposal": properties(proposed)["proposal"],
			"status":   map[string]any{"type": "string", "enum": []any{StatusPendingApproval}},
		},
		"required":             []any{"proposal", "status"},
		"additionalProperties": false,
		"description":          "The command has not run: your policy needs a person's approval, and it is now this pending Proposal.",
	}
	return out.withDefs(map[string]any{"type": "object", "anyOf": []any{map[string]any{"$ref": answer}, pending}}), nil
}

// describe is a tool's description: the operation's own, and for a data command or a query what the
// autonomy policy does with it by default (R-3.13.1). Only our code writes it, never stored text.
func describe(summary, description string, t *Tool) string {
	text := summary
	if description != "" {
		text += ". " + description
	}
	if t.Category == "" {
		return text
	}
	return fmt.Sprintf("%s\n\nPolicy category %s (default %s): your agent's policy may differ.", text, t.Category, t.Category.Default())
}
