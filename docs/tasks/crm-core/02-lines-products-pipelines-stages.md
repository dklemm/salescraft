---
title: 'Lines, products, pipelines, stages'
proposal: docs/proposals/crm-core.md
status: ready                # draft | ready | building | built | blocked | dropped
owns: [server/migrations/, server/internal/workspace/, server/internal/pipeline/, server/internal/command/, server/internal/i18n/, server/internal/store/, server/internal/app/, api/, web/src/api/generated/, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [crm-core/01]    # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/pipeline/pipeline_test.go, server/internal/pipeline/templates_test.go, server/internal/workspace/business_line_test.go, server/internal/command/event_lines_test.go, server/internal/store/isolation_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
---

## Brief

Step 2 of the `crm-core` proposal (docs/proposals/crm-core.md §6), estimated 1 day:

Lines, products, pipelines, stages: migration 00005; `business_line.update/archive/restore`, colour, currency and template on create; `product.*`, `pipeline.*`, `stage.*`, `lost_reason.*`, localised templates; `EntityRef.BusinessLine` → `events.business_lines`; queries; isolation fixtures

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

- `server/internal/pipeline/pipeline_test.go`
- `server/internal/pipeline/templates_test.go`
- `server/internal/workspace/business_line_test.go`
- `server/internal/command/event_lines_test.go`
- `server/internal/store/isolation_test.go`

Plus the tests docs/proposals/crm-core.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->
