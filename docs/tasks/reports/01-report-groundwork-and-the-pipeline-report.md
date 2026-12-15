---
title: Report groundwork and the pipeline report
proposal: docs/proposals/reports.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/report/, server/internal/store/, server/migrations/, server/internal/app/, api/, web/src/api/generated/, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [crm-core/12, crm-core/14] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/report/period/period_test.go, server/internal/report/pipeline_test.go, server/internal/report/golden_test.go, server/internal/report/weighted_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T14:49:33.017Z'
base: 5b80b4ca99abd313ebf137c10c05d82aa5d6a112
built: '2026-12-15T15:18:08.669Z'
built-tree: e3c991ea0d1eb92cb109d15f75d1fb863e0cfc6d
units: [api-contract, server-core, server-crm, server-store, web]
blocked-by:
---

## Brief

Step 1 of the `reports` proposal (docs/proposals/reports.md §6), estimated 1–1.5 days:

Report groundwork and the pipeline report: `report` package (params, pure `period`, reference `model`, oracle and golden harness), `money_mul_round_pct` and indexes if missing, `GET /v1/reports/pipeline`, equality with the board, benchmark; SPEC §3.16 terms and rules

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

## Tests

- `server/internal/report/period/period_test.go`
- `server/internal/report/pipeline_test.go`
- `server/internal/report/golden_test.go`
- `server/internal/report/weighted_test.go`

Plus the tests docs/proposals/reports.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- `server/internal/report/`: `report.go` (reader, read-only REPEATABLE READ transaction with a 10 s
  statement timeout, exact sums), `params.go` (filters, period, interval), `pipeline.go`
  (`GET /v1/reports/pipeline`, query `pipeline.snapshot`), `period/` (pure), `model/` (the oracle).
  Store: `store.ReadTenant`, `store.StatementTimeout`, `queries/reports.sql`; migration 15
  (`money_mul_round_pct`, no indexes: the benchmark reads the report in about 33 ms at 5,000 open and
  50,000 closed deals). SPEC §3.16 R-3.16.1–R-3.16.7 with the worked example.
- Decisions: "Reports weight values per deal in SQL with money_mul_round_pct", "Report periods
  resolved in Go, each day starting at its first instant in the zone".
- Conventions: the query id `pipeline.snapshot` (tag `report`) so the MCP tool is `pipeline_snapshot`;
  schema names `DealFigures`, `MoneyFigure`, `RowKey`, `AppliedFilters`, `PipelineReport`.
- Assumptions (docs/assumptions/reports.md): a8 only stages are listed without deals, `none` answers
  the total alone; a9 a report past its statement timeout answers `500 internal` (the proposal's
  `503 report_timeout` needs `server/internal/httpapi`, outside this task); a10 a period is under
  5 calendar years (`to` before `from` + 5 years).
