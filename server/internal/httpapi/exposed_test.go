package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

type noInput struct{}

type noOutput struct{}

func definedAs(name string, p command.Permission) command.Command {
	return command.Define(command.Info{Name: name, Permission: p, Summary: name},
		func(context.Context, command.Tx, *command.Actor, noInput) (noOutput, []command.EntityRef, error) {
			return noOutput{}, nil, nil
		})
}

type registryRunner struct{ reg *command.Registry }

func (r registryRunner) Registry() *command.Registry { return r.reg }

func (registryRunner) Run(context.Context, *command.Actor, string, any, command.Options) (command.Result, error) {
	return command.Result{}, command.ErrForbidden
}

// Commands that need the permission ingest run from the ingest endpoint only, and operator commands
// from crmd admin only: REST has no route for them and the contract does not list them (docs/SPEC.md
// §2). Every other command is exposed.
func TestOnlyExposedCommandsHaveRoutes(t *testing.T) {
	reg := command.MustRegistry(
		definedAs("thing.record", command.PermIngest),
		definedAs("thing.create_workspace", command.PermOperator),
		definedAs("thing.update", command.PermData),
	)
	for _, c := range reg.All() {
		want := c.Info().Name == "thing.update"
		if httpapi.Exposed(c) != want {
			t.Errorf("Exposed(%s) = %v", c.Info().Name, !want)
		}
	}

	data, err := httpapi.Spec(reg)
	if err != nil {
		t.Fatal(err)
	}
	doc := parseSpec(t, data)
	for path := range doc.Paths {
		if strings.Contains(path, "thing.record") || strings.Contains(path, "thing.create_workspace") {
			t.Errorf("the contract lists %s", path)
		}
	}
	if _, ok := doc.Paths[httpapi.CommandPathPrefix+"thing.update"]; !ok {
		t.Error("the contract lacks thing.update")
	}

	logger, _ := testutil.CaptureLogs(t)
	r := chi.NewRouter()
	httpapi.Mount(r, registryRunner{reg}, httpapi.Unauthenticated, logger)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	for name, want := range map[string]int{"thing.record": 404, "thing.create_workspace": 404, "thing.update": 401} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+httpapi.CommandPathPrefix+name, strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("POST %s: %d, want %d", name, resp.StatusCode, want)
		}
	}
}

// SpecWith adds the operations of endpoints outside the command and query routes.
func TestSpecWithDescribers(t *testing.T) {
	data, err := httpapi.SpecWith(command.MustRegistry(), nil, func(api huma.API) {
		api.OpenAPI().AddOperation(&huma.Operation{
			OperationID: "extra.op", Method: http.MethodPost, Path: "/extra/v1/op",
			Responses: map[string]*huma.Response{
				"401": httpapi.ProblemResponse(api.OpenAPI().Components.Schemas)("No."),
				"422": httpapi.ValidationResponse(api.OpenAPI().Components.Schemas, "Invalid."),
			},
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	doc := parseSpec(t, data)
	op, ok := doc.Paths["/extra/v1/op"]["post"]
	if !ok || op.OperationID != "extra.op" {
		t.Fatalf("the extra operation is missing: %v", doc.Paths["/extra/v1/op"])
	}
	if ref := op.Responses["422"].Content[httpapi.ProblemContentType].Schema.Ref; !strings.HasSuffix(ref, "ValidationProblem") {
		t.Errorf("422 body %q", ref)
	}
	if ref := op.Responses["401"].Content[httpapi.ProblemContentType].Schema.Ref; !strings.HasSuffix(ref, "/Problem") {
		t.Errorf("401 body %q", ref)
	}
}
