---
title: Shell
proposal: docs/proposals/design-system.md
status: ready                # draft | ready | building | built | blocked | dropped
owns: [web/src/features/shell/, web/src/app/, web/src/i18n/locales/, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [design-system/05, design-system/07] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/src/features/shell/Shell.test.tsx, web/src/features/shell/Home.test.tsx, web/src/app/App.test.tsx] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
---

## Brief

Step 8 of the `design-system` proposal (docs/proposals/design-system.md §6), estimated 1 day:

Shell: left sidebar (workspace, line switcher, search ⌘K, nav list with icons, user menu with language and theme), drawer at phone width, toast viewport, palette commands, Home getting started, Not found; spec R-5.1.2, new R-5.1.4 (theme) and R-5.1.5 (palette, shortcuts)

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

- `web/src/features/shell/Shell.test.tsx`
- `web/src/features/shell/Home.test.tsx`
- `web/src/app/App.test.tsx`

Plus the tests docs/proposals/design-system.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->
