package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/analysis"
	"github.com/chaordic-io/crm/server/internal/config"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/report"
	"github.com/chaordic-io/crm/server/internal/telemetry"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

var traceparentPattern = regexp.MustCompile(`^00-([0-9a-f]{32})-([0-9a-f]{16})-0[01]$`)

type fixture struct {
	app   *App
	logs  *testutil.Logs
	spans *tracetest.SpanRecorder
	// reports are the options the session client's reports read with.
	reports []report.Option
	// analysis are the options the session client's analysis queries read with.
	analysis []analysis.Option
	// crm mounts the session client's API as crmd does (MountCRM), from the app's configuration.
	crm bool
}

func newFixture(t *testing.T, checks ...ReadinessCheck) fixture {
	t.Helper()
	spans := tracetest.NewSpanRecorder()
	tp := telemetry.NewTracerProvider(sdktrace.WithSpanProcessor(spans))
	tel, err := telemetry.Setup(t.Context(), "", "test")
	if err != nil {
		t.Fatalf("telemetry: %v", err)
	}
	tel.TracerProvider = tp
	t.Cleanup(func() { _ = tp.Shutdown(context.WithoutCancel(t.Context())) })

	_, logs := testutil.CaptureLogs(t)
	logger := slog.New(telemetry.WithTraceIDs(logs.Handler()))
	cfg := testutil.Config(t, nil)
	return fixture{app: New(&cfg, logger, tel, checks...), logs: logs, spans: spans}
}

func (f *fixture) server(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(f.app.Handler())
	t.Cleanup(srv.Close)
	return srv
}

// response is what a test needs of an HTTP response, read and closed.
type response struct {
	StatusCode int
	Header     http.Header
	Body       string
}

func fetch(ctx context.Context, method, url string, header http.Header) (response, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, http.NoBody)
	if err != nil {
		return response{}, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return response{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return response{}, err
	}
	return response{StatusCode: resp.StatusCode, Header: resp.Header, Body: string(body)}, nil
}

func do(t *testing.T, method, url string, header http.Header) response {
	t.Helper()
	resp, err := fetch(t.Context(), method, url, header)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	return resp
}

func get(t *testing.T, url string, header http.Header) response {
	t.Helper()
	return do(t, http.MethodGet, url, header)
}

func traceID(t *testing.T, resp response) string {
	t.Helper()
	m := traceparentPattern.FindStringSubmatch(resp.Header.Get("Traceparent"))
	if m == nil {
		t.Fatalf("Traceparent header %q is not a W3C traceparent", resp.Header.Get("Traceparent"))
	}
	return m[1]
}

func TestHealthAndReadiness(t *testing.T) {
	f := newFixture(t, ReadinessCheck{Name: "always", Check: func(context.Context) error { return nil }})
	srv := f.server(t)
	for _, path := range []string{"/healthz", "/readyz"} {
		resp := get(t, srv.URL+path, nil)
		if resp.StatusCode != http.StatusOK || resp.Body != "ok" {
			t.Errorf("GET %s = %d %q, want 200 \"ok\"", path, resp.StatusCode, resp.Body)
		}
		traceID(t, resp)
	}
	// No error logs during normal requests: the log capture fails the test at cleanup otherwise.
}

func TestRequestCarriesTraceID(t *testing.T) {
	f := newFixture(t)
	srv := f.server(t)

	resp := get(t, srv.URL+"/healthz", nil)
	id := traceID(t, resp)

	spans := f.spans.Ended()
	if len(spans) != 1 {
		t.Fatalf("recorded %d spans, want 1", len(spans))
	}
	if got := spans[0].SpanContext().TraceID().String(); got != id {
		t.Errorf("header trace id %s, span trace id %s", id, got)
	}
	if spans[0].Name() != "GET /healthz" {
		t.Errorf("span name = %q, want %q", spans[0].Name(), "GET /healthz")
	}
}

