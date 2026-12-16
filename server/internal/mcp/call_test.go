package mcp_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel/trace"

	"github.com/chaordic-io/crm/server/internal/app"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/csvimport"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/mcp"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// standIn is an MCP server whose REST is the handler given, for an agent authenticated without a
// database: what the adapter itself does with the requests it makes and the answers it gets.
type standIn struct {
	url  string
	logs *testutil.Logs

	mu   sync.Mutex
	last *http.Request
	body string
}

func newStandIn(t *testing.T, rest http.HandlerFunc, authn httpapi.Authenticator) *standIn {
	t.Helper()
	s := &standIn{}
	_, s.logs = testutil.CaptureLogs(t)
	if authn == nil {
		authn = func(*http.Request) (command.Actor, error) {
			return command.Actor{Kind: command.ActorAgent, ID: uuid.New(), Workspace: uuid.New(), Role: command.RoleMember, Lines: command.AllLines()}, nil
		}
	}
	srv, err := mcp.New(&mcp.Config{
		Registry: app.Commands(nil), Queries: app.Queries(nil, nil), OpenAPI: committed(t), Authenticate: authn,
		Logger: slog.New(s.logs.Handler()),
		REST: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			s.mu.Lock()
			s.last, s.body = r, string(body)
			s.mu.Unlock()
			rest(w, r)
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	t.Cleanup(hs.Close)
	s.url = hs.URL
	return s
}

func (s *standIn) client(t *testing.T) *sdk.ClientSession {
	t.Helper()
	c := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := c.Connect(t.Context(), &sdk.StreamableClientTransport{
		Endpoint: s.url + mcp.Path, HTTPClient: &http.Client{Transport: bearer{"acme.crm.test", "crm_at_token"}}, DisableStandaloneSSE: true, MaxRetries: -1,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func (s *standIn) request() (req *http.Request, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last, s.body
}

func answer(status int, contentType, body string, header ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		for i := 0; i+1 < len(header); i += 2 {
			w.Header().Set(header[i], header[i+1])
		}
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

// A command tool's call is POST /v1/commands/<name>: its input the body, its other arguments the
// headers REST takes, with the agent's own Authorization.
func TestCommandRequest(t *testing.T) {
	s := newStandIn(t, answer(http.StatusOK, "application/json", `{"id":"x"}`), nil)
	cs := s.client(t)
	deal := uuid.NewString()
	res := call(t, cs, "deal_move", map[string]any{"dealId": deal, "stageId": deal, "ifMatch": 3, "rationale": "Über 100% sure: they signed", "idempotencyKey": "k-1"})
	if res.IsError {
		t.Fatalf("deal_move: %v", data(t, res))
	}
	req, body := s.request()
	rationale, err := url.PathUnescape(req.Header.Get(httpapi.HeaderRationale))
	if req.Method != http.MethodPost || req.URL.Path != "/v1/commands/deal.move" || req.Header.Get("Authorization") != "Bearer crm_at_token" ||
		req.Header.Get(httpapi.HeaderIfMatch) != `"3"` || req.Header.Get(httpapi.HeaderIdempotencyKey) != "k-1" || err != nil ||
		rationale != "Über 100% sure: they signed" || req.Header.Get("Content-Type") != "application/json" {
		t.Errorf("the request: %s %s %v", req.Method, req.URL, req.Header)
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(body), &sent); err != nil || len(sent) != 2 || sent["dealId"] != deal {
		t.Errorf("the body: %s", body)
	}
	if got := structured(t, res); got["id"] != "x" {
		t.Errorf("the result: %v", got)
	}

	for _, args := range []map[string]any{
		{"dealId": deal, "ifMatch": -1},
		{"dealId": deal, "ifMatch": "3"},
		{"dealId": deal, "rationale": 5},
	} {
		if p := data(t, call(t, cs, "deal_move", args)); p["code"] != "invalid_input" {
			t.Errorf("%v: %v", args, p)
		}
	}
	// A command without If-Match leaves ifMatch in the body, which REST's schema refuses.
	call(t, cs, "person_create", map[string]any{"name": "Ada", "ifMatch": 2, "idempotencyKey": nil})
	if _, body := s.request(); !strings.Contains(body, `"ifMatch":2`) || strings.Contains(body, "idempotencyKey") {
		t.Errorf("person_create's body: %s", body)
	}
}

// A command's input reaches REST as the agent wrote it, compacted: <, > and & are not HTML-escaped,
// which would grow the body past a limit REST itself keeps (E11, R-3.13.11).
func TestCommandBodyUnescaped(t *testing.T) {
	s := newStandIn(t, answer(http.StatusOK, "application/json", `{"id":"x"}`), nil)
	text := "<p>Tom & Jerry</p> <b>&lt;</b>"
	call(t, s.client(t), "note_create", map[string]any{"body": text, "personId": uuid.NewString()})
	_, body := s.request()
	var sent map[string]any
	if err := json.Unmarshal([]byte(body), &sent); err != nil || sent["body"] != text {
		t.Fatalf("the body: %s", body)
	}
	if !strings.Contains(body, `"body":"`+text+`"`) || strings.Contains(body, `\u003c`) || strings.Contains(body, `\u0026`) {
		t.Errorf("the body is escaped: %s", body)
	}
}

// A query tool's call is GET /v1/<path>: path arguments in the path, the others as query parameters, a
// list repeated.
func TestQueryRequest(t *testing.T) {
	s := newStandIn(t, answer(http.StatusOK, "application/json", `{"deals":[]}`), nil)
	cs := s.client(t)
	call(t, cs, "deals_list", map[string]any{"tag": []any{"a", "b c"}, "limit": 5, "deleted": true, "owner": nil})
	req, _ := s.request()
	q := req.URL.Query()
	if req.Method != http.MethodGet || req.URL.Path != "/v1/deals" || !slices.Equal(q["tag"], []string{"a", "b c"}) ||
		q.Get("limit") != "5" || q.Get("deleted") != "true" || q.Has("owner") {
		t.Errorf("the request: %s %s", req.Method, req.URL)
	}
	id := uuid.NewString()
	call(t, cs, "deals_get", map[string]any{"id": id})
	if req, _ = s.request(); req.URL.Path != "/v1/deals/"+id {
		t.Errorf("deals_get: %s", req.URL)
	}
	for _, args := range []map[string]any{{"id": ""}, {"id": []any{id, id}}, {"id": nil}} {
		if p := data(t, call(t, cs, "deals_get", args)); p["code"] != "invalid_input" {
			t.Errorf("deals_get %v: %v", args, p)
		}
	}
}

// REST's refusals are error results carrying the problem and when to retry; what is no answer of the
// API is a failure of ours, logged once (CLAUDE.md "Observable, with quiet logs").
func TestAnswers(t *testing.T) {
	for _, c := range []struct {
		name      string
		rest      http.HandlerFunc
		code      string
		retry     float64
		failure   string
		structure bool
	}{
		{name: "a refusal", rest: answer(http.StatusTooManyRequests, httpapi.ProblemContentType, `{"status":429,"code":"too_many_attempts"}`, "Retry-After", "7"), code: "too_many_attempts", retry: 7},
		{name: "a failure REST logged", rest: answer(http.StatusInternalServerError, httpapi.ProblemContentType, `{"status":500,"code":"internal"}`), code: "internal"},
		{name: "a page", rest: answer(http.StatusNotFound, "text/plain", "404 page not found"), code: "internal", failure: "mcp tool got no answer of the API"},
		{name: "no JSON", rest: answer(http.StatusOK, "application/json", "{"), code: "internal", failure: "mcp tool got an answer that is no JSON"},
		{name: "an unreadable proposal", rest: answer(http.StatusAccepted, "application/json", `{}`), code: "internal", failure: "mcp tool got a proposal it cannot read"},
		{name: "an unreadable problem", rest: answer(http.StatusForbidden, httpapi.ProblemContentType, `[]`), code: "internal", failure: "mcp tool got a problem it cannot read"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newStandIn(t, c.rest, nil)
			if c.failure != "" {
				s.logs.ExpectError(c.failure)
			}
			res := call(t, s.client(t), "person_create", map[string]any{"name": "Ada"})
			p := data(t, res)
			if !res.IsError || res.StructuredContent != nil || p["code"] != c.code || (c.retry != 0 && p["retryAfter"] != c.retry) {
				t.Errorf("%v", p)
			}
		})
	}
	s := newStandIn(t, answer(http.StatusAccepted, "application/json", `{"proposal":{"id":"p"}}`, httpapi.HeaderReplayed, "true"), nil)
	res := call(t, s.client(t), "person_create", map[string]any{"name": "Ada"})
	if got := structured(t, res); res.IsError || got["status"] != mcp.StatusPendingApproval || res.Meta["idempotentReplayed"] != true {
		t.Errorf("a proposal: %v %v", got, res.Meta)
	}
}

// The endpoint answers a refused authentication as REST does: 429 with Retry-After for an agent over
// its rate; an actor that is no agent is a bug, 500 logged once.
func TestEndpointRefusals(t *testing.T) {
	limited := newStandIn(t, answer(http.StatusOK, "application/json", `{}`), func(*http.Request) (command.Actor, error) {
		return command.Actor{}, &httpapi.RetryAfterError{Err: httpapi.ErrTooManyRequests, After: 1500 * time.Millisecond}
	})
	resp := post(t, limited.url+mcp.Path, "acme.crm.test", "crm_at_token", `{}`)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") != "2" || resp.Header.Get("WWW-Authenticate") != "" {
		t.Errorf("over the rate: %d %v", resp.StatusCode, resp.Header)
	}

	person := newStandIn(t, answer(http.StatusOK, "application/json", `{}`), func(*http.Request) (command.Actor, error) {
		return command.Actor{Kind: command.ActorUser, ID: uuid.New(), Workspace: uuid.New(), Role: command.RoleOwner}, nil
	})
	person.logs.ExpectError("mcp request failed")
	resp = post(t, person.url+mcp.Path, "acme.crm.test", "crm_at_token", `{}`)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusInternalServerError {
		t.Errorf("a person: %d", resp.StatusCode)
	}
}

// What the SDK refuses outside JSON-RPC is problem+json with a code, as REST answers, never its plain
// text; the SDK's message is the detail (CLAUDE.md "Errors"; R-3.13.11).
func TestTransportRefusals(t *testing.T) {
	s := newStandIn(t, answer(http.StatusOK, "application/json", `{}`), nil)
	ping := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	for _, c := range []struct {
		name, method, contentType, accept, version, body string
		status                                           int
		code                                             string
	}{
		{"a GET", http.MethodGet, "", "application/json, text/event-stream", "", "", 405, "method_not_allowed"},
		{"a DELETE", http.MethodDelete, "", "application/json, text/event-stream", "", "", 405, "method_not_allowed"},
		{"no JSON", http.MethodPost, "text/plain", "application/json, text/event-stream", "", ping, 415, "unsupported_media_type"},
		{"a narrow Accept", http.MethodPost, "application/json", "application/json", "", ping, 400, "invalid_request"},
		{"an unknown protocol version", http.MethodPost, "application/json", "application/json, text/event-stream", "1999-01-01", ping, 400, "invalid_request"},
		{"a body over the limit", http.MethodPost, "application/json", "application/json, text/event-stream", "", `{"x":"` + strings.Repeat("a", csvimport.MaxBodyBytes+128<<10) + `"}`, 413, "body_too_large"},
	} {
		t.Run(c.name, func(t *testing.T) {
			req, err := http.NewRequestWithContext(t.Context(), c.method, s.url+mcp.Path, strings.NewReader(c.body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer crm_at_token")
			req.Header.Set("Accept", c.accept)
			if c.contentType != "" {
				req.Header.Set("Content-Type", c.contentType)
			}
			if c.version != "" {
				req.Header.Set("Mcp-Protocol-Version", c.version)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			raw, _ := io.ReadAll(resp.Body)
			var p map[string]any
			if err := json.Unmarshal(raw, &p); err != nil {
				t.Fatalf("%d %q: %v", resp.StatusCode, raw, err)
			}
			if resp.StatusCode != c.status || resp.Header.Get("Content-Type") != httpapi.ProblemContentType ||
				p["code"] != c.code || p["status"] != float64(c.status) || p["detail"] == "" {
				t.Errorf("%d %v %v", resp.StatusCode, resp.Header, p)
			}
		})
	}
	// A JSON-RPC answer passes untouched.
	resp := post(t, s.url+mcp.Path, "acme.crm.test", "crm_at_token", ping)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		t.Errorf("a ping: %d %v", resp.StatusCode, resp.Header)
	}
}

// REST's 499 (the client gone, the work cancelled) is no result and no error log (the log capture
// fails the test on one): nobody reads it.
func TestClientGone(t *testing.T) {
	s := newStandIn(t, answer(httpapi.StatusClientClosedRequest, "", ""), nil)
	res, err := s.client(t).CallTool(t.Context(), &sdk.CallToolParams{Name: "person_create", Arguments: map[string]any{"name": "Ada"}})
	if err == nil && (res == nil || !res.IsError) {
		t.Errorf("a call whose client went: %v", res)
	}
}

// A 5xx the SDK writes as text is a failure of ours: logged at error level once, and answered as a
// problem with code internal, the trace id and no detail, its text kept from the client (CLAUDE.md
// "Observable, with quiet logs"; "Errors").
func TestTransportFailure(t *testing.T) {
	_, logs := testutil.CaptureLogs(t)
	logs.ExpectError("mcp request failed")
	h := mcp.Problems(slog.New(logs.Handler()), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom: internal state", http.StatusInternalServerError)
	}))
	traceID := trace.TraceID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	ctx := trace.ContextWithSpanContext(t.Context(), trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: traceID, SpanID: trace.SpanID{1, 2, 3, 4, 5, 6, 7, 8}, TraceFlags: trace.FlagsSampled,
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodPost, mcp.Path, http.NoBody))

	var p httpapi.Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("%d %q: %v", rec.Code, rec.Body.Bytes(), err)
	}
	if rec.Code != http.StatusInternalServerError || rec.Header().Get("Content-Type") != httpapi.ProblemContentType ||
		p.Status != http.StatusInternalServerError || p.Code != "internal" || p.Detail != "" || p.TraceID != traceID.String() {
		t.Errorf("%d %v %+v", rec.Code, rec.Header(), p)
	}
	if strings.Contains(rec.Body.String(), "boom") {
		t.Errorf("the SDK's text reached the client: %s", rec.Body.String())
	}
	n := 0
	for _, r := range logs.Records() {
		if r.Message == "mcp request failed" && r.Level == slog.LevelError {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d error logs, want 1: %v", n, logs.Records())
	}
}
