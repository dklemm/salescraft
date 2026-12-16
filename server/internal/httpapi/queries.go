package httpapi

import (
	"context"
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strconv"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"

	"github.com/chaordic-io/crm/server/internal/command"
)

// Query is a read exposed as GET /v1/<path> (docs/SPEC.md §5.3: queries are resource-style GET
// routes). It reads for the request's actor, with the input the request's path and query parameters
// give; who may read what is the query's own rule (the reader refuses with a *command.Error, as the
// command layer does).
type Query struct {
	QueryInfo

	in, out reflect.Type
	run     func(ctx context.Context, actor *command.Actor, in any) (any, error)
}

// QueryInfo describes a query: what the API publishes about it.
type QueryInfo struct {
	// ID is the operation id, `<resource>.list` (or `.get`, ...) in lower snake case.
	ID string
	// Path is the route below /v1/, e.g. members or people/{id}. Each {name} in it is a path field of
	// the query's input.
	Path string
	// Tag groups the operation with the commands on the same resource: the prefix of their names
	// (membership for membership.change_role), so a tag-grouped client has one group per resource.
	Tag string
	// Permission names the row of docs/SPEC.md §2 the query needs, if it needs one (x-permission).
	Permission  command.Permission
	Summary     string
	Description string
	// Errors adds to the description of a status the query answers (e.g. "404", "422") the refusals
	// that are its own: ones the generic description does not name.
	Errors map[string]string
	// Conflict, when set, says when the query answers 409: a record in a state it cannot be read in
	// (an import whose file is gone). Most queries never answer 409.
	Conflict string
	// Unavailable, when set, says when the query answers 503: a failure the client may retry later
	// (a report past its time limit), an error with an Unavailable code (Unavailable).
	Unavailable string
}

// NoInput is the input of a query that takes no parameters.
type NoInput struct{}

// DefineQuery is a query whose input is an In and whose answer is an Out (a struct, so the API can add
// fields compatibly). In is a struct whose fields are the query's parameters, each tagged with where it
// comes from, `path:"id"` (a {id} segment of the path) or `query:"limit"`, and huma's validation tags
// (minimum, maximum, minLength, maxLength, pattern, enum, format, default, required, doc). A field is a
// string, bool or integer type, a type that reads itself from text (encoding.TextUnmarshaler, e.g.
// uuid.UUID), or a slice of strings or text types (a repeated query parameter: ?tag=a&tag=b). Embedded
// structs (Page) add their fields. An absent query parameter leaves its field's zero value, or its
// default. DefineQuery panics on an input it cannot serve: a programming error, found when the
// server starts and by the tests.
func DefineQuery[In, Out any](info *QueryInfo, run func(ctx context.Context, actor *command.Actor, in In) (Out, error)) Query {
	in := reflect.TypeFor[In]()
	if _, err := inputFields(in, info.Path); err != nil {
		panic(fmt.Sprintf("httpapi: query %s: %v", info.ID, err))
	}
	return Query{
		QueryInfo: *info,
		in:        in,
		out:       reflect.TypeFor[Out](),
		run: func(ctx context.Context, actor *command.Actor, input any) (any, error) {
			typed, ok := input.(In)
			if !ok {
				return nil, fmt.Errorf("httpapi: query %s got a %T, not its input", info.ID, input)
			}
			return run(ctx, actor, typed)
		},
	}
}

// QueryPathPrefix is where queries are exposed: GET /v1/<path>.
const QueryPathPrefix = "/v1/"

// Where a query parameter comes from.
const (
	inPath  = "path"
	inQuery = "query"
)

// inputField is one parameter of a query's input.
type inputField struct {
	field reflect.StructField // with Index relative to the input struct
	name  string
	in    string // inPath or inQuery
	slice bool   // a repeated query parameter
	elem  reflect.Type
}

var (
	textUnmarshaler = reflect.TypeFor[encoding.TextUnmarshaler]()
	pathSegment     = regexp.MustCompile(`\{([^{}/]+)\}`)
)

