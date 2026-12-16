---
title: Retryable server failures answer 503 with their own code through httpapi.Unavailable
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [reports]              # one or two of the spec's areas, e.g. invoicing
spec: [R-3.16.6, "5.3 problem body"]                     # the docs/SPEC.md section(s)
tests: [server/internal/httpapi/queries_test.go, server/internal/app/reports_test.go]                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: reports/02             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

docs/proposals/reports.md §3.4: a report past its statement timeout is `503 report_timeout`, logged
once at error level. Task reports/01 could not build it (httpapi was outside its paths) and answered
`500 internal` (docs/assumptions/reports.md#a9); task reports/02 was asked to map it in httpapi.

## Decision

`httpapi.Unavailable` is an interface, `error` plus `Unavailable() string` (the code). The HTTP
adapter answers an error that is one, however wrapped, with `503` and that code, and logs it once at
error level as it logs a 500 (it is a failure of the server, not an expected outcome), unless the
client abandoned the request. `report.ErrTimeout` implements it with `report_timeout`. A query that
can fail so describes its 503 in the OpenAPI document (`QueryInfo.Unavailable`).

## Alternatives turned down

- A new `command.Kind` mapped to 503: kinds are expected outcomes, never logged at error level, and a
  timeout is a failure; the command package was also outside the task's paths.
- `httpapi` importing `report` to test `errors.Is(err, report.ErrTimeout)`: the adapter would depend on
  one domain package, and every later retryable failure would add another import.
- Keeping `500 internal`: hides from clients and agents that trying again later, or narrowing the
  report, can help.
