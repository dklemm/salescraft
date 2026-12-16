package httpapi_test

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

type namesOutput struct {
	Names []string `json:"names" nullable:"false"`
}

// testQueries: names answers the actor's role; secrets is for owners only; broken fails.
func testQueries() []httpapi.Query {
	return []httpapi.Query{
		httpapi.DefineQuery(&httpapi.QueryInfo{ID: "names.list", Path: "names", Summary: "List names"},
			func(_ context.Context, a *command.Actor, _ httpapi.NoInput) (namesOutput, error) {
				return namesOutput{Names: []string{string(a.Role)}}, nil
			}),
		httpapi.DefineQuery(&httpapi.QueryInfo{ID: "secrets.list", Path: "secrets", Permission: command.PermMembers, Summary: "List secrets"},
			func(_ context.Context, a *command.Actor, _ httpapi.NoInput) (namesOutput, error) {
				if !command.Allowed(a, command.PermMembers) {
					return namesOutput{}, command.ErrForbidden
				}
				return namesOutput{Names: []string{}}, nil
			}),
		httpapi.DefineQuery(&httpapi.QueryInfo{ID: "broken.list", Path: "broken", Summary: "Fail"},
			func(context.Context, *command.Actor, httpapi.NoInput) (namesOutput, error) {
				return namesOutput{}, errors.New("the disk is on fire")
			}),
	}
}

// queryEnv serves queries for the actors owner and member; any other actor is unauthenticated.
type queryEnv struct {
	srv  *httptest.Server
	logs *testutil.Logs
}

func newQueryEnv(t *testing.T, queries []httpapi.Query) queryEnv {
	t.Helper()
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
	httpapi.MountQueries(r, queries, authn, logger)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return queryEnv{srv: srv, logs: logs}
}

// get reads path (with its query string) as actor, decoding the body into a map.
func (e queryEnv) get(t *testing.T, path, actor string) (status int, hdr http.Header, body map[string]any) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, e.srv.URL+path, http.NoBody)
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
	_ = json.Unmarshal(data, &body) // an empty body leaves it nil
	return resp.StatusCode, resp.Header, body
}

// Queries answer GET /v1/<path> for the authenticated actor as JSON that no cache keeps; refusals are
// their problem, quietly; a failure is 500, logged once.
func TestQueries(t *testing.T) {
	e := newQueryEnv(t, testQueries())
	status, hdr, body := e.get(t, "/v1/names", "member")
	if names, _ := body["names"].([]any); status != http.StatusOK || len(names) != 1 || names[0] != "member" {
		t.Errorf("names: %d %v", status, body)
	}
	if hdr.Get("Cache-Control") != "no-store" || hdr.Get("Content-Type") != "application/json" {
		t.Errorf("headers %v", hdr)
	}
	if status, _, body := e.get(t, "/v1/names", ""); status != http.StatusUnauthorized || body["code"] != "unauthenticated" {
		t.Errorf("anonymous: %d %v", status, body)
	}
	if status, _, body := e.get(t, "/v1/secrets", "member"); status != http.StatusForbidden || body["code"] != "forbidden" {
		t.Errorf("member reads secrets: %d %v", status, body)
	}
	if status, _, body := e.get(t, "/v1/secrets", "owner"); status != http.StatusOK || body["names"] == nil {
		t.Errorf("owner reads secrets: %d %v", status, body)
	}
	e.logs.ExpectError("query failed")
	if status, _, body := e.get(t, "/v1/broken", "owner"); status != http.StatusInternalServerError || body["code"] != "internal" {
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
		if len(op.Parameters) != 0 || op.Responses["422"].Description != "" {
			t.Errorf("%s: a query without input has parameters %+v or a 422", q.ID, op.Parameters)
		}
	}
	assertRoutesAreTheSpec(t, testQueries(), doc)
}

// assertRoutesAreTheSpec checks that the mounted routes are exactly the spec's GET operations.
func assertRoutesAreTheSpec(t *testing.T, queries []httpapi.Query, doc document) {
	t.Helper()
	r := chi.NewRouter()
	httpapi.MountQueries(r, queries, httpapi.Unauthenticated, nil)
	n := 0
	_ = chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if _, ok := doc.Paths[route][map[string]string{http.MethodGet: "get"}[method]]; !ok {
			t.Errorf("route %s %s is not in the spec", method, route)
		}
		n++
		return nil
	})
	if n != len(queries) {
		t.Errorf("%d routes for %d queries", n, len(queries))
	}
}

