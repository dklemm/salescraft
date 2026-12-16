package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
)

// The outcomes of a tool call, as crm_agent_calls_total counts them.
const (
	outcomeOK       = "ok"
	outcomeProposed = "proposed"
	outcomeRefused  = "refused"
	outcomeFailed   = "failed"
)

// call is a tool's handler: the REST request of its command or query, made for the request's agent
// with its own bearer token, and REST's answer as the tool's result.
func (s *Server) call(t *Tool) sdk.ToolHandler {
	return func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		ctx, span := s.tracer.Start(ctx, "mcp tool "+t.SDK.Name, trace.WithAttributes(attribute.String("mcp.tool", t.SDK.Name)))
		defer span.End()
		caller, ok := callerFrom(ctx)
		if !ok {
			return nil, errNoActor
		}
		var args json.RawMessage
		if req.Params != nil {
			args = req.Params.Arguments
		}
		res, outcome, err := s.run(ctx, t, caller, args)
		if err != nil {
			return nil, err
		}
		if outcome == outcomeFailed {
			span.SetStatus(codes.Error, "tool failed")
		}
		s.calls.Add(ctx, 1, metric.WithAttributes(attribute.String("tool_or_command", t.Operation), attribute.String("outcome", outcome)))
		return res, nil
	}
}

// run serves the tool's REST request and makes its result. An error is the caller gone.
func (s *Server) run(ctx context.Context, t *Tool, caller *caller, args json.RawMessage) (*sdk.CallToolResult, string, error) {
	// The REST routes run as if routed afresh (no route context of /mcp), for the agent's workspace.
	rctx := context.WithValue(httpapi.WithWorkspace(ctx, caller.actor.Workspace), chi.RouteCtxKey, (*chi.Context)(nil))
	req, refusals := t.request(rctx, args)
	if len(refusals) > 0 {
		return s.refused(ctx, refusals)
	}
	req.Header.Set(httpapi.HeaderAuthorization, caller.authorization)
	rec := s.serveREST(t, req)
	if rec.status == httpapi.StatusClientClosedRequest {
		// The client went away and the work was cancelled with it: nobody reads a result.
		cause := context.Cause(ctx)
		if cause == nil {
			cause = context.Canceled
		}
		return nil, "", fmt.Errorf("mcp: %s: %w", t.SDK.Name, cause)
	}
	mediaType, _, _ := mime.ParseMediaType(rec.header.Get("Content-Type"))
	switch {
	case mediaType == "application/json" && (rec.status == http.StatusOK || rec.status == http.StatusAccepted):
		return s.answer(ctx, t, rec)
	case mediaType == httpapi.ProblemContentType:
		return s.problem(ctx, rec)
	default:
		// REST answers every request of a known route with JSON or a problem: anything else is a bug.
		s.log.ErrorContext(ctx, "mcp tool got no answer of the API", "tool", t.SDK.Name, "status", rec.status, "content_type", mediaType)
		return s.failure(ctx)
	}
}

// serveREST serves the tool's REST request in a span of its own, "<method> <route>" below the tool's,
// with its route and status, and an error status for a failure (5xx) (docs/SPEC.md R-3.13.11).
func (s *Server) serveREST(t *Tool, req *http.Request) *recorder {
	ctx, span := s.tracer.Start(req.Context(), t.method+" "+t.path, trace.WithSpanKind(trace.SpanKindInternal),
		trace.WithAttributes(attribute.String("http.request.method", t.method), attribute.String("http.route", t.path)))
	defer span.End()
	rec := &recorder{header: http.Header{}}
	s.rest.ServeHTTP(rec, req.WithContext(ctx))
	span.SetAttributes(attribute.Int("http.response.status_code", rec.status))
	if rec.status >= http.StatusInternalServerError {
		span.SetStatus(codes.Error, http.StatusText(rec.status))
	}
	return rec
}

// answer is the result of a command that ran or was proposed, or of a query: its output as structured
// content, and as text, marked as data.
func (s *Server) answer(ctx context.Context, t *Tool, rec *recorder) (*sdk.CallToolResult, string, error) {
	body, outcome := rec.body.Bytes(), outcomeOK
	if rec.status == http.StatusAccepted {
		var proposed struct {
			Proposal json.RawMessage `json:"proposal"`
		}
		if err := json.Unmarshal(body, &proposed); err != nil || len(proposed.Proposal) == 0 {
			s.log.ErrorContext(ctx, "mcp tool got a proposal it cannot read", "tool", t.SDK.Name)
			return s.failure(ctx)
		}
		body, _ = json.Marshal(struct { //nolint:errchkjson // valid JSON and a string
			Proposal json.RawMessage `json:"proposal"`
			Status   string          `json:"status"`
		}{proposed.Proposal, StatusPendingApproval})
		outcome = outcomeProposed
	}
	structured, err := decodeJSON(body)
	if err != nil {
		s.log.ErrorContext(ctx, "mcp tool got an answer that is no JSON", "tool", t.SDK.Name)
		return s.failure(ctx)
	}
	res := &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: asData(body)}}, StructuredContent: structured}
	if rec.header.Get(httpapi.HeaderReplayed) == "true" {
		res.Meta = sdk.Meta{"idempotentReplayed": true}
	}
	return res, outcome, nil
}

