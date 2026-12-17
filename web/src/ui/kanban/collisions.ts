// What a dragged card on the kanban board is over (docs/SPEC.md "Kanban board"): dnd-kit's collision
// detection for the board, and how the board's dnd-kit ids name cards, columns and drop zones.
import { closestCenter, pointerWithin, type CollisionDetection, type UniqueIdentifier } from '@dnd-kit/core';
import { hasSortableData } from '@dnd-kit/sortable';

export const zoneDragId = (zoneId: string) => `zone:${zoneId}`;

/** What a dnd-kit id names: a card, a column's list or a drop zone. */
export function target(
  id: UniqueIdentifier | undefined,
): { card: string } | { column: string } | { zone: string } | undefined {
  const value = String(id ?? '');
  const colon = value.indexOf(':');
  const kind = value.slice(0, colon);
  const rest = value.slice(colon + 1);
  if (kind === 'card') return { card: rest };
  if (kind === 'column') return { column: rest };
  if (kind === 'zone') return { zone: rest };
  return undefined;
}

export const isZone = (id: UniqueIdentifier) => String(id).startsWith('zone:');

/**
 * Zones win when the pointer is inside one. Otherwise the column is the one under the dragged card's
 * middle, by its left and right edges alone (the nearest when it is between two), and the target the
 * card of that column nearest the dragged card's middle, or the column itself when it has none.
 *
 * Choosing the column by the horizontal position alone is what keeps a drag across columns still:
 * moving the card into a column shifts the cards of both columns up or down, never the columns
 * sideways. The earlier rule (dnd-kit's closestCorners over every card and column) could then find a
 * card of the column the card had just left nearest, move it back, and so on at every render, until
 * React stopped it ("Maximum update depth exceeded", React error #185, on the deals board).
 */
export const collisions: CollisionDetection = (args) => {
  const zones = pointerWithin({
    ...args,
    droppableContainers: args.droppableContainers.filter((container) => isZone(container.id)),
  });
  if (zones.length > 0) return zones;
  const middle = args.collisionRect.left + args.collisionRect.width / 2;
  let column: { id: UniqueIdentifier; name: string } | undefined;
  let distance = Infinity;
  for (const container of args.droppableContainers) {
    const place = target(container.id);
    const rect = args.droppableRects.get(container.id);
    if (!place || !('column' in place) || !rect) continue;
    const away = Math.max(rect.left - middle, middle - rect.right, 0);
    if (away < distance) {
      distance = away;
      column = { id: container.id, name: place.column };
    }
  }
  if (!column) return [];
  const name = column.name;
  const cards = args.droppableContainers.filter(
    (container) => hasSortableData(container) && container.data.current.sortable.containerId === name,
  );
  const nearest = closestCenter({ ...args, droppableContainers: cards });
  return nearest.length > 0 ? nearest : [{ id: column.id }];
};
