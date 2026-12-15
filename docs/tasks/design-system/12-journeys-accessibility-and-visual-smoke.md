---
title: 'Journeys, accessibility and visual smoke'
proposal: docs/proposals/design-system.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [web/src/ui/, web/src/app/, web/src/features/shell/, web/src/i18n/, server/internal/httpapi/, server/internal/telemetry/, web/e2e/, .github/, Makefile, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [design-system/10, design-system/11] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/e2e/auth.spec.ts, web/e2e/members.spec.ts, web/e2e/shell.spec.ts, web/e2e/palette.spec.ts, web/e2e/a11y.spec.ts, web/e2e/visual.spec.ts] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T10:09:19.185Z'
base: 9ecf65856b6c0717cf71e14f5aa9d5d244fd5b36
built: '2026-12-15T10:42:05.479Z'
built-tree: cb8829a11e78e946de38a4a9a0b7d9479a6725ae
units: [dependencies, infra, server-core, web, web-e2e, web-i18n, web-ui]
blocked-by:
---

## Brief

Step 12 of the `design-system` proposal (docs/proposals/design-system.md §6), estimated 1 day:

Journeys, accessibility and visual smoke: auth, invite and accept, member drawer, revoke, language, theme, palette and shortcuts, phone width; axe on every screen in light and dark; screenshot baselines; the CI `e2e` job; spec §6 names `make e2e`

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

- `web/e2e/auth.spec.ts`
- `web/e2e/members.spec.ts`
- `web/e2e/shell.spec.ts`
- `web/e2e/palette.spec.ts`
- `web/e2e/a11y.spec.ts`
- `web/e2e/visual.spec.ts`

Plus the tests docs/proposals/design-system.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Journeys: `web/e2e/auth.spec.ts` (a reset through the emailed link and sign-in with the new password,
  a used reset link refused, the pages before sign-in without their token), `members.spec.ts` (invite
  to one line in the dialog, accept in a second browser, the switcher shows only that line; access and
  role changed in the drawer; revoke through the confirmation, the link then refused),
  `shell.spec.ts` (theme held across a reload and set by `/theme.js` with the app's own script
  answered empty; language de-CH and back for a member of the test's own, held across a reload; Home
  to Members; Not found; phone width: the sidebar drawer, Members, an invitation), `palette.spec.ts`
  (chord, type, Enter; Esc; theme from the palette; `g m`, `g h`, `?`; not while typing). Shared steps
  in `web/e2e/app.ts`; `Mailpit.nextLink` in `fixtures.ts` waits for a second email to someone.
- `a11y.spec.ts`: axe on every screen of the shell, Members and the pages before sign-in, each overlay
  open, crm-core's four list pages (empty), two screens at phone width; light and dark.
- `visual.spec.ts`: 16 baselines under `web/e2e/__screenshots__/chromium/visual.spec.ts/`, on fixed data
  (decision docs/decisions/2026-12-15-screenshot-baselines-on-fixed-data-the-screens-team-invitati.md).
- CI: job `e2e` in `.github/workflows/check.yml`, `actions/upload-artifact` v7.0.2 pinned by SHA.
- Spec: §4.6 (what the suite covers, the CI job), §6 (the gate and the slow suites).
- Not green: the suite finds four defects in code outside this task's paths (listed in the build
  report): the Select's listbox opens under dialogs and drawers; the line switcher's and the account
  menu's buttons have names without their visible text; modal menus leave focusable content under
  aria-hidden; crmd logs requests the client abandoned (context canceled) at error level.
