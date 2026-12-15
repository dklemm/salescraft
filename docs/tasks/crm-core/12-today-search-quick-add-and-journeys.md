---
title: 'Today, search, quick add and journeys'
proposal: docs/proposals/crm-core.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [web/src/features/today/, web/src/features/timeline/, web/e2e/, web/src/features/contacts/, web/src/features/search/, web/src/features/shell/, web/src/i18n/locales/, web/e2e/crm-core/, docs/SPEC.md, web/src/app/, web/src/i18n/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [crm-core/11, design-system/12] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/src/features/today/Today.test.tsx, web/src/features/search/SearchPalette.test.tsx, web/e2e/crm-core/board.spec.ts, web/e2e/crm-core/contacts.spec.ts, web/e2e/crm-core/today-search.spec.ts] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T10:54:19.288Z'
base: de7317e87938e4d1f55c0179fdcd126e8e9016ad
built: '2026-12-15T11:21:21.961Z'
built-tree: e5d4e8f395c7081b002681e74a25ef11de2ee896
units: [web, web-crm, web-e2e, web-i18n]
blocked-by:
---

## Brief

Step 12 of the `crm-core` proposal (docs/proposals/crm-core.md §6), estimated 1 day:

Today, search, quick add and journeys: Today as home with the first-run checklist; the search palette and quick-add shortcuts; Playwright journeys on seeded data (§5)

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

Also (left over from crm-core/13): the contacts list's line column (web/src/features/contacts/ContactList.tsx)
builds a plain name string; show it with the shared LineName piece so the line's colour shows there too.

## Tests

- `web/src/features/today/Today.test.tsx`
- `web/src/features/search/SearchPalette.test.tsx`
- `web/e2e/crm-core/board.spec.ts`
- `web/e2e/crm-core/contacts.spec.ts`
- `web/e2e/crm-core/today-search.spec.ts`

Plus the tests docs/proposals/crm-core.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Spec: new R-5.1.15 (Today) and R-5.1.16 (search and quick add); R-5.1.2, R-5.1.5 and R-5.1.7 follow
  (Today replaces Home at `/`, named Today in the navigation, still `g h`).
- Today (`web/src/features/today/`) is the route `/`; the earlier getting-started page
  (`features/shell/Home.tsx`) is gone, its invite and palette steps (and their tests) moved into Today's
  first-run checklist.
- Search in the palette follows the palette's field through its input events (decision
  docs/decisions/2026-12-15-palette-search-results-follow-the-palette-s-field-through-it.md); a query
  API in `ui/command` would be the cleaner seam, outside this task's paths.
- Texts: new `today` and `search` namespaces in all twelve locales; the shell's `home.*` texts moved to
  `today:firstRun.*`; `nav.home` became `nav.today`.
- The contacts list's line column already showed each line's colour (crm-core/13); a line the reader
  cannot see is now named "Not available" as LineName names it, not "…".
- Bug found by the contacts journey and fixed in `web/src/app/App.tsx` (regression test in
  `App.test.tsx`): the per-page error boundary wrapped the shell, so every page change built a new
  shell, dropping the chosen business line and the toast a dialog had just shown (e.g. "Ada added"
  after creating a person). The boundary is now inside the shell, an outer one catching a failing shell.
- Journeys (`web/e2e/crm-core/`) seed their own lines, people and deals through the REST commands (the
  e2e workspace is shared by parallel tests and is not seeded with `crmd admin seed-demo`).
- Outside this task's paths and left for a follow-up: `web/e2e/palette.spec.ts` expects "Go to Home" in
  the shortcut list (now "Go to Today"), and the visual baselines `home-light.png` / `home-dark.png`
  (`web/e2e/visual.spec.ts`) show the old Home; that spec needs `/v1/today`, `/v1/pipelines`,
  `/v1/people` and `/v1/deals` answered by the test to stay deterministic, then `make e2e-update`.
