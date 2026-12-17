// The kanban board (docs/proposals/design-system.md §3.2 and §5): columns named by their headings with
// the caller's totals; cards picked up and moved by keyboard through the model, each step announced;
// every move also in each card's menu (WCAG 2.5.7); pointer drags through dnd-kit; and moves the
// server refuses put back and announced.
import { act, fireEvent, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { renderUi } from '../base/testing';
import { MenuItem } from '../overlay';
import { Board, type BoardProps, type KanbanColumn } from './Board';
import type { MoveIntent } from './move';
import { useOptimisticMove } from './useOptimisticMove';

interface Deal {
  id: string;
  title: string;
}

const columns: readonly KanbanColumn<Deal>[] = [
  {
    id: 'lead',
    title: 'Lead',
    summary: '2 deals · $3,000',
    footer: <button type="button">Show more</button>,
    cards: [
      { id: 'a', title: 'Acme' },
      { id: 'b', title: 'Globex' },
    ],
  },
  { id: 'won', title: 'Proposal', cards: [{ id: 'c', title: 'Initech' }] },
  { id: 'lost', title: 'Negotiation', cards: [] },
];

type Send = (intent: MoveIntent) => Promise<unknown>;

/** The board as a screen uses it: over useOptimisticMove, which sends each move. */
function Pipeline({ send, ...props }: { send: Send } & Partial<BoardProps<Deal>>) {
  const { board, move } = useOptimisticMove(columns, send);
  return (
    <Board
      label="Sales pipeline"
      columns={board}
      cardLabel={(deal) => deal.title}
      renderCard={(deal) => <strong>{deal.title}</strong>}
      onMove={move}
      {...props}
    />
  );
}

function setup(props: Partial<BoardProps<Deal>> = {}, locale?: Parameters<typeof renderUi>[1]) {
  const send = vi.fn<Send>(() => Promise.resolve());
  const user = userEvent.setup();
  renderUi(<Pipeline send={send} {...props} />, locale);
  return { send, user };
}

const column = (name: string) => screen.getByRole('region', { name });
const cardsIn = (name: string) =>
  within(column(name))
    .queryAllByRole('button', { name: (_, element) => element.getAttribute('aria-roledescription') !== null })
    .map((card) => card.textContent);
const card = (name: string) => screen.getByRole('button', { name });
const announced = () => within(screen.getByRole('region', { name: 'Sales pipeline' })).getByRole('status');

describe('Board', () => {
  it('shows named columns with their summary and footer, and cards that say how to move them', () => {
    setup();
    const board = screen.getByRole('region', { name: 'Sales pipeline' });
    expect(
      within(board)
        .getAllByRole('heading', { level: 2 })
        .map((h) => h.textContent),
    ).toEqual(['Lead', 'Proposal', 'Negotiation']);
    expect(within(column('Lead')).getByText('2 deals · $3,000')).toBeInTheDocument();
    expect(within(column('Lead')).getByRole('button', { name: 'Show more' })).toBeInTheDocument();
    expect(cardsIn('Lead')).toEqual(['Acme', 'Globex']);
    expect(cardsIn('Negotiation')).toEqual([]);

    const acme = card('Acme');
    expect(acme).toHaveAttribute('aria-roledescription', 'movable card');
    expect(acme).toHaveAttribute('aria-pressed', 'false');
    expect(acme).toHaveAccessibleDescription(/press Space or Enter to pick it up/);
    expect(screen.getByRole('button', { name: 'Actions for Acme' })).toHaveAttribute('aria-haspopup', 'menu');
  });

  it('moves a card by keyboard: Space picks it up, arrows move it through the board, Space drops it', async () => {
    const { send, user } = setup();
    await user.tab();
    expect(card('Acme')).toHaveFocus();

    await user.keyboard(' ');
    expect(card('Acme')).toHaveAttribute('aria-pressed', 'true');
    expect(announced()).toHaveTextContent('Picked up Acme. Lead, position 1 of 2.');

    await user.keyboard('{ArrowRight}');
    expect(cardsIn('Proposal')).toEqual(['Acme', 'Initech']);
    expect(card('Acme')).toHaveFocus();
    expect(announced()).toHaveTextContent('Proposal, position 1 of 2.');

    await user.keyboard('{ArrowDown}');
    expect(cardsIn('Proposal')).toEqual(['Initech', 'Acme']);
    expect(announced()).toHaveTextContent('Proposal, position 2 of 2.');

    await user.keyboard('{ArrowDown}');
    expect(announced()).toHaveTextContent('Proposal, position 2 of 2.');

    await user.keyboard('{ArrowRight}');
    expect(cardsIn('Negotiation')).toEqual(['Acme']);
    await user.keyboard('{ArrowRight}');
    expect(cardsIn('Negotiation')).toEqual(['Acme']);
    await user.keyboard('{ArrowLeft}');
    expect(cardsIn('Proposal')).toEqual(['Acme', 'Initech']);
    await user.keyboard('{ArrowDown}');
    expect(cardsIn('Proposal')).toEqual(['Initech', 'Acme']);
    expect(send).not.toHaveBeenCalled();

    await user.keyboard(' ');
    expect(send).toHaveBeenCalledExactlyOnceWith({ cardId: 'a', toColumn: 'won', index: 1 });
    expect(announced()).toHaveTextContent('Dropped Acme. Proposal, position 2 of 2.');
    expect(cardsIn('Lead')).toEqual(['Globex']);
    expect(cardsIn('Proposal')).toEqual(['Initech', 'Acme']);
    expect(card('Acme')).toHaveAttribute('aria-pressed', 'false');
    expect(card('Acme')).toHaveFocus();
  });

  it('picks up and drops with Enter too; a drop where it started sends nothing', async () => {
    const { send, user } = setup();
    card('Globex').focus();
    await user.keyboard('{Enter}');
    expect(card('Globex')).toHaveAttribute('aria-pressed', 'true');
    await user.keyboard('{ArrowUp}{Enter}');
    expect(send).toHaveBeenCalledExactlyOnceWith({ cardId: 'b', toColumn: 'lead', index: 0 });
    expect(cardsIn('Lead')).toEqual(['Globex', 'Acme']);

    await user.keyboard('{Enter}{Enter}');
    expect(send).toHaveBeenCalledTimes(1);
    expect(announced()).toHaveTextContent('Dropped Globex. Lead, position 1 of 2.');
  });

  it('puts the card back with Escape, keeping the focus on it, and sends nothing', async () => {
    const { send, user } = setup();
    card('Initech').focus();
    await user.keyboard(' {ArrowLeft}{ArrowDown}');
    expect(cardsIn('Lead')).toEqual(['Acme', 'Initech', 'Globex']);
    await user.keyboard('{Escape}');
    expect(cardsIn('Lead')).toEqual(['Acme', 'Globex']);
    expect(cardsIn('Proposal')).toEqual(['Initech']);
    expect(card('Initech')).toHaveFocus();
    expect(announced()).toHaveTextContent('Move canceled. Initech is back in Proposal, position 1 of 1.');
    expect(send).not.toHaveBeenCalled();
  });

  it('puts the card back when the focus leaves with Tab or the pointer presses elsewhere', async () => {
    const { send, user } = setup();
    card('Acme').focus();
    await user.keyboard(' {ArrowRight}');
    await user.tab();
    expect(cardsIn('Lead')).toEqual(['Acme', 'Globex']);
    expect(announced()).toHaveTextContent('Move canceled. Acme is back in Lead, position 1 of 2.');

    card('Acme').focus();
    await user.keyboard(' {ArrowRight}');
    await user.click(screen.getByRole('heading', { name: 'Lead' }));
    expect(cardsIn('Lead')).toEqual(['Acme', 'Globex']);
    expect(card('Acme')).toHaveAttribute('aria-pressed', 'false');

    card('Acme').focus();
    await user.keyboard(' {ArrowRight}');
    act(() => {
      card('Globex').focus();
    });
    expect(cardsIn('Lead')).toEqual(['Acme', 'Globex']);
    expect(send).not.toHaveBeenCalled();
  });

  it('leaves other keys alone, and moves only the card picked up', async () => {
    const { send, user } = setup();
    card('Acme').focus();
    await user.keyboard('{ArrowRight}{ArrowDown}a');
    expect(cardsIn('Lead')).toEqual(['Acme', 'Globex']);
    expect(card('Acme')).toHaveAttribute('aria-pressed', 'false');
    expect(send).not.toHaveBeenCalled();
  });

  it('moves a card from its menu: to the top of another column, or up and down its own', async () => {
    const { send, user } = setup();
    await user.click(screen.getByRole('button', { name: 'Actions for Acme' }));
    const menu = screen.getByRole('menu');
    expect(within(menu).getByText('Move to')).toBeInTheDocument();
    expect(within(menu).getByRole('menuitem', { name: 'Lead' })).toHaveAttribute('aria-disabled', 'true');
    expect(within(menu).getByRole('menuitem', { name: 'Move up' })).toHaveAttribute('aria-disabled', 'true');
    expect(within(menu).queryByRole('menuitem', { name: 'Open' })).toBeNull();

    await user.click(within(menu).getByRole('menuitem', { name: 'Proposal' }));
    expect(send).toHaveBeenCalledExactlyOnceWith({ cardId: 'a', toColumn: 'won', index: 0 });
    expect(cardsIn('Proposal')).toEqual(['Acme', 'Initech']);
    expect(announced()).toHaveTextContent('Dropped Acme. Proposal, position 1 of 2.');
    expect(card('Acme')).toHaveFocus();

    await user.click(screen.getByRole('button', { name: 'Actions for Acme' }));
    await user.click(screen.getByRole('menuitem', { name: 'Move down' }));
    expect(send).toHaveBeenLastCalledWith({ cardId: 'a', toColumn: 'won', index: 1 });
    expect(cardsIn('Proposal')).toEqual(['Initech', 'Acme']);

    await user.click(screen.getByRole('button', { name: 'Actions for Acme' }));
    expect(screen.getByRole('menuitem', { name: 'Move down' })).toHaveAttribute('aria-disabled', 'true');
    await user.click(screen.getByRole('menuitem', { name: 'Move up' }));
    expect(send).toHaveBeenLastCalledWith({ cardId: 'a', toColumn: 'won', index: 0 });
  });

  it('puts the card back and says so when the server refuses the move', async () => {
    const { send, user } = setup();
    send.mockRejectedValueOnce(new Error('version_conflict'));
    card('Acme').focus();
    await user.keyboard(' {ArrowRight} ');
    await act(() => Promise.resolve());
    expect(cardsIn('Lead')).toEqual(['Acme', 'Globex']);
    expect(cardsIn('Proposal')).toEqual(['Initech']);
    expect(announced()).toHaveTextContent("Acme couldn't be moved and is back in Lead.");
    expect(card('Acme')).toHaveFocus();
  });

  it('opens a card with a click or its menu, and adds the caller’s own items to the menu', async () => {
    const onOpen = vi.fn();
    const onWin = vi.fn<(id: string) => void>();
    const { user } = setup({
      onOpen,
      cardActions: (deal) => (
        <MenuItem
          onSelect={() => {
            onWin(deal.id);
          }}
        >
          Mark as won
        </MenuItem>
      ),
    });
    await user.click(card('Globex'));
    expect(onOpen).toHaveBeenCalledExactlyOnceWith({ id: 'b', title: 'Globex' });

    await user.click(screen.getByRole('button', { name: 'Actions for Acme' }));
    const items = within(screen.getByRole('menu')).getAllByRole('menuitem');
    expect(items[0]).toHaveTextContent('Open');
    expect(items.at(-1)).toHaveTextContent('Mark as won');
    await user.click(screen.getByRole('menuitem', { name: 'Mark as won' }));
    expect(onWin).toHaveBeenCalledWith('a');

    await user.click(screen.getByRole('button', { name: 'Actions for Initech' }));
    await user.click(screen.getByRole('menuitem', { name: 'Open' }));
    expect(onOpen).toHaveBeenLastCalledWith({ id: 'c', title: 'Initech' });
  });

  it('speaks the reader’s language', async () => {
    const { user } = setup({}, 'de-CH');
    expect(card('Acme')).toHaveAttribute('aria-roledescription', 'verschiebbare Karte');
    expect(card('Acme')).toHaveAccessibleDescription(/Leertaste/);
    expect(screen.getByRole('button', { name: 'Aktionen für Acme' })).toBeInTheDocument();
    card('Acme').focus();
    await user.keyboard(' {ArrowRight}');
    expect(announced()).toHaveTextContent('Proposal, Position 1 von 2.');
    await user.keyboard('{Escape}');
    expect(announced()).toHaveTextContent(
      'Verschieben abgebrochen. Acme ist wieder in Lead, Position 1 von 2.',
    );
  });
});

describe('Board, dragged with the pointer', () => {
  // jsdom lays nothing out: each column's list and card gets the box a browser would give it, columns
  // 300 px apart, cards 60 px apart, and drop zones in a row below.
  beforeEach(() => {
    vi.spyOn(Element.prototype, 'getBoundingClientRect').mockImplementation(function (this: Element) {
      const box = (left: number, top: number, width: number, height: number) =>
        DOMRect.fromRect({ x: left, y: top, width, height });
      const lists = Array.from(document.querySelectorAll('ul'));
      if (this.tagName === 'UL') return box(lists.indexOf(this as HTMLUListElement) * 300, 100, 280, 400);
      const list = this.parentElement;
      if (this.tagName === 'LI' && list?.tagName === 'UL') {
        const index = Array.from(list.children).indexOf(this);
        return box(lists.indexOf(list as HTMLUListElement) * 300, 100 + index * 60, 280, 50);
      }
      // dnd-kit's drag overlay (it measures the content inside it), placed with inline styles where the
      // card it lifts was.
      const overlay = this.parentElement;
      if (overlay?.style.position === 'fixed') {
        const { left, top, width, height } = overlay.style;
        return box(parseFloat(left), parseFloat(top), parseFloat(width), parseFloat(height));
      }
      const zone = ['Won', 'Lost'].indexOf(this.textContent);
      if (this.tagName === 'DIV' && this.children.length === 0 && zone >= 0)
        return box(zone * 450, 600, 440, 80);
      return box(0, 0, 0, 0);
    });
  });

  const press = (element: Element, x: number, y: number) => {
    fireEvent.mouseDown(element, { button: 0, clientX: x, clientY: y });
  };
  const pointTo = (x: number, y: number) => {
    act(() => {
      fireEvent.mouseMove(document, { clientX: x, clientY: y });
    });
  };
  // The drop settles after the overlay's drop animation, which is asynchronous.
  // A browser follows the release with a click on what was pressed, in the same turn: dnd-kit stops
  // that click for 50 ms after a drag, so it must not wait for the drop to settle.
  const release = async (x: number, y: number, clicked?: Element) => {
    await act(async () => {
      fireEvent.mouseUp(document, { clientX: x, clientY: y });
      if (clicked) fireEvent.click(clicked);
      await Promise.resolve();
    });
  };

  it('moves a card to where it is dropped', async () => {
    const { send } = setup();
    press(card('Acme'), 10, 110);
    pointTo(20, 110);
    expect(announced()).toHaveTextContent('Picked up Acme. Lead, position 1 of 2.');
    pointTo(320, 110);
    expect(cardsIn('Proposal')).toEqual(['Acme', 'Initech']);
    await release(320, 110);
    expect(send).toHaveBeenCalledExactlyOnceWith({ cardId: 'a', toColumn: 'won', index: 0 });
    expect(cardsIn('Proposal')).toEqual(['Acme', 'Initech']);
    expect(announced()).toHaveTextContent('Dropped Acme. Proposal, position 1 of 2.');
  });

  it('reorders a card within its column, below the card it passed', async () => {
    const { send } = setup();
    press(card('Acme'), 10, 110);
    pointTo(20, 110);
    pointTo(20, 200);
    expect(cardsIn('Lead')).toEqual(['Globex', 'Acme']);
    pointTo(20, 205);
    expect(cardsIn('Lead')).toEqual(['Globex', 'Acme']);
    await release(20, 205);
    expect(send).toHaveBeenCalledExactlyOnceWith({ cardId: 'a', toColumn: 'lead', index: 1 });
    expect(cardsIn('Lead')).toEqual(['Globex', 'Acme']);
    expect(announced()).toHaveTextContent('Dropped Acme. Lead, position 2 of 2.');
  });

  // Regression: the column's sortable strategy drew the placeholder at the slot of the card under the
  // pointer while the board's own model kept the card where it was (a middle in the top half of the
  // next card down stays put), so the board showed a place the drop would not land in.
  it('shows the placeholder where the card will land, not displaced by the card it is over', async () => {
    const { send } = setup();
    press(card('Acme'), 10, 110);
    pointTo(10, 115);
    // Acme's middle moves from 125 to 170: over Globex (centre 185), in its top half.
    pointTo(10, 155);
    expect(cardsIn('Lead')).toEqual(['Acme', 'Globex']);
    const placeholder = card('Acme').closest('li');
    expect(placeholder?.style.transform ?? '').not.toMatch(/translate/);
    for (const item of document.querySelectorAll('li')) expect(item.style.transform).not.toMatch(/translate/);
    await release(10, 155);
    expect(send).not.toHaveBeenCalled();
    expect(cardsIn('Lead')).toEqual(['Acme', 'Globex']);
  });

  describe('on touch', () => {
    beforeEach(() => {
      vi.useFakeTimers();
    });
    afterEach(() => {
      vi.useRealTimers();
    });

    const touch = (x: number, y: number) => ({ touches: [{ clientX: x, clientY: y }] });
    const touchStart = (element: Element, x: number, y: number) => {
      fireEvent.touchStart(element, touch(x, y));
    };
    const touchMove = (element: Element, x: number, y: number) => {
      act(() => {
        fireEvent.touchMove(element, touch(x, y));
      });
    };
    const wait = (ms: number) => {
      act(() => {
        vi.advanceTimersByTime(ms);
      });
    };

    it('moves a card after a long press', async () => {
      const send = vi.fn<Send>(() => Promise.resolve());
      renderUi(<Pipeline send={send} />);
      const acme = card('Acme');
      touchStart(acme, 10, 110);
      wait(260);
      expect(announced()).toHaveTextContent('Picked up Acme. Lead, position 1 of 2.');
      touchMove(acme, 320, 110);
      expect(cardsIn('Proposal')).toEqual(['Acme', 'Initech']);
      await act(async () => {
        fireEvent.touchEnd(acme, { changedTouches: [{ clientX: 320, clientY: 110 }] });
        await Promise.resolve();
      });
      expect(send).toHaveBeenCalledExactlyOnceWith({ cardId: 'a', toColumn: 'won', index: 0 });
    });

    it('starts no drag when the finger moves before the long press, so a swipe still scrolls', async () => {
      const send = vi.fn<Send>(() => Promise.resolve());
      renderUi(<Pipeline send={send} />);
      const acme = card('Acme');
      touchStart(acme, 10, 110);
      wait(100);
      touchMove(acme, 10, 130);
      wait(300);
      touchMove(acme, 320, 110);
      await act(async () => {
        fireEvent.touchEnd(acme, { changedTouches: [{ clientX: 320, clientY: 110 }] });
        await Promise.resolve();
      });
      expect(announced().textContent).toBe('');
      expect(cardsIn('Lead')).toEqual(['Acme', 'Globex']);
      expect(send).not.toHaveBeenCalled();
    });
  });

  it('drops on an empty column, and does not open the card it dragged', async () => {
    const onOpen = vi.fn();
    const { send } = setup({ onOpen });
    press(card('Globex'), 10, 170);
    pointTo(20, 170);
    pointTo(610, 300);
    await release(610, 300, card('Globex'));
    expect(send).toHaveBeenCalledExactlyOnceWith({ cardId: 'b', toColumn: 'lost', index: 0 });
    expect(cardsIn('Negotiation')).toEqual(['Globex']);
    expect(onOpen).not.toHaveBeenCalled();
  });

  it('shows the drop zones while dragging and hands a card dropped on one to the caller', async () => {
    const onDropInZone = vi.fn();
    const { send } = setup({
      zones: [
        { id: 'won', label: 'Won', tone: 'success' },
        { id: 'lost', label: 'Lost', tone: 'danger' },
      ],
      onDropInZone,
    });
    expect(screen.queryByText('Won')).toBeNull();
    press(card('Initech'), 310, 110);
    pointTo(320, 110);
    expect(screen.getByText('Won')).toBeInTheDocument();
    pointTo(500, 640);
    await release(500, 640);
    expect(onDropInZone).toHaveBeenCalledExactlyOnceWith('c', 'lost');
    expect(send).not.toHaveBeenCalled();
    expect(screen.queryByText('Lost')).toBeNull();
    expect(announced()).toHaveTextContent('Dropped Initech on Lost.');
    expect(cardsIn('Proposal')).toEqual(['Initech']);
  });

  it('puts the card back when the drag is cancelled with Escape', async () => {
    const { send } = setup();
    press(card('Acme'), 10, 110);
    pointTo(20, 110);
    pointTo(320, 110);
    await act(async () => {
      fireEvent.keyDown(document, { key: 'Escape', code: 'Escape' });
      await Promise.resolve();
    });
    expect(cardsIn('Lead')).toEqual(['Acme', 'Globex']);
    expect(announced()).toHaveTextContent('Move canceled. Acme is back in Lead, position 1 of 2.');
    expect(send).not.toHaveBeenCalled();
  });
});
