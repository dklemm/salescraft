---
title: Members rebuilt
proposal: docs/proposals/design-system.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [web/src/features/members/, web/src/ui/Field.tsx, web/src/index.css, web/eslint.config.js, web/src/ui/theme/, web/src/i18n/locales/, docs/SPEC.md, web/src/app/App.test.tsx, web/src/ui/overlay/, web/src/ui/base/, web/src/ui/kanban/, web/src/features/, web/src/i18n/, web/src/api/, server/internal/auth/, server/internal/app/, server/internal/search/, api/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [design-system/04, design-system/08, design-system/09] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/src/features/members/Members.test.tsx, web/src/ui/theme/tokens.test.ts] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T04:56:50.644Z'
base: e852550597d6c96a5d96d4570d66fdbf8b1b3481
built: '2026-12-15T05:09:37.455Z'
built-tree: 7daf3b1a7a7d3ec0ff8e8f8324cd54a650b3db54
units: [web, web-i18n, web-ui]
blocked-by:
---

## Brief

Step 10 of the `design-system` proposal (docs/proposals/design-system.md §6), estimated 1 day:

Members rebuilt: PageHeader, Table, invite Dialog, role-and-access Drawer, revoke Confirm, toasts, empty state; then the clean-up: old classes out of `index.css`, `ui/Field.tsx` deleted, ESLint forbids raw controls and tables in `features/`, colour-literal test over all CSS; spec R-5.1.3, R-5.1.6 (design system rules)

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

- `web/src/features/members/Members.test.tsx`
- `web/src/ui/theme/tokens.test.ts`

Plus the tests docs/proposals/design-system.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Members page rebuilt on the design system (`features/members/`: `Members.tsx`, `InviteDialog.tsx`,
  `MemberDrawer.tsx`, `RoleField.tsx`, `AccessPicker.tsx`, `Members.module.css`); `InviteForm.tsx` and
  `ui/Field.tsx` deleted; `index.css` down to the four classes the app frame still names; ESLint
  `no-restricted-syntax` on raw controls and tables in `src/features/**/*.tsx`; the token test now checks
  every stylesheet for undeclared tokens and pins what is left in `index.css`. Spec R-5.1.3 extended,
  R-5.1.6 added.
- Assumptions (listed for docs/assumptions/design-system.md): invitations as a second table rather than
  a tab; the empty state for an owner or admin who is the only member; `index.css` keeps `.auth`,
  `.loading`, `.error`, `.notice` (used by `app/App.tsx`, `ui/ErrorBoundary.tsx`, `ui/messages.tsx`,
  outside this task); the row menu's dots come from `ui/kanban/MoreGlyph.tsx` (Icon.tsx has no
  Ellipsis; since design-system/10's review the glyph is gone and the code uses `Icon.Ellipsis`); no toast when a change changed nothing; the expiry column shows the date alone.
  Listed as A56 to A62; docs/SPEC.md R-5.1.3 and R-5.1.6 carry their `#aN` anchors.
- Left open: `web/src/app/App.test.tsx` ("goes to sign-in when any request finds the session ended")
  clicks Revoke and expects the request at once; Revoke now asks first, so that test needs a click on
  "Revoke invitation" in the confirmation. The file is outside this task's paths.
