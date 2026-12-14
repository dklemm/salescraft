package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/chaordic-io/crm/server/internal/httpapi"
)

func decode(t *testing.T, rec *httptest.ResponseRecorder) httpapi.Problem {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); ct != httpapi.ProblemContentType {
		t.Errorf("Content-Type = %q", ct)
	}
	var p httpapi.Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	return p
}

func TestWriteProblemCarriesTraceID(t *testing.T) {
	tp := sdktrace.NewTracerProvider()
	t.Cleanup(func() { _ = tp.Shutdown(t.Context()) })
	ctx, span := tp.Tracer("test").Start(t.Context(), "req")
	defer span.End()

	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/x", http.NoBody)
	httpapi.WriteProblem(rec, req, http.StatusNotFound, "not_found", "no such thing")

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d", rec.Code)
	}
	want := httpapi.Problem{
		Type: "about:blank", Title: "Not Found", Status: 404, Code: "not_found", Detail: "no such thing",
		TraceID: span.SpanContext().TraceID().String(),
	}
	if got := decode(t, rec); got != want {
		t.Errorf("problem = %+v, want %+v", got, want)
	}
}

func TestWriteProblemWithoutSpan(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/x", http.NoBody)
	httpapi.WriteProblem(rec, req, http.StatusInternalServerError, "internal", "")
	if p := decode(t, rec); p.TraceID != "" || p.Detail != "" || p.Title != "Internal Server Error" {
		t.Errorf("problem = %+v", p)
	}
}
