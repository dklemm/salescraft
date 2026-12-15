---
title: 'Spans never keep a URL query: a span processor redacts url.query and url.full'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [observability, search]
spec: ["§4.6 Observability", "R-3.3.9"]
tests: [server/internal/telemetry/redact_test.go, server/internal/app/search_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from:                        # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

The review loop (server-core, server-crm, security lens) found that `GET /v1/search?q=<term>` put the
term on every HTTP server span: otelhttp v0.73.0 records `url.query` with only signature parameters
(X-Amz-Signature, sig, ...) redacted. R-3.3.9 says the term never reaches logs, spans or metrics, and
CLAUDE.md forbids personal data in traces. The `q` of `GET /v1/people` and `GET /v1/organisations`
leaked the same way.

## Decision

`telemetry.NewTracerProvider` registers a span processor first (`queryRedactor`) that, when a span
starts, replaces `url.query` with `REDACTED` and the query of `url.full` with `?REDACTED`, before any
other processor or exporter sees the span. It applies to every span of the server, whatever created it.

## Alternatives turned down

- An otelhttp option or a wrapper that hides the query from otelhttp (a copy of the request without
  it): covers only the server handler, and each later instrumentation (an HTTP client) would need the
  same care again.
- Keeping the parameter names and redacting only their values (`q=REDACTED`): parsing would have to
  guess what is a name in a malformed query, and the route already says which parameters exist.