func TestIncomingTraceIsContinued(t *testing.T) {
	f := newFixture(t)
	srv := f.server(t)
	const incoming = "4bf92f3577b34da6a3ce929d0e0e4736"
	resp := get(t, srv.URL+"/healthz", http.Header{"Traceparent": {"00-" + incoming + "-00f067aa0ba902b7-01"}})
	if got := traceID(t, resp); got != incoming {
		t.Errorf("trace id %s, want the caller's %s", got, incoming)
	}
}

// The caller's trace id is continued, but not its sampling decision: a `-00` traceparent still gets a
// recorded span and a sampled Traceparent response (docs/SPEC.md §4.6, "every request gets a span").
func TestUnsampledIncomingTraceIsStillRecorded(t *testing.T) {
	f := newFixture(t)
	srv := f.server(t)
	const incoming = "4bf92f3577b34da6a3ce929d0e0e4736"
	resp := get(t, srv.URL+"/healthz", http.Header{"Traceparent": {"00-" + incoming + "-00f067aa0ba902b7-00"}})
	if got := traceID(t, resp); got != incoming {
		t.Errorf("trace id %s, want the caller's %s", got, incoming)
	}
	if tp := resp.Header.Get("Traceparent"); !strings.HasSuffix(tp, "-01") {
		t.Errorf("Traceparent %q, want the sampled flag 01", tp)
	}
	spans := f.spans.Ended()
	if len(spans) != 1 || spans[0].SpanContext().TraceID().String() != incoming {
		t.Fatalf("recorded %d spans, want 1 in the caller's trace", len(spans))
	}
}

func decodeProblem(t *testing.T, resp response) httpapi.Problem {
	t.Helper()
	if ct := resp.Header.Get("Content-Type"); ct != httpapi.ProblemContentType {
		t.Errorf("Content-Type = %q", ct)
	}
	var p httpapi.Problem
	if err := json.Unmarshal([]byte(resp.Body), &p); err != nil {
		t.Fatalf("problem body %q: %v", resp.Body, err)
	}
	if p.TraceID != traceID(t, resp) {
		t.Errorf("body trace id %q differs from the header's", p.TraceID)
	}
	return p
}

func TestErrorBodiesCarryTraceID(t *testing.T) {
	f := newFixture(t)
	srv := f.server(t)

	resp := get(t, srv.URL+"/nope", nil)
	if p := decodeProblem(t, resp); resp.StatusCode != http.StatusNotFound || p.Code != "not_found" {
		t.Errorf("GET /nope = %d %+v", resp.StatusCode, p)
	}

	resp = do(t, http.MethodPost, srv.URL+"/healthz", nil)
	if p := decodeProblem(t, resp); resp.StatusCode != http.StatusMethodNotAllowed || p.Code != "method_not_allowed" {
		t.Errorf("POST /healthz = %d %+v", resp.StatusCode, p)
	}
}

func TestPanicIsOneErrorLogAndA500(t *testing.T) {
	f := newFixture(t)
	f.app.router.Get("/boom", func(http.ResponseWriter, *http.Request) { panic("kaboom") })
	srv := f.server(t)
	f.logs.ExpectError("panic while handling a request")

	resp := get(t, srv.URL+"/boom", nil)
	p := decodeProblem(t, resp)
	if resp.StatusCode != http.StatusInternalServerError || p.Code != "internal" {
		t.Errorf("GET /boom = %d %+v", resp.StatusCode, p)
	}
	rec, ok := f.logs.Find("panic while handling a request")
	if !ok {
		t.Fatal("no panic log")
	}
	if rec.Attrs[telemetry.TraceIDKey] != p.TraceID || rec.Attrs["panic"] != "kaboom" {
		t.Errorf("panic log attrs = %v, want trace id %s", rec.Attrs, p.TraceID)
	}
}

func TestAbortHandlerPanicIsNotLogged(t *testing.T) {
	f := newFixture(t)
	f.app.router.Get("/abort", func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })
	srv := f.server(t)
	if _, err := fetch(t.Context(), http.MethodGet, srv.URL+"/abort", nil); err == nil {
		t.Fatal("aborted request got a response")
	}
}