// inputFields lists the parameters of an input type, checking that the type is one DefineQuery can
// serve: a struct of tagged, supported fields whose path fields are exactly the path's {segments}.
func inputFields(in reflect.Type, path string) ([]inputField, error) {
	if in.Kind() != reflect.Struct {
		return nil, fmt.Errorf("the input %s is not a struct", in)
	}
	var fields []inputField
	seen := map[string]bool{}
	for _, f := range reflect.VisibleFields(in) {
		if f.Anonymous && f.Type.Kind() == reflect.Struct {
			continue // its fields are visited themselves
		}
		p, inPathTag := f.Tag.Lookup(inPath)
		q, inQueryTag := f.Tag.Lookup(inQuery)
		field := inputField{field: f, name: p, in: inPath, elem: f.Type}
		switch {
		case !f.IsExported():
			return nil, fmt.Errorf("field %s is not exported", f.Name)
		case inPathTag == inQueryTag:
			return nil, fmt.Errorf("field %s needs exactly one of the tags path and query", f.Name)
		case inQueryTag:
			field.name, field.in = q, inQuery
		}
		if field.name == "" || seen[field.in+"."+field.name] {
			return nil, fmt.Errorf("field %s: the %s parameter name %q is empty or used twice", f.Name, field.in, field.name)
		}
		seen[field.in+"."+field.name] = true
		if f.Type.Kind() == reflect.Slice && !isText(f.Type) {
			if field.in == inPath {
				return nil, fmt.Errorf("field %s: a path parameter is one value", f.Name)
			}
			field.slice, field.elem = true, f.Type.Elem()
		}
		if !isText(field.elem) && !slices.Contains(scalarKinds, field.elem.Kind()) {
			return nil, fmt.Errorf("field %s: type %s is not a string, bool, integer or text type", f.Name, f.Type)
		}
		fields = append(fields, field)
	}
	for _, m := range pathSegment.FindAllStringSubmatch(path, -1) {
		if !seen[inPath+"."+m[1]] {
			return nil, fmt.Errorf("the path segment {%s} has no field tagged path:%q", m[1], m[1])
		}
		delete(seen, inPath+"."+m[1])
	}
	for k := range seen {
		if k[:len(inPath)+1] == inPath+"." {
			return nil, fmt.Errorf("the path parameter %s is not a segment of the path %q", k, path)
		}
	}
	return fields, nil
}

// scalarKinds are the kinds a parameter may have besides text types.
var scalarKinds = []reflect.Kind{reflect.String, reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64}

// isText reports whether a value of t reads itself from text.
func isText(t reflect.Type) bool {
	return reflect.PointerTo(t).Implements(textUnmarshaler)
}

// queryParam is a parameter with its schema, as a mounted query validates it.
type queryParam struct {
	inputField
	schema   *huma.Schema
	required bool
	dflt     string
	hasDflt  bool
}

// queryParams are the parameters of the query's input with their schemas in reg.
func queryParams(reg huma.Registry, q *Query) []queryParam {
	fields, _ := inputFields(q.in, q.Path) // DefineQuery checked them
	params := make([]queryParam, 0, len(fields))
	for i := range fields {
		f := &fields[i]
		p := queryParam{inputField: *f, schema: huma.SchemaFromField(reg, f.field, "")}
		if f.slice {
			p.schema.Nullable = false // an absent parameter is an empty list; a parameter is never null
		}
		p.required = f.in == inPath || f.field.Tag.Get("required") == "true"
		p.dflt, p.hasDflt = f.field.Tag.Lookup("default")
		params = append(params, p)
	}
	return params
}

