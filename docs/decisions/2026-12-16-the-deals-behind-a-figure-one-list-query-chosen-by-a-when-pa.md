---
title: 'The deals behind a figure: one list query chosen by a when parameter, the funnel''s cohort repeated in its SQL'
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [reports, agents]      # one or two of the spec's areas, e.g. invoicing
spec: [R-3.16.12, R-3.13.9]  # the docs/SPEC.md section(s)
tests: [server/internal/report/deals_test.go, server/internal/mcp/reports_test.go, server/internal/app/reports_test.go] # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: reports/04             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task reports/04 builds docs/proposals/reports.md §3.2.6, "the deals behind a figure"
(`GET /v1/reports/deals`, MCP `report_deals`): the reports' filters plus what identifies a figure
(status, stage, currency, kind, a close-time or expected-close date range, overdue, undated,
reachedStage with a cohort period), up to 200 deals by value descending with `truncated`, as crm-core's
deal list items. The proposal leaves the parameters' shape and the implementation open.

## Decision

- One sqlc query, `ReportDealList` (`server/internal/store/queries/reports.sql`), returns the deal rows
  (`deals.*`, so crm-core's `db.Deal`) for every figure: the reports' scope and filters, plus optional
  `stage`, `currency`, `kind` (the same `CASE` on `motion_type` as `ReportDeals`), `lostReason`,
  `unowned`, a close-time range, an expected-close date range, `undated`, and the funnel's cohort with a
  minimum reach. The deals are ordered by `value_minor DESC, id DESC` and read `MaxDeals + 1` rows to
  know `truncated`.
- Which figure's dates apply is one enum parameter, `when` (`closed`, `expected`, `overdue`, `undated`,
  `entered`), so contradictory combinations (overdue and undated at once, a date range on both close
  time and expected close) cannot be expressed; a `status` the figure never counts is `422`.
  `expected` starts at today when the period starts earlier, exactly as the forecast's open buckets do.
- The deal list items are built by `deal.List`, an exported wrapper of the deal package's `loadAll`
  that runs inside the report's read-only `REPEATABLE READ` transaction, so the items are the ones
  `GET /v1/deals` answers (people, next activity, flags in the reader's zone).
- The cohort's definition (first entry, reach) is repeated in the query's CTEs from `ReportFunnel`,
  and a property test (`TestDealsBehindEveryFigure`) pins the two together: the deals behind every
  figure (pipeline, forecast, won/lost, funnel) count and sum to the figure.

## Alternatives turned down

- **Separate boolean parameters `overdue` and `undated` and two date ranges** (`closedFrom/To`,
  `expectedFrom/To`), as the proposal lists the ingredients: more parameters, and combinations that
  mean nothing (overdue and undated, both ranges) needing their own refusals.
- **Widening crm-core's `GET /v1/deals` (`ListDeals`)** with the date, currency, kind and reach filters:
  the proposal turned it down (§3.2.6); it would mix the reports' definitions (close time, kind,
  cohort) into the deals' list and its cursor paging, which orders by id rather than value.
- **Computing the cohort in Go** by loading the pipeline's deals and stage changes: repeats work SQL
  already does and loads every change per request (as the proposal turned down for the reports, §4).
- **A shared SQL function or view for the cohort**, used by both `ReportFunnel` and this query: one
  definition, but a migration outside this task's paths; the property test keeps the two in step
  until one is worth adding.

## Conventions taken during the build

- Up to 200 deals, largest value first, then newest (`id DESC`, UUIDv7).
- `reachedStage` that is no stage of `pipeline` is `404 stage_not_found`, like a stage that does not
  exist; `stage` of a hidden line is the same 404.
- `lostReason` and `unowned` are filters beyond the proposal's list, so the lost-reason rows and the
  owner row without an owner can be drilled into.
- Without `from` and `to`, `closed`, `expected` and `entered` read this quarter in `tz`, as the
  reports do (R-3.16.5).