func TestNotReady(t *testing.T) {
	f := newFixture(t, ReadinessCheck{Name: "database", Check: func(context.Context) error { return errors.New("down") }})
	srv := f.server(t)
	resp := get(t, srv.URL+"/readyz", nil)
	p := decodeProblem(t, resp)
	if resp.StatusCode != http.StatusServiceUnavailable || p.Code != "not_ready" || p.Detail != "database is not ready" {
		t.Errorf("GET /readyz = %d %+v", resp.StatusCode, p)
	}
	if rec, ok := f.logs.Find("not ready"); !ok || rec.Attrs["dependency"] != "database" || rec.Level != slog.LevelWarn {
		t.Errorf("not-ready warning = %v, %v", rec, ok)
	}
}

// Readiness is logged only when it changes: a warning once when a dependency becomes not ready, an
// info line once when all are ready again, nothing on repeated probes (SPEC "Health";
// docs/decisions/2026-12-14-logs-only-for-exceptional-events-trace-ids-without-a-collect.md).
func TestReadinessLoggedOnlyOnChange(t *testing.T) {
	var dbErr, cacheErr atomic.Pointer[error]
	check := func(p *atomic.Pointer[error]) func(context.Context) error {
		return func(context.Context) error {
			if e := p.Load(); e != nil {
				return *e
			}
			return nil
		}
	}
	f := newFixture(t,
		ReadinessCheck{Name: "database", Check: check(&dbErr)},
		ReadinessCheck{Name: "cache", Check: check(&cacheErr)})
	srv := f.server(t)
	down := errors.New("down")
	probe := func(want int) {
		t.Helper()
		if resp := get(t, srv.URL+"/readyz", nil); resp.StatusCode != want {
			t.Fatalf("GET /readyz = %d, want %d", resp.StatusCode, want)
		}
	}
	type line struct {
		level slog.Level
		msg   string
		dep   any
	}
	readinessLogs := func() []line {
		var out []line
		for _, r := range f.logs.Records() {
			if r.Message == "not ready" || r.Message == "ready again" {
				out = append(out, line{r.Level, r.Message, r.Attrs["dependency"]})
			}
		}
		return out
	}

	probe(http.StatusOK)
	probe(http.StatusOK)
	dbErr.Store(&down)
	probe(http.StatusServiceUnavailable)
	probe(http.StatusServiceUnavailable)
	probe(http.StatusServiceUnavailable)
	dbErr.Store(nil)
	cacheErr.Store(&down)
	probe(http.StatusServiceUnavailable)
	probe(http.StatusServiceUnavailable)
	cacheErr.Store(nil)
	probe(http.StatusOK)
	probe(http.StatusOK)

	want := []line{
		{slog.LevelWarn, "not ready", "database"},
		{slog.LevelWarn, "not ready", "cache"},
		{slog.LevelInfo, "ready again", nil},
	}
	if got := readinessLogs(); !slices.Equal(got, want) {
		t.Errorf("readiness logs = %+v, want %+v", got, want)
	}
}

// Whatever the sequence of probe outcomes, set reports a change exactly when the outcome differs from
// the previous one (the server starts ready), so the log has one line per change and none per repeat.
func TestReadinessStateReportsOnlyChanges(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		outcomes := rapid.SliceOf(rapid.SampledFrom([]string{"", "database", "cache"})).Draw(t, "outcomes")
		var s readinessState
		prev := ""
		for i, o := range outcomes {
			if got, want := s.set(o), o != prev; got != want {
				t.Fatalf("probe %d: set(%q) after %q = %v, want %v", i, o, prev, got, want)
			}
			prev = o
		}
	})
}

func listen(t *testing.T) net.Listener {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return ln
}

// slowRoute registers a route that signals when it starts and finishes when released.
func slowRoute(f *fixture) (started, release chan struct{}) {
	started, release = make(chan struct{}), make(chan struct{})
	f.app.router.Get("/slow", func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		writeText(w, http.StatusOK, "done")
	})
	return started, release
}

