---
title: The Reports page
proposal: docs/proposals/reports.md
status: ready                # draft | ready | building | built | blocked | dropped
owns: [web/src/features/reports/, web/src/app/, web/src/features/shell/, web/src/i18n/locales/, docs/SPEC.md, web/src/i18n/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [reports/04, reports/05] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/src/features/reports/Reports.test.tsx, web/src/features/reports/filters.test.ts, web/src/i18n/catalogues.test.ts] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
---

## Brief

Step 6 of the `reports` proposal (docs/proposals/reports.md §6), estimated 1–1.5 days:

The Reports page: routes and sidebar entry, tabs, filter bar in the URL, currency and kind picker, drill-through drawer, empty states, loading and errors, phone layout, `reports.json` in 12 locales; SPEC §5.1 rule

The design is in docs/proposals/reports.md §3 (and §5 for its tests); its §Q-a answers are built as
listed in docs/assumptions/reports.md. Build exactly this step's part of that design, inside the paths
this task owns; later steps build the rest. Update docs/SPEC.md where the step changes behaviour, with
assumption markers pointing at docs/assumptions/reports.md#aN for the answers it builds on.

Read first: CLAUDE.md (rules), docs/SPEC.md (the sections this step touches), docs/proposals/reports.md,
.agents/review-context.md, .agents/ENVIRONMENT.md (sandbox and Docker quirks), and the code of the steps
this depends on. The look follows decision "Visual direction: crisp and modern design system" and, once
built, the design system in web/src/ui/ (tokens and shared components only; no raw controls in
features). Every write is a command; every tenant table has RLS and an isolation test; money is minor
units + currency; national rules are data; 12 locales written for their market. Check every new
dependency (maintained, licence allowed, pinned). Keep `make check` green; never weaken lint or lower
coverage thresholds.

## Tests

- `web/src/features/reports/Reports.test.tsx`
- `web/src/features/reports/filters.test.ts`
- `web/src/i18n/catalogues.test.ts`

Plus the tests docs/proposals/reports.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->
