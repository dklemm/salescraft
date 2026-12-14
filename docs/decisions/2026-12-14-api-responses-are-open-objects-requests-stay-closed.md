---
title: API responses are open objects; requests stay closed
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [api]                  # one or two of the spec's areas, e.g. invoicing
spec: ['4.2']                # the docs/SPEC.md section(s)
tests: [server/internal/httpapi/openschemas_test.go]  # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: crm-core/02             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task crm-core/02 added `colour`, `defaultCurrency` and `archivedAt` to business lines. The breaking-change
check (`make lint-api`, oasdiff) failed: huma publishes every object schema with `additionalProperties:
false`, so each field added to a response counts as breaking (`response-*-property-added`). Every later
step that grows a response would have failed the same way.

## Decision

- The published OpenAPI document leaves response objects open: `httpapi.Spec` removes
  `additionalProperties: false` from every schema reachable only from responses, and from objects written
  inside them (`server/internal/httpapi/openschemas.go`). Clients must ignore response fields they don't
  know (SPEC §4.2).
- Schemas any request body or parameter uses stay closed, and the server keeps validating requests
  against its own closed registry, so unknown input fields are still refused.
- The one-time change (203 oasdiff entries: the widening itself and crm-core/02's additions measured
  against the old closed schemas) is accepted in `api/oasdiff-ignore.txt`, passed to oasdiff with
  `--err-ignore` by `make lint-api`. Its lines can go once this commit is the base of every check.

## Alternatives turned down

- huma's `AllowAdditionalPropertiesByDefault`: opens request schemas too, so unknown input fields would be
  accepted silently.
- Downgrading oasdiff's `response-*-property-added` checks: would also hide real breaks for clients
  where a schema really is closed.
- Accepting each addition by hand in the ignore file: every task growing a response would need it.

## Tried and abandoned

- Opening only the `BusinessLine` schema with a huma struct tag (crm-core/02's builder): oasdiff then
  flags the opening itself, and every other response stays closed.
