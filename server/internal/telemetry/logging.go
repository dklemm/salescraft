package telemetry

import (
	"context"
	"io"
	"log/slog"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	otellog "go.opentelemetry.io/otel/log"
	"go.opentelemetry.io/otel/trace"
)

// Log attribute keys for the ids of the span a log line belongs to.
const (
	TraceIDKey = "trace_id"
	SpanIDKey  = "span_id"
)

// NewHandler is the server's log handler: JSON lines on w with the trace and span ids of the
// context's span, and the same records through the OpenTelemetry bridge when lp is not nil.
func NewHandler(w io.Writer, level slog.Leveler, lp otellog.LoggerProvider) slog.Handler {
	h := WithTraceIDs(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level}))
	if lp == nil {
		return h
	}
	// The bridge takes the span from the context itself. Its own Enabled asks the SDK, which takes every
	// severity, so the level is applied to it here: the collector gets what stdout gets.
	bridge := levelHandler{level: level, next: otelslog.NewHandler(ServiceName, otelslog.WithLoggerProvider(lp))}
	return slog.NewMultiHandler(h, bridge)
}

// levelHandler drops the records below level before they reach next.
type levelHandler struct {
	level slog.Leveler
	next  slog.Handler
}

func (h levelHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return level >= h.level.Level() && h.next.Enabled(ctx, level)
}

//nolint:gocritic // hugeParam: the slog.Handler interface takes the record by value
func (h levelHandler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level < h.level.Level() {
		return nil
	}
	return h.next.Handle(ctx, r) //nolint:wrapcheck // a decorator: the wrapped handler's error is the error
}

func (h levelHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return levelHandler{level: h.level, next: h.next.WithAttrs(attrs)}
}

func (h levelHandler) WithGroup(name string) slog.Handler {
	return levelHandler{level: h.level, next: h.next.WithGroup(name)}
}

// WithTraceIDs wraps h so every record logged with a context holding a valid span carries that span's
// trace and span ids.
func WithTraceIDs(h slog.Handler) slog.Handler { return traceHandler{next: h} }

type traceHandler struct {
	next slog.Handler
}

func (h traceHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

//nolint:gocritic // hugeParam: the slog.Handler interface takes the record by value
func (h traceHandler) Handle(ctx context.Context, r slog.Record) error {
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		r = r.Clone()
		r.AddAttrs(slog.String(TraceIDKey, sc.TraceID().String()), slog.String(SpanIDKey, sc.SpanID().String()))
	}
	return h.next.Handle(ctx, r) //nolint:wrapcheck // a decorator: the wrapped handler's error is the error
}

func (h traceHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return traceHandler{next: h.next.WithAttrs(attrs)}
}

func (h traceHandler) WithGroup(name string) slog.Handler {
	return traceHandler{next: h.next.WithGroup(name)}
}
