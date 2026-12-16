---
title: The import preview takes its mapping as one JSON query parameter
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [inbound]              # one or two of the spec's areas, e.g. invoicing
spec: [R-3.9.11]                     # the docs/SPEC.md section(s)
tests: [server/internal/app/imports_test.go]                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: inbound/09             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task inbound/09: `GET /v1/imports/{id}/preview?mapping=…` (docs/proposals/inbound.md) takes a mapping of up to 200 columns, where `""` ignores a column.

## Decision

The mapping is one query parameter holding the JSON array `import.run` takes (2–20,000 characters); anything else is `422 invalid_input` at `query.mapping`, and the other choices are plain query parameters (`tag` repeated), as the PQL preview takes its conditions (R-3.10.10).

## Alternatives turned down

- A repeated `mapping` parameter: empty values (ignored columns) are easy to lose in clients and proxies, and the positions would hang on order alone.
- A POST preview: a query that writes nothing would be a command, with an event per preview.
