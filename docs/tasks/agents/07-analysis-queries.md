---
title: Analysis queries
proposal: docs/proposals/agents.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/analysis/, server/internal/store/, server/internal/app/, api/, docs/SPEC.md, web/src/api/generated/, server/internal/command/policy.go] # the paths this task changes; nobody else edits them meanwhile
depends-on: [agents/02]      # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/analysis/history_test.go, server/internal/analysis/stale_test.go, server/internal/analysis/durations_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-16T11:44:01.105Z'
base: 9256b7be2d05ded02321b6950638b9cd2dd20f11
built: '2026-12-16T12:07:16.777Z'
built-tree: ce809347ca4db08a4af7d311a15311e73f3c93d5
units: [api-contract, server-agents, server-core, server-store, web]
blocked-by:
---

## Brief

Step 7 of the `agents` proposal (docs/proposals/agents.md §6), estimated 0.5–1 day:

Analysis queries: `history`, `stale_records`, `stage_durations`

The design is in docs/proposals/agents.md §3 (and §5 for its tests); its §Q-a answers are built as
listed in docs/assumptions/agents.md. Build exactly this step's part of that design, inside the paths
this task owns; later steps build the rest. Update docs/SPEC.md where the step changes behaviour, with
assumption markers pointing at docs/assumptions/agents.md#aN for the answers it builds on.

Read first: CLAUDE.md (rules), docs/SPEC.md (the sections this step touches), docs/proposals/agents.md,
.agents/review-context.md, .agents/ENVIRONMENT.md (sandbox and Docker quirks), and the code of the steps
this depends on. The look follows decision "Visual direction: crisp and modern design system" and, once
built, the design system in web/src/ui/ (tokens and shared components only; no raw controls in
features). Every write is a command; every tenant table has RLS and an isolation test; money is minor
units + currency; national rules are data; 12 locales written for their market. Check every new
dependency (maintained, licence allowed, pinned). Keep `make check` green; never weaken lint or lower
coverage thresholds.

## Tests

- `server/internal/analysis/history_test.go`
- `server/internal/analysis/stale_test.go`
- `server/internal/analysis/durations_test.go`

Plus the tests docs/proposals/agents.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Package `server/internal/analysis` (reader, `history`, `stale_records`, `stage_durations`), queries in
  `server/internal/store/queries/analysis.sql`, wired in `server/internal/app/analysis.go`
  (`GET /v1/analysis/{history,stale-records,stage-durations}`, tag `analysis`, category `read` in
  `command/policy.go`); spec R-3.13.9 and the `503 analysis_timeout` code.
- Stage history from `deal_stage_changes` and the deals' close times, percentiles in Go integers:
  docs/decisions/2026-12-16-stage-durations-reads-deal-stage-changes-and-the-deals-close.md.
- Assumptions (spec markers agents.md#a51 to #a56): what a stay is and when it ends (a51); pipeline
  required, percentile method and rounding (a52); what touches a customer relationship (a53); list
  limits and the 10,000-deal read (a54); history's shape, no arguments, empty for hidden records (a55);
  who reads the history (a56).
- Not built here: crm-core's audit-trail view reading `history` (a web change outside this task's paths).
