---
title: Stage funnel in one aggregation pass per deal over its stage changes
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [reports]              # one or two of the spec's areas, e.g. invoicing
spec: [docs/SPEC.md §3.16 R-3.16.11, docs/SPEC.md §4.4 "Reports"]
tests: [server/internal/report/conversion_test.go, server/internal/report/golden_test.go, server/internal/report/pipeline_bench_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: reports/03             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Building the conversion report (task reports/03, docs/proposals/reports.md §3.2.4): the funnel needs,
per deal now in the pipeline, its first entry into the pipeline's stages and the highest stage it
entered, from `deal_stage_changes` plus the stage it was created in. The proposal's budget is 300 ms
p95 at 5,000 open and 50,000 closed deals with 200,000 stage changes.

## Decision

`ReportFunnel` (server/internal/store/queries/reports.sql) reads the pipeline's deals left-joined with
their stage changes and the pipeline's current stages, and aggregates once per deal: the first change
into one of the pipeline's stages (`min(changed_at) FILTER`), the highest position entered, and the
creation stage (the first change's from stage by an ordered `array_agg`, or the deal's stage without
any change). A second step adds the creation entry with `least` / `greatest` (which ignore NULL), and
the result counts deals by reach and status, carrying the status through so nothing joins back to the
deals. Go turns those counts into `reached` per stage and the rates. Measured
(`BenchmarkConversionReport`, every deal of the benchmark workspace in one pipeline): about 225 ms.

The benchmark workspace now runs `ANALYZE` as the tables' owner: as the app role, Postgres skips it with
a warning, so the benchmarks ran without statistics.

## Alternatives turned down

- **Computing the funnel in Go over loaded deals and histories:** loads every deal and its changes per
  request (docs/proposals/reports.md §4 already turned it down for all reports); Go keeps only the
  reference model for tests.
- **Ignoring the creation stage and reading only `to_stage_id`:** crm-core records creation as a change
  from none (docs/assumptions/crm-core.md#a69), so it would give the same figures today, but the
  proposal defines the entries with the creation stage, and a history imported or recorded without it
  would lose its first stage. Kept, and pinned by two golden deals inserted without a creation change.

## Tried and abandoned

- **An `entry` CTE (a UNION ALL of every change's to stage, the first change's from stage by a
  per-deal `LATERAL ... LIMIT 1`, and the stage of deals without changes), aggregated by deal and
  joined back to a `deal` CTE for the status:** correct, but without statistics the planner estimated one
  row per CTE and nested-looped the join back (55,000 × 55,000): over the 10 s statement timeout.
- **The same entries with the status carried through and `row_number()` instead of the lateral:** no
  join back, but it materialised and sorted 220,000 wide rows: about 700 ms in the benchmark.
