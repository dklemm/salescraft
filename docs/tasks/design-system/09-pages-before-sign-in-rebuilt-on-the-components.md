---
title: Pages before sign-in rebuilt on the components
proposal: docs/proposals/design-system.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [web/src/features/auth/, web/src/i18n/locales/, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [design-system/03] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/src/features/auth/Login.test.tsx, web/src/features/auth/AuthScreens.test.tsx] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T03:33:12.293Z'
base: 24b4370bd09854f6e3435bf41807f2775942c67e
built: '2026-12-15T03:39:06.918Z'
built-tree: 43bf4e2df5d1ff98b12967ebe00fd7a9cd0ee4a4
units: [web, web-i18n]
blocked-by:
---

## Brief

Step 9 of the `design-system` proposal (docs/proposals/design-system.md §6), estimated 0.5 day:

Pages before sign-in rebuilt on the components: AuthLayout card and wordmark, FormField, PasswordInput, loading buttons; behaviour as R-5.1.1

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

- `web/src/features/auth/Login.test.tsx`
- `web/src/features/auth/AuthScreens.test.tsx`

Plus the tests docs/proposals/design-system.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- `AuthLayout` (wordmark with an accent mark above a `Card`, the page title inside, links at the card's
  foot) and its parts `AuthForm` (fields, the error, one full-width primary `Button` with `loading`),
  `AuthIntro`, `AuthError`, `AuthAlert`, `AuthNotice`, styled in `AuthLayout.module.css` on tokens only.
  The four pages use `FormField` with `TextInput` / `PasswordInput`; behaviour as R-5.1.1.
- Convention: the login button keeps its label while busy (the loading spinner replaces "Signing in…",
  whose key `auth:login.submitting` left all 12 catalogues), per A20's loading button.
- Errors stay `ui/messages` `ErrorMessage` (role=alert), now inside a tinted box in the card.
- Spec R-5.1.1 says how the pages look, with markers to design-system.md#a20 and #a21.
