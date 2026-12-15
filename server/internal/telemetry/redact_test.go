package telemetry_test

import (
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/telemetry"
)

// No span keeps a URL's query (docs/SPEC.md R-3.3.9: a search term never reaches spans): whatever the
// query, url.query and url.full carry Redacted in its place, and the other attributes stay as they are.
func TestSpansNeverKeepAURLQuery(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		secret := "zq" + rapid.StringMatching(`[a-zA-Z0-9@.+%= &-]{1,40}`).Draw(rt, "secret")
		path := "/" + rapid.StringMatching(`[a-z/]{0,12}`).Draw(rt, "path")
		spans := tracetest.NewSpanRecorder()
		tp := telemetry.NewTracerProvider(sdktrace.WithSpanProcessor(spans))
		_, span := tp.Tracer("test").Start(rt.Context(), "GET", trace.WithAttributes(
			attribute.String("url.query", "q="+secret),
			attribute.String("url.full", "https://acme.crm.test"+path+"?q="+secret),
			attribute.String("url.path", path),
		))
		span.End()
		ended := spans.Ended()
		if len(ended) != 1 {
			rt.Fatalf("%d spans ended", len(ended))
		}
		got := map[attribute.Key]string{}
		for _, kv := range ended[0].Attributes() {
			if strings.Contains(kv.Value.String(), secret) {
				rt.Errorf("%s = %q keeps the query", kv.Key, kv.Value.String())
			}
			got[kv.Key] = kv.Value.String()
		}
		if got["url.query"] != telemetry.Redacted || got["url.full"] != "https://acme.crm.test"+path+"?"+telemetry.Redacted || got["url.path"] != path {
			rt.Errorf("attributes %v", got)
		}
	})
}

// A URL without a query, and attributes that carry none, are left as they are.
func TestRedactAttributeLeavesTheRestAlone(t *testing.T) {
	for _, kv := range []attribute.KeyValue{
		attribute.String("url.full", "https://acme.crm.test/v1/people"),
		attribute.String("url.path", "/v1/search"),
		attribute.String("http.request.method", "GET"),
		attribute.Int("search.people", 3),
	} {
		if got, ok := telemetry.RedactAttribute(kv); ok || got != kv {
			t.Errorf("%s: %v, %v", kv.Key, got, ok)
		}
	}
}
