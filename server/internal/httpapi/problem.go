// Package httpapi is the HTTP adapter: it turns requests into commands and queries and their results
// into responses. For now it holds the error body every HTTP error uses (CLAUDE.md "Errors").
package httpapi

import (
	"encoding/json"
	"net/http"

	"go.opentelemetry.io/otel/trace"
)

// ProblemContentType is the media type of error bodies (RFC 9457).
const ProblemContentType = "application/problem+json"

// Problem is an RFC 9457 problem details body. Code is a stable, machine-readable error code; TraceID
// lets an operator find the request's trace and logs.
type Problem struct {
	Type    string `json:"type"`
	Title   string `json:"title"`
	Status  int    `json:"status"`
	Code    string `json:"code"`
	Detail  string `json:"detail,omitempty"`
	TraceID string `json:"traceId,omitempty"`
}

// WriteProblem writes a problem+json response carrying the trace id of the request's span.
func WriteProblem(w http.ResponseWriter, r *http.Request, status int, code, detail string) {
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
	w.Header().Set("Content-Type", ProblemContentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	body, _ := json.Marshal(p) // strings and an int: cannot fail
	w.WriteHeader(status)
	// A failed write means the client has gone; there is no one left to tell.
	_, _ = w.Write(append(body, '\n'))
}
