---
title: Conversion
proposal: docs/proposals/reports.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/report/, server/internal/store/, server/internal/app/, api/, web/src/api/generated/, docs/SPEC.md, server/internal/command/policy.go] # the paths this task changes; nobody else edits them meanwhile
depends-on: [reports/02, inbound/02] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/report/conversion_test.go, server/internal/report/golden_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-16T12:44:56.539Z'
base: 3144ccac902ca6af3106e2e64d618b5c3bb29a9e
built: '2026-12-16T13:18:37.554Z'
built-tree: 99e944a3843b2f0a802869783e7ab664ad78a88b
units: [api-contract, server-core, server-crm, server-store, web]
blocked-by:
---

## Brief

Step 3 of the `reports` proposal (docs/proposals/reports.md §6), estimated 1 day:

Conversion: stage funnel from `deal_stage_changes` (cohort, reach, rates), lead conversion by source; `GET /v1/reports/conversion`; oracle properties, golden figures, benchmark; SPEC §3.16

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

- `server/internal/report/conversion_test.go`
- `server/internal/report/golden_test.go`

Plus the tests docs/proposals/reports.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- `server/internal/report/conversion.go`: `GET /v1/reports/conversion` (query `conversion_rates`,
  read policy `auto` in `server/internal/command/policy.go`): the funnel of the pipeline filtered by
  (cohort by first entry, reach by current positions, a won deal through every stage, `reached` and
  conversions per stage, open/won/lost and win rate) and lead conversion by source. Store:
  `ReportFunnel`, `ReportLeads`; no migration, no index (funnel about 225 ms with all 55,000 benchmark
  deals in one pipeline). `model/conversion.go` is the oracle (`FunnelReport`, `LeadsReport`); the
  model's deals carry their stage `Entries`, the workspace its `Leads`.
- Tests: `TestConversionMatchesTheModel` (rapid, the timed world now also moving deals within and
  between pipelines and adding leads of every source, qualified, disqualified, converted, deleted),
  `TestGoldenConversion` (SPEC §3.16 worked example, including two deals of a history without a
  recorded creation, pinning the creation-stage rule), `TestConversionOnTheDemo`, answer, refusals,
  isolation, timeout, span; REST (`TestConversionOverREST`, 503, no permission);
  `BenchmarkConversionReport`; model unit and property tests.
- Decision: "Stage funnel in one aggregation pass per deal over its stage changes".
- Assumptions (to list in docs/assumptions/reports.md): without `pipeline` the conversion report
  answers lead conversion and no funnel (rather than 422); lead sources are listed only with leads, by
  name. Conventions: query id `conversion_rates` (as a18); leads counted by their status now, deleted
  leads left out; a `businessLine` filter that is not the pipeline's line gives an empty cohort.
