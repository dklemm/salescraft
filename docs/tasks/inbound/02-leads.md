---
title: Leads
proposal: docs/proposals/inbound.md
status: ready                # draft | ready | building | built | blocked | dropped
owns: [server/internal/lead/, server/migrations/, server/internal/store/, server/internal/app/, api/, docs/SPEC.md, web/src/api/generated/, server/internal/deal/, server/internal/contact/, server/internal/activity/, server/internal/search/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [inbound/01, crm-core/04, crm-core/05, crm-core/03] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/lead/transition_test.go, server/internal/lead/commands_test.go, server/internal/lead/queries_test.go, server/internal/store/isolation_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T12:53:11.715Z'
base: 468dcd8d746fe6eaaa9773c05ca47ef241548c95
built:
built-tree:
units: []
blocked-by:
---

## Brief

Step 2 of the `inbound` proposal (docs/proposals/inbound.md §6), estimated 1 day:

Leads: migration, `lead.*` commands, transition table, queries and REST, timeline and search registration, isolation fixtures

The design is in docs/proposals/inbound.md §3 (and §5 for its tests); its §Q-a answers are built as
listed in docs/assumptions/inbound.md. Build exactly this step's part of that design, inside the paths
this task owns; later steps build the rest. Update docs/SPEC.md where the step changes behaviour, with
assumption markers pointing at docs/assumptions/inbound.md#aN for the answers it builds on.

Read first: CLAUDE.md (rules), docs/SPEC.md (the sections this step touches), docs/proposals/inbound.md,
.agents/review-context.md, .agents/ENVIRONMENT.md (sandbox and Docker quirks), and the code of the steps
this depends on. The look follows decision "Visual direction: crisp and modern design system" and, once
built, the design system in web/src/ui/ (tokens and shared components only; no raw controls in
features). Every write is a command; every tenant table has RLS and an isolation test; money is minor
units + currency; national rules are data; 12 locales written for their market. Check every new
dependency (maintained, licence allowed, pinned). Keep `make check` green; never weaken lint or lower
coverage thresholds.

## Tests

- `server/internal/lead/transition_test.go`
- `server/internal/lead/commands_test.go`
- `server/internal/lead/queries_test.go`
- `server/internal/store/isolation_test.go`

Plus the tests docs/proposals/inbound.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->
