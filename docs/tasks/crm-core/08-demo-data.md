---
title: Demo data
proposal: docs/proposals/crm-core.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/command/, server/internal/demo/, server/cmd/crmd/, Makefile, scripts/smoke.sh, .agents/ENVIRONMENT.md, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [crm-core/07]    # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/command/clock_test.go, server/internal/demo/demo_test.go, server/cmd/crmd/admin_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T05:22:17.991Z'
base: c89b38f58f9a95af099d8f28201fec7cbe21ffcf
built: '2026-12-15T05:48:04.005Z'
built-tree: c5005010147043c4696746dd92e3ce021997b457
units: [infra, server-core, server-crm]
blocked-by:
---

## Brief

Step 8 of the `crm-core` proposal (docs/proposals/crm-core.md §6), estimated 1 day:

Demo data: the layer's clock for handlers and events (actor `system` only); `server/internal/demo` deterministic generator; `crmd admin seed-demo`; `make demo`; seeding in `make smoke`

The design is in docs/proposals/crm-core.md §3 (and §5 for its tests); its §Q-a answers are built as
listed in docs/assumptions/crm-core.md. Build exactly this step's part of that design, inside the paths
this task owns; later steps build the rest. Update docs/SPEC.md where the step changes behaviour, with
assumption markers pointing at docs/assumptions/crm-core.md#aN for the answers it builds on.

Read first: CLAUDE.md (rules), docs/SPEC.md (the sections this step touches), docs/proposals/crm-core.md,
.agents/review-context.md, .agents/ENVIRONMENT.md (sandbox and Docker quirks), and the code of the steps
this depends on. The look follows decision "Visual direction: crisp and modern design system" and, once
built, the design system in web/src/ui/ (tokens and shared components only; no raw controls in
features). Every write is a command; every tenant table has RLS and an isolation test; money is minor
units + currency; national rules are data; 12 locales written for their market. Check every new
dependency (maintained, licence allowed, pinned). Keep `make check` green; never weaken lint or lower
coverage thresholds.

## Tests

- `server/internal/command/clock_test.go`
- `server/internal/demo/demo_test.go`
- `server/cmd/crmd/admin_test.go`

Plus the tests docs/proposals/crm-core.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Dated runs: `command.WithClock` dates runs of actor `system` (event `occurred_at`, the `now()`
  timestamps the run's transaction wrote in updatable tenant columns, the output's copies, `Tx.Now()`);
  people and agents never. How and why:
  docs/decisions/2026-12-15-demo-data-dated-runs-move-the-transaction-s-timestamps-after.md
  (`server/internal/command/clock.go`, `layer.go`). The guard test `TestOnlyTheLayerWritesEvents`
  allows the layer's one dated-event statement in `layer.go`, citing that decision.
- `server/internal/demo`: `New(seed, now)` deterministic plan, `Seed` executor; `crmd admin seed-demo
  --slug <s> [--seed <n>]` (default seed 1) in `server/cmd/crmd/seed_demo.go`; `make demo`; smoke
  step 13 seeds workspace B and checks a board answers cards (`make smoke` passed, 16 steps).
- Assumptions (reported to the workflow): demo content in English only; records owned by and
  activities assigned to the members with every line, in turn (unowned without one); "CRM data" that
  refuses a seed = any business line, person, organisation, custom field, own activity type or lost
  reason; `make demo` keeps an existing workspace and seeds it; seed-demo prints a JSON info line with
  the counts plus a one-line summary.
- Known limit: `deal_stage_changes.changed_at` is append-only for the app role, so a seeded deal's
  stage history keeps the seeding time; fixing it needs the deal handlers to take `Tx.Now()` (outside
  this task's paths).