// problem is the error result of a refusal or failure REST answered: its problem body (code, detail,
// traceId, and what the outreach rules or validation add), with retryAfter when it said when to retry.
// REST logged a failure already.
func (s *Server) problem(ctx context.Context, rec *recorder) (*sdk.CallToolResult, string, error) {
	decoded, err := decodeJSON(rec.body.Bytes())
	p, ok := decoded.(map[string]any)
	if err != nil || !ok {
		s.log.ErrorContext(ctx, "mcp tool got a problem it cannot read", "status", rec.status)
		return s.failure(ctx)
	}
	if secs, err := strconv.Atoi(rec.header.Get("Retry-After")); err == nil {
		p["retryAfter"] = secs
	}
	if errs, ok := p["errors"].([]any); ok {
		for _, e := range errs {
			if fe, ok := e.(map[string]any); ok {
				if loc, ok := fe["location"].(string); ok {
					fe["location"] = argumentLocation(loc)
				}
			}
		}
	}
	outcome := outcomeRefused
	if rec.status >= http.StatusInternalServerError {
		outcome = outcomeFailed
	}
	return errorResult(p), outcome, nil
}

// argumentLocation is where in the tool's arguments REST's location of a reason is: the body's fields
// and the query's parameters are all arguments.
func argumentLocation(loc string) string {
	for _, prefix := range []string{"body", "query", "path"} {
		if rest, ok := strings.CutPrefix(loc, prefix); ok && (rest == "" || rest[0] == '.' || rest[0] == '[') {
			return "arguments" + rest
		}
	}
	return loc
}

// refused is the result of arguments the tool refused before any request: 422 invalid_input with every
// reason, as REST answers.
func (s *Server) refused(ctx context.Context, reasons []httpapi.FieldError) (*sdk.CallToolResult, string, error) {
	p := httpapi.ValidationProblem{
		Problem: httpapi.NewProblem(ctx, http.StatusUnprocessableEntity, command.CodeInvalidInput, "the arguments do not match the tool's schema"),
		Errors:  reasons,
	}
	return errorResult(p), outcomeRefused, nil
}

// failure is the result of a failure of ours, logged already: 500 internal.
func (s *Server) failure(ctx context.Context) (*sdk.CallToolResult, string, error) {
	return errorResult(httpapi.NewProblem(ctx, http.StatusInternalServerError, "internal", "")), outcomeFailed, nil
}

// errorResult is an error result: the problem as text, marked as data like every result (its detail
// may name what people wrote).
func errorResult(problem any) *sdk.CallToolResult {
	body, _ := json.Marshal(problem) //nolint:errchkjson // a problem: strings, numbers, booleans, lists and maps of them
	return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: asData(body)}}}
}

// decodeJSON decodes JSON keeping its numbers exact.
func decodeJSON(body []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	return v, nil
}

// request is the REST request of a call with the arguments given, or the reasons the arguments are
// refused before any request.
func (t *Tool) request(ctx context.Context, raw json.RawMessage) (*http.Request, []httpapi.FieldError) {
	args := map[string]json.RawMessage{}
	if trimmed := bytes.TrimSpace(raw); len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		if err := json.Unmarshal(trimmed, &args); err != nil {
			return nil, []httpapi.FieldError{{Location: "arguments", Message: "the arguments must be a JSON object"}}
		}
	}
	if t.Kind == KindQuery {
		return t.queryRequest(ctx, args)
	}
	return t.commandRequest(ctx, args)
}