// thing is a record of the test queries with typed inputs.
type thing struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// thingsInput is a list query's input: paging, a search text, filters of every supported kind.
type thingsInput struct {
	httpapi.Page
	Q       string        `query:"q" maxLength:"10" doc:"Search text"`
	Owner   uuid.UUID     `query:"owner" doc:"Only this owner's"`
	Status  string        `query:"status" enum:"open,won,lost" default:"open"`
	Tags    []string      `query:"tag" maxItems:"3"`
	Deleted bool          `query:"deleted"`
	Units   money.Decimal `query:"units"`
	Min     int32         `query:"min" minimum:"0"`
}

type thingsOutput struct {
	Things []thing        `json:"things" nullable:"false"`
	Echo   echoedSettings `json:"echo"`
	httpapi.NextPage
}

// echoedSettings is the input as the query received it, so the tests can see the decoding.
type echoedSettings struct {
	Q       string        `json:"q"`
	Owner   uuid.UUID     `json:"owner"`
	Status  string        `json:"status"`
	Tags    []string      `json:"tags" nullable:"false"`
	Deleted bool          `json:"deleted"`
	Units   money.Decimal `json:"units"`
	Min     int32         `json:"min"`
	Limit   int           `json:"limit"`
}

type thingInput struct {
	ID uuid.UUID `path:"id" doc:"The thing's id"`
}

// findInput has a required query parameter; its reader refuses the name "reject" by a rule of its own.
type findInput struct {
	Name string `query:"name" required:"true" doc:"The name to find"`
}

// thingKey is where a listing of things by name resumes.
type thingKey struct {
	Name string    `json:"n"`
	ID   uuid.UUID `json:"i"`
}

// paramQueries list and read things from all, ordered by name then id, with keyset paging.
func paramQueries(all []thing) []httpapi.Query {
	return []httpapi.Query{
		httpapi.DefineQuery(&httpapi.QueryInfo{ID: "things.list", Path: "things", Tag: "thing", Summary: "List things"},
			func(_ context.Context, _ *command.Actor, in thingsInput) (thingsOutput, error) {
				after, ok, err := httpapi.DecodeCursor[thingKey](in.Cursor)
				if err != nil {
					return thingsOutput{}, err
				}
				rows := pageAfter(all, after, ok, in.Limit+1)
				items, next, err := httpapi.Paginate(rows, in.Limit, func(t thing) thingKey { return thingKey{t.Name, t.ID} })
				return thingsOutput{Things: items, NextPage: next, Echo: echoedSettings{
					Q: in.Q, Owner: in.Owner, Status: in.Status, Tags: in.Tags, Deleted: in.Deleted, Units: in.Units, Min: in.Min, Limit: in.Limit,
				}}, err
			}),
		httpapi.DefineQuery(&httpapi.QueryInfo{ID: "things.get", Path: "things/{id}", Tag: "thing", Summary: "Read a thing"},
			func(_ context.Context, _ *command.Actor, in thingInput) (thing, error) {
				for _, t := range all {
					if t.ID == in.ID {
						return t, nil
					}
				}
				return thing{}, command.NotFound("thing_not_found", "no such thing")
			}),
		httpapi.DefineQuery(&httpapi.QueryInfo{
			ID: "things.find", Path: "thing-by-name", Tag: "thing", Summary: "Find a thing by name",
			Errors: map[string]string{"404": "Also thing_not_found for a name no thing has."},
		},
			func(_ context.Context, _ *command.Actor, in findInput) (thing, error) {
				switch in.Name {
				case "reject":
					return thing{}, command.Invalid(command.CodeInvalidInput, "that name is refused")
				case "reserved":
					return thing{}, httpapi.InvalidParam("query.name", "a reserved name")
				}
				for _, t := range all {
					if t.Name == in.Name {
						return t, nil
					}
				}
				return thing{}, command.NotFound("thing_not_found", "no such thing")
			}),
	}
}

