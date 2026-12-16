// Package httpapi is the HTTP adapter: it authenticates requests, turns them into commands and
// queries and their results into responses. It holds no business rules and writes nothing itself:
// every write is a command run by the command layer. Errors are problem+json (CLAUDE.md "Errors").
package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"slices"

	"github.com/danielgtaylor/huma/v2"

	"go.opentelemetry.io/otel/trace"

	"github.com/chaordic-io/crm/server/internal/command"
)

// ProblemContentType is the media type of error bodies (RFC 9457).
const ProblemContentType = "application/problem+json"

// Problem is an RFC 9457 problem details body. Code is a stable, machine-readable error code; TraceID
// lets an operator find the request's trace and logs.
type Problem struct {
	Type    string `json:"type" doc:"A URI reference for the problem type; about:blank, as the code identifies it"`
	Title   string `json:"title" doc:"The HTTP status text"`
	Status  int    `json:"status" doc:"The HTTP status code"`
	Code    string `json:"code" doc:"Stable, machine-readable error code"`
	Detail  string `json:"detail,omitempty" doc:"What went wrong in this occurrence, for a person"`
	TraceID string `json:"traceId,omitempty" doc:"The request's trace id, for support"`
}

// FieldError is one reason an input failed validation.
type FieldError struct {
	Location string `json:"location" doc:"Where in the request, e.g. body.name"`
	Message  string `json:"message" doc:"What is wrong there"`
}

// ValidationProblem is the problem body of a request whose input failed validation: the Problem
// fields and every reason.
type ValidationProblem struct {
	Problem
	Errors []FieldError `json:"errors,omitempty" nullable:"false" doc:"Every validation failure"`
}

// OutreachProblem is the problem body of a command the outreach rules refused (403 outreach_denied,
// docs/SPEC.md R-3.14.4, §5.3): the Problem fields and what the refusal says of the outreach.
type OutreachProblem struct {
	Problem
	command.OutreachDenied
}

// WriteProblem writes a problem+json response carrying the trace id of the request's span.
func WriteProblem(w http.ResponseWriter, r *http.Request, status int, code, detail string) {
	writeProblem(w, status, newProblem(r, status, code, detail))
}

func newProblem(r *http.Request, status int, code, detail string) Problem {
	return NewProblem(r.Context(), status, code, detail)
}

// NewProblem is the problem of a status, code and detail, carrying the trace id of the context's span:
// the body every adapter's refusals and failures share (MCP's error results hold the same).
func NewProblem(ctx context.Context, status int, code, detail string) Problem {
	p := Problem{
		Type:   "about:blank",
		Title:  http.StatusText(status),
		Status: status,
		Code:   code,
		Detail: detail,
	}
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		p.TraceID = sc.TraceID().String()
	}
	return p
}

// writeProblem writes body, a Problem, a ValidationProblem or an OutreachProblem, with its status.
func writeProblem(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", ProblemContentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	data, _ := json.Marshal(body) //nolint:errchkjson // a Problem, ValidationProblem or OutreachProblem: strings, ints, bools, UUIDs and slices of strings cannot fail
	w.WriteHeader(status)
	// A failed write means the client has gone; there is no one left to tell.
	_, _ = w.Write(append(data, '\n'))
}

// problemResponse makes the OpenAPI responses whose body is a Problem, with their description.
func problemResponse(reg huma.Registry) func(desc string) *huma.Response {
	return func(desc string) *huma.Response {
		return &huma.Response{Description: desc, Content: map[string]*huma.MediaType{
			ProblemContentType: {Schema: reg.Schema(reflect.TypeFor[Problem](), true, "")},
		}}
	}
}

// ProblemResponse makes the OpenAPI responses whose body is a Problem, for an endpoint described
// outside this package (the ingest endpoint).
func ProblemResponse(reg huma.Registry) func(desc string) *huma.Response { return problemResponse(reg) }

// outreachResponse is the OpenAPI 403 of a command the outreach rules may refuse, with its
// description. Its body is an OutreachProblem whose outreach fields are present only when the outreach
// rules refused it (code outreach_denied): every other 403 of the command (forbidden,
// business_line_forbidden, …) is a plain Problem, so the schema requires only the Problem's fields.
func outreachResponse(reg huma.Registry, desc string) *huma.Response {
	ref := reg.Schema(reflect.TypeFor[OutreachProblem](), true, "")
	if s := reg.SchemaFromRef(ref.Ref); s != nil {
		s.Required = slices.Clone(reg.SchemaFromRef(reg.Schema(reflect.TypeFor[Problem](), true, "").Ref).Required)
		s.Description = "A Problem; when its code is outreach_denied, also what the outreach rules' refusal says of the outreach (docs/SPEC.md R-3.14.4)."
		s.PrecomputeMessages()
	}
	return &huma.Response{Description: desc, Content: map[string]*huma.MediaType{
		ProblemContentType: {Schema: ref},
	}}
}

// ValidationResponse is the OpenAPI response whose body is a ValidationProblem, with its description.
func ValidationResponse(reg huma.Registry, desc string) *huma.Response {
	return &huma.Response{Description: desc, Content: map[string]*huma.MediaType{
		ProblemContentType: {Schema: reg.Schema(reflect.TypeFor[ValidationProblem](), true, "")},
	}}
}
