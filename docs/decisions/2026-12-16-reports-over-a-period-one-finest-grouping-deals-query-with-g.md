---
title: 'Reports over a period: one finest-grouping deals query with Go-resolved bucket edges, exact medians from percentile_disc pairs'
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [reports]              # one or two of the spec's areas, e.g. invoicing
spec: [R-3.16.6, R-3.16.8, R-3.16.9, R-3.16.10]                     # the docs/SPEC.md section(s)
tests: [server/internal/report/forecast_test.go, server/internal/report/winloss_test.go, server/internal/report/golden_test.go, server/internal/report/rate_test.go]                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: reports/02             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task reports/02 (docs/proposals/reports.md §3.1, §3.2.2, §3.2.3): the forecast and the won/lost report
cut a period into buckets in the reader's zone, split them by pipeline, line or owner, and the
won/lost report answers a median and a mean sales cycle per total, row, bucket and row of a bucket.
The pipeline report already read one query at the finest grouping (decision "Reports weight values
per deal in SQL with money_mul_round_pct"); the SQL may not interpret a zone (decision "Report
periods resolved in Go").

## Decision

- **One deals query** (`ReportDeals`, replacing `ReportPipeline`) serves the three reports: the deals
  in scope of the statuses asked for (closed ones only with their close time in the period), counted
  and summed per line, pipeline, stage, owner, currency, kind, status, lost reason, and two bucket
  numbers: `width_bucket` of the close time over the buckets' first instants plus the period's end,
  and of the expected close date over the buckets' first days plus the day after the period (-1
  without a date), with `overdue` (before today). Go resolves the edges (package `period`), adds the
  groups up in `math/big` to what each report answers, and names and orders rows once
  (`groupKeys`). Only open deals are weighted in SQL (`FILTER (WHERE status = 'open')`): weighting
  50,000 closed deals doubled the won/lost report's time for a figure nobody reads.
- **Sales cycles** have their own query (`ReportSalesCycles`), since medians do not add up from finer
  groups: one pass with `GROUPING SETS ((), (group), (bucket), (group, bucket))`, the cycle of each
  won deal in exact microseconds (`extract(epoch …)` is `numeric`), and per set the count, the sum
  and the two middle values, `percentile_disc(0.5)` ascending (the lower middle) and descending (the
  upper). Their mean is `percentile_cont(0.5)`'s median without its floating point; Go divides
  exactly and rounds half to even to 1 place.
- Rates are `numerator / denominator` rounded half to even in `math/big`, pinned to the reference
  model's own rounding by a rapid property test.

## Alternatives turned down

- One query per report section (won, open, overdue, undated, lost reasons): the same scoping SQL five
  times, the unpriced rule copied into each (the duplication gate counts SQL), and five scans.
- Loading the closed deals into Go and computing everything there, medians included: 50,000 rows per
  request at the expected sizes, and the scoping repeated in Go.
- `percentile_cont(0.5)` over `double precision` seconds: a float in a figure the API answers as an
  exact decimal string; over `interval`, Postgres rounds the interpolated half microsecond its own
  way, which the model would have to copy.
- Buckets by `date_trunc(… AT TIME ZONE tz)` in SQL: turned down by the periods decision (two zone
  databases).

## Conventions taken during the build

- Query ids `forecast` and `win_loss` (tag `report`), so the MCP adapter's `.` → `_` gives the tool
  names of SPEC §3.13 (`forecast`, `win_loss`), as `pipeline.snapshot` gives `pipeline_snapshot`.
- The benchmarks (2026-12-16, 5,000 open and 50,000 closed deals): forecast of a year by week about
  70 ms, won/lost of a year with a monthly series about 130 ms; no index of their own.
