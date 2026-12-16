package httpapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/chaordic-io/crm/server/internal/app"
	"github.com/chaordic-io/crm/server/internal/command"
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

// NewProblem, the body MCP's own refusals share with REST's (R-3.13.11), takes the trace id from the
// context's span, and is what WriteProblem writes for the same request.
func TestNewProblemFromContext(t *testing.T) {
	tp := sdktrace.NewTracerProvider()
	t.Cleanup(func() { _ = tp.Shutdown(t.Context()) })
	ctx, span := tp.Tracer("test").Start(t.Context(), "call")
	defer span.End()
	got := httpapi.NewProblem(ctx, http.StatusUnprocessableEntity, "invalid_input", "bad")
	want := httpapi.Problem{
		Type: "about:blank", Title: "Unprocessable Entity", Status: 422, Code: "invalid_input", Detail: "bad",
		TraceID: span.SpanContext().TraceID().String(),
	}
	if got != want {
		t.Errorf("problem = %+v, want %+v", got, want)
	}
	rec := httptest.NewRecorder()
	httpapi.WriteProblem(rec, httptest.NewRequestWithContext(ctx, http.MethodPost, "/x", http.NoBody), 422, "invalid_input", "bad")
	if written := decode(t, rec); written != got {
		t.Errorf("written %+v, built %+v", written, got)
	}
	if p := httpapi.NewProblem(t.Context(), 500, "internal", ""); p.TraceID != "" {
		t.Errorf("without a span: %+v", p)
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

// A refusal by the outreach rules is 403 outreach_denied whose problem body carries the outreach as
// fields beside the problem's: the rule, every rule, the reason (also the detail), the channel, the
// country, the target and whether a person may override it (docs/SPEC.md R-3.14.4, §5.3). Expected,
// so never logged.
func TestOutreachDeniedProblem(t *testing.T) {
	tp := sdktrace.NewTracerProvider()
	t.Cleanup(func() { _ = tp.Shutdown(t.Context()) })
	ctx, span := tp.Tracer("test").Start(t.Context(), "req")
	defer span.End()
	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewJSONHandler(logs, nil))

	line, person := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	refusal := command.OutreachRefusal(&command.OutreachDenied{
		Rule: "DACH-cold-email", Rules: []string{"DACH-cold-email", "unverified-cold-email"},
		Reason: "denied: cold email to DE (rule DACH-cold-email)", Channel: command.ChannelEmail, Country: "DE",
		Overridable: true, BusinessLineID: line, PersonID: &person,
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/commands/touch.log", http.NoBody)
	httpapi.WriteError(rec, req, logger, "command failed", fmt.Errorf("command touch.log: %w", refusal))

	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", rec.Code)
	}
	if logs.Len() != 0 {
		t.Errorf("an expected refusal was logged: %s", logs)
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	want := map[string]any{
		"type": "about:blank", "title": "Forbidden", "status": float64(403), "code": "outreach_denied",
		"detail": "denied: cold email to DE (rule DACH-cold-email)", "traceId": span.SpanContext().TraceID().String(),
		"rule": "DACH-cold-email", "rules": []any{"DACH-cold-email", "unverified-cold-email"},
		"reason": "denied: cold email to DE (rule DACH-cold-email)", "channel": "email", "country": "DE",
		"overridable": true, "businessLineId": line.String(), "personId": person.String(),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problem = %v\nwant      %v", got, want)
	}
	// The detail and the reason agree; the refusal keeps its own copy of the rules.
	if refusal.Detail != refusal.Outreach.Reason {
		t.Errorf("detail %q, reason %q", refusal.Detail, refusal.Outreach.Reason)
	}

	// Any other refusal has none of the outreach fields.
	rec = httptest.NewRecorder()
	httpapi.WriteError(rec, req, logger, "command failed", command.ErrForbidden)
	var plain map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &plain); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"rule", "rules", "reason", "channel", "overridable", "businessLineId"} {
		if _, ok := plain[field]; ok {
			t.Errorf("a forbidden problem has %s: %v", field, plain)
		}
	}
}

// Every outreach command's 403 in the contract is the outreach problem and names outreach_denied; so
// is that of a command that runs another in its place (proposal.approve), which the outreach rules
// refuse at approval (docs/SPEC.md R-3.14.7: "the approval is refused and the Proposal stays pending");
// every other command's is the plain problem.
func TestOutreachDeniedInTheContract(t *testing.T) {
	data, err := app.OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	doc := parseSpec(t, data)
	reg := app.Commands(nil)
	for _, c := range reg.All() {
		if !httpapi.Exposed(c) {
			continue
		}
		op := doc.Paths[httpapi.CommandPathPrefix+c.Info().Name]["post"]
		forbidden := op.Responses["403"]
		ref := schemaName(forbidden.Content[httpapi.ProblemContentType].Schema.Ref)
		scoped := c.InputType().Implements(reflect.TypeFor[command.OutreachScoped]()) || command.Delegates(c)
		if want := map[bool]string{true: "OutreachProblem", false: "Problem"}[scoped]; ref != want {
			t.Errorf("%s: 403 is %s, want %s", c.Info().Name, ref, want)
		}
		if names := strings.Contains(forbidden.Description, "outreach_denied"); names != scoped {
			t.Errorf("%s: 403 names outreach_denied %v, want %v", c.Info().Name, names, scoped)
		}
	}
	if !strings.Contains(doc.Paths[httpapi.CommandPathPrefix+"proposal.approve"]["post"].Responses["403"].Description, "Proposal stays pending") {
		t.Error("proposal.approve's 403 does not say the Proposal stays pending")
	}
	for _, name := range command.OutreachCommands {
		if _, ok := doc.Paths[httpapi.CommandPathPrefix+name]; !ok {
			t.Errorf("outreach command %s is not in the contract", name)
		}
	}
	props := doc.Components.Schemas["OutreachProblem"].Properties
	for _, field := range []string{"code", "detail", "traceId", "rule", "rules", "reason", "channel", "country", "overridable", "businessLineId", "personId", "organisationId"} {
		if _, ok := props[field]; !ok {
			t.Errorf("OutreachProblem has no %s", field)
		}
	}
}

// The 403 of an outreach command also answers forbidden, business_line_forbidden, csrf_token_invalid
// and the agents' codes as a plain Problem, so the published schema requires only the Problem's fields:
// a client generated from the contract finds the outreach fields optional, and a plain 403 body is
// valid against it.
func TestOutreachProblemRequiresOnlyTheProblem(t *testing.T) {
	data, err := app.OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	schemas := parseSpec(t, data).Components.Schemas
	if got, want := schemas["OutreachProblem"].Required, schemas["Problem"].Required; !slices.Equal(got, want) || len(want) == 0 {
		t.Errorf("OutreachProblem requires %v, want the Problem's %v", got, want)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/commands/outreach_draft.mark_sent", http.NoBody)
	httpapi.WriteError(rec, req, slog.New(slog.DiscardHandler), "command failed", command.ErrForbidden)
	var plain map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &plain); err != nil {
		t.Fatal(err)
	}
	for _, field := range schemas["OutreachProblem"].Required {
		if _, ok := plain[field]; !ok {
			t.Errorf("a plain 403 lacks %s, which the outreach 403's schema requires", field)
		}
	}
}

// A command only people run (outreach_draft.mark_sent) never becomes a Proposal: its contract offers
// no 202 and no CRM-Rationale header, which every other data command offers (R-3.11.6: an agent is
// 403 forbidden).
func TestPeopleOnlyCommandsOfferNoProposal(t *testing.T) {
	data, err := app.OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	doc := parseSpec(t, data)
	peopleOnly := 0
	for _, c := range app.Commands(nil).All() {
		info := c.Info()
		if !httpapi.Exposed(c) || info.Permission != command.PermData {
			continue
		}
		op := doc.Paths[httpapi.CommandPathPrefix+info.Name]["post"]
		_, accepted := op.Responses["202"]
		rationale := false
		for _, p := range op.Parameters {
			rationale = rationale || p.Name == httpapi.HeaderRationale
		}
		only := command.IsPeopleOnly(c)
		if only {
			peopleOnly++
		}
		if accepted == only || rationale == only {
			t.Errorf("%s (people only %v): 202 %v, CRM-Rationale %v", info.Name, only, accepted, rationale)
		}
	}
	if peopleOnly == 0 {
		t.Error("no command is for people only: outreach_draft.mark_sent is")
	}
}
