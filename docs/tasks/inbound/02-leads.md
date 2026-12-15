---
title: Leads
proposal: docs/proposals/inbound.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/lead/, server/migrations/, server/internal/store/, server/internal/app/, api/, docs/SPEC.md, web/src/api/generated/, server/internal/deal/, server/internal/contact/, server/internal/activity/, server/internal/search/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [inbound/01, crm-core/04, crm-core/05, crm-core/03] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/lead/transition_test.go, server/internal/lead/commands_test.go, server/internal/lead/queries_test.go, server/internal/store/isolation_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T16:14:59.381Z'
base: 1349904f5e2ef4307548232b9bdfd2bbdfda1524
built: '2026-12-15T16:43:24.436Z'
built-tree: dd7e0c6c35cf3d89b55268d5cdc520882d589413
units: [api-contract, server-core, server-crm, server-inbound, server-store, web]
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

- Migration `00016_leads.sql`: `leads` with RLS, composite FKs keeping the target pipeline, product and
  converted deal in the lead's line (`products_line_id` added for that), CHECKs tying the status to its
  fields, one lead in use per person and product (docs/assumptions/inbound.md#a7), a title trigram index
  for search. Constraints tested in `server/internal/store/leads_test.go`; isolation fixture `leads`.
- Package `server/internal/lead`: the pure transition table (`transition.go`, property-tested), the nine
  `lead.*` commands, `lead.convert` opening the deal through `deal.Create` and relationships through
  `contact.EnsureRelationship` in its own transaction
  (docs/decisions/2026-12-15-leads-reach-crm-core-through-exported-in-transaction-entry-p.md), the
  reader (`Leads`, `Lead`, `Counts`). REST: `GET /v1/leads`, `/v1/leads/counts`, `/v1/leads/{id}`.
- Registered with the timeline (`entityType=lead`, events only) and search (`leads` hits).
- Assumptions built (reported to the workflow, spec-marked #a38–#a45): a new person is linked to the
  lead's organisation; lead.create makes no relationship, convert does; set_score without a score
  clears it; strict transitions (re-qualifying is 409); convert copies title, owner, tags and the person
  (role other); a lead's timeline is events only, notes and activities not linked; merge does not move
  leads; search hit shape. Also: the query parameter is `businessLine` (as A34); `pql` false lists the
  non-PQLs; source agent/api/manual by actor kind; counts include `newPql`; updates allowed whatever
  the status.
