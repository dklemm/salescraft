---
title: 'Logs only for exceptional events: trace ids without a collector, no access log, readiness logged on change'
date: 2026-12-14
kind: product                # product | technical
decided-by: together         # agent | together | people
people: [Wille Faler]        # who decided (names or roles); empty when an agent decided alone
area: [operations]           # one or two of the spec's areas, e.g. invoicing
spec: ["4.6"]  # the docs/SPEC.md section(s)
tests: []                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: 'foundation#a4'        # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Assumptions A4, A6 and A7 of docs/assumptions/foundation.md. Wille Faler, 2026-12-14: A4 "yes"; A6 "No, logs
should be quiet, only for exceptional events. Tracing is for request level stuff."; A7 "what do you
recommend?", answered with the agent's recommendation below and agreed ("ok on all").

## Decision

- Requests get trace ids even with no OTLP collector configured (the SDK tracer runs without an exporter).
- No access log; requests are seen in traces and metrics.
- Readiness is logged only on change: a warning once when a dependency becomes not ready (naming it), an
  info line once when all are ready again; nothing on repeated probes.

## Alternatives turned down

- **A no-op tracer without a collector:** no trace ids in logs and error bodies.
- **An access log line per request, at info or debug:** noise and personal data (IPs, paths) in logs.
- **Warn on every failing probe** (what was built) **or error per probe:** floods the logs every few seconds.
