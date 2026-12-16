package httpapi

import (
	"log/slog"
	"net/http"
	"reflect"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"

	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
)

// ClientErrorPath is where the web app reports its own failures (CLAUDE.md "Observable, with quiet
// logs": client errors are reported through our own endpoint).
const ClientErrorPath = "/v1/client-errors"

// ClientErrorInput is a failure the web app met: a render error, an error nothing caught, an answer
// from the network that was no answer of the API, or something the Content Security Policy blocked. It
// carries no personal data: the page's path without query or fragment, the error's class and message
// (for a CSP violation, the directive and the blocked URL's origin only).
type ClientErrorInput struct {
	Kind    string `json:"kind" enum:"render,unhandled,network,csp" doc:"render: a page failed to render; unhandled: an error nothing caught; network: an answer that was no answer of the API (e.g. a 502 from the proxy); csp: the Content Security Policy blocked something (name: the effective directive; message: the blocked URL's origin, or inline, eval or the like)."`
	Name    string `json:"name,omitempty" maxLength:"100" doc:"The error's class, e.g. TypeError; for csp, the effective directive, e.g. style-src-elem."`
	Message string `json:"message" maxLength:"1000" doc:"The error's message; for csp, what was blocked: the URL's origin, or inline, eval or the like."`
	Path    string `json:"path" maxLength:"500" doc:"The page's path, without query or fragment."`
	Status  int    `json:"status,omitempty" minimum:"0" maximum:"599" doc:"The HTTP status of a network failure, if there was an answer."`
	TraceID string `json:"traceId,omitempty" maxLength:"64" doc:"The trace id of the API answer the failure followed, if any."`
}

// errTooManyReports: the client error reports of one address reached auth.ClientErrorsPerIP.
var errTooManyReports = &command.Error{Kind: command.KindRateLimited, Code: "too_many_attempts", Detail: "too many error reports from this address; later ones are dropped for a while"}

// describeClientErrors adds the client error report to the API's OpenAPI document.
func describeClientErrors(api huma.API) *huma.Operation {
	reg := api.OpenAPI().Components.Schemas
	problem := problemResponse(reg)
	op := &huma.Operation{
		OperationID: "client_errors.report",
		Method:      http.MethodPost,
		Path:        ClientErrorPath,
		Summary:     "Report a failure of the web app",
		Description: "The web app reports a failure it met, so it is logged with the server's own (at error level). Needs no session, so failures before sign-in are reported too; limited per client address.",
		Tags:        []string{"client_errors"},
		RequestBody: &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{
			"application/json": {Schema: reg.Schema(reflect.TypeFor[ClientErrorInput](), true, "")},
		}},
		Responses: map[string]*huma.Response{
			"204": {Description: "Logged."},
			"400": problem("The body is not valid JSON or could not be read."),
			"404": problem("The host names no workspace (workspace_not_found)."),
			"413": problem("The body is larger than 1 MiB."),
			"415": problem("The body is not sent as application/json."),
			"422": {Description: "The body does not match the schema (invalid_input).", Content: map[string]*huma.MediaType{
				ProblemContentType: {Schema: reg.Schema(reflect.TypeFor[ValidationProblem](), true, "")},
			}},
			"429": problem("Too many reports from this address (too_many_attempts)."),
			"500": problem("The server failed."),
		},
	}
	api.OpenAPI().AddOperation(op)
	return op
}

// MountClientErrors exposes POST /v1/client-errors on the router, which must resolve the request's
// workspace first (ResolveWorkspace). Each report within limit is logged once at error level: it is a
// failure of ours that no server log has seen.
func MountClientErrors(r chi.Router, limit *auth.Limiter, logger *slog.Logger) {
	api := newAPI(r)
	op := describeClientErrors(api)
	registry := api.OpenAPI().Components.Schemas
	schema := op.RequestBody.Content["application/json"].Schema
	api.Adapter().Handle(op, func(ctx huma.Context) {
		req, w := humachi.Unwrap(ctx)
		serveClientError(w, req, registry, schema, limit, logger)
	})
}

func serveClientError(w http.ResponseWriter, r *http.Request, registry huma.Registry, schema *huma.Schema, limit *auth.Limiter, logger *slog.Logger) {
	fail := func(err error) { writeError(w, r, logger, "client error report failed", err) }
	if _, err := workspaceOf(r); err != nil {
		fail(err)
		return
	}
	in, err := decodeInput(w, r, registry, schema, reflect.TypeFor[ClientErrorInput](), MaxBodyBytes)
	if err != nil {
		fail(err)
		return
	}
	report, err := bodyAs[ClientErrorInput](in)
	if err != nil {
		fail(err)
		return
	}
	if !limit.Allow(ClientIP(r)) {
		fail(errTooManyReports)
		return
	}
	logger.ErrorContext(r.Context(), "client error",
		"kind", report.Kind, "name", report.Name, "message", report.Message,
		"path", pagePath(report.Path), "status", report.Status, "client_trace_id", report.TraceID)
	w.WriteHeader(http.StatusNoContent)
}

// pagePath is the path without query or fragment, which may carry tokens (#token=…).
func pagePath(p string) string {
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		return p[:i]
	}
	return p
}
