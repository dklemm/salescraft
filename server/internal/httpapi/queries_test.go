package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

type namesOutput struct {
	Names []string `json:"names" nullable:"false"`
}

// testQueries: names answers the actor's role; secrets is for owners only; broken fails.
func testQueries() []httpapi.Query {
	return []httpapi.Query{
		httpapi.DefineQuery(&httpapi.QueryInfo{ID: "names.list", Path: "names", Summary: "List names"},
			func(_ context.Context, a *command.Actor) (namesOutput, error) {
				return namesOutput{Names: []string{string(a.Role)}}, nil
			}),
		httpapi.DefineQuery(&httpapi.QueryInfo{ID: "secrets.list", Path: "secrets", Permission: command.PermMembers, Summary: "List secrets"},
			func(_ context.Context, a *command.Actor) (namesOutput, error) {
				if !command.Allowed(a, command.PermMembers) {
					return namesOutput{}, command.ErrForbidden
				}
				return namesOutput{Names: []string{}}, nil
			}),
		httpapi.DefineQuery(&httpapi.QueryInfo{ID: "broken.list", Path: "broken", Summary: "Fail"},
			func(context.Context, *command.Actor) (namesOutput, error) {
				return namesOutput{}, errors.New("the disk is on fire")
			}),
	}
}

// Queries answer GET /v1/<path> for the authenticated actor as JSON that no cache keeps; refusals are
// their problem, quietly; a failure is 500, logged once.
func TestQueries(t *testing.T) {
	logger, logs := testutil.CaptureLogs(t)
	actors := map[string]command.Actor{
		"owner":  {Kind: command.ActorUser, Role: command.RoleOwner},
		"member": {Kind: command.ActorUser, Role: command.RoleMember},
	}
	authn := func(r *http.Request) (command.Actor, error) {
		a, ok := actors[r.Header.Get(actorHeader)]
		if !ok {
			return command.Actor{}, command.ErrUnauthenticated
		}
		return a, nil
	}
	r := chi.NewRouter()
	httpapi.MountQueries(r, testQueries(), authn, logger)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	get := func(path, actor string) (int, http.Header, map[string]any) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+path, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(actorHeader, actor)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		data, _ := io.ReadAll(resp.Body)
		var body map[string]any
		_ = json.Unmarshal(data, &body) // an empty body leaves it nil
		return resp.StatusCode, resp.Header, body
	}

	status, hdr, body := get("/v1/names", "member")
	if names, _ := body["names"].([]any); status != http.StatusOK || len(names) != 1 || names[0] != "member" {
		t.Errorf("names: %d %v", status, body)
	}
	if hdr.Get("Cache-Control") != "no-store" || hdr.Get("Content-Type") != "application/json" {
		t.Errorf("headers %v", hdr)
	}
	if status, _, body := get("/v1/names", ""); status != http.StatusUnauthorized || body["code"] != "unauthenticated" {
		t.Errorf("anonymous: %d %v", status, body)
	}
	if status, _, body := get("/v1/secrets", "member"); status != http.StatusForbidden || body["code"] != "forbidden" {
		t.Errorf("member reads secrets: %d %v", status, body)
	}
	if status, _, body := get("/v1/secrets", "owner"); status != http.StatusOK || body["names"] == nil {
		t.Errorf("owner reads secrets: %d %v", status, body)
	}
	logs.ExpectError("query failed")
	if status, _, body := get("/v1/broken", "owner"); status != http.StatusInternalServerError || body["code"] != "internal" {
		t.Errorf("broken: %d %v", status, body)
	}
}

// Every query is in the spec as GET /v1/<path>, with its answer's schema and its permission when it
// names one; the mounted routes are exactly the spec's operations.
func TestQueriesAreInTheSpec(t *testing.T) {
	data, err := httpapi.Spec(command.MustRegistry(), testQueries()...)
	if err != nil {
		t.Fatal(err)
	}
	doc := parseSpec(t, data)
	for _, q := range testQueries() {
		op, ok := doc.Paths[httpapi.QueryPathPrefix+q.Path]["get"]
		if !ok {
			t.Errorf("%s: no GET", q.ID)
			continue
		}
		if op.OperationID != q.ID || op.Summary != q.Summary || op.Permission != string(q.Permission) {
			t.Errorf("%s: operation %+v", q.ID, op)
		}
		assertSchemaHasFields(t, doc, schemaName(op.Responses["200"].Content["application/json"].Schema.Ref), reflect.TypeFor[namesOutput]())
		for _, status := range []string{"401", "403", "404", "500"} {
			if _, ok := op.Responses[status].Content[httpapi.ProblemContentType]; !ok {
				t.Errorf("%s: response %s is not problem+json", q.ID, status)
			}
		}
	}
	r := chi.NewRouter()
	httpapi.MountQueries(r, testQueries(), httpapi.Unauthenticated, nil)
	n := 0
	_ = chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if _, ok := doc.Paths[route][map[string]string{http.MethodGet: "get"}[method]]; !ok {
			t.Errorf("route %s %s is not in the spec", method, route)
		}
		n++
		return nil
	})
	if n != len(testQueries()) {
		t.Errorf("%d routes for %d queries", n, len(testQueries()))
	}
}
