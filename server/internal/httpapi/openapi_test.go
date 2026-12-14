package httpapi_test

import (
	"bytes"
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
)

// committedSpec is api/openapi.yaml, from the repository root.
var committedSpec = filepath.Join("..", "..", "..", "api", "openapi.yaml")

// document is the part of an OpenAPI document the tests read.
type document struct {
	OpenAPI string `yaml:"openapi"`
	Paths   map[string]map[string]struct {
		OperationID string `yaml:"operationId"`
		Summary     string `yaml:"summary"`
		Permission  string `yaml:"x-permission"`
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
	if len(doc.Paths) != len(reg.All()) {
		t.Errorf("%d paths for %d commands", len(doc.Paths), len(reg.All()))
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

// The routes Mount serves are exactly the operations of the spec.
func TestMountedRoutesMatchTheSpec(t *testing.T) {
	reg := testRegistry()
	r := chi.NewRouter()
	httpapi.Mount(r, command.NewLayer(nil, reg), httpapi.Unauthenticated, nil)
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

// The committed api/openapi.yaml is the one generated from the server's commands: `make gen`
// regenerates it.
func TestCommittedSpecIsCurrent(t *testing.T) {
	want, err := httpapi.Spec(app.Commands())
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
