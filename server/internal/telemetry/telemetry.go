// Package telemetry sets up crmd's traces, metrics and logs (docs/SPEC.md §4.6, CLAUDE.md "Observable,
// with quiet logs"): OpenTelemetry exported over OTLP/HTTP when an endpoint is configured, and JSON logs
// carrying the trace and span ids of the request they belong to.
package telemetry

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	otellog "go.opentelemetry.io/otel/log"
	"go.opentelemetry.io/otel/metric"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// ServiceName is the OpenTelemetry service.name of the server.
const ServiceName = "crmd"

// Telemetry holds the providers the server instruments itself with. They are passed explicitly, not
// set as globals, so tests can run side by side.
type Telemetry struct {
	TracerProvider trace.TracerProvider
	MeterProvider  metric.MeterProvider
	// LoggerProvider receives the logs through the slog bridge; nil when logs are not exported.
	LoggerProvider otellog.LoggerProvider
	Propagator     propagation.TextMapPropagator

	shutdown []func(context.Context) error
}

// Setup creates the providers. With an empty endpoint nothing is exported, but spans still get trace
// ids, so logs, response headers and error bodies carry them. With an endpoint (the base URL, as in
// OTEL_EXPORTER_OTLP_ENDPOINT), traces, metrics and logs go to <endpoint>/v1/{traces,metrics,logs}.
func Setup(ctx context.Context, endpoint, serviceVersion string) (*Telemetry, error) {
	res, err := resource.Merge(resource.Default(), resource.NewSchemaless(
		attribute.String("service.name", ServiceName),
		attribute.String("service.version", serviceVersion),
	))
	if err != nil {
		return nil, fmt.Errorf("telemetry resource: %w", err)
	}
	t := &Telemetry{
		Propagator: propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}),
	}

	if endpoint == "" {
		tp := NewTracerProvider(sdktrace.WithResource(res))
		t.TracerProvider = tp
		t.MeterProvider = metricnoop.NewMeterProvider()
		t.shutdown = append(t.shutdown, tp.Shutdown)
		return t, nil
	}

	base := strings.TrimRight(endpoint, "/")
	traceExp, err := otlptracehttp.New(ctx, otlptracehttp.WithEndpointURL(base+"/v1/traces"))
	if err != nil {
		return nil, fmt.Errorf("OTLP trace exporter: %w", err)
	}
	metricExp, err := otlpmetrichttp.New(ctx, otlpmetrichttp.WithEndpointURL(base+"/v1/metrics"))
	if err != nil {
		return nil, fmt.Errorf("OTLP metric exporter: %w", err)
	}
	logExp, err := otlploghttp.New(ctx, otlploghttp.WithEndpointURL(base+"/v1/logs"))
	if err != nil {
		return nil, fmt.Errorf("OTLP log exporter: %w", err)
	}

	tp := NewTracerProvider(sdktrace.WithResource(res), sdktrace.WithBatcher(traceExp))
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithResource(res),
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metricExp)))
	lp := sdklog.NewLoggerProvider(sdklog.WithResource(res),
		sdklog.WithProcessor(sdklog.NewBatchProcessor(logExp)))
	t.TracerProvider, t.MeterProvider, t.LoggerProvider = tp, mp, lp
	// Logs last: spans and metrics recorded while shutting down can still be logged about.
	t.shutdown = append(t.shutdown, tp.Shutdown, mp.Shutdown, lp.Shutdown)
	return t, nil
}

// NewTracerProvider is a tracer provider that samples every span, whatever the caller's traceparent
// says. The caller's trace id is continued (docs/SPEC.md §4.6), but the sampling decision is the
// server's: with the SDK's default ParentBased sampler, a request sent with the flags `-00` would get a
// span that is never recorded or exported, so any client could leave no trace (E9). Its first span
// processor replaces every URL query on a span (queryRedactor), so no other processor or exporter sees
// one.
func NewTracerProvider(opts ...sdktrace.TracerProviderOption) *sdktrace.TracerProvider {
	return sdktrace.NewTracerProvider(append([]sdktrace.TracerProviderOption{
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
		sdktrace.WithSpanProcessor(queryRedactor{}),
	}, opts...)...)
}

// Shutdown flushes and stops the providers.
func (t *Telemetry) Shutdown(ctx context.Context) error {
	errs := make([]error, 0, len(t.shutdown))
	for _, f := range t.shutdown {
		errs = append(errs, f(ctx))
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("telemetry shutdown: %w", err)
	}
	return nil
}
