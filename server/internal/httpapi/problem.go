// Package httpapi is the HTTP adapter: it authenticates requests, turns them into commands and
// queries and their results into responses. It holds no business rules and writes nothing itself:
// every write is a command run by the command layer. Errors are problem+json (CLAUDE.md "Errors").
package httpapi

import (
	"encoding/json"
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"

	"go.opentelemetry.io/otel/trace"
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

// WriteProblem writes a problem+json response carrying the trace id of the request's span.
func WriteProblem(w http.ResponseWriter, r *http.Request, status int, code, detail string) {
	writeProblem(w, status, newProblem(r, status, code, detail))
}

func newProblem(r *http.Request, status int, code, detail string) Problem {
	p := Problem{
		Type:   "about:blank",
		Title:  http.StatusText(status),
		Status: status,
		Code:   code,
		Detail: detail,
	}
	if sc := trace.SpanContextFromContext(r.Context()); sc.IsValid() {
		p.TraceID = sc.TraceID().String()
	}
	return p
}

// writeProblem writes body, a Problem or a ValidationProblem, with its status.
func writeProblem(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", ProblemContentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	data, _ := json.Marshal(body) //nolint:errchkjson // a Problem or ValidationProblem: strings, ints and a slice of strings cannot fail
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

// ValidationResponse is the OpenAPI response whose body is a ValidationProblem, with its description.
func ValidationResponse(reg huma.Registry, desc string) *huma.Response {
	return &huma.Response{Description: desc, Content: map[string]*huma.MediaType{
		ProblemContentType: {Schema: reg.Schema(reflect.TypeFor[ValidationProblem](), true, "")},
	}}
}
