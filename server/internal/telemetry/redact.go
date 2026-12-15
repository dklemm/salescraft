package telemetry

import (
	"context"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// Redacted replaces a URL's query on every span: a query carries what people type (a search term, a
// filter by name or email address), which is personal data and never reaches spans (CLAUDE.md
// "Observable, with quiet logs", docs/SPEC.md R-3.3.9).
const Redacted = "REDACTED"

// The span attributes that carry a URL's query (OpenTelemetry semantic conventions).
const (
	urlQueryKey = attribute.Key("url.query")
	urlFullKey  = attribute.Key("url.full")
)

// queryRedactor is a span processor that replaces the query of url.query and url.full when a span
// starts, before any other processor or exporter sees the span. otelhttp records url.query on every
// server span with only signature parameters redacted.
type queryRedactor struct{}

var _ sdktrace.SpanProcessor = queryRedactor{}

func (queryRedactor) OnStart(_ context.Context, s sdktrace.ReadWriteSpan) {
	var redacted []attribute.KeyValue
	for _, kv := range s.Attributes() {
		if r, ok := RedactAttribute(kv); ok {
			redacted = append(redacted, r)
		}
	}
	if len(redacted) > 0 {
		s.SetAttributes(redacted...)
	}
}

func (queryRedactor) OnEnd(sdktrace.ReadOnlySpan) {}

func (queryRedactor) Shutdown(context.Context) error { return nil }

func (queryRedactor) ForceFlush(context.Context) error { return nil }

// RedactAttribute is kv with its URL query replaced by Redacted, and whether it carried one: url.query
// whatever its value, url.full when it has a query.
func RedactAttribute(kv attribute.KeyValue) (attribute.KeyValue, bool) {
	switch kv.Key {
	case urlQueryKey:
		return urlQueryKey.String(Redacted), true
	case urlFullKey:
		full := kv.Value.String()
		base, _, hasQuery := strings.Cut(full, "?")
		if !hasQuery {
			return kv, false
		}
		// A fragment never reaches a server, but a client span's URL could carry one after the query.
		return urlFullKey.String(base + "?" + Redacted), true
	default:
		return kv, false
	}
}
