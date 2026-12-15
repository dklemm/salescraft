---
title: People and organisations
proposal: docs/proposals/crm-core.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [web/src/features/contacts/, web/src/features/timeline/, web/src/features/records/, web/src/i18n/locales/, web/package.json, web/package-lock.json, docs/SPEC.md, web/src/features/shell/, web/src/app/, web/src/i18n/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [crm-core/09]    # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/src/features/contacts/People.test.tsx, web/src/features/contacts/PersonDetail.test.tsx, web/src/features/contacts/Merge.test.tsx, web/src/features/timeline/Timeline.test.tsx, web/src/features/timeline/Composer.test.tsx] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T06:48:10.588Z'
base: 1e1c6be46aba1128fb254914a003ac2b2f47ec77
built: '2026-12-15T07:32:06.177Z'
built-tree: fc75d901ac9af5653f2d15efe1e008096ea611b2
units: [dependencies, web, web-crm, web-i18n]
blocked-by:
---

## Brief

Step 10 of the `crm-core` proposal (docs/proposals/crm-core.md §6), estimated 1–1.5 days:

People and organisations: lists with search and filters; detail pages with relationships per line, links, deals; the timeline and composer (notes with Markdown, activities, complete and schedule next); create with duplicate hint; merge dialog; delete and restore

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

- `web/src/features/contacts/People.test.tsx`
- `web/src/features/contacts/PersonDetail.test.tsx`
- `web/src/features/contacts/Merge.test.tsx`
- `web/src/features/timeline/Timeline.test.tsx`
- `web/src/features/timeline/Composer.test.tsx`

Plus the tests docs/proposals/crm-core.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->