// pageAfter is what a keyset reader's SQL does: the rows after the key, in key order, at most limit.
func pageAfter(all []thing, after thingKey, ok bool, limit int) []thing {
	sorted := slices.Clone(all)
	byKey := func(a, b thing) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.ID.String(), b.ID.String()))
	}
	slices.SortFunc(sorted, byKey)
	start := 0
	if ok {
		start = len(sorted)
		for i, t := range sorted {
			if byKey(t, thing{ID: after.ID, Name: after.Name}) > 0 {
				start = i
				break
			}
		}
	}
	return sorted[start:min(len(sorted), start+limit)]
}

func newThings(n int) []thing {
	out := make([]thing, n)
	for i := range out {
		out[i] = thing{ID: uuid.Must(uuid.NewV7()), Name: string(rune('a' + i%5))} // names repeat: the id breaks ties
	}
	return out
}

// A query's input comes from its path and query parameters: defaults when absent, every kind of field
// decoded, a repeated parameter as a list.
func TestQueryInputFromParameters(t *testing.T) {
	things := newThings(3)
	e := newQueryEnv(t, paramQueries(things))
	status, _, body := e.get(t, "/v1/things", "member")
	echo, _ := body["echo"].(map[string]any)
	if status != http.StatusOK || echo["limit"] != float64(httpapi.DefaultPageLimit) || echo["status"] != "open" || echo["q"] != "" || echo["units"] != "0" {
		t.Errorf("defaults: %d %v", status, body)
	}
	owner := uuid.Must(uuid.NewV7())
	q := url.Values{"q": {"acme"}, "owner": {owner.String()}, "status": {"won"}, "tag": {"a", "b"}, "deleted": {"true"}, "units": {"8.50"}, "min": {"7"}, "limit": {"2"}, "unknown": {"ignored"}}
	status, _, body = e.get(t, "/v1/things?"+q.Encode(), "member")
	echo, _ = body["echo"].(map[string]any)
	want := map[string]any{"q": "acme", "owner": owner.String(), "status": "won", "tags": []any{"a", "b"}, "deleted": true, "units": "8.50", "min": float64(7), "limit": float64(2)}
	if status != http.StatusOK || !reflect.DeepEqual(echo, want) {
		t.Errorf("parameters: %d %v, want echo %v", status, body, want)
	}
	if items, _ := body["things"].([]any); len(items) != 2 || body["nextCursor"] == nil {
		t.Errorf("page of 2: %v", body)
	}
	status, _, body = e.get(t, "/v1/things/"+things[1].ID.String(), "member")
	if status != http.StatusOK || body["id"] != things[1].ID.String() {
		t.Errorf("get: %d %v", status, body)
	}
	if status, _, body := e.get(t, "/v1/things/"+uuid.Must(uuid.NewV7()).String(), "member"); status != http.StatusNotFound || body["code"] != "thing_not_found" {
		t.Errorf("get missing: %d %v", status, body)
	}
}

// Parameters that break their schema are 422 invalid_input with every reason and where it is, never
// logged as errors; authentication comes first.
func TestQueryInputIsValidated(t *testing.T) {
	e := newQueryEnv(t, paramQueries(newThings(1)))
	cases := []struct {
		path      string
		locations []string
	}{
		{"/v1/things/not-a-uuid", []string{"path.id"}},
		{"/v1/things?limit=0", []string{"query.limit"}},
		{"/v1/things?limit=201", []string{"query.limit"}},
		{"/v1/things?limit=ten", []string{"query.limit"}},
		{"/v1/things?limit=1&limit=2", []string{"query.limit"}},
		{"/v1/things?status=pending", []string{"query.status"}},
		{"/v1/things?q=" + strings.Repeat("x", 11), []string{"query.q"}},
		{"/v1/things?owner=nobody", []string{"query.owner"}},
		{"/v1/things?deleted=maybe", []string{"query.deleted"}},
		{"/v1/things?units=8,5", []string{"query.units"}},
		{"/v1/things?min=-1", []string{"query.min"}},
		{"/v1/things?min=2147483648", []string{"query.min"}},
		{"/v1/things?tag=a&tag=b&tag=c&tag=d", []string{"query.tag"}},
		{"/v1/things?cursor=%21%21", []string{"query.cursor"}},
		{"/v1/things?cursor=" + strings.Repeat("A", 1025), []string{"query.cursor"}},
		{"/v1/things?limit=0&status=x&min=-3", []string{"query.limit", "query.status", "query.min"}},
		{"/v1/thing-by-name", []string{"query.name"}},
	}
	for _, c := range cases {
		status, hdr, body := e.get(t, c.path, "member")
		if status != http.StatusUnprocessableEntity || body["code"] != "invalid_input" || hdr.Get("Content-Type") != httpapi.ProblemContentType {
			t.Errorf("%s: %d %v", c.path, status, body)
			continue
		}
		errs, _ := body["errors"].([]any)
		var got []string
		for _, e := range errs {
			if m, _ := e.(map[string]any); m != nil {
				loc, _ := m["location"].(string)
				got = append(got, loc)
			}
		}
		slices.Sort(got)
		got = slices.Compact(got)
		want := slices.Sorted(slices.Values(c.locations))
		if !slices.Equal(got, want) {
			t.Errorf("%s: errors at %v, want %v (%v)", c.path, got, want, body)
		}
	}
	if status, _, body := e.get(t, "/v1/things?limit=0", ""); status != http.StatusUnauthorized {
		t.Errorf("anonymous with bad input: %d %v", status, body)
	}
	// Regression: an oversized decimal is refused without being echoed back.
	long := strings.Repeat("9", 5000)
	if status, _, body := e.get(t, "/v1/things?units="+long, "member"); status != http.StatusUnprocessableEntity || strings.Contains(fmt.Sprint(body), long[:41]) {
		t.Errorf("oversized units: %d %v", status, body)
	}
	if status, _, body := e.get(t, "/v1/thing-by-name?name=a", "member"); status != http.StatusOK || body["name"] != "a" {
		t.Errorf("required parameter given: %d %v", status, body)
	}
}

