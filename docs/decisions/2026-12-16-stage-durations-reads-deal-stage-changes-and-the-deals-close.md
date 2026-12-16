---
title: 'stage_durations reads deal_stage_changes and the deals'' close times, not the event log; percentiles in Go integers'
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [agents/analysis]      # one or two of the spec's areas, e.g. invoicing
spec: [docs/SPEC.md R-3.13.9]                     # the docs/SPEC.md section(s)
tests: [server/internal/analysis/durations_test.go]                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: agents/07              # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Building task agents/07. docs/proposals/agents.md §3.6 says `stage_durations` is computed "from the
`deal.move`, `deal.create`, `deal.win`, `deal.lose` events", while docs/proposals/reports.md (§1, §4)
chose crm-core's `deal_stage_changes` as the stage history so reports never parse event JSON, and says
the Conversion tab shows agents/07's `stage_durations`.

## Decision

- A stay is read from `deal_stage_changes` (one row per stage entered, written in the same command as
  each create, move and `stage.delete` move): it ends at the deal's next row, or for its last row at the
  deal's `won_at`/`lost_at` when it is closed now. One SQL statement (`AnalysisStageStays`, a `lead()`
  window per deal) answers per stage the lengths in microseconds (exact: epochs are numeric) of the
  stays that ended in the period, sorted.
- The median and 75th percentile are computed in Go with integers only (`analysis.Percentile`): the
  position q/4 × (n−1) has a fraction that is a multiple of 1/4, so 4 × the value is exact; days to 1
  place, half to even, as the reports' sales cycle. A property test compares it with an exact rational
  reference, and a model test over random histories compares the whole query with the definition.
- The analysis reader uses the reports' read transaction pattern (`store.ReadTenant`, the statement
  timeout set by `ReportBegin`), with its own 503 code `analysis_timeout`.

## Alternatives turned down

- **The event log** (deal.create / deal.move / deal.win / deal.lose / deal.reopen events): parses JSON
  entities and results, misses stage changes other commands make (`stage.delete` moving deals,
  `lead.convert`, imports) unless each is listed, and would be a second stage history beside the one
  reports read (E2). It would show the time a deal spent closed before a reopen, which the deals' single
  `won_at`/`lost_at` cannot; that limit is listed as an assumption (docs/assumptions/agents.md#a51).
- **`percentile_cont` in SQL:** answers a double precision value (floats, against CLAUDE.md "Never
  floats" for figures we round); the reports' `percentile_disc` trick gives only the median.

## Conventions taken during the build

- Each visit to a stage is its own stay; a stay that would end before it began (a closed deal moved by
  `stage.delete` after its close) is left out.
