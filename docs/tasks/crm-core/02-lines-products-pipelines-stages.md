---
title: 'Lines, products, pipelines, stages'
proposal: docs/proposals/crm-core.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/migrations/, server/internal/workspace/, server/internal/pipeline/, server/internal/command/, server/internal/i18n/, server/internal/store/, server/internal/app/, api/, web/src/api/generated/, docs/SPEC.md, server/internal/httpapi/, Makefile, web/src/test/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [crm-core/01]    # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/pipeline/pipeline_test.go, server/internal/pipeline/templates_test.go, server/internal/workspace/business_line_test.go, server/internal/command/event_lines_test.go, server/internal/store/isolation_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-14T20:53:06.476Z'
base: 08af84f6577d17bc3f262cc6f89132cb4fa140d0
built: '2026-12-14T21:26:24.251Z'
built-tree: c77465926643214ab0b166b498f045dcb21e3594
units: [api-contract, infra, server-core, server-crm, server-store, web]
blocked-by:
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
- Migration `00005_pipelines.sql`: `business_lines` + `colour`, `default_currency`, `archived_at`;
  `products`, `pipelines`, `stages`, `lost_reasons`; the events' lines in a table `event_lines`
  instead of the proposal's `events.business_lines` array (decision
  docs/decisions/2026-12-14-event-business-lines-in-an-event-lines-table-not-an-events-b.md).
- `command.EntityRef.BusinessLine` (`command.InLine`), written to `event_lines` by the layer;
  `command.Change` / `AddChange` for update answers; `store.UniqueViolation`, `store.ForeignKeyViolation`.
- `server/internal/pipeline`: `product.*`, `pipeline.*`, `stage.*`, `lost_reason.*`, the templates
  (stage names in the server catalogue, 12 locales), `pipeline.Reader`; `stage.delete` takes a
  `StageDealsMover` from the deals step (decision
  docs/decisions/2026-12-14-stage-delete-moves-deals-through-a-mover-the-deals-feature-p.md).
- `server/internal/workspace`: `business_line.create` (+ `colour`, `defaultCurrency`,
  `pipelineTemplate`), `business_line.update/archive/restore`; `GET /v1/business-lines?archived=`.
- Queries `GET /v1/products`, `GET /v1/pipelines`, `GET /v1/lost-reasons`. Spec R-3.2.1 to R-3.2.7.
- Conventions: update answers are the record plus `changes`; archiving what is archived succeeds and
  changes nothing; `rottingDays` 0 means never in the API (NULL in the database); `business_line.create`
  still answers the line alone (its pipeline is in the event's entities and `GET /v1/pipelines`).
- Assumed (spec marks them; to be listed in docs/assumptions/crm-core.md): the twelve line colour
  names and the default colour; the default currency by the workspace's locale; archived lines and
  records are read-only until restored; the first pipeline is named after the line; the template stages
  and rotting thresholds; lost reasons seeded with the workspace's first pipeline; rotting 0 = never.
- Not built: restore for products, pipelines and lost reasons (the proposal lists archive only);
  `activity_type.*` (its table is migration 00009, step 6).
