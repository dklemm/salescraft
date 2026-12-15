---
title: Reports weight values per deal in SQL with money_mul_round_pct
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [reports]              # one or two of the spec's areas, e.g. invoicing
spec: [R-3.16.4, R-3.16.6, R-3.16.7]                     # the docs/SPEC.md section(s)
tests: [server/internal/report/weighted_test.go, server/internal/report/pipeline_test.go, server/internal/store/read_test.go]                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: reports/01             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task reports/01 (docs/proposals/reports.md §3.1, §3.3, §4): the pipeline report must equal the
board's stage totals, which crm-core sums in Go with each deal's weighted value rounded half to even
on its own (decision "Deal values stored on the deal; board totals summed in Go with per-deal
weighting"). Reports group by stage, pipeline, line and owner over up to 5,000 open and 50,000 closed
deals per workspace.

## Decision

Reports aggregate in SQL. Each deal's weighted value is `money_mul_round_pct(value_minor,
win_probability)` (migration 15): value × pct / 100 in `numeric`, with `div` and `mod` (which truncate
towards zero) and an explicit half-to-even rule, immutable and parallel safe. A rapid property test
pins it to `money.MulRound` for any bigint value and probability 0–100, and the halves are listed by
hand. The report query groups by the finest key (line, pipeline, stage, owner, currency, kind) and
answers the sums as numeric text; Go adds the groups up to the grouping asked for in `math/big` and
refuses a figure beyond 2^53−1 (`422 amount_out_of_range`), as the board does. A report reads in one
read-only `REPEATABLE READ` tenant transaction (`store.ReadTenant`, added to the store's one tenant
helper) with a 10 s `statement_timeout` set for that transaction only.

## Alternatives turned down

- Loading the open deals into Go and summing there, as the board does: one definition of the rounding
  in Go only, but every report would load every row of its scope (55,000 deals for won/lost over a
  year) and repeat the scoping the SQL does anyway.
- `round(value * pct / 100.0)` in SQL: Postgres rounds `numeric` half away from zero, so a report
  would differ from the board and the deal page by a minor unit on exact halves.
- `trunc(p / 100)` on a numeric division: Postgres picks the scale of a numeric quotient from the
  operands' size, so large products would be rounded before truncating.
- `SUM(value * pct) / 100` rounded once per figure: closer by at most half a minor unit per row, but a
  stage's figure would differ from the sum of its cards and the board's total.
- A transaction at the default READ COMMITTED: the rows, the names and the totals of one report could
  come from different moments.

## Conventions taken during the build

- The query id `pipeline.snapshot` (tag `report`), so the agents' MCP adapter (`.` → `_`) names the tool
  `pipeline_snapshot` of SPEC §3.13 without renaming the operation in step 4.
- No index of its own: the benchmark (`BenchmarkPipelineReport`) reads the report in about 33 ms at
  the expected sizes with crm-core's indexes.