// A reader's own refusal of its input (a rule no schema expresses) is 422 invalid_input reported at
// the query's parameters, never at a body a GET does not have (docs/SPEC.md §5.3).
func TestQueryReaderRefusalIsAtTheParameters(t *testing.T) {
	e := newQueryEnv(t, paramQueries(newThings(1)))
	status, hdr, body := e.get(t, "/v1/thing-by-name?name=reject", "member")
	if status != http.StatusUnprocessableEntity || body["code"] != "invalid_input" || hdr.Get("Content-Type") != httpapi.ProblemContentType {
		t.Fatalf("%d %v", status, body)
	}
	errs, _ := body["errors"].([]any)
	if len(errs) != 1 {
		t.Fatalf("errors %v", errs)
	}
	first, _ := errs[0].(map[string]any)
	if first["location"] != "query" || first["message"] != "that name is refused" {
		t.Errorf("errors %v", errs)
	}
	if detail, _ := body["detail"].(string); strings.Contains(detail, "command") {
		t.Errorf("detail %q speaks of a command", detail)
	}
}

// A reader's refusal of one parameter is 422 invalid_input at that parameter.
func TestQueryReaderRefusesOneParameter(t *testing.T) {
	e := newQueryEnv(t, paramQueries(newThings(1)))
	status, _, body := e.get(t, "/v1/thing-by-name?name=reserved", "member")
	errs, _ := body["errors"].([]any)
	if status != http.StatusUnprocessableEntity || body["code"] != "invalid_input" || len(errs) != 1 {
		t.Fatalf("%d %v", status, body)
	}
	if first, _ := errs[0].(map[string]any); first["location"] != "query.name" || first["message"] != "a reserved name" {
		t.Errorf("errors %v", errs)
	}
}

// A query's own refusals are added to the description of the status that answers them; describing a
// status the query does not answer is a programming error.
func TestQueryErrorsAreDescribed(t *testing.T) {
	data, err := httpapi.Spec(command.MustRegistry(), paramQueries(nil)...)
	if err != nil {
		t.Fatal(err)
	}
	doc := parseSpec(t, data)
	d := doc.Paths["/v1/thing-by-name"]["get"].Responses["404"].Description
	if !strings.HasPrefix(d, "The host names no workspace") || !strings.HasSuffix(d, " Also thing_not_found for a name no thing has.") {
		t.Errorf("404: %q", d)
	}
	bad := httpapi.DefineQuery(&httpapi.QueryInfo{ID: "bad.list", Path: "bad", Summary: "Bad", Errors: map[string]string{"409": "never"}},
		func(context.Context, *command.Actor, httpapi.NoInput) (namesOutput, error) { return namesOutput{}, nil })
	defer func() {
		if recover() == nil {
			t.Error("a description of a status the query does not answer was accepted")
		}
	}()
	_, _ = httpapi.Spec(command.MustRegistry(), bad)
}

