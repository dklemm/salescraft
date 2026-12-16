package app

import (
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/mcp"
	"github.com/chaordic-io/crm/server/internal/oauth"
)

// mountMCP serves the MCP endpoint at /mcp on the workspace's host (docs/SPEC.md R-3.13.11): a tool
// per command and query, for agents' API tokens. Each tool call is the REST request of its command or
// query, served in-process by the same runner and authenticators as /v1 (so the same autonomy policy,
// outreach rules, validation, errors and per-agent rate limits), on a router of its own; MCP requests
// themselves count against a bucket of their own at the agents' read rate. It panics on a command or
// query the OpenAPI document does not describe: a programming error, found when the server starts and
// by the tests.
//
// agentReads are the agents' read bearers (agentBearers): /mcp takes the same tokens under the same
// rule at the same rate as the queries, in buckets of its own (WithBearers makes them per call).
//
// It is the OAuth protected resource of authz (docs/SPEC.md R-3.13.15): it takes the access tokens
// issued for it, and answers a request without a valid token with the challenge that points a client
// to the authorisation server.
func (a *App) mountMCP(r chi.Router, run httpapi.Runner, queries []httpapi.Query, commandsAuth, queriesAuth httpapi.Authenticator, agentReads []httpapi.Bearer, authz *oauth.Server, o *options) {
	rest := chi.NewRouter()
	rest.Use(a.recoverer)
	rest.NotFound(NotFound)
	rest.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		httpapi.WriteProblem(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "")
	})
	httpapi.Mount(rest, run, commandsAuth, a.log)
	httpapi.MountQueries(rest, queries, queriesAuth, a.log)
	spec, err := httpapi.SpecJSON(run.Registry(), queries...)
	if err != nil {
		panic(fmt.Sprintf("app: the MCP tools' OpenAPI document: %v", err))
	}
	srv, err := mcp.New(&mcp.Config{
		Registry: run.Registry(), Queries: queries, OpenAPI: spec, REST: rest,
		Authenticate: httpapi.WithBearers(httpapi.Unauthenticated, o.now, agentReads...),
		Challenge: func(r *http.Request, errorCode string) string {
			return oauth.ChallengeHeader(authz.ResourceMetadataURL(r), errorCode)
		},
		Logger: a.log, TracerProvider: a.tel.TracerProvider, MeterProvider: a.tel.MeterProvider,
	})
	if err != nil {
		panic(fmt.Sprintf("app: the MCP server: %v", err))
	}
	r.Handle(mcp.Path, oauth.AtResource(authz.Resource, srv))
}
