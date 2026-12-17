// The kanban board's model and its placement logic (docs/proposals/design-system.md §3.2): pure
// functions over columns of cards, shared by pointer drags, keyboard moves, the "Move to…" menu and
// useOptimisticMove, so every way of moving a card places it by the same rule.

/** What the board needs of a card: an id unique on the board. */
export interface BoardCard {
  readonly id: string;
}

/** A column of cards, in their order. */
export interface BoardColumn<C extends BoardCard = BoardCard> {
  readonly id: string;
  readonly cards: readonly C[];
}

/**
 * Where a card should go: the column, and its index there once it has left where it was (0 is the
 * top). An index beyond the column is clamped to its end, and one below 0 to its top.
 */
export interface MoveIntent {
  readonly cardId: string;
  readonly toColumn: string;
  readonly index: number;
}

/** Where a card is: its column (by position on the board and by id) and its index there. */
export interface CardPlace {
  readonly column: number;
  readonly columnId: string;
  readonly index: number;
  /** How many cards the column holds, this one included. */
  readonly size: number;
}

/** The card's place on the board, or undefined when it is not on it. */
export function locate(board: readonly BoardColumn[], cardId: string): CardPlace | undefined {
  for (const [column, col] of board.entries()) {
    const index = col.cards.findIndex((card) => card.id === cardId);
    if (index >= 0) return { column, columnId: col.id, index, size: col.cards.length };
  }
  return undefined;
}

/** The intent that leaves a card where it is. */
export function stay(place: CardPlace, cardId: string): MoveIntent {
  return { cardId, toColumn: place.columnId, index: place.index };
}

function clamp(index: number, max: number): number {
  if (!Number.isFinite(index)) return index === Infinity ? max : 0;
  return Math.min(Math.max(Math.trunc(index), 0), max);
}

/**
 * The board with the card moved as the intent says. Every other card keeps its column and its order;
 * columns the move does not touch are the same objects. A card or column not on the board, or a move
 * to where the card already is, gives back the board itself.
 */
export function move<C extends BoardCard, K extends BoardColumn<C>>(
  board: readonly K[],
  intent: MoveIntent,
): readonly K[] {
  const from = locate(board, intent.cardId);
  const to = board.findIndex((col) => col.id === intent.toColumn);
  if (!from) return board;
  const source = board[from.column];
  const target = board[to];
  const card = source?.cards[from.index];
  if (!source || !target || !card) return board;

  const remaining = source.cards.filter((_, i) => i !== from.index);
  const into = to === from.column ? remaining : target.cards;
  const index = clamp(intent.index, into.length);
  if (to === from.column && index === from.index) return board;

  const placed = [...into.slice(0, index), card, ...into.slice(index)];
  // A column with new cards: its other fields (title, totals) stay as they were.
  const withCards = (col: K, cards: readonly C[]) => ({ ...col, cards }) as K;
  return board.map((col, i) => {
    if (i === to) return withCards(col, placed);
    if (i === from.column) return withCards(col, remaining);
    return col;
  });
}

/** A keyboard step of a picked-up card. */
export type Step = 'up' | 'down' | 'left' | 'right';

/**
 * Where one keyboard step takes a card: up and down within its column (stopping at either end), left
 * and right to the next column at the same height, or its end when that column is shorter (stopping at
 * the first and last column). Computed from the board's model, never from where things are drawn.
 */
export function step(board: readonly BoardColumn[], cardId: string, direction: Step): MoveIntent | undefined {
  const at = locate(board, cardId);
  if (!at) return undefined;
  switch (direction) {
    case 'up':
      return { cardId, toColumn: at.columnId, index: Math.max(at.index - 1, 0) };
    case 'down':
      return { cardId, toColumn: at.columnId, index: Math.min(at.index + 1, at.size - 1) };
    case 'left':
    case 'right': {
      const column = clamp(at.column + (direction === 'left' ? -1 : 1), board.length - 1);
      const target = board[column];
      if (!target || column === at.column) return stay(at, cardId);
      return { cardId, toColumn: target.id, index: Math.min(at.index, target.cards.length) };
    }
  }
}

/**
 * Where a dragged card goes when it is over another card or a column: before the other card when the
 * dragged card's middle is in that card's top half, after it when in its bottom half (`below`); over
 * itself, where it is; over a column, that column's end.
 *
 * Placing by the half is what keeps a drag still: the card that is passed moves away from the dragged
 * card's middle, never back under it, so the next reading of the pointer asks for the same place. The
 * earlier rule ("into the other card's place") flipped between the places above and below a card taller
 * than the dragged one at every render, until React stopped it ("Maximum update depth exceeded").
 */
export function dropTarget(
  board: readonly BoardColumn[],
  cardId: string,
  over: { readonly card: string; readonly below: boolean } | { readonly column: string },
): MoveIntent | undefined {
  const from = locate(board, cardId);
  if (!from) return undefined;
  if ('card' in over) {
    if (over.card === cardId) return stay(from, cardId);
    const at = locate(board, over.card);
    if (!at) return undefined;
    // The other card's index once the dragged one has left the column.
    const index = at.columnId === from.columnId && from.index < at.index ? at.index - 1 : at.index;
    return { cardId, toColumn: at.columnId, index: index + (over.below ? 1 : 0) };
  }
  const column = board.find((col) => col.id === over.column);
  if (!column) return undefined;
  const others = column.cards.filter((card) => card.id !== cardId).length;
  return { cardId, toColumn: column.id, index: others };
}

/** Whether two intents put the card in the same place. */
export function samePlace(a: MoveIntent, b: MoveIntent): boolean {
  return a.cardId === b.cardId && a.toColumn === b.toColumn && a.index === b.index;
}
