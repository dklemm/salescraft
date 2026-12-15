package pql

import (
	"context"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
)

// What started an evaluation: the trigger label of crm_pql_evaluation_seconds.
const (
	triggerRuleChange = "rule_change" // pql_rule.*: the product's new and qualified leads
	triggerIngest     = "ingest"      // ingest.record: the event's lead
	triggerPreview    = "preview"     // the match preview: the product's new and qualified leads, nothing stored
)

// Metrics times evaluations in crm_pql_evaluation_seconds{trigger}. The commands run inside the command
// layer, which hands them no meter, so the server puts Metrics in each request's context (WithMetrics);
// an evaluation without one in its context is not timed.
type Metrics struct {
	seconds metric.Float64Histogram
}

// NewMetrics records with mp; nil is no meter.
func NewMetrics(mp metric.MeterProvider) *Metrics {
	if mp == nil {
		mp = metricnoop.NewMeterProvider()
	}
	meter := mp.Meter("github.com/chaordic-io/crm/server/internal/pql")
	// The instrument's name is a constant: creating it cannot fail, and a no-op one is kept if it did.
	seconds, _ := meter.Float64Histogram("crm_pql_evaluation_seconds",
		metric.WithDescription("How long a PQL evaluation took, by what started it (rule_change, ingest, preview)"), metric.WithUnit("s"))
	return &Metrics{seconds: seconds}
}

type metricsKey struct{}

// WithMetrics is ctx with the metrics evaluations under it record to.
func WithMetrics(ctx context.Context, m *Metrics) context.Context {
	return context.WithValue(ctx, metricsKey{}, m)
}

// MetricsFrom is the metrics in ctx (WithMetrics), nil when it has none.
func MetricsFrom(ctx context.Context) *Metrics {
	m, _ := ctx.Value(metricsKey{}).(*Metrics)
	return m
}

// observe records the time since start of an evaluation the trigger started, when ctx has Metrics.
func observe(ctx context.Context, trigger string, start time.Time) {
	m := MetricsFrom(ctx)
	if m == nil {
		return
	}
	m.seconds.Record(ctx, time.Since(start).Seconds(), metric.WithAttributes(attribute.String("trigger", trigger)))
}
