---
title: Tokens and theme
proposal: docs/proposals/design-system.md
status: ready                # draft | ready | building | built | blocked | dropped
owns: [web/src/ui/theme/, web/src/index.css, web/src/main.tsx, web/public/, web/index.html, web/package.json, web/package-lock.json, web/vite.config.ts, web/src/test/, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [foundation/10]  # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/src/ui/theme/contrast.test.ts, web/src/ui/theme/tokens.test.ts, web/src/ui/theme/theme.test.ts, web/src/test/licences.test.ts] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
---

## Brief

Step 1 of the `design-system` proposal (docs/proposals/design-system.md §6), estimated 0.5–1 day:

Tokens and theme: `tokens.css` (grey, accent, status, type, space, radius, shadow, motion, focus, z-index) with `light-dark()`, `base.css`, Inter variable (latin, latin-ext) self-hosted, `theme.ts` + `public/theme.js` (system/light/dark, before first paint), contrast and colour-literal tests; licence allow-list check in the gate and its decision; vendor chunk for the UI libraries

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

- `web/src/ui/theme/contrast.test.ts`
- `web/src/ui/theme/tokens.test.ts`
- `web/src/ui/theme/theme.test.ts`
- `web/src/test/licences.test.ts`

Plus the tests docs/proposals/design-system.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->
