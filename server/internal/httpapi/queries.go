package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"

	"github.com/chaordic-io/crm/server/internal/command"
)

// Query is a read exposed as GET /v1/<path> (docs/SPEC.md §5.3: queries are resource-style GET
// routes). It reads for the request's actor; who may read what is the query's own rule (the reader
// refuses with a *command.Error, as the command layer does).
type Query struct {
	QueryInfo

	out reflect.Type
	run func(ctx context.Context, actor *command.Actor) (any, error)
}

// QueryInfo describes a query: what the API publishes about it.
type QueryInfo struct {
	// ID is the operation id, `<resource>.list` in lower snake case.
	ID string
	// Path is the route below /v1/, e.g. members.
	Path string
	// Tag groups the operation with the commands on the same resource: the prefix of their names
	// (membership for membership.change_role), so a tag-grouped client has one group per resource.
	Tag string
	// Permission names the row of docs/SPEC.md §2 the query needs, if it needs one (x-permission).
	Permission  command.Permission
	Summary     string
	Description string
}

// DefineQuery is a query whose answer is an Out (a struct, so the API can add fields compatibly).
func DefineQuery[Out any](info *QueryInfo, run func(ctx context.Context, actor *command.Actor) (Out, error)) Query {
	return Query{
		QueryInfo: *info,
		out:       reflect.TypeFor[Out](),
		run:       func(ctx context.Context, actor *command.Actor) (any, error) { return run(ctx, actor) },
	}
}

// QueryPathPrefix is where queries are exposed: GET /v1/<path>.
const QueryPathPrefix = "/v1/"

// describeQuery adds the query's operation to the API's OpenAPI document.
func describeQuery(api huma.API, q *Query) *huma.Operation {
	reg := api.OpenAPI().Components.Schemas
	problem := problemResponse(reg)
	op := &huma.Operation{
		OperationID: q.ID,
		Method:      http.MethodGet,
		Path:        QueryPathPrefix + q.Path,
		Summary:     q.Summary,
		Description: q.Description,
		Tags:        []string{q.Tag},
		Responses: map[string]*huma.Response{
			"200": {
				Description: "The answer, as of now.",
				Content:     map[string]*huma.MediaType{"application/json": {Schema: reg.Schema(q.out, true, "")}},
			},
			"401": problem("No valid credentials (unauthenticated)."),
			"403": problem("The actor may not read this (forbidden)."),
			"404": problem("The host names no workspace (workspace_not_found)."),
			"500": problem("The server failed."),
		},
	}
	if q.Permission != "" {
		op.Extensions = map[string]any{"x-permission": string(q.Permission)}
	}
	api.OpenAPI().AddOperation(op)
	return op
}

// MountQueries exposes the queries on the router, for actors that auth authenticates.
func MountQueries(r chi.Router, queries []Query, auth Authenticator, logger *slog.Logger) {
	api := newAPI(r)
	for i := range queries {
		q := queries[i]
		op := describeQuery(api, &q)
		api.Adapter().Handle(op, func(ctx huma.Context) {
			req, w := humachi.Unwrap(ctx)
			serveQuery(w, req, &q, auth, logger)
		})
	}
}

func serveQuery(w http.ResponseWriter, r *http.Request, q *Query, auth Authenticator, logger *slog.Logger) {
	fail := func(err error) { writeError(w, r, logger, "query failed", err, "query", q.ID) }
	actor, err := auth(r)
	if err != nil {
		fail(err)
		return
	}
	out, err := q.run(r.Context(), &actor)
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
