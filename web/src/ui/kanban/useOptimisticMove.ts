import { useCallback, useLayoutEffect, useMemo, useRef, useState } from 'react';

import { move, type BoardCard, type BoardColumn, type MoveIntent } from './move';

/** A move shown before the server has answered, or answered but not yet in the board given. */
interface Shown {
  readonly key: number;
  readonly intent: MoveIntent;
  /** Whether the server has accepted it. */
  readonly accepted: boolean;
  /** The board's version when the server accepted it; once another arrives, that one carries the move. */
  readonly acceptedOn?: unknown;
}

export interface OptimisticMoveOptions {
  /**
   * The version of the server's data the board was built from (e.g. a query's `dataUpdatedAt`). An
   * accepted move is laid over the board until this changes. Without it, the version is where the
   * board's cards are (each column's id and its cards' ids, in order), so a board rebuilt from the
   * same data (a new array, new summaries or footers) keeps the move.
   *
   * Screens over server data pass it. Without it the hook cannot tell a refetch from a rebuild: when
   * the refetch after an accepted move shows the cards exactly where they were before it (a teammate
   * moved the card back, the server undid the move, a stale cached answer), the move stays laid over
   * the board, showing the card where the server no longer has it, until some card's place changes.
   */
  readonly version?: unknown;
}

export interface OptimisticMove<K> {
  /** The board as given, with the moves not yet in it applied in the order they were made. */
  readonly board: readonly K[];
  /**
   * Shows the move at once and sends it. When the send fails, the card goes back (other moves stay)
   * and the promise rejects with the send's error, so the board can say so; the caller's own handling
   * of the failure (a toast, a refresh on a conflict) belongs in `send`.
   */
  readonly move: (intent: MoveIntent) => Promise<void>;
  /** Whether a move is still waiting for the server. */
  readonly pending: boolean;
}

/** Where a board's cards are: its columns' ids and their cards' ids, in order. */
function placement(board: readonly BoardColumn[]): string {
  return JSON.stringify(board.map((column) => [column.id, column.cards.map((card) => card.id)]));
}

/**
 * Moves on a board, shown before the server confirms them (docs/proposals/design-system.md §3.2): the
 * board stays the caller's (the server's answer), and each move is laid over it until the server has
 * accepted it and a newer version of the board has arrived, or taken away when the server refuses it.
 * The board's identity does not matter: a version (`options.version`, or else where its cards are)
 * says when the server's data has changed.
 */
export function useOptimisticMove<C extends BoardCard, K extends BoardColumn<C>>(
  board: readonly K[],
  send: (intent: MoveIntent) => Promise<unknown>,
  options: OptimisticMoveOptions = {},
): OptimisticMove<K> {
  const [shown, setShown] = useState<readonly Shown[]>([]);
  const nextKey = useRef(0);
  const given = options.version;
  const version = useMemo(() => (given === undefined ? placement(board) : given), [board, given]);
  const latest = useRef<{ version: unknown; send: typeof send }>({ version, send });
  useLayoutEffect(() => {
    latest.current = { version, send };
  });

  const moveCard = useCallback(async (intent: MoveIntent) => {
    const key = nextKey.current++;
    setShown((all) => [...all, { key, intent, accepted: false }]);
    try {
      await latest.current.send(intent);
    } catch (error) {
      setShown((all) => all.filter((one) => one.key !== key));
      throw error;
    }
    const acceptedOn = latest.current.version;
    // Accepted: shown until a version other than the current one arrives; moves accepted on an older
    // version are in the current one already.
    setShown((all) =>
      all
        .filter((one) => !one.accepted || one.acceptedOn === acceptedOn)
        .map((one) => (one.key === key ? { ...one, accepted: true, acceptedOn } : one)),
    );
  }, []);

  const visible = useMemo(
    () =>
      shown
        .filter((one) => !one.accepted || one.acceptedOn === version)
        .reduce((current, one) => move<C, K>(current, one.intent), board),
    [board, version, shown],
  );

  return {
    board: visible,
    move: moveCard,
    pending: shown.some((one) => !one.accepted),
  };
}