// describeQuery adds the query's operation to the API's OpenAPI document.
func describeQuery(api huma.API, q *Query) (*huma.Operation, []queryParam) {
	reg := api.OpenAPI().Components.Schemas
	problem := problemResponse(reg)
	params := queryParams(reg, q)
	op := &huma.Operation{
		OperationID: q.ID,
		Method:      http.MethodGet,
		Path:        QueryPathPrefix + q.Path,
		Summary:     q.Summary,
		Description: q.Description,
		Tags:        []string{q.Tag},
		Security:    []map[string][]string{{SecuritySession: {}}, {SecurityBearer: {}}},
		Responses: map[string]*huma.Response{
			"200": {
				Description: "The answer, as of now.",
				Content:     map[string]*huma.MediaType{"application/json": {Schema: reg.Schema(q.out, true, "")}},
			},
			"401": problem("No valid credentials: no session cookie, or an Authorization: Bearer token that is malformed, unknown in this workspace, revoked or expired, of a deactivated agent, or of a kind that reads nothing (unauthenticated)."),
			"403": problem("The actor may not read this (forbidden), or an agent's policy denies it (agent_policy_denied)."),
			"429": tooManyRequests(problem),
			"404": problem("The host names no workspace (workspace_not_found)."),
			"500": problem("The server failed."),
		},
	}
	for i := range params {
		p := &params[i]
		op.Parameters = append(op.Parameters, &huma.Param{
			Name: p.name, In: p.in, Required: p.required, Description: p.schema.Description, Schema: p.schema,
		})
	}
	if len(params) > 0 {
		op.Responses["422"] = &huma.Response{
			Description: "A path or query parameter is invalid (invalid_input with every reason).",
			Content: map[string]*huma.MediaType{
				ProblemContentType: {Schema: reg.Schema(reflect.TypeFor[ValidationProblem](), true, "")},
			},
		}
	}
	if q.Conflict != "" {
		op.Responses["409"] = problem(q.Conflict)
	}
	if q.Unavailable != "" {
		op.Responses["503"] = problem(q.Unavailable)
	}
	if pathSegment.MatchString(q.Path) {
		op.Responses["404"] = problem("The host names no workspace (workspace_not_found), or the record the path names does not exist or is hidden from you (<thing>_not_found).")
	}
	for status, more := range q.Errors {
		r, ok := op.Responses[status]
		if !ok {
			panic(fmt.Sprintf("httpapi: query %s: no %s answer to describe", q.ID, status))
		}
		r.Description += " " + more
	}
	if q.Permission != "" {
		op.Extensions = map[string]any{"x-permission": string(q.Permission)}
	}
	api.OpenAPI().AddOperation(op)
	return op, params
}

// MountQueries exposes the queries on the router, for actors that auth authenticates.
func MountQueries(r chi.Router, queries []Query, auth Authenticator, logger *slog.Logger) {
	api := newAPI(r)
	reg := api.OpenAPI().Components.Schemas
	for i := range queries {
		q := queries[i]
		op, params := describeQuery(api, &q)
		api.Adapter().Handle(op, func(ctx huma.Context) {
			req, w := humachi.Unwrap(ctx)
			serveQuery(w, req, &q, func() (any, error) { return decodeQuery(ctx, req, reg, q.in, params) }, auth, logger)
		})
	}
}

func serveQuery(w http.ResponseWriter, r *http.Request, q *Query, decode func() (any, error), auth Authenticator, logger *slog.Logger) {
	fail := func(err error) { writeErrorFor(w, r, queryInputRefusal, logger, "query failed", err, "query", q.ID) }
	actor, err := auth(r)
	if err != nil {
		fail(err)
		return
	}
	// An agent's policy may deny it the query (docs/SPEC.md R-3.13.2); people and integrations carry
	// no policy (a policy on one is an authenticator's bug, which QueryPolicy refuses).
	if actor.Kind == command.ActorAgent || actor.Policy != nil {
		if err = command.QueryPolicy(&actor, q.ID); err != nil {
			fail(err)
			return
		}
	}
	in, err := decode()
	if err != nil {
		fail(err)
		return
	}
	out, err := q.run(r.Context(), &actor, in)
	if err != nil {
		fail(err)
		return
	}
	body, err := json.Marshal(out)
	if err != nil {
		fail(fmt.Errorf("encode the answer: %w", err))
		return
	}
	// The answers hold people's names and emails: no cache keeps them.
	w.Header().Set("Cache-Control", "no-store")
	writeBody(w, http.StatusOK, body)
}

