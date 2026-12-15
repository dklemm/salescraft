---
title: 'A request its client abandoned is answered 499 and logged at debug, never as an error'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [observability, api]  # one or two of the spec's areas, e.g. invoicing
spec: ["§5.3 Problem body (499)"] # the docs/SPEC.md section(s)
tests: [server/internal/httpapi/commands_test.go TestAbandonedRequestIsNotAFailure, server/internal/httpapi/auth_test.go TestResolveWorkspace]
superseded-by:               # set later: the file of the decision that replaced it
from:                        # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

The browser end-to-end journeys (task design-system/12) found crmd logging `command failed`, `query
failed` and `workspace resolution failed` at error level with `context canceled`, and answering 500,
whenever a page navigated away mid-request: the request's context was cancelled, the database call
returned the cancellation, and `writeErrorFor` (server/internal/httpapi/commands.go) treated it as a
failure of the server. That breaks CLAUDE.md "Observable, with quiet logs" (an expected outcome logged
as an error) and E9.

## Decision

An error that is the request's own cancellation (`errors.Is(err, context.Canceled)` while the request's
context is itself cancelled) is an expected outcome: no error log, a debug record `request abandoned
by the client` with the same attributes, and the status 499 (nginx's "client closed request"), written
with no body. The span stays as it is (a 4xx is not a span error), so the trace still shows the
abandoned request. A `context.Canceled` while the request's context is still live, and a deadline
(`context.DeadlineExceeded`), remain failures: 500, logged once at error level.

## Alternatives turned down

- Write nothing at all: Go then records 200 for the request, so traces, metrics and the access log
  would show an abandoned request as a success.
- 500 without the error log: still a server failure in metrics and on the span, for something the
  server did right.
- Treat any error as client-gone when the request's context is done: a real failure that happens to
  coincide with a disconnect would be hidden.
