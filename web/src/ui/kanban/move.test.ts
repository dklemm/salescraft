// The kanban placement rule (docs/proposals/design-system.md §3.2 and §5): move() conserves the cards,
// keeps every other card's relative order, puts the card at the requested index (clamped) and is the
// identity for a no-op; keyboard steps and drop targets are computed from the model.
import fc from 'fast-check';

import { dropTarget, locate, move, samePlace, stay, step, type BoardColumn, type MoveIntent } from './move';

interface Column extends BoardColumn {
  readonly title: string;
}

/** Boards of up to five columns, each with up to six cards, every id unique. */
const boards = fc.array(fc.nat({ max: 6 }), { maxLength: 5 }).map((sizes): readonly Column[] => {
  let next = 0;
  return sizes.map((size, c) => ({
    id: `col-${c.toString()}`,
    title: `Column ${c.toString()}`,
    cards: Array.from({ length: size }, () => ({ id: `card-${(next++).toString()}` })),
  }));
});

const cardIds = (board: readonly BoardColumn[]) => board.flatMap((col) => col.cards.map((card) => card.id));

/** A board with at least one card, and an intent for one of its cards. */
const withIntent = boards
  .filter((board) => cardIds(board).length > 0)
  .chain((board) =>
    fc.record({
      board: fc.constant(board),
      cardId: fc.constantFrom(...cardIds(board)),
      toColumn: fc.constantFrom(...board.map((col) => col.id)),
      index: fc.oneof(
        fc.integer({ min: -3, max: 10 }),
        fc.constantFrom(Number.NaN, Infinity, -Infinity, 1.5),
      ),
    }),
  );

function intentOf({ cardId, toColumn, index }: MoveIntent): MoveIntent {
  return { cardId, toColumn, index };
}

describe('move', () => {
  it('keeps every card and every column, in the columns’ order', () => {
    fc.assert(
      fc.property(withIntent, ({ board, ...intent }) => {
        const after = move(board, intentOf(intent));
        expect(after.map((col) => col.id)).toEqual(board.map((col) => col.id));
        expect(cardIds(after).sort()).toEqual(cardIds(board).sort());
        expect(after.map((col) => col.title)).toEqual(board.map((col) => col.title));
      }),
    );
  });

  it('keeps the relative order of every other card', () => {
    fc.assert(
      fc.property(withIntent, ({ board, ...intent }) => {
        const after = move(board, intentOf(intent));
        const others = (cols: readonly BoardColumn[]) =>
          cols.map((col) => col.cards.map((card) => card.id).filter((id) => id !== intent.cardId));
        expect(others(after)).toEqual(others(board));
      }),
    );
  });

  it('puts the card in the column asked for, at the index asked for, clamped', () => {
    fc.assert(
      fc.property(withIntent, ({ board, ...intent }) => {
        const after = move(board, intentOf(intent));
        const at = locate(after, intent.cardId);
        expect(at?.columnId).toBe(intent.toColumn);
        const last = (at?.size ?? 0) - 1;
        const want = Number.isNaN(intent.index) ? 0 : Math.min(Math.max(Math.trunc(intent.index), 0), last);
        expect(at?.index).toBe(want);
      }),
    );
  });

  it('gives back the board itself for a no-op, and leaves untouched columns as they were', () => {
    fc.assert(
      fc.property(withIntent, ({ board, ...intent }) => {
        const from = locate(board, intent.cardId);
        if (!from) throw new Error('the card is on the board');
        expect(move(board, stay(from, intent.cardId))).toBe(board);
        const after = move(board, intentOf(intent));
        for (const [i, col] of board.entries()) {
          if (col.id !== intent.toColumn && col.id !== from.columnId) expect(after[i]).toBe(col);
        }
      }),
    );
  });

  it('ignores a card or column that is not on the board', () => {
    fc.assert(
      fc.property(withIntent, ({ board, ...intent }) => {
        expect(move(board, { ...intent, cardId: 'missing' })).toBe(board);
        expect(move(board, { ...intent, toColumn: 'missing' })).toBe(board);
      }),
    );
  });

  it('moves within a column and across columns', () => {
    const board: readonly Column[] = [
      { id: 'lead', title: 'Lead', cards: [{ id: 'a' }, { id: 'b' }, { id: 'c' }] },
      { id: 'won', title: 'Won', cards: [{ id: 'd' }] },
    ];
    const ids = (cols: readonly BoardColumn[]) => cols.map((col) => col.cards.map((card) => card.id));
    expect(ids(move(board, { cardId: 'a', toColumn: 'lead', index: 2 }))).toEqual([['b', 'c', 'a'], ['d']]);
    expect(ids(move(board, { cardId: 'c', toColumn: 'won', index: 0 }))).toEqual([
      ['a', 'b'],
      ['c', 'd'],
    ]);
    expect(ids(move(board, { cardId: 'b', toColumn: 'won', index: 99 }))).toEqual([
      ['a', 'c'],
      ['d', 'b'],
    ]);
  });
});

