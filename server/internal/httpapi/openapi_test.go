package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"go.yaml.in/yaml/v3"

	"github.com/chaordic-io/crm/server/internal/app"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/oidc"
)

// committedSpec is api/openapi.yaml, from the repository root.
var committedSpec = filepath.Join("..", "..", "..", "api", "openapi.yaml")

// document is the part of an OpenAPI document the tests read.
type document struct {
	OpenAPI string `yaml:"openapi"`
	Paths   map[string]map[string]struct {
		OperationID string `yaml:"operationId"`
		Summary     string `yaml:"summary"`
		Description string `yaml:"description"`
		Permission  string `yaml:"x-permission"`
		Parameters  []struct {
			Name     string         `yaml:"name"`
			In       string         `yaml:"in"`
			Required bool           `yaml:"required"`
			Schema   map[string]any `yaml:"schema"`
		} `yaml:"parameters"`
		RequestBody struct {
			Required bool `yaml:"required"`
			Content  map[string]struct {
				Schema struct {
					Ref string `yaml:"$ref"`
				} `yaml:"schema"`
			} `yaml:"content"`
		} `yaml:"requestBody"`
		Responses map[string]struct {
			Description string `yaml:"description"`
			Content     map[string]struct {
				Schema struct {
					Ref string `yaml:"$ref"`
				} `yaml:"schema"`
			} `yaml:"content"`
		} `yaml:"responses"`
	} `yaml:"paths"`
	Components struct {
		Schemas map[string]struct {
			Properties map[string]struct {
				Type   any    `yaml:"type"`
				Format string `yaml:"format"`
			} `yaml:"properties"`
			Required []string `yaml:"required"`
		} `yaml:"schemas"`
	} `yaml:"components"`
}

func parseSpec(t *testing.T, data []byte) document {
	t.Helper()
	var doc document
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("the generated spec is not YAML: %v", err)
	}
	return doc
}

// schemaName is the component a $ref names.
func schemaName(ref string) string { return strings.TrimPrefix(ref, "#/components/schemas/") }

// Every registered command appears in the generated spec as POST /v1/commands/<name>, with its input
// and output schemas, its permission, and a problem+json body for its errors.
func TestEveryRegisteredCommandIsInTheSpec(t *testing.T) {
	reg := testRegistry()
	data, err := httpapi.Spec(reg)
	if err != nil {
		t.Fatal(err)
	}
	doc := parseSpec(t, data)
	if doc.OpenAPI != "3.1.0" {
		t.Errorf("openapi %q", doc.OpenAPI)
	}
	commands := 0
	for path := range doc.Paths {
		if strings.HasPrefix(path, httpapi.CommandPathPrefix) {
			commands++
		}
	}
	if commands != len(reg.All()) {
		t.Errorf("%d command paths for %d commands", commands, len(reg.All()))
	}
	for _, c := range reg.All() {
		info := c.Info()
		op, ok := doc.Paths[httpapi.CommandPathPrefix+info.Name]["post"]
		if !ok {
			t.Errorf("%s: no POST %s%s", info.Name, httpapi.CommandPathPrefix, info.Name)
			continue
		}
		if op.OperationID != info.Name || op.Summary != info.Summary || op.Permission != string(info.Permission) || !op.RequestBody.Required {
			t.Errorf("%s: operation %+v", info.Name, op)
		}
		in := schemaName(op.RequestBody.Content["application/json"].Schema.Ref)
		out := schemaName(op.Responses["200"].Content["application/json"].Schema.Ref)
		assertSchemaHasFields(t, doc, in, c.InputType())
		assertSchemaHasFields(t, doc, out, c.OutputType())
		for _, status := range []string{"400", "401", "403", "404", "409", "413", "415", "422", "500"} {
			if _, ok := op.Responses[status].Content[httpapi.ProblemContentType]; !ok {
				t.Errorf("%s: response %s is not problem+json", info.Name, status)
			}
		}
		// The descriptions follow docs/SPEC.md §5.3: a bad Idempotency-Key is 422, only a bad If-Match 400.
		if d := op.Responses["400"].Description; !strings.Contains(d, "If-Match") || strings.Contains(d, "a bad header") {
			t.Errorf("%s: 400 description %q", info.Name, d)
		}
		if d := op.Responses["422"].Description; !strings.Contains(d, "invalid_idempotency_key") || !strings.Contains(d, "invalid_input") {
			t.Errorf("%s: 422 description %q", info.Name, d)
		}
	}
	// A uuid.UUID is a string in UUID format.
	if p := doc.Components.Schemas["CounterInput"].Properties["line"]; p.Type != "string" || p.Format != "uuid" {
		t.Errorf("uuid field = %+v", p)
	}
}

