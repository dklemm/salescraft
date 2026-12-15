---
title: Deal values stored on the deal; board totals summed in Go with per-deal weighting
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [crm/deals]            # one or two of the spec's areas, e.g. invoicing
spec: [R-3.4.1, R-3.6.8]                     # the docs/SPEC.md section(s)
tests: [server/internal/deal/value_property_test.go, server/internal/deal/board_test.go]                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: crm-core/05            # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task crm-core/05: the board shows totals and weighted totals per currency (docs/assumptions/crm-core.md#a11), and lists filter and sort deals by value.

## Decision

The deal value is computed in Go (`deal.Value`) on every write and stored in `deals.value_minor`, so queries and reports read it without the motion rules. The board reads the value and win probability of every open deal in the column's filter and sums in Go with `math/big`: each deal's weighted value is rounded half to even on its own, then summed, so a column's weighted total equals the sum of its cards. A total beyond 2^53−1 (`deal.MaxExactMinor`) answers `422 amount_out_of_range` rather than wrapping or being rounded by a client: the API sends amounts as JSON numbers, which browsers and many tools read as IEEE doubles, exact only up to 2^53−1. The same bound holds for a deal's `tcvMinor` (MRR × term months), which `deal.Value` refuses beyond it. (Refined in the review of task crm-core/05: the first version refused only totals beyond int64, so totals and TCVs between 2^53 and 2^63 reached the generated TypeScript client rounded.)

## Alternatives turned down

- Sending totals and TCV as decimal strings: exact at any size, but unlike every other amount of the API, and no realistic pipeline approaches 2^53 minor units (90 trillion euros).

- Computing values in SQL (a generated column or view): duplicates the motion rules in two languages and Postgres rounds `numeric` half away from zero, not half to even like `money.MulRound`.
- `SUM(value * probability) / 100` in SQL: rounds once per column, so the total differs from the sum of its cards by a few minor units.
- Computing values only on read: every list and report would need every motion column and the rules.