// commandRequest is POST /v1/commands/<name> with the input as its body and the other arguments as
// their headers. An argument the command does not take stays in the body, which REST refuses.
func (t *Tool) commandRequest(ctx context.Context, args map[string]json.RawMessage) (*http.Request, []httpapi.FieldError) {
	header := http.Header{"Content-Type": {"application/json"}}
	var refusals []httpapi.FieldError
	take := func(name string, set func(json.RawMessage) string) {
		v, ok := args[name]
		if !ok {
			return
		}
		delete(args, name)
		if bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return
		}
		if msg := set(v); msg != "" {
			refusals = append(refusals, httpapi.FieldError{Location: "arguments." + name, Message: msg})
		}
	}
	take(ArgIdempotencyKey, func(v json.RawMessage) string {
		var key string
		if json.Unmarshal(v, &key) != nil {
			return "expected a string"
		}
		header.Set(httpapi.HeaderIdempotencyKey, key)
		return ""
	})
	if t.ifMatch {
		take(ArgIfMatch, func(v json.RawMessage) string {
			var version int64
			if json.Unmarshal(v, &version) != nil || version < 0 {
				return "expected a version: a whole number, 0 or more"
			}
			header.Set(httpapi.HeaderIfMatch, strconv.Quote(strconv.FormatInt(version, 10)))
			return ""
		})
	}
	if t.rationale {
		take(ArgRationale, func(v json.RawMessage) string {
			var rationale string
			if json.Unmarshal(v, &rationale) != nil {
				return "expected a string"
			}
			header.Set(httpapi.HeaderRationale, url.PathEscape(rationale))
			return ""
		})
	}
	if len(refusals) > 0 {
		return nil, refusals
	}
	// The input as the agent wrote it, compacted: HTML escaping would grow each <, > and & sixfold
	// and take a body REST accepts past its limit (E11).
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(args); err != nil {
		return nil, []httpapi.FieldError{{Location: "arguments", Message: "the arguments must be a JSON object"}}
	}
	body := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	req, err := http.NewRequestWithContext(ctx, t.method, t.path, bytes.NewReader(body))
	if err != nil {
		return nil, []httpapi.FieldError{{Location: "arguments", Message: err.Error()}}
	}
	req.Header = header
	return req, nil
}

// queryRequest is GET /v1/<path> with the arguments as the path's segments and the query's parameters.
func (t *Tool) queryRequest(ctx context.Context, args map[string]json.RawMessage) (*http.Request, []httpapi.FieldError) {
	path, values := t.path, url.Values{}
	var refusals []httpapi.FieldError
	refuse := func(name, msg string) {
		refusals = append(refusals, httpapi.FieldError{Location: "arguments." + name, Message: msg})
	}
	for name, v := range args {
		in, known := t.params[name]
		if !known {
			refuse(name, "the tool takes no such argument")
			continue
		}
		texts, ok, err := paramTexts(v)
		switch {
		case err != nil:
			refuse(name, err.Error())
		case !ok:
			// null: as if not given
		case in == "path" && (len(texts) != 1 || texts[0] == ""):
			refuse(name, "expected one value, not empty")
		case in == "path":
			path = strings.ReplaceAll(path, "{"+name+"}", url.PathEscape(texts[0]))
		default:
			values[name] = texts
		}
	}
	for name, in := range t.params {
		if in == "path" && strings.Contains(path, "{"+name+"}") && !hasRefusal(refusals, name) {
			refuse(name, "required argument is missing")
		}
	}
	if len(refusals) > 0 {
		return nil, refusals
	}
	target := path
	if len(values) > 0 {
		target += "?" + values.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, t.method, target, http.NoBody)
	if err != nil {
		return nil, []httpapi.FieldError{{Location: "arguments", Message: err.Error()}}
	}
	return req, nil
}

func hasRefusal(refusals []httpapi.FieldError, name string) bool {
	for _, r := range refusals {
		if r.Location == "arguments."+name {
			return true
		}
	}
	return false
}

var errParamValue = errors.New("expected a string, number or boolean, or a list of them")

// paramTexts is an argument of a query as the text of its parameter's values: one for a string,
// number or boolean, one each for a list of them; not ok for null.
func paramTexts(raw json.RawMessage) (texts []string, ok bool, err error) {
	v, err := decodeJSON(raw)
	if err != nil {
		return nil, false, errParamValue
	}
	if v == nil {
		return nil, false, nil
	}
	if list, isList := v.([]any); isList {
		for _, e := range list {
			text, scalar := scalarText(e)
			if !scalar {
				return nil, false, errParamValue
			}
			texts = append(texts, text)
		}
		return texts, true, nil
	}
	text, scalar := scalarText(v)
	if !scalar {
		return nil, false, errParamValue
	}
	return []string{text}, true, nil
}

func scalarText(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case json.Number:
		return x.String(), true
	case bool:
		return strconv.FormatBool(x), true
	}
	return "", false
}

// caller is the agent of an MCP request and the Authorization header it presented, which its tool
// calls present to REST in turn.
type caller struct {
	actor         *command.Actor
	authorization string
}

func callerFrom(ctx context.Context) (*caller, bool) {
	c, ok := ctx.Value(actorKey{}).(*caller)
	return c, ok
}

// recorder keeps REST's answer to a tool's request.
type recorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (r *recorder) Header() http.Header { return r.header }

func (r *recorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.body.Write(b) //nolint:wrapcheck // a buffer's write never fails
}