// Walking a list page by page with the cursors it gives visits every item once, in order, whatever the
// page size.
func TestQueryPagesWalkTheWholeList(t *testing.T) {
	things := newThings(23)
	e := newQueryEnv(t, paramQueries(things))
	for _, limit := range []string{"1", "5", "22", "23", "50"} {
		var seen []string
		cursor := ""
		for pages := 0; ; pages++ {
			if pages > 30 {
				t.Fatalf("limit %s: the pages never end", limit)
			}
			status, _, body := e.get(t, "/v1/things?"+url.Values{"limit": {limit}, "cursor": {cursor}}.Encode(), "member")
			if status != http.StatusOK {
				t.Fatalf("limit %s: %d %v", limit, status, body)
			}
			items, _ := body["things"].([]any)
			for _, it := range items {
				m, _ := it.(map[string]any)
				id, _ := m["id"].(string)
				seen = append(seen, id)
			}
			next, _ := body["nextCursor"].(string)
			if next == "" {
				break
			}
			cursor = next
		}
		want := pageAfter(things, thingKey{}, false, len(things))
		if len(seen) != len(want) {
			t.Fatalf("limit %s: %d items, want %d", limit, len(seen), len(want))
		}
		for i, w := range want {
			if seen[i] != w.ID.String() {
				t.Errorf("limit %s: item %d is %s, want %s", limit, i, seen[i], w.ID)
			}
		}
	}
}

// Path and query parameters appear in the spec with their schemas; a query with parameters documents
// its 422, and one with a path id its 404.
func TestQueryParametersAreInTheSpec(t *testing.T) {
	queries := paramQueries(nil)
	data, err := httpapi.Spec(command.MustRegistry(), queries...)
	if err != nil {
		t.Fatal(err)
	}
	doc := parseSpec(t, data)
	list := doc.Paths["/v1/things"]["get"]
	params := map[string]map[string]any{}
	for _, p := range list.Parameters {
		if p.In != "query" || p.Required {
			t.Errorf("parameter %+v", p)
		}
		params[p.Name] = p.Schema
	}
	for name, typ := range map[string]string{"cursor": "string", "limit": "integer", "q": "string", "owner": "string", "status": "string", "tag": "array", "deleted": "boolean", "units": "string", "min": "integer"} {
		if params[name]["type"] != typ {
			t.Errorf("parameter %s: schema %v, want type %s", name, params[name], typ)
		}
	}
	if params["limit"]["maximum"] != httpapi.MaxPageLimit || params["limit"]["default"] != httpapi.DefaultPageLimit || params["owner"]["format"] != "uuid" || params["units"]["pattern"] == nil {
		t.Errorf("schemas %v", params)
	}
	if _, ok := list.Responses["422"].Content[httpapi.ProblemContentType]; !ok {
		t.Errorf("no 422: %+v", list.Responses)
	}
	get := doc.Paths["/v1/things/{id}"]["get"]
	if len(get.Parameters) != 1 || get.Parameters[0].Name != "id" || get.Parameters[0].In != "path" || !get.Parameters[0].Required || get.Parameters[0].Schema["format"] != "uuid" {
		t.Errorf("path parameter %+v", get.Parameters)
	}
	if !strings.Contains(get.Responses["404"].Description, "_not_found") {
		t.Errorf("404 %q", get.Responses["404"].Description)
	}
	find := doc.Paths["/v1/thing-by-name"]["get"]
	if len(find.Parameters) != 1 || find.Parameters[0].Name != "name" || find.Parameters[0].In != "query" || !find.Parameters[0].Required {
		t.Errorf("required query parameter %+v", find.Parameters)
	}
	assertSchemaHasFields(t, doc, schemaName(list.Responses["200"].Content["application/json"].Schema.Ref), reflect.TypeFor[struct {
		Things     []thing `json:"things"`
		NextCursor string  `json:"nextCursor"`
	}]())
	assertRoutesAreTheSpec(t, queries, doc)
}