// assertSchemaHasFields checks that the component describes every JSON field of the Go type.
func assertSchemaHasFields(t *testing.T, doc document, name string, typ reflect.Type) {
	t.Helper()
	schema, ok := doc.Components.Schemas[name]
	if !ok {
		t.Errorf("no component %q for %s", name, typ)
		return
	}
	for f := range typ.Fields() {
		field := strings.Split(f.Tag.Get("json"), ",")[0]
		if _, ok := schema.Properties[field]; !ok {
			t.Errorf("component %s lacks field %s of %s", name, field, typ)
		}
	}
}

// The routes Mount, MountAuth and MountClientErrors serve are exactly the operations of the spec.
func TestMountedRoutesMatchTheSpec(t *testing.T) {
	reg := testRegistry()
	r := chi.NewRouter()
	httpapi.Mount(r, command.NewLayer(nil, reg), httpapi.Unauthenticated, nil)
	httpapi.MountAuth(r, nil, nil, nil)
	httpapi.MountClientErrors(r, nil, nil)
	var routes []string
	err := chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		routes = append(routes, method+" "+route)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	data, err := httpapi.Spec(reg)
	if err != nil {
		t.Fatal(err)
	}
	var ops []string
	for path, methods := range parseSpec(t, data).Paths {
		for method := range methods {
			ops = append(ops, strings.ToUpper(method)+" "+path)
		}
	}
	sort.Strings(routes)
	sort.Strings(ops)
	if strings.Join(routes, "\n") != strings.Join(ops, "\n") {
		t.Errorf("routes:\n%s\nspec operations:\n%s", strings.Join(routes, "\n"), strings.Join(ops, "\n"))
	}
}

