---
title: 'Kanban drag: the column by the dragged card''s horizontal position, before or after a card by its half'
date: 2026-12-17
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [design-system]        # one or two of the spec's areas, e.g. invoicing
spec: ["Kanban board"]       # the docs/SPEC.md section(s)
tests: [web/src/ui/kanban/collisions.test.ts, web/src/ui/kanban/move.test.ts, web/e2e/crm-core/board.spec.ts]
superseded-by:               # set later: the file of the decision that replaced it
from:                        # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Wille, on the preview (2026-12-17): "Just tried to pull a deal in the pipeline and got: Something went
wrong. Please try again." The preview's log held one client error on /deals: React error #185
("Maximum update depth exceeded"). Reproduced on a copy of the preview's data by carrying a tall card
slowly over the next column and the gap beside it: the card flipped between two columns at every
render (moving it shifts the cards of both columns up or down; dnd-kit re-measures, finds a card of the
other column nearest, the board moves it back) until React stopped it.

## Decision

- **The column** a dragged card is over is the column under the dragged card's middle, by the columns'
  left and right edges alone (the nearest when it is between two). Cards shifting up or down cannot
  change it. Within that column, the target is the card nearest the dragged card's middle
  (dnd-kit's closestCenter over that column's cards), or the column itself when it has none. Drop
  zones still win when the pointer is inside one. (`web/src/ui/kanban/collisions.ts`)
- **The place:** before the card it is over, or after it when the dragged card's middle is in that
  card's bottom half; over itself, where it is; over a column's empty space, its end. A card passed
  moves away from the dragged card's middle, so the next reading asks for the same place
  (`dropTarget` in `web/src/ui/kanban/move.ts`, a fixpoint property in `move.test.ts`).

## Alternatives turned down

- **Keep closestCorners and skip moves for a frame after each one** (the guard of dnd-kit's
  multiple-containers example): it stops the crash but leaves the card flickering between two columns
  at frame rate, and a skipped reading can leave the preview stale until the pointer moves.
- **Move cards only between columns during a drag and reorder within a column on drop:** the card
  would not show where it lands in its own column until released.

## Tried and abandoned

- **The half rule alone** (keeping closestCorners over every card and column): it fixed flips within a
  column, but the copy still crashed with the card flipping between two columns.
- **The earlier rule** "into the other card's place" (design-system/09): stable only for cards of equal
  height, which is why the browser journeys (cards of one height) never met it.
