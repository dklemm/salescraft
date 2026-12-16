---
title: Forecast and won/lost
proposal: docs/proposals/reports.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/httpapi/, server/internal/report/, server/internal/store/, server/internal/app/, api/, web/src/api/generated/, docs/SPEC.md, server/internal/command/policy.go, web/e2e/guard.ts, web/e2e/harness.spec.ts] # the paths this task changes; nobody else edits them meanwhile
depends-on: [reports/01]     # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/report/forecast_test.go, server/internal/report/winloss_test.go, server/internal/report/golden_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-16T04:42:39.214Z'
base: 36e341d153baad0fd5c5bfdb41f5731ad5258b79
built: '2026-12-16T05:35:23.289Z'
built-tree: b1efe59e288c8f32cbc2f9b3fadb88cf553c8e17
units: [api-contract, server-core, server-crm, server-store, web, web-e2e]
blocked-by:
---

## Brief

Step 2 of the `reports` proposal (docs/proposals/reports.md §6), estimated 1 day:

Forecast and won/lost: buckets, overdue and undated, win rates, average won deal, sales cycle, lost reasons, series; `GET /v1/reports/forecast`, `GET /v1/reports/win-loss`; oracle properties, golden figures, benchmarks; SPEC §3.16

The design is in docs/proposals/reports.md §3 (and §5 for its tests); its §Q-a answers are built as
listed in docs/assumptions/reports.md. Build exactly this step's part of that design, inside the paths
this task owns; later steps build the rest. Update docs/SPEC.md where the step changes behaviour, with
assumption markers pointing at docs/assumptions/reports.md#aN for the answers it builds on.

Read first: CLAUDE.md (rules), docs/SPEC.md (the sections this step touches), docs/proposals/reports.md,
.agents/review-context.md, .agents/ENVIRONMENT.md (sandbox and Docker quirks), and the code of the steps
this depends on. The look follows decision "Visual direction: crisp and modern design system" and, once
built, the design system in web/src/ui/ (tokens and shared components only; no raw controls in
features). Every write is a command; every tenant table has RLS and an isolation test; money is minor
units + currency; national rules are data; 12 locales written for their market. Check every new
dependency (maintained, licence allowed, pinned). Keep `make check` green; never weaken lint or lower
coverage thresholds.

Also (left from reports/01, docs/assumptions/reports.md#a9): a report query past its timeout answers
`503 report_timeout` (proposal §3, the error table), not `500 internal`: map the report reader's
ErrTimeout in server/internal/httpapi, logged once at error level, with a test at the HTTP level (inject a
shorter timeout so the test is fast). Settle a9 to the built behaviour in the spec.

## Tests

- `server/internal/report/forecast_test.go`
- `server/internal/report/winloss_test.go`
- `server/internal/report/golden_test.go`

Plus the tests docs/proposals/reports.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- `server/internal/report/`: `forecast.go` (`GET /v1/reports/forecast`, query `forecast`), `winloss.go`
  (`GET /v1/reports/win-loss`, query `win_loss`), `rows.go` (row naming and order, shared with the
  pipeline report), rates and closed figures in `report.go`, periods and buckets as SQL takes them in
  `params.go`; `model/periodic.go` (the oracle). Store: `ReportDeals` (replaces `ReportPipeline`),
  `ReportSalesCycles`, `ReportLostReasons`; no migration, no index (benchmarks: forecast about 70 ms,
  won/lost about 130 ms at 5,000 open and 50,000 closed deals).
- a9: a report past its timeout answers `503 report_timeout` (`httpapi.Unavailable`,
  `QueryInfo.Unavailable`), logged once at error level with the trace id; tested over HTTP with a
  200 ms timeout (`server/internal/app/reports_test.go`, `TestReportTimeoutIs503`). The spec states
  it (R-3.16.6); the assumption a9 still lists the 500 first built and is to be settled.
- Tests: oracle properties (`TestForecastMatchesTheModel`, `TestWinLossMatchesTheModel`, on random
  dated histories in five zones, with the split property for won/lost), golden figures
  (`TestGoldenForecast`, `TestGoldenWinLoss`, the SPEC §3.16 worked example), rates pinned to the
  model (`rate_test.go`), isolation, refusals, timeouts, spans, out of range, REST, benchmarks.
- Decisions: "Reports over a period: one finest-grouping deals query with Go-resolved bucket edges,
  exact medians from percentile_disc pairs"; "Retryable server failures answer 503 with their own code
  through httpapi.Unavailable".
- Assumptions (to list in docs/assumptions/reports.md): the default grouping is `none`; `groupBy`
  splits overdue and undated too; a sales-cycle day is 24 hours; a rate whose denominator is beyond
  2^53−1 is `422 amount_out_of_range`. Conventions: query ids `forecast` and `win_loss`; closed deals
  answer no weighted value (`ClosedFigures`, `AmountFigure`); lost reasons tied on count go by position.
