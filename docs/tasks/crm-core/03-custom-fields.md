---
title: Custom fields
proposal: docs/proposals/crm-core.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/migrations/, server/internal/customfield/, server/internal/store/, server/internal/app/, api/, web/src/api/generated/, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [crm-core/02]    # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/customfield/validate_test.go, server/internal/customfield/validate_property_test.go, server/internal/customfield/commands_test.go, server/internal/store/isolation_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-14T21:45:26.166Z'
base: 53da6fce0d3948fc9cade65d24c5394cf8f5023d
built: '2026-12-14T22:00:29.755Z'
built-tree: 46aae883f8736085ba2827693cdc782003ae8348
units: [api-contract, server-core, server-crm, server-store, web]
blocked-by:
---

## Brief

Step 3 of the `crm-core` proposal (docs/proposals/crm-core.md §6), estimated 0.5–1 day:

Custom fields: migration 00006; `server/internal/customfield` validator (all 11 types); `custom_field.*` commands; `GET /v1/custom-fields`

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

- `server/internal/customfield/validate_test.go`
- `server/internal/customfield/validate_property_test.go`
- `server/internal/customfield/commands_test.go`
- `server/internal/store/isolation_test.go`

Plus the tests docs/proposals/crm-core.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Migration 00006 (`custom_field_defs`), queries `server/internal/store/queries/custom_fields.sql`,
  package `server/internal/customfield` (types, `Validate`/`Normalise`, `Defs`, the four commands,
  `Reader`), `GET /v1/custom-fields`, SPEC R-3.8.1 to R-3.8.6, §4.4, §5.3.
- Decision: docs/decisions/2026-12-14-custom-field-validator-checks-references-through-a-refs-look.md
  (reference values checked through a `Refs` lookup crm-core/04 provides).
- Conventions: the custom field commands lock per workspace and entity type (advisory lock); a field
  of an archived line is frozen like the rest of the line's catalogue (A36); no `custom_field.restore`
  (as A24); text and url values are trimmed; URLs at most 2 048 characters.
- Assumptions (reported to the build loop for docs/assumptions/crm-core.md): how several value
  refusals are reported; what clears a value; label uniqueness per entity type and scope; order per
  entity type and scope; options updated as a whole list without dropping keys; keys never reused;
  `businessLine` on `GET /v1/custom-fields` meaning "the fields a record of that line has".