// queryInputDetail is the detail of a 422 answer to a query's parameters.
const queryInputDetail = "the path or query parameters do not match the query's schema"

// decodeQuery reads the request's path and query parameters into a new value of typ, validating each
// against its schema; it answers every reason at once.
func decodeQuery(ctx huma.Context, r *http.Request, reg huma.Registry, typ reflect.Type, params []queryParam) (any, error) {
	in := reflect.New(typ).Elem()
	values := r.URL.Query()
	var errs []FieldError
	for i := range params {
		p := &params[i]
		raw := values[p.name]
		if p.in == inPath {
			raw = []string{ctx.Param(p.name)}
		}
		switch {
		case len(raw) == 0 && p.required:
			errs = append(errs, FieldError{Location: p.in + "." + p.name, Message: "required parameter is missing"})
			continue
		case len(raw) == 0 && !p.hasDflt:
			continue
		case len(raw) == 0:
			raw = []string{p.dflt}
		case len(raw) > 1 && !p.slice:
			errs = append(errs, FieldError{Location: p.in + "." + p.name, Message: "give this parameter at most once"})
			continue
		}
		errs = append(errs, p.decode(reg, raw, in.FieldByIndex(p.field.Index))...)
	}
	if len(errs) > 0 {
		return nil, &invalidInputError{errs: errs, detail: queryInputDetail}
	}
	return in.Interface(), nil
}

// decode validates the parameter's text values and sets dst from them.
func (p *queryParam) decode(reg huma.Registry, raw []string, dst reflect.Value) []FieldError {
	loc := p.in + "." + p.name
	vals := make([]reflect.Value, 0, len(raw))
	typed := make([]any, 0, len(raw))
	var errs []FieldError
	for _, s := range raw {
		v, t, err := parseParam(p.elem, s)
		if err != nil {
			errs = append(errs, FieldError{Location: loc, Message: err.Error()})
			continue
		}
		vals, typed = append(vals, v), append(typed, t)
	}
	if len(errs) > 0 {
		return errs
	}
	value := typed[0]
	if p.slice {
		value = typed
	}
	res := &huma.ValidateResult{}
	huma.Validate(reg, p.schema, huma.NewPathBuffer([]byte(loc), len(loc)), huma.ModeWriteToServer, value, res)
	for _, e := range res.Errors {
		fe := FieldError{Location: loc, Message: e.Error()}
		if d, ok := e.(*huma.ErrorDetail); ok { //nolint:errorlint // huma's results are its own details, never wrapped
			fe = FieldError{Location: d.Location, Message: d.Message}
		}
		errs = append(errs, fe)
	}
	if len(errs) > 0 {
		return errs
	}
	if !p.slice {
		dst.Set(vals[0])
		return nil
	}
	s := reflect.MakeSlice(dst.Type(), 0, len(vals))
	dst.Set(reflect.Append(s, vals...))
	return nil
}

// parseParam reads one text value as a t, and as what its schema validates: the text for strings and
// text types, a number or a bool otherwise.
func parseParam(t reflect.Type, s string) (reflect.Value, any, error) {
	v := reflect.New(t)
	if isText(t) {
		u, ok := v.Interface().(encoding.TextUnmarshaler)
		if !ok {
			return v, nil, fmt.Errorf("type %s does not read text", t)
		}
		if err := u.UnmarshalText([]byte(s)); err != nil {
			return v, nil, fmt.Errorf("invalid value: %w", err)
		}
		return v.Elem(), s, nil
	}
	switch t.Kind() {
	case reflect.String:
		v.Elem().SetString(s)
		return v.Elem(), s, nil
	case reflect.Bool:
		b, err := strconv.ParseBool(s)
		if err != nil {
			return v, nil, errors.New("expected true or false")
		}
		v.Elem().SetBool(b)
		return v.Elem(), b, nil
	default:
		n, err := strconv.ParseInt(s, 10, t.Bits())
		if err != nil {
			return v, nil, fmt.Errorf("expected an integer of at most %d bits", t.Bits())
		}
		v.Elem().SetInt(n)
		return v.Elem(), n, nil
	}
}
