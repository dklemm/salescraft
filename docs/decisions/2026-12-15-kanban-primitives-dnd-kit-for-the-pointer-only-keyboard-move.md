---
title: 'Kanban primitives: dnd-kit for the pointer only, keyboard moves on the board''s model, optimistic moves laid over the server''s board'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [ux]                   # one or two of the spec's areas, e.g. invoicing
spec: [docs/SPEC.md §4.2]    # the docs/SPEC.md section(s)
tests: [web/src/ui/kanban/move.test.ts, web/src/ui/kanban/Board.test.tsx, web/src/ui/kanban/useOptimisticMove.test.tsx]
superseded-by:               # set later: the file of the decision that replaced it
from: design-system/06       # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task design-system/06 builds `web/src/ui/kanban/` (docs/proposals/design-system.md §3.2): Board, Column
(totals slot), Card; pointer drag with dnd-kit; model-based keyboard moves with announcements; a "Move
to…" menu; a pure `move()`; `useOptimisticMove` with rollback. The proposal chose the library (§4:
`@dnd-kit/core` 6.3.1, `@dnd-kit/sortable` 10.0.0, `@dnd-kit/utilities` 3.2.2, MIT) but not how the
pieces fit, and `crm-core/11` (the deal board) must build on them without editing this folder.

## Decision

- **Dependencies**, pinned exactly: `@dnd-kit/core` 6.3.1, `@dnd-kit/sortable` 10.0.0,
  `@dnd-kit/utilities` 3.2.2 (and `@dnd-kit/accessibility` 3.1.1 with core), all MIT. Only
  `web/src/ui/kanban/` imports them.
- **dnd-kit handles the pointer only**: `MouseSensor` (4 px before a drag starts, so a click still
  clicks) and `TouchSensor` (a 250 ms press, so a swipe still scrolls the board). No `KeyboardSensor`:
  keyboard moves are our own, computed by `step()` from the board's model.
- **One placement rule**: `move(board, {cardId, toColumn, index})` with the index counted once the card
  has left its place, clamped; the identity (the same object) for a no-op or an unknown card or column;
  columns it does not touch keep their identity. Pointer drags (`dropTarget()`), keyboard steps
  (`step()`), the menu and `useOptimisticMove` all go through it, so previews and the final move agree.
- **The board is data-driven and generic**: `Board<C>` takes `columns` (id, title, cards, optional
  `summary` and `footer` slots), `cardLabel`, `renderCard` and `onMove`; `Column` and `Card` are its
  parts. It renders a preview of a move in progress (`move(columns, intent)`) and never changes data.
- **One live region**: the board's own (`role="status"`, polite) announces pointer and keyboard moves
  in the catalogue's words; dnd-kit's announcements are silenced and its region portalled to the body.
- **Focus follows the card**: the card being moved by keyboard or from its menu is focused again after
  every render, since a move to another column mounts it afresh there.
- **`useOptimisticMove` lays moves over the caller's board** instead of keeping a copy: each move is
  shown until the server accepts it and a newer board arrives, and taken back alone when the server
  refuses it (its promise rejects; the board announces the failure). Moves in flight stay laid over a
  board that is refreshed meanwhile.
- **Hooks for the deal board** (`crm-core/11` cannot edit this folder): `onOpen` (a click, not the end
  of a drag, and the menu's first item), `cardActions` (the caller's menu items), `zones` with
  `onDropInZone` (Won and Lost while dragging).

## Alternatives turned down

- dnd-kit's `KeyboardSensor` with `sortableKeyboardCoordinates`: it moves by measured geometry, so the
  result depends on layout (scroll, column heights, zoom) and is hard to test in jsdom; the proposal
  asks for moves computed from the model.
- `PointerSensor` alone: on touch it either blocks scrolling the board (with `touch-action: none` on
  the cards) or loses drags to the scroll.
- A compositional API (`<Board><Column><Card/></Column></Board>` written by the caller): the board needs
  the whole model for keyboard steps and the menu's destinations, so it would have to be given twice.
- `useOptimisticMove` keeping a local copy of the board and restoring a snapshot on failure: a refused
  move would also undo later moves that succeeded, and a refresh arriving meanwhile would be ignored.
- Announcing through dnd-kit's live region: it only hears pointer drags; two regions would speak for
  one board.

## Conventions taken during the build

- The menu button's dots are drawn in `web/src/ui/kanban/MoreGlyph.tsx` in lucide's grid, as the
  overlays' close cross was (docs/assumptions/design-system.md#a27): `web/src/ui/base/Icon.tsx`, outside
  this task, does not export `Ellipsis`. Replace it with Icon's when `ui/base` next changes.
- Texts are under `common:ui.kanban.*`, as docs/assumptions/design-system.md#a19 settled for `ui/base`.
- dnd-kit moves cards with inline transforms through the CSSOM (`element.style`), which the page's
  `style-src` does not govern (docs/proposals/design-system.md §2, CSP Level 3); no `<style>` element is
  injected.
