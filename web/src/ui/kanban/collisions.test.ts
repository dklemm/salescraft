// What a dragged card is over (collisions.ts; docs/SPEC.md "Kanban board"). The column comes from the
// dragged card's horizontal position alone, so cards shifting up or down as the drag moves a card
// between columns never change it: the deals board crashed when they did ("Maximum update depth
// exceeded", React error #185, 2026-12-17).
import type { ClientRect, CollisionDetection, DroppableContainer, UniqueIdentifier } from '@dnd-kit/core';
import fc from 'fast-check';
import { describe, expect, it } from 'vitest';

import { cardDragId } from './Card';
import { collisions, target, zoneDragId } from './collisions';
import { columnDragId } from './Column';

type Args = Parameters<CollisionDetection>[0];

const WIDTH = 240;
const GAP = 16;

function rect(left: number, top: number, width: number, height: number): ClientRect {
  return { left, top, width, height, right: left + width, bottom: top + height };
}

function container(id: UniqueIdentifier, data?: Record<string, unknown>): DroppableContainer {
  return {
    id,
    key: String(id),
    data: { current: data },
    disabled: false,
    node: { current: null },
    rect: { current: null },
  };
}

/** A board of columns side by side, each with cards of the given heights stacked from `tops`. */
interface Layout {
  readonly columns: readonly { readonly heights: readonly number[]; readonly top: number }[];
}

function args(layout: Layout, dragged: ClientRect, zones: readonly ClientRect[] = []): Args {
  const containers: DroppableContainer[] = [];
  const rects = new Map<UniqueIdentifier, ClientRect>();
  layout.columns.forEach((column, c) => {
    const id = `c${String(c)}`;
    const left = c * (WIDTH + GAP);
    const items = column.heights.map((_, i) => cardDragId(`${id}-${String(i)}`));
    containers.push(container(columnDragId(id)));
    rects.set(columnDragId(id), rect(left, 0, WIDTH, 2000));
    let top = column.top;
    column.heights.forEach((height, i) => {
      const cardId = items[i] ?? '';
      containers.push(container(cardId, { sortable: { containerId: id, index: i, items } }));
      rects.set(cardId, rect(left + 8, top, WIDTH - 16, height));
      top += height + 8;
    });
  });
  zones.forEach((zone, z) => {
    containers.push(container(zoneDragId(`z${String(z)}`)));
    rects.set(zoneDragId(`z${String(z)}`), zone);
  });
  return {
    active: {
      id: 'card:dragged',
      data: { current: undefined },
      rect: { current: { initial: null, translated: dragged } },
    },
    collisionRect: dragged,
    droppableRects: rects,
    droppableContainers: containers,
    pointerCoordinates: { x: dragged.left + dragged.width / 2, y: dragged.top + dragged.height / 2 },
  };
}

/** The column a result names: the column itself, or the column of the card it names. */
function columnOf(result: ReturnType<CollisionDetection>): string | undefined {
  const first = result[0];
  const place = target(first?.id);
  if (!place) return undefined;
  if ('column' in place) return place.column;
  if ('card' in place) return place.card.split('-')[0];
  return `zone ${place.zone}`;
}

const layouts = fc.record({
  columns: fc.array(
    fc.record({
      heights: fc.array(fc.integer({ min: 40, max: 260 }), { maxLength: 8 }),
      top: fc.integer({ min: 0, max: 200 }),
    }),
    { minLength: 1, maxLength: 6 },
  ),
});

const draggedRects = fc
  .record({
    x: fc.integer({ min: -100, max: 6 * (WIDTH + GAP) + 100 }),
    y: fc.integer({ min: -100, max: 1600 }),
    height: fc.integer({ min: 40, max: 260 }),
  })
  .map(({ x, y, height }) => rect(x, y, WIDTH - 16, height));

describe('collisions', () => {
  it('chooses the column by the dragged card’s horizontal position alone, wherever the cards are', () => {
    fc.assert(
      fc.property(
        layouts,
        fc.array(fc.integer({ min: -300, max: 300 }), { minLength: 6, maxLength: 6 }),
        fc.array(fc.array(fc.integer({ min: 40, max: 260 }), { maxLength: 8 }), {
          minLength: 6,
          maxLength: 6,
        }),
        draggedRects,
        (layout, shifts, heights, dragged) => {
          // The same columns, their cards moved up or down and of other heights (a card moved in or out).
          const shifted: Layout = {
            columns: layout.columns.map((column, c) => ({
              heights: heights[c] ?? [],
              top: column.top + (shifts[c] ?? 0),
            })),
          };
          expect(columnOf(collisions(args(shifted, dragged)))).toBe(
            columnOf(collisions(args(layout, dragged))),
          );
        },
      ),
    );
  });

  it('chooses the column under the dragged card’s middle, or the nearest when it is between two', () => {
    const layout: Layout = {
      columns: [
        { heights: [80], top: 60 },
        { heights: [], top: 0 },
        { heights: [100, 60], top: 60 },
      ],
    };
    expect(columnOf(collisions(args(layout, rect(10, 70, 224, 90))))).toBe('c0');
    // An empty column: the column itself, so the card goes to its end.
    expect(collisions(args(layout, rect(WIDTH + GAP + 10, 300, 224, 90)))[0]?.id).toBe(columnDragId('c1'));
    // In the gap between the first two, nearer the first.
    expect(columnOf(collisions(args(layout, rect(WIDTH - 110, 70, 224, 90))))).toBe('c0');
    // Beyond the last column.
    expect(columnOf(collisions(args(layout, rect(5 * WIDTH, 70, 224, 90))))).toBe('c2');
  });

  it('chooses the card of that column nearest the dragged card’s middle', () => {
    const layout: Layout = { columns: [{ heights: [80, 80, 80], top: 0 }] };
    // Cards at 0–80, 88–168 and 176–256: a dragged middle at 140 is nearest the second.
    expect(collisions(args(layout, rect(8, 100, 224, 80)))[0]?.id).toBe(cardDragId('c0-1'));
  });

  it('lets a zone win when the pointer is inside it', () => {
    const layout: Layout = { columns: [{ heights: [80], top: 0 }] };
    const zone = rect(0, 900, 400, 80);
    expect(collisions(args(layout, rect(60, 890, 224, 60), [zone]))[0]?.id).toBe(zoneDragId('z0'));
    expect(collisions(args(layout, rect(60, 0, 224, 60), [zone]))[0]?.id).toBe(cardDragId('c0-0'));
  });
});
