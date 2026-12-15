---
title: PQL evaluation metrics reach the commands through the request context
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [inbound]              # one or two of the spec's areas, e.g. invoicing
spec: [R-3.10.9]                     # the docs/SPEC.md section(s)
tests: [server/internal/pql/commands_test.go, server/internal/app/pql_test.go]                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: inbound/08             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task inbound/08: docs/proposals/inbound.md §3 "Observability" asks for `crm_pql_evaluation_seconds`.
The evaluations run inside commands (pql_rule.*, ingest.record), which the command layer runs without
any meter, and the layer is built in `cmd/crmd` from `app.Commands`, outside the task's paths.

## Decision

`pql.Metrics` (a Float64Histogram, label `trigger`: `rule_change`, `ingest`, `preview`) travels in the
request's context: `app.MountAPI` adds a middleware (`withPQLMetrics`) to the API's router group, which
holds the command routes, the queries and the ingest endpoint, and the evaluation records to
`pql.MetricsFrom(ctx)` when it is there. A run without it (crmd's demo seeding, tests) is not timed.

## Alternatives turned down

- The global OpenTelemetry meter provider: the server never sets one (telemetry passes providers
  explicitly), and a global would leak between tests.
- An Option to `app.Commands` carrying the meter provider: crmd builds the registry without it, and
  changing crmd is outside the task; every other caller of `app.Commands` would also need it.
- A Runner wrapper timing whole commands (as `crm_capture_total` counts captures): it would time the
  command, not the evaluation, and miss the preview query.