// An input DefineQuery cannot serve is refused when the query is defined, not when it is first called.
func TestDefineQueryRefusesInputsItCannotServe(t *testing.T) {
	type untagged struct{ Name string }
	type both struct {
		Name string `path:"name" query:"name"`
	}
	type float struct {
		X float64 `query:"x"`
	}
	type mapped struct {
		M map[string]string `query:"m"`
	}
	type twice struct {
		A string `query:"a"`
		B string `query:"a"`
	}
	type pathList struct {
		IDs []string `path:"ids"`
	}
	type unexported struct {
		x string `query:"x"` //nolint:unused // the field under test
	}
	cases := map[string]func(){
		"not a struct":              func() { define[string]("x") },
		"untagged field":            func() { define[untagged]("x") },
		"path and query":            func() { define[both]("x/{name}") },
		"float":                     func() { define[float]("x") },
		"map":                       func() { define[mapped]("x") },
		"name used twice":           func() { define[twice]("x") },
		"list in path":              func() { define[pathList]("x/{ids}") },
		"unexported":                func() { define[unexported]("x") },
		"segment without its field": func() { define[httpapi.NoInput]("x/{id}") },
		"path field not in path":    func() { define[thingInput]("x") },
	}
	for name, f := range cases {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("defined")
				}
			}()
			f()
		})
	}
}

func define[In any](path string) httpapi.Query {
	return httpapi.DefineQuery(&httpapi.QueryInfo{ID: "x.get", Path: path, Tag: "x"},
		func(context.Context, *command.Actor, In) (namesOutput, error) { return namesOutput{}, nil })
}

// A query that sets Conflict answers 409 with that description; one that does not has no 409.
func TestQueryConflictIsDescribed(t *testing.T) {
	gone := httpapi.DefineQuery(&httpapi.QueryInfo{ID: "gone.get", Path: "gone", Summary: "Gone", Conflict: "The thing is gone (thing_gone)."},
		func(context.Context, *command.Actor, httpapi.NoInput) (namesOutput, error) { return namesOutput{}, nil })
	data, err := httpapi.Spec(command.MustRegistry(), append(paramQueries(nil), gone)...)
	if err != nil {
		t.Fatal(err)
	}
	doc := parseSpec(t, data)
	if d := doc.Paths["/v1/gone"]["get"].Responses["409"].Description; d != "The thing is gone (thing_gone)." {
		t.Errorf("409: %q", d)
	}
	if _, ok := doc.Paths["/v1/thing-by-name"]["get"].Responses["409"]; ok {
		t.Error("a query without Conflict answers 409")
	}
}

// busy is a failure the client may retry: an Unavailable with its code.
type busy struct{}

func (busy) Error() string       { return "the thing ran out of time" }
func (busy) Unavailable() string { return "thing_busy" }

// A query failing with an Unavailable error, however wrapped, answers 503 with its code (a report past
// its time limit: report_timeout, docs/SPEC.md R-3.16.6), logged once at error level like any failure;
// a query that sets Unavailable describes its 503, one that does not has none.
func TestQueryUnavailable(t *testing.T) {
	slow := httpapi.DefineQuery(&httpapi.QueryInfo{ID: "slow.get", Path: "slow", Summary: "Slow", Unavailable: "The thing ran out of time (thing_busy)."},
		func(context.Context, *command.Actor, httpapi.NoInput) (namesOutput, error) {
			return namesOutput{}, fmt.Errorf("read the thing: %w", busy{})
		})
	e := newQueryEnv(t, []httpapi.Query{slow})
	e.logs.ExpectError("query failed")
	if status, _, body := e.get(t, "/v1/slow", "owner"); status != http.StatusServiceUnavailable || body["code"] != "thing_busy" || body["status"] != 503.0 {
		t.Errorf("slow: %d %v", status, body)
	}
	if rec, ok := e.logs.Find("query failed"); !ok || rec.Attrs["query"] != "slow.get" {
		t.Errorf("the error log: %+v", rec)
	}

	data, err := httpapi.Spec(command.MustRegistry(), append(paramQueries(nil), slow)...)
	if err != nil {
		t.Fatal(err)
	}
	doc := parseSpec(t, data)
	if d := doc.Paths["/v1/slow"]["get"].Responses["503"].Description; d != "The thing ran out of time (thing_busy)." {
		t.Errorf("503: %q", d)
	}
	if _, ok := doc.Paths["/v1/thing-by-name"]["get"].Responses["503"]; ok {
		t.Error("a query without Unavailable answers 503")
	}
}
