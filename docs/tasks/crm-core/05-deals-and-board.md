---
title: Deals and board
proposal: docs/proposals/crm-core.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/migrations/, server/internal/deal/, server/internal/store/, server/internal/app/, api/, web/src/api/generated/, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [crm-core/04]    # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/deal/value_property_test.go, server/internal/deal/rank_property_test.go, server/internal/deal/deal_test.go, server/internal/deal/board_test.go, server/internal/deal/scope_property_test.go, server/internal/store/isolation_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-14T23:38:02.590Z'
base: 780ebc3b1ac92f8873f5a1a07b36b32c0af94506
built: '2026-12-15T00:06:26.835Z'
built-tree: 3eb28d6d4805b5e9d6d3a071b1f9153983a29515
units: [api-contract, server-core, server-crm, server-store, web]
blocked-by:
---

## Brief

Step 5 of the `crm-core` proposal (docs/proposals/crm-core.md §6), estimated 1 day:

Deals and board: migration 00008; value per motion, rank keys; `deal.*` commands with stage history; deal list/detail and board queries with totals and weighted totals per currency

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

- `server/internal/deal/value_property_test.go`
- `server/internal/deal/rank_property_test.go`
- `server/internal/deal/deal_test.go`
- `server/internal/deal/board_test.go`
- `server/internal/deal/scope_property_test.go`
- `server/internal/store/isolation_test.go`

Plus the tests docs/proposals/crm-core.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

Built: migration 00008 (deals, deal_people, deal_stage_changes), server/internal/deal (values, rank
keys, the ten `deal.*` commands, the list/detail/board reader, the mover `stage.delete` uses), the
queries `GET /v1/deals`, `GET /v1/deals/{id}`, `GET /v1/pipelines/{id}/board`; docs/SPEC.md R-3.4.1,
R-3.6.1 to R-3.6.10, §4.4 "Deals", §5.3. Decisions: rank keys under a column lock; values stored and
board totals summed in Go; stage history without a foreign key to stages (docs/decisions/2026-12-15-*).

Conventions taken without asking (reported to the workflow as assumptions, marked in the spec):
- Motion fields are one nested `motion` object; `deal.update` with `motion` replaces all of them; a
  field of another motion or fee type is refused (422 invalid_input).
- A value whose fields are incomplete is 0 with `valueIncomplete` naming the missing fields; amounts
  are at most 10^15 minor units (422 amount_out_of_range beyond).
- `deal.win`/`deal.lose` of a closed deal is 409 deal_closed; `deal.reopen` of an open one, delete of
  a deleted one and restore of a live one change nothing.
- Reopened and restored deals go to the top of their column; `afterDealId` wins over `beforeDealId`.
- `deal.create` records a stage change with no from-stage; deals in an archived pipeline may be
  updated but not created or moved.
- `stage.delete` moves every deal of the stage (closed and deleted too), after the target column's
  deals.
- The deals list is newest first; `tag` filters mean all of them; `cf.<key>` filters, next-activity and
  rotting flags on cards are left for later steps (activities, custom-field filters).

Known duplication: the custom-value merge and owner checks mirror contact's unexported helpers, and the
deal test helpers mirror pipeline's; consolidating them touches packages outside this task's paths.
