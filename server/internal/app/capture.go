package app

import (
	"context"
	"errors"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	metricnoop "go.opentelemetry.io/otel/metric/noop"

	"github.com/chaordic-io/crm/server/internal/capture"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
)

// The results crm_capture_total counts (docs/SPEC.md R-3.9.6).
const (
	captureCreated  = "created"  // a lead or a deal was opened
	captureExisting = "existing" // the open lead of the person or organisation was answered
	captureRefused  = "refused"  // an expected outcome: invalid input, forbidden, not found, a conflict
	captureFailed   = "failed"   // the server failed
	captureReplayed = "replayed" // an idempotent replay: the first run's answer, nothing run again
)

// capturesMetered is a Runner that counts the runs of capture.submit by result.
type capturesMetered struct {
	httpapi.Runner
	total metric.Int64Counter
}

// meterCaptures counts the runs of capture.submit through run in crm_capture_total{result}; nil mp is
// no meter.
func meterCaptures(run httpapi.Runner, mp metric.MeterProvider) httpapi.Runner {
	if mp == nil {
		mp = metricnoop.NewMeterProvider()
	}
	meter := mp.Meter("github.com/chaordic-io/crm/server/internal/capture")
	// The instrument's name is a constant: creating it cannot fail, and a no-op one is kept if it did.
	total, _ := meter.Int64Counter("crm_capture_total", metric.WithDescription("Runs of capture.submit, by result (created, existing, refused, failed, replayed)"))
	return &capturesMetered{Runner: run, total: total}
}

// Run runs the command, counting it when it is capture.submit.
func (m *capturesMetered) Run(ctx context.Context, actor *command.Actor, name string, input any, opts command.Options) (command.Result, error) {
	res, err := m.Runner.Run(ctx, actor, name, input, opts)
	if name == capture.SubmitCommand {
		m.total.Add(ctx, 1, metric.WithAttributes(attribute.String("result", captureResult(res, err))))
	}
	return res, err //nolint:wrapcheck // the layer's answer, as it is
}

// captureResult is the result label of a run of capture.submit.
func captureResult(res command.Result, err error) string {
	if err != nil {
		if _, expected := errors.AsType[*command.Error](err); expected {
			return captureRefused
		}
		return captureFailed
	}
	if res.Replayed {
		return captureReplayed
	}
	if out, ok := res.Output.(capture.Captured); ok && !out.Created {
		return captureExisting
	}
	return captureCreated
}
