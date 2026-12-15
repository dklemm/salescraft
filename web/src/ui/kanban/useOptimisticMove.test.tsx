// useOptimisticMove (docs/proposals/design-system.md §3.2): a move shows at once, stays until the board
// that carries it arrives, and goes back, alone, when the server refuses it.
import { act, renderHook } from '@testing-library/react';

import type { BoardColumn, MoveIntent } from './move';
import { useOptimisticMove } from './useOptimisticMove';

interface Deferred {
  promise: Promise<unknown>;
  resolve: () => void;
  reject: (error: Error) => void;
}

function deferred(): Deferred {
  let resolve: () => void = () => undefined;
  let reject: (error: Error) => void = () => undefined;
  const promise = new Promise<unknown>((res, rej) => {
    resolve = () => {
      res(undefined);
    };
    reject = rej;
  });
  return { promise, resolve, reject };
}

const board: readonly BoardColumn[] = [
  { id: 'lead', cards: [{ id: 'a' }, { id: 'b' }] },
  { id: 'won', cards: [{ id: 'c' }] },
];

const ids = (cols: readonly BoardColumn[]) => cols.map((col) => col.cards.map((card) => card.id));

/** The hook over a board the test changes, with a send that answers when the test says. */
function setup() {
  const sends: { intent: MoveIntent; answer: Deferred }[] = [];
  const send = vi.fn((intent: MoveIntent) => {
    const answer = deferred();
    sends.push({ intent, answer });
    return answer.promise;
  });
  const hook = renderHook(({ current }) => useOptimisticMove(current, send), {
    initialProps: { current: board },
  });
  return { hook, send, sends };
}