// The committed api/openapi.yaml is the one generated from the server's commands and queries: `make
// gen` regenerates it.
func TestCommittedSpecIsCurrent(t *testing.T) {
	want, err := app.OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(committedSpec) //nolint:gosec // a fixed path in the repository
	if err != nil {
		t.Fatalf("read the committed spec: %v (run make gen)", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s is stale: run make gen", committedSpec)
	}
}

// The sign-in endpoints are in the spec under /v1/auth, with their success status, the session cookie
// they set, and problem+json for their errors.
func TestAuthRoutesAreInTheSpec(t *testing.T) {
	data, err := httpapi.Spec(command.MustRegistry())
	if err != nil {
		t.Fatal(err)
	}
	doc := parseSpec(t, data)
	for _, tt := range []struct{ method, path, id, ok string }{
		{"post", "login", "auth.login", "200"},
		{"post", "logout", "auth.logout", "204"},
		{"get", "me", "auth.me", "200"},
		{"post", "invites/accept", "auth.accept_invite", "200"},
		{"post", "password-reset/request", "auth.request_password_reset", "202"},
		{"post", "password-reset/confirm", "auth.set_password", "200"},
	} {
		op, ok := doc.Paths[httpapi.AuthPathPrefix+tt.path][tt.method]
		if !ok || op.OperationID != tt.id {
			t.Errorf("%s %s: %+v", tt.method, tt.path, op)
			continue
		}
		if _, ok := op.Responses[tt.ok]; !ok {
			t.Errorf("%s: no %s response", tt.id, tt.ok)
		}
		if tt.ok == "200" && schemaName(op.Responses["200"].Content["application/json"].Schema.Ref) != "Me" {
			t.Errorf("%s: 200 is not Me", tt.id)
		}
		for status, r := range op.Responses {
			if status[0] != '2' {
				if _, ok := r.Content[httpapi.ProblemContentType]; !ok {
					t.Errorf("%s: %s is not problem+json", tt.id, status)
				}
			}
		}
	}
}

// R-4.5.27, R-4.5.34: the callback's description lists every code a refused sign-in sends the browser
// to the sign-in page with, so a client built from the contract has a message for each.
// Regression: oidc_blocked was missing.
func TestOIDCCallbackListsEveryRefusal(t *testing.T) {
	data, err := httpapi.Spec(command.MustRegistry())
	if err != nil {
		t.Fatal(err)
	}
	op := parseSpec(t, data).Paths[httpapi.AuthPathPrefix+"oidc/callback"]["get"]
	for _, code := range []string{
		oidc.ReasonNotAllowed, oidc.ReasonBlocked, oidc.ReasonFailed, oidc.ReasonUnavailable,
		oidc.ReasonPasswordMode, "too_many_attempts", oidc.ReasonIdentityTaken, oidc.ReasonAlreadyLinked,
	} {
		if !strings.Contains(op.Description, code) {
			t.Errorf("the callback's description leaves out %s: %q", code, op.Description)
		}
	}
}

// childInput's If-Match carries its parent's version; reorderInput's carries none.
type (
	childInput   struct{}
	reorderInput struct{}
)

func (childInput) VersionOf() string   { return "parent" }
func (reorderInput) VersionOf() string { return command.NoVersion }

// If-Match names the record whose version it carries when the input says (command.VersionOwner), and
// a command that checks no version (NoVersion) is offered no If-Match at all.
func TestIfMatchParameterFollowsTheCommand(t *testing.T) {
	reg := command.MustRegistry(
		command.Define(command.Info{Name: "thing.plain", Permission: command.PermData, Summary: "Plain"},
			func(context.Context, command.Tx, *command.Actor, emptyInput) (emptyOutput, []command.EntityRef, error) {
				return emptyOutput{}, nil, nil
			}),
		command.Define(command.Info{Name: "thing.child", Permission: command.PermData, Summary: "Child"},
			func(context.Context, command.Tx, *command.Actor, childInput) (emptyOutput, []command.EntityRef, error) {
				return emptyOutput{}, nil, nil
			}),
		command.Define(command.Info{Name: "thing.reorder", Permission: command.PermData, Summary: "Reorder"},
			func(context.Context, command.Tx, *command.Actor, reorderInput) (emptyOutput, []command.EntityRef, error) {
				return emptyOutput{}, nil, nil
			}),
	)
	data, err := httpapi.Spec(reg)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]struct {
			Parameters []struct {
				Name        string `yaml:"name"`
				Description string `yaml:"description"`
			} `yaml:"parameters"`
		} `yaml:"paths"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	ifMatch := func(name string) (string, bool) {
		for _, p := range doc.Paths[httpapi.CommandPathPrefix+name]["post"].Parameters {
			if p.Name == httpapi.HeaderIfMatch {
				return p.Description, true
			}
		}
		return "", false
	}
	if d, ok := ifMatch("thing.plain"); !ok || !strings.HasPrefix(d, "The version of the record you read") {
		t.Errorf("thing.plain If-Match %q, %v", d, ok)
	}
	if d, ok := ifMatch("thing.child"); !ok || !strings.HasPrefix(d, "The version of the parent you read") {
		t.Errorf("thing.child If-Match %q, %v", d, ok)
	}
	if d, ok := ifMatch("thing.reorder"); ok {
		t.Errorf("thing.reorder offers If-Match %q", d)
	}
}

// R-4.5.34: a block has no version, so membership.unblock offers no If-Match (it would promise a 409 it
// never sends); membership.remove, which checks the membership's version, does.
// Regression: membership.unblock offered If-Match.
func TestUnblockOffersNoIfMatch(t *testing.T) {
	data, err := app.OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	doc := parseSpec(t, data)
	offers := func(name string) bool {
		for _, p := range doc.Paths[httpapi.CommandPathPrefix+name]["post"].Parameters {
			if p.Name == httpapi.HeaderIfMatch {
				return true
			}
		}
		return false
	}
	if offers("membership.unblock") {
		t.Error("membership.unblock offers If-Match")
	}
	if !offers("membership.remove") {
		t.Error("membership.remove offers no If-Match")
	}
}

// SpecJSON is Spec's document, as JSON: what the MCP tools are built from at start is the contract.
func TestSpecJSONIsSpec(t *testing.T) {
	reg, queries := app.Commands(nil), app.Queries(nil, nil)
	asYAML, err := httpapi.Spec(reg, queries...)
	if err != nil {
		t.Fatal(err)
	}
	asJSON, err := httpapi.SpecJSON(reg, queries...)
	if err != nil {
		t.Fatal(err)
	}
	var fromYAML, fromJSON any
	if err := yaml.Unmarshal(asYAML, &fromYAML); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(asJSON, &fromJSON); err != nil {
		t.Fatal(err)
	}
	// Both through JSON, so numbers and maps compare alike.
	if a, b := roundTrip(t, fromYAML), roundTrip(t, fromJSON); !reflect.DeepEqual(a, b) {
		t.Error("SpecJSON describes another document than Spec")
	}
}

func roundTrip(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}
