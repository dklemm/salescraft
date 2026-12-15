---
title: Data display
proposal: docs/proposals/design-system.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [web/src/ui/data/, web/package.json, web/package-lock.json, web/src/i18n/locales/, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [design-system/03] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/src/ui/data/Table.test.tsx, web/src/ui/data/Tabs.test.tsx, web/src/ui/data/EmptyState.test.tsx] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T01:09:13.358Z'
base: df77287ca31583c2d4f0f0c3ed298f41acfba43b
built: '2026-12-15T01:19:13.491Z'
built-tree: 487ca0380f81a7d6e91b6e5fbc212ede5d921e3e
units: [dependencies, web-i18n, web-ui]
blocked-by:
---

## Brief

Step 5 of the `design-system` proposal (docs/proposals/design-system.md §6), estimated 0.5–1 day:

Data display: Table (sticky header, sort affordance, row actions, selection, skeleton, stacking at phone width), Tabs, PageHeader, EmptyState, Skeleton, DescriptionList

The design is in docs/proposals/design-system.md §3 (and §5 for its tests); its §Q-a answers are built as
listed in docs/assumptions/design-system.md. Build exactly this step's part of that design, inside the paths
this task owns; later steps build the rest. Update docs/SPEC.md where the step changes behaviour, with
assumption markers pointing at docs/assumptions/design-system.md#aN for the answers it builds on.

Read first: CLAUDE.md (rules), docs/SPEC.md (the sections this step touches), docs/proposals/design-system.md,
.agents/review-context.md, .agents/ENVIRONMENT.md (sandbox and Docker quirks), and the code of the steps
this depends on. The look follows decision "Visual direction: crisp and modern design system" and, once
built, the design system in web/src/ui/ (tokens and shared components only; no raw controls in
features). Every write is a command; every tenant table has RLS and an isolation test; money is minor
units + currency; national rules are data; 12 locales written for their market. Check every new
dependency (maintained, licence allowed, pinned). Keep `make check` green; never weaken lint or lower
coverage thresholds.

## Tests

- `web/src/ui/data/Table.test.tsx`
- `web/src/ui/data/Tabs.test.tsx`
- `web/src/ui/data/EmptyState.test.tsx`

Plus the tests docs/proposals/design-system.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Dependency: `@radix-ui/react-tabs` 1.2.4 (MIT, pinned exactly; its Radix dependencies dedupe with the
  ones already in the lockfile: one package added), the tabs primitive the proposal (§4) chose.
- Table API *(convention)*: columns as data (`key`, `header`, `cell`, `sortable`, `numeric`); the caller
  sorts the rows and holds the selection (a set of row keys); the first column is the title of the
  stacked card at phone width; a visually hidden live status says "Loading…" while loading.
- Assumed (listed for docs/assumptions/design-system.md): a sortable heading toggles ascending and
  descending only (no third "unsorted" press); the header checkbox selects all rows on the table, or
  clears them when all are chosen, and keeps chosen rows not on the table; the stacked card labels come
  from each cell's own visible label (hidden on wide screens), not CSS generated content; the actions
  column's hidden header reads "Row actions" in English (French "Actions" would equal the English
  "Actions", which the catalogue test refuses).
- Texts: `common:ui.selectAllRows`, `common:ui.selectRow`, `common:ui.rowActions` in all 12 locales.
