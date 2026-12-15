---
title: 'Today, search, quick add and journeys'
proposal: docs/proposals/crm-core.md
status: ready                # draft | ready | building | built | blocked | dropped
owns: [web/src/features/today/, web/src/features/contacts/, web/src/features/search/, web/src/features/shell/, web/src/i18n/locales/, web/e2e/crm-core/, docs/SPEC.md, web/src/app/, web/src/i18n/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [crm-core/11, design-system/12] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/src/features/today/Today.test.tsx, web/src/features/search/SearchPalette.test.tsx, web/e2e/crm-core/board.spec.ts, web/e2e/crm-core/contacts.spec.ts, web/e2e/crm-core/today-search.spec.ts] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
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