describe('useOptimisticMove', () => {
  it('shows the move at once, while it is sent, and keeps it once the server accepts it', async () => {
    const { hook, send, sends } = setup();
    expect(hook.result.current.board).toBe(board);
    expect(hook.result.current.pending).toBe(false);

    let moved: Promise<void> | undefined;
    act(() => {
      moved = hook.result.current.move({ cardId: 'a', toColumn: 'won', index: 1 });
    });
    expect(send).toHaveBeenCalledWith({ cardId: 'a', toColumn: 'won', index: 1 });
    expect(ids(hook.result.current.board)).toEqual([['b'], ['c', 'a']]);
    expect(hook.result.current.pending).toBe(true);

    await act(async () => {
      sends[0]?.answer.resolve();
      await moved;
    });
    expect(ids(hook.result.current.board)).toEqual([['b'], ['c', 'a']]);
    expect(hook.result.current.pending).toBe(false);
  });

  it('gives way to the next board once the server has accepted the move', async () => {
    const { hook, sends } = setup();
    await act(async () => {
      const moved = hook.result.current.move({ cardId: 'a', toColumn: 'won', index: 0 });
      sends[0]?.answer.resolve();
      await moved;
    });
    // The server's board puts the card elsewhere (someone else moved it meanwhile): it is the truth.
    const fresh: readonly BoardColumn[] = [
      { id: 'lead', cards: [{ id: 'b' }, { id: 'a' }] },
      { id: 'won', cards: [{ id: 'c' }] },
    ];
    hook.rerender({ current: fresh });
    expect(hook.result.current.board).toBe(fresh);
  });

  it('puts the card back and rejects with the error when the server refuses the move', async () => {
    const { hook, sends } = setup();
    let moved: Promise<void> | undefined;
    act(() => {
      moved = hook.result.current.move({ cardId: 'c', toColumn: 'lead', index: 0 });
    });
    expect(ids(hook.result.current.board)).toEqual([['c', 'a', 'b'], []]);

    const conflict = new Error('version_conflict');
    await act(async () => {
      sends[0]?.answer.reject(conflict);
      await expect(moved).rejects.toBe(conflict);
    });
    expect(hook.result.current.board).toBe(board);
    expect(hook.result.current.pending).toBe(false);
  });

  it('takes back only the refused move; the others stay', async () => {
    const { hook, sends } = setup();
    let first: Promise<void> | undefined;
    let second: Promise<void> | undefined;
    act(() => {
      first = hook.result.current.move({ cardId: 'a', toColumn: 'won', index: 0 });
      second = hook.result.current.move({ cardId: 'b', toColumn: 'won', index: 2 });
    });
    expect(ids(hook.result.current.board)).toEqual([[], ['a', 'c', 'b']]);

    await act(async () => {
      sends[0]?.answer.reject(new Error('refused'));
      await expect(first).rejects.toThrow('refused');
    });
    expect(ids(hook.result.current.board)).toEqual([['a'], ['c', 'b']]);
    expect(hook.result.current.pending).toBe(true);

    await act(async () => {
      sends[1]?.answer.resolve();
      await second;
    });
    expect(ids(hook.result.current.board)).toEqual([['a'], ['c', 'b']]);
    expect(hook.result.current.pending).toBe(false);
  });

  it('keeps a move still in flight on top of a board that arrives meanwhile', async () => {
    const { hook, sends } = setup();
    let moved: Promise<void> | undefined;
    act(() => {
      moved = hook.result.current.move({ cardId: 'a', toColumn: 'won', index: 0 });
    });
    // A refresh lands before the server has answered the move: a new card has joined.
    const refreshed: readonly BoardColumn[] = [
      { id: 'lead', cards: [{ id: 'd' }, { id: 'a' }, { id: 'b' }] },
      { id: 'won', cards: [{ id: 'c' }] },
    ];
    hook.rerender({ current: refreshed });
    expect(ids(hook.result.current.board)).toEqual([
      ['d', 'b'],
      ['a', 'c'],
    ]);

    await act(async () => {
      sends[0]?.answer.resolve();
      await moved;
    });
    // Accepted on the refreshed board, so still shown over it until the next one arrives.
    expect(ids(hook.result.current.board)).toEqual([
      ['d', 'b'],
      ['a', 'c'],
    ]);
    const next: readonly BoardColumn[] = [
      { id: 'lead', cards: [{ id: 'd' }, { id: 'b' }] },
      { id: 'won', cards: [{ id: 'a' }, { id: 'c' }] },
    ];
    hook.rerender({ current: next });
    expect(hook.result.current.board).toBe(next);
  });

  it('keeps an accepted move over a board rebuilt from the same data', async () => {
    const { hook, sends } = setup();
    await act(async () => {
      const moved = hook.result.current.move({ cardId: 'a', toColumn: 'won', index: 1 });
      sends[0]?.answer.resolve();
      await moved;
    });
    // The caller builds its columns afresh on every render (new arrays, new summaries): not newer.
    const rebuilt: readonly BoardColumn[] = board.map((col) => ({
      ...col,
      cards: col.cards.map((one) => ({ ...one })),
    }));
    hook.rerender({ current: rebuilt });
    expect(ids(hook.result.current.board)).toEqual([['b'], ['c', 'a']]);
  });

  it('keeps an accepted move until the version given changes, whatever the board shows meanwhile', async () => {
    const send = vi.fn(() => Promise.resolve());
    const hook = renderHook(({ current, version }) => useOptimisticMove(current, send, { version }), {
      initialProps: { current: board, version: 1 },
    });
    await act(async () => {
      await hook.result.current.move({ cardId: 'a', toColumn: 'won', index: 1 });
    });
    // "Show more" on another column: more cards shown, the same server data.
    const more: readonly BoardColumn[] = [
      board[0] ?? { id: 'lead', cards: [] },
      {
        id: 'won',
        cards: [{ id: 'c' }, { id: 'e' }],
      },
    ];
    hook.rerender({ current: more, version: 1 });
    expect(ids(hook.result.current.board)).toEqual([['b'], ['c', 'a', 'e']]);

    const next: readonly BoardColumn[] = [
      { id: 'lead', cards: [{ id: 'b' }] },
      { id: 'won', cards: [{ id: 'c' }, { id: 'a' }, { id: 'e' }] },
    ];
    hook.rerender({ current: next, version: 2 });
    expect(hook.result.current.board).toBe(next);
  });

  it('drops an accepted move once a newer version arrives, even one with the cards where they were', async () => {
    const send = vi.fn(() => Promise.resolve());
    const hook = renderHook(({ current, version }) => useOptimisticMove(current, send, { version }), {
      initialProps: { current: board, version: 1 },
    });
    await act(async () => {
      await hook.result.current.move({ cardId: 'a', toColumn: 'won', index: 1 });
    });
    expect(ids(hook.result.current.board)).toEqual([['b'], ['c', 'a']]);
    // The refetch says the card is back in Lead (a teammate moved it back): the server's board is shown.
    const back = board.map((col) => ({ ...col, cards: [...col.cards] }));
    hook.rerender({ current: back, version: 2 });
    expect(hook.result.current.board).toBe(back);
  });

  it('sends with the latest send function, through a move that stays the same', async () => {
    const first = vi.fn(() => Promise.resolve());
    const latest = vi.fn(() => Promise.resolve());
    const hook = renderHook(({ send }) => useOptimisticMove(board, send), { initialProps: { send: first } });
    const move = hook.result.current.move;
    hook.rerender({ send: latest });
    expect(hook.result.current.move).toBe(move);
    await act(async () => {
      await move({ cardId: 'a', toColumn: 'won', index: 0 });
    });
    expect(first).not.toHaveBeenCalled();
    expect(latest).toHaveBeenCalledTimes(1);
  });
});
