package telemetry_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"go.opentelemetry.io/otel/trace"

	"github.com/chaordic-io/crm/server/internal/telemetry"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// Collector is a stand-in OTLP/HTTP receiver that counts the requests per path.
type collector struct {
	mu    sync.Mutex
	paths map[string]int
}

func newCollector(t *testing.T) (c *collector, url string) {
	t.Helper()
	c = &collector{paths: map[string]int{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		c.paths[r.Method+" "+r.URL.Path]++
		c.mu.Unlock()
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	return c, srv.URL
}

func (c *collector) count(path string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.paths["POST "+path]
}

func TestSetupWithoutEndpointStillMakesTraceIDs(t *testing.T) {
	tel, err := telemetry.Setup(t.Context(), "", "test")
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	if tel.LoggerProvider != nil {
		t.Error("logs are exported without an endpoint")
	}
	_, span := tel.TracerProvider.Tracer("test").Start(t.Context(), "op")
	span.End()
	if !span.SpanContext().IsValid() {
		t.Error("span has no valid trace id")
	}
	if err := tel.Shutdown(t.Context()); err != nil {
		t.Errorf("Shutdown: %v", err)
	}
}

func TestSetupWithEndpointExportsEverySignal(t *testing.T) {
	c, endpoint := newCollector(t)
	tel, err := telemetry.Setup(t.Context(), endpoint+"/", "test")
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	ctx, span := tel.TracerProvider.Tracer("test").Start(t.Context(), "op")
	counter, err := tel.MeterProvider.Meter("test").Int64Counter("ops")
	if err != nil {
		t.Fatal(err)
	}
	counter.Add(ctx, 1)
	slog.New(telemetry.NewHandler(&bytes.Buffer{}, slog.LevelInfo, tel.LoggerProvider)).InfoContext(ctx, "hello")
	span.End()

	if err := tel.Shutdown(t.Context()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	for _, path := range []string{"/v1/traces", "/v1/metrics", "/v1/logs"} {
		if c.count(path) == 0 {
			t.Errorf("nothing exported to %s (got %v)", path, c.paths)
		}
	}
}

func TestLogLevelAppliesToExportedLogs(t *testing.T) {
	c, endpoint := newCollector(t)
	tel, err := telemetry.Setup(t.Context(), endpoint, "test")
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	var stdout bytes.Buffer
	logger := slog.New(telemetry.NewHandler(&stdout, slog.LevelInfo, tel.LoggerProvider))
	logger.DebugContext(t.Context(), "debug detail")
	logger.With("k", "v").WithGroup("g").DebugContext(t.Context(), "debug detail")
	if err := tel.Shutdown(t.Context()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if stdout.Len() != 0 || c.count("/v1/logs") != 0 {
		t.Errorf("debug records below the Info level went out: stdout %q, %d log exports", stdout.String(), c.count("/v1/logs"))
	}
}

// A caller cannot switch tracing off: a parent sent as not sampled (traceparent flags -00) still gets a
// recorded, sampled span in the caller's trace.
func TestSpansAreSampledWhateverTheParentSays(t *testing.T) {
	for _, endpoint := range []string{"", "collector"} {
		t.Run("endpoint="+endpoint, func(t *testing.T) {
			if endpoint != "" {
				_, endpoint = newCollector(t)
			}
			tel, err := telemetry.Setup(t.Context(), endpoint, "test")
			if err != nil {
				t.Fatalf("Setup: %v", err)
			}
			t.Cleanup(func() { _ = tel.Shutdown(context.WithoutCancel(t.Context())) })
			parent := trace.NewSpanContext(trace.SpanContextConfig{
				TraceID: trace.TraceID{1}, SpanID: trace.SpanID{1}, Remote: true, // flags 00: not sampled
			})
			ctx := trace.ContextWithRemoteSpanContext(t.Context(), parent)
			_, span := tel.TracerProvider.Tracer("test").Start(ctx, "op")
			defer span.End()
			sc := span.SpanContext()
			if !span.IsRecording() || !sc.IsSampled() || sc.TraceID() != parent.TraceID() {
				t.Errorf("recording %v, sampled %v, trace %s; want a sampled span in the caller's trace",
					span.IsRecording(), sc.IsSampled(), sc.TraceID())
			}
		})
	}
}

func TestShutdownReportsExportFailure(t *testing.T) {
	_, endpoint := newCollector(t)
	tel, err := telemetry.Setup(t.Context(), endpoint, "test")
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := tel.Shutdown(ctx); err == nil {
		t.Error("Shutdown with a canceled context reported no error")
	}
}

func TestJSONLinesCarryTraceAndSpanIDs(t *testing.T) {
	tel, err := telemetry.Setup(t.Context(), "", "test")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	logger := slog.New(telemetry.NewHandler(&buf, slog.LevelInfo, nil)).With("component", "x").WithGroup("g")
	ctx, span := tel.TracerProvider.Tracer("test").Start(t.Context(), "op")
	logger.InfoContext(ctx, "in span", "k", "v")
	span.End()

	var line struct {
		Msg string            `json:"msg"`
		G   map[string]string `json:"g"`
	}
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("log line %q: %v", buf.String(), err)
	}
	sc := span.SpanContext()
	if line.Msg != "in span" || line.G[telemetry.TraceIDKey] != sc.TraceID().String() ||
		line.G[telemetry.SpanIDKey] != sc.SpanID().String() || line.G["k"] != "v" {
		t.Errorf("log line = %s", buf.String())
	}

	buf.Reset()
	logger.Debug("below the level")
	if buf.Len() != 0 {
		t.Errorf("debug line written at info level: %s", buf.String())
	}
}

func TestNoIDsWithoutSpan(t *testing.T) {
	_, logs := testutil.CaptureLogs(t)
	logger := slog.New(telemetry.WithTraceIDs(logs.Handler()))
	logger.InfoContext(t.Context(), "no span")
	logger.InfoContext(trace.ContextWithSpanContext(t.Context(), trace.SpanContext{}), "invalid span")
	for _, r := range logs.Records() {
		if _, ok := r.Attrs[telemetry.TraceIDKey]; ok {
			t.Errorf("%q has a trace id: %v", r.Message, r.Attrs)
		}
	}
}
