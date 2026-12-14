---
title: 'Server observability: explicit OTel providers, slog JSON plus OTel bridge, trace ids without an exporter'
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [architecture]         # one or two of the spec's areas, e.g. invoicing
spec: ["4.6"]  # the docs/SPEC.md section(s)
tests: [server/internal/telemetry/telemetry_test.go, server/internal/app/app_test.go, server/cmd/crmd/main_test.go]  # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: foundation/01          # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task foundation/01 (docs/proposals/foundation.md §3 "Observability"): slog JSON with trace ids, the
OpenTelemetry SDK with an OTLP exporter when `OTEL_EXPORTER_OTLP_ENDPOINT` is set, "no-op otherwise",
trace id in a response header and in error bodies (CLAUDE.md "Observable, with quiet logs", E9).

## Decision

- `server/internal/telemetry.Setup` builds the tracer, meter and logger providers and returns them; the
  app passes them to otelhttp explicitly. Nothing sets the OTel globals yet, so tests run side by side
  with their own providers (a span recorder in the app tests).
- Without an endpoint the tracer provider is still the SDK's, with no exporter: every request gets a
  real trace id for the `Traceparent` response header, the `traceId` of problem bodies and the log
  lines; nothing is exported, metrics are a no-op provider and logs go to stdout only.
- With an endpoint, traces, metrics and logs go over OTLP/HTTP to `<endpoint>/v1/traces|metrics|logs`
  (the endpoint is the base URL, as the OTel spec defines the variable); logs through the
  `otelslog` bridge, fanned out with `slog.NewMultiHandler` next to the JSON handler.
- The JSON handler is wrapped by `telemetry.WithTraceIDs`, which adds `trace_id` and `span_id` from the
  context's span to every record logged with that context.
- chi routes are named on the span (`GET /healthz`) and on otelhttp's metric labeler (`http.route`)
  after routing, by a middleware inside the otelhttp handler.

## Alternatives turned down

- **Global providers (`otel.SetTracerProvider`)**: simpler wiring, but tests in one binary would share
  them; can be added in `main` later for libraries that only read the globals (pgx instrumentation).
- **A no-op tracer provider without an endpoint**: no trace ids in logs, headers or error bodies on a
  self-hosted server without a collector, which CLAUDE.md requires.
- **`otelchi` (riandyrn/otelchi)**: a third-party middleware with one maintainer; the official otelhttp
  plus a ten-line route-naming middleware does the same.
- **Letting the exporters read `OTEL_EXPORTER_OTLP_ENDPOINT` themselves**: works, but the config package
  would no longer be the one place the endpoint is read and validated.
- **gRPC OTLP exporters**: HTTP is what most collectors and hosted backends accept, without HTTP/2
  plumbing.
