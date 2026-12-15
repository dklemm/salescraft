---
title: PQL thresholds are decimal strings compared exactly with JSON numbers; the preview takes its conditions as a JSON query parameter
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [inbound]              # one or two of the spec's areas, e.g. invoicing
spec: [R-3.10.8, R-3.10.10]                     # the docs/SPEC.md section(s)
tests: [server/internal/pql/evaluate_test.go, server/internal/app/pql_test.go]                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: inbound/08             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task inbound/08: the proposal's `property_at_least` condition has a `value` without a type, and the
rule editor's match preview needs the conditions of a rule not yet saved, through a query (queries are
GET, docs/decisions/2026-12-14-query-routes-are-get-v1-resource-answering-an-object-defined.md).

## Decision

- `value` is a `money.Decimal`, a string in plain decimal notation in JSON, as every decimal in the
  API is (§4.4, CLAUDE.md "Money ... rates are decimals. Never floats").
- A signal's property is compared with it exactly on its decimal digits (`pql.AtLeast`): the JSON
  number is read as sign, digits and exponent (clamped, so `1e99999999` costs nothing) and compared
  digit by digit. Property-tested against `math/big` and fuzzed.
- The preview is `GET /v1/products/{id}/pql-rules/preview?conditions=<JSON array>`: the same schema as
  `pql_rule.create`, decoded strictly (unknown fields refused), at most 8 KiB; any problem is
  `422 invalid_input` at `query.conditions`.

## Alternatives turned down

- `value` as a JSON number held in a float64: "2.9999999999999999 seats" would count as 3.
- Comparing through `big.Rat`: exact, but `1e1000000` in a property (jsonb writes it out in full, up to
  the 16 KiB limit) would make each comparison allocate; the digit comparison never does.
- A preview as a POST query or as a dry-run command: queries are GET by decision, and a command writes
  an event.
- The conditions as repeated query parameters: three kinds with different fields do not flatten
  without inventing a second encoding.