func TestGracefulShutdownCompletesInFlightRequests(t *testing.T) {
	f := newFixture(t)
	started, release := slowRoute(&f)
	ln := listen(t)
	url := "http://" + ln.Addr().String()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	served := make(chan error, 1)
	go func() { served <- f.app.Serve(ctx, ln) }()

	type result struct {
		resp response
		err  error
	}
	got := make(chan result, 1)
	go func() {
		resp, err := fetch(t.Context(), http.MethodGet, url+"/slow", nil)
		got <- result{resp, err}
	}()
	<-started
	cancel()

	select {
	case err := <-served:
		t.Fatalf("Serve returned %v while a request was in flight", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)

	if r := <-got; r.err != nil || r.resp.StatusCode != http.StatusOK || r.resp.Body != "done" {
		t.Errorf("in-flight request = %+v", r)
	}
	if err := <-served; err != nil {
		t.Errorf("Serve = %v, want nil after a graceful shutdown", err)
	}
	if _, ok := f.logs.Find("stopped"); !ok {
		t.Error("no \"stopped\" log")
	}
	dialer := net.Dialer{Timeout: time.Second}
	if conn, err := dialer.DialContext(t.Context(), "tcp", ln.Addr().String()); err == nil {
		_ = conn.Close()
		t.Error("the server still accepts connections after shutdown")
	}
}

func TestShutdownTimeoutIsAnError(t *testing.T) {
	f := newFixture(t)
	f.app.ShutdownTimeout = 50 * time.Millisecond
	started, release := slowRoute(&f)
	defer close(release)
	ln := listen(t)

	ctx, cancel := context.WithCancel(t.Context())
	served := make(chan error, 1)
	go func() { served <- f.app.Serve(ctx, ln) }()
	go func() { _, _ = fetch(t.Context(), http.MethodGet, "http://"+ln.Addr().String()+"/slow", nil) }()
	<-started
	cancel()
	if err := <-served; !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Serve = %v, want the shutdown deadline", err)
	}
}

func TestServeReportsListenerFailure(t *testing.T) {
	f := newFixture(t)
	ln := listen(t)
	_ = ln.Close()
	if err := f.app.Serve(t.Context(), ln); err == nil || !strings.HasPrefix(err.Error(), "serve: ") {
		t.Errorf("Serve on a closed listener = %v", err)
	}
}

func TestRun(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := f.app.Run(ctx); err != nil {
		t.Errorf("Run with a canceled context = %v, want a clean stop", err)
	}

	taken := listen(t) // the port is in use, so listening on it fails without any DNS lookup
	t.Cleanup(func() { _ = taken.Close() })
	addr := taken.Addr().String()
	bad := testutil.Config(t, map[string]string{config.EnvHTTPAddr: addr})
	f.app.cfg = &bad
	if err := f.app.Run(t.Context()); err == nil || !strings.Contains(err.Error(), "listen on "+addr) {
		t.Errorf("Run on a bad address = %v", err)
	}
}

// R-4.2.1: the web app answers every GET the server has no route for; /v1 paths and the health checks keep
// their own answers.
func TestMountWebUI(t *testing.T) {
	f := newFixture(t)
	f.app.MountWebUI(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "the app")
	}))
	srv := f.server(t)
	for _, tt := range []struct {
		path   string
		status int
		body   string
	}{
		{"/login", http.StatusOK, "the app"},
		{"/", http.StatusOK, "the app"},
		{"/v1extra", http.StatusOK, "the app"},
		{"/healthz", http.StatusOK, "ok"},
		{"/v1", http.StatusNotFound, `"code":"not_found"`},
		{"/v1/nothing", http.StatusNotFound, `"code":"not_found"`},
	} {
		resp := get(t, srv.URL+tt.path, nil)
		if resp.StatusCode != tt.status || !strings.Contains(resp.Body, tt.body) {
			t.Errorf("GET %s = %d %q, want %d %q", tt.path, resp.StatusCode, resp.Body, tt.status, tt.body)
		}
	}
}