describe('step', () => {
  const steps = withIntent.chain((value) =>
    fc.record({
      value: fc.constant(value),
      direction: fc.constantFrom('up', 'down', 'left', 'right' as const),
    }),
  );

  it('moves at most one place in the column, or to the next column, never off the board', () => {
    fc.assert(
      fc.property(steps, ({ value: { board, cardId }, direction }) => {
        const from = locate(board, cardId);
        const intent = step(board, cardId, direction);
        if (!from || !intent) throw new Error('the card is on the board');
        const to = locate(move(board, intent), cardId);
        if (!to) throw new Error('the card stays on the board');
        if (direction === 'up' || direction === 'down') {
          expect(to.column).toBe(from.column);
          expect(to.index - from.index).toBe(
            direction === 'up' ? 0 - Math.min(from.index, 1) : Math.min(from.size - 1 - from.index, 1),
          );
        } else {
          const want = Math.min(Math.max(from.column + (direction === 'left' ? -1 : 1), 0), board.length - 1);
          expect(to.column).toBe(want);
          if (want !== from.column) expect(to.index).toBe(Math.min(from.index, to.size - 1));
          else expect(to.index).toBe(from.index);
        }
      }),
    );
  });

  it('knows nothing of a card not on the board', () => {
    expect(step([{ id: 'lead', cards: [] }], 'missing', 'up')).toBeUndefined();
  });
});

describe('dropTarget', () => {
  it('over a card in its own column, lands where that card was (as dragging through the list)', () => {
    fc.assert(
      fc.property(
        withIntent.filter(({ board, cardId }) => (locate(board, cardId)?.size ?? 0) > 1),
        fc.nat(),
        ({ board, cardId }, pick) => {
          const from = locate(board, cardId);
          const column = from && board[from.column];
          if (!from || !column) throw new Error('the card is on the board');
          const over = column.cards[pick % column.cards.length];
          if (!over) throw new Error('the column has cards');
          const at = locate(board, over.id);
          const intent = dropTarget(board, cardId, { card: over.id });
          if (!intent || !at) throw new Error('both cards are on the board');
          expect(locate(move(board, intent), cardId)).toEqual(at);
        },
      ),
    );
  });

  it('over a card in another column, takes its place, the other card below; over a column, its end', () => {
    const board: readonly BoardColumn[] = [
      { id: 'lead', cards: [{ id: 'a' }, { id: 'b' }] },
      { id: 'won', cards: [{ id: 'c' }, { id: 'd' }] },
      { id: 'lost', cards: [] },
    ];
    expect(dropTarget(board, 'a', { card: 'd' })).toEqual({ cardId: 'a', toColumn: 'won', index: 1 });
    expect(dropTarget(board, 'a', { column: 'won' })).toEqual({ cardId: 'a', toColumn: 'won', index: 2 });
    expect(dropTarget(board, 'a', { column: 'lead' })).toEqual({ cardId: 'a', toColumn: 'lead', index: 1 });
    expect(dropTarget(board, 'a', { column: 'lost' })).toEqual({ cardId: 'a', toColumn: 'lost', index: 0 });
    expect(dropTarget(board, 'a', { column: 'gone' })).toBeUndefined();
    expect(dropTarget(board, 'a', { card: 'gone' })).toBeUndefined();
    expect(dropTarget(board, 'gone', { card: 'a' })).toBeUndefined();
  });
});

describe('samePlace', () => {
  it('compares card, column and index', () => {
    const a: MoveIntent = { cardId: 'a', toColumn: 'lead', index: 0 };
    expect(samePlace(a, { ...a })).toBe(true);
    expect(samePlace(a, { ...a, index: 1 })).toBe(false);
    expect(samePlace(a, { ...a, toColumn: 'won' })).toBe(false);
    expect(samePlace(a, { ...a, cardId: 'b' })).toBe(false);
  });
});
