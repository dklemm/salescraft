---
title: Kanban primitives
proposal: docs/proposals/design-system.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [web/src/ui/kanban/, web/package.json, web/package-lock.json, web/src/i18n/locales/, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [design-system/04] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/src/ui/kanban/move.test.ts, web/src/ui/kanban/Board.test.tsx, web/src/ui/kanban/useOptimisticMove.test.tsx] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T01:28:38.983Z'
base: 3a26683b4917ead74675258d8fd9cd0384253eaf
built: '2026-12-15T01:48:01.136Z'
built-tree: d3ba5249a44a32a11e5e2db0d89898f96d83b9cd
units: [dependencies, web-i18n, web-ui]
blocked-by:
---

## Brief

Step 6 of the `design-system` proposal (docs/proposals/design-system.md §6), estimated 1 day:

Kanban primitives: Board, Column (totals slot), Card; pointer drag with dnd-kit; model-based keyboard moves with announcements; "Move to…" menu; pure `move()`; `useOptimisticMove` with rollback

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

- `web/src/ui/kanban/move.test.ts`
- `web/src/ui/kanban/Board.test.tsx`
- `web/src/ui/kanban/useOptimisticMove.test.tsx`

Plus the tests docs/proposals/design-system.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- `web/src/ui/kanban/`: `move.ts` (the model: `move`, `locate`, `step`, `dropTarget`), `Board.tsx`,
  `Column.tsx`, `Card.tsx`, `useOptimisticMove.ts` (accepted moves kept until the server's data has a newer
  version, given or else where the cards are), `elements.ts` (the card elements the board keeps the
  focus with, let go when a card leaves), `MoreGlyph.tsx`, `Board.module.css`, `index.ts`;
  `imports.test.ts` keeps dnd-kit inside this folder.
  Dependencies `@dnd-kit/core` 6.3.1, `@dnd-kit/sortable` 10.0.0, `@dnd-kit/utilities` 3.2.2 (MIT, pinned).
  Texts under `common:ui.kanban.*` in all 12 locales (as #a19). Decision:
  docs/decisions/2026-12-15-kanban-primitives-dnd-kit-for-the-pointer-only-keyboard-move.md.
- Assumed (reported for docs/assumptions/design-system.md): "Move to" a column puts the card at its top
  (as `deal.move` with no neighbour, R-3.6.3), and the menu also offers Move up / Move down; Escape,
  Tab, focus moving to another element or a press anywhere puts a keyboard-lifted card back; the board
  offers `onOpen` (a click, not a drag's end, and the menu's first item), `cardActions` and drop `zones`
  for crm-core/11, which cannot edit this folder.
- Convention: the menu button's dots are a local glyph (`MoreGlyph.tsx`), as #a27 did for the close
  cross, until `ui/base/Icon.tsx` exports lucide's `Ellipsis`. (It does since design-system/10's review: the
  glyph is gone and the card uses `Icon.Ellipsis`.)
