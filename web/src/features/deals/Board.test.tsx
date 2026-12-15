// docs/SPEC.md R-3.6.3, R-3.6.8 and R-5.1.13 (docs/proposals/crm-core.md §3.5, §5): the deals board. A
// column per stage with its count, totals and weighted totals per currency; cards with their flags; moves
// by keyboard, pointer and menu sent as deal.move with the card's version and the neighbour above;
// a version conflict puts the card back, says so in a toast and reads the board again; Won and Lost drop
// zones and menu items; filters and the list view in the address; first-run empty states.
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { json, LINE_A, LINE_B, me, problem, type FakeServer } from '../../test/fakeApi';
import type { Locale } from '../../i18n/locales';
import { renderWith } from '../../test/render';
import { ToastProvider } from '../../ui/overlay';
import { present } from '../contacts/fixtures';
import { neighbours } from './api';
import { choosePipeline, DealsPage, filtersFrom } from './DealsPage';
import { statusFrom } from './DealList';
import {
  ACME,
  ACME_DEAL,
  board,
  dealServer,
  GLOBEX,
  GLOBEX_DEAL,
  INITECH,
  INITECH_DEAL,
  LEAD,
  LOST_PRICE,
  NEGOTIATION,
  pipeline,
  PIPELINE_ID,
  PROPOSAL,
} from './fixtures';

const EN_US: Locale = 'en-US';
const BOARD = `GET /v1/pipelines/${PIPELINE_ID}/board`;

function show(s: FakeServer = dealServer(), { path = '/deals', who = me(), locale = EN_US } = {}) {
  const user = userEvent.setup();
  const rendered = renderWith(
    <ToastProvider>
      <DealsPage me={who} />
    </ToastProvider>,
    s.api,
    { path, locale },
  );
  return { user, s, ...rendered };
}

const column = (name: string) => screen.getByRole('region', { name });
const card = (title: string) =>
  screen.getByRole('button', {
    name: (name, element) => name.startsWith(title) && element.getAttribute('aria-roledescription') !== null,
  });
const cardsIn = (name: string) =>
  within(column(name))
    .queryAllByRole('button', { name: (_, element) => element.getAttribute('aria-roledescription') !== null })
    .map((c) => c.querySelector('span span')?.textContent);
const moved = (s: FakeServer) => s.to('POST /v1/commands/deal.move');

async function shown() {
  await screen.findByRole('region', { name: 'Board of Consulting projects' });
  await waitFor(() => {
    expect(screen.getAllByText('€12,000.00').length).toBeGreaterThan(0);
  });
}

describe('the deals board', () => {
  it('shows a column per stage with its count, totals and weighted totals, and cards with their flags', async () => {
    const s = dealServer();
    show(s);
    await shown();
    expect(screen.getByRole('heading', { level: 1, name: 'Deals' })).toBeInTheDocument();
    const lead = column('Lead');
    expect(within(lead).getByText('2 deals')).toBeInTheDocument();
    expect(within(lead).getByText('€20,000.00')).toBeInTheDocument();
    expect(within(lead).getByText('weighted €2,000.00')).toBeInTheDocument();
    expect(within(column('Proposal')).getByText('1 deal')).toBeInTheDocument();
    expect(within(column('Proposal')).getAllByText('$5,000.00').length).toBeGreaterThan(0);
    expect(within(column('Proposal')).getByText('weighted $2,500.00')).toBeInTheDocument();
    expect(within(column('Negotiation')).getByText('0 deals')).toBeInTheDocument();
    expect(cardsIn('Lead')).toEqual(['Acme rollout', 'Globex pilot']);

    const acme = card('Acme rollout');
    expect(within(acme).getByText('Acme AG')).toBeInTheDocument();
    expect(within(acme).getByRole('img', { name: 'Olive' })).toBeInTheDocument();
    expect(within(acme).getByText('Overdue: Dec 10, 2026')).toBeInTheDocument();
    const globex = card('Globex pilot');
    expect(within(globex).getByText('No next activity')).toBeInTheDocument();
    expect(within(globex).getByText('Rotting: 21 days idle')).toBeInTheDocument();
    expect(within(card('Initech audit')).getByText('Due today')).toBeInTheDocument();

    const asked = s.to(BOARD)[0];
    expect(asked?.query.get('limit')).toBe('100');
    expect(asked?.query.get('tz')).not.toBeNull();
  });

  it('moves a card to another stage by keyboard, with its version and the card above it', async () => {
    const s = dealServer();
    s.on('POST /v1/commands/deal.move', () => {
      s.on(
        BOARD,
        json(200, board({ [LEAD]: [ACME], [PROPOSAL]: [INITECH, { ...GLOBEX, stageId: PROPOSAL }] })),
      );
      return json(200, { ...GLOBEX, changes: [] });
    });
    const { user } = show(s);
    await shown();
    card('Globex pilot').focus();
    await user.keyboard(' ');
    await user.keyboard('{ArrowRight}');
    expect(cardsIn('Proposal')).toEqual(['Initech audit', 'Globex pilot']);
    await user.keyboard(' ');
    await waitFor(() => {
      expect(moved(s)).toHaveLength(1);
    });
    const sent = moved(s)[0];
    expect(sent?.body).toEqual({ dealId: GLOBEX_DEAL, stageId: PROPOSAL, afterDealId: INITECH_DEAL });
    expect(sent?.headers.get('If-Match')).toBe('"2"');
    // Read again after, where the server now has it.
    await waitFor(() => {
      expect(s.to(BOARD).length).toBeGreaterThan(1);
    });
    expect(cardsIn('Proposal')).toEqual(['Initech audit', 'Globex pilot']);
    expect(cardsIn('Lead')).toEqual(['Acme rollout']);
  });

  it('moves a card to the top of a column with no neighbour, and reorders within a column', async () => {
    const s = dealServer({ 'POST /v1/commands/deal.move': json(200, { ...ACME, changes: [] }) });
    const { user } = show(s);
    await shown();
    card('Acme rollout').focus();
    await user.keyboard(' {ArrowRight} ');
    await waitFor(() => {
      expect(moved(s)).toHaveLength(1);
    });
    expect(moved(s)[0]?.body).toEqual({ dealId: ACME_DEAL, stageId: PROPOSAL });

    card('Globex pilot').focus();
    await user.keyboard(' {ArrowUp} ');
    await waitFor(() => {
      expect(moved(s)).toHaveLength(2);
    });
    expect(moved(s)[1]?.body).toEqual({ dealId: GLOBEX_DEAL, stageId: LEAD });
  });

  it('puts the card back on a version conflict, says so in a toast and reads the board again', async () => {
    const s = dealServer({ 'POST /v1/commands/deal.move': problem(409, 'version_conflict') });
    const { user } = show(s);
    await shown();
    const before = s.to(BOARD).length;
    card('Acme rollout').focus();
    await user.keyboard(' {ArrowRight}{ArrowRight} ');
    expect(await screen.findByText('“Acme rollout” was changed by someone else')).toBeInTheDocument();
    await waitFor(() => {
      expect(cardsIn('Lead')).toEqual(['Acme rollout', 'Globex pilot']);
    });
    expect(cardsIn('Negotiation')).toEqual([]);
    expect(moved(s)[0]?.headers.get('If-Match')).toBe('"4"');
    await waitFor(() => {
      expect(s.to(BOARD).length).toBeGreaterThan(before);
    });
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('puts the card back and says why when the server refuses the move otherwise', async () => {
    const s = dealServer({ 'POST /v1/commands/deal.move': problem(409, 'deal_closed') });
    const { user } = show(s);
    await shown();
    card('Initech audit').focus();
    await user.keyboard(' {ArrowLeft} ');
    expect(await screen.findByRole('alert')).toHaveTextContent('This deal is won or lost. Reopen it first.');
    await waitFor(() => {
      expect(cardsIn('Proposal')).toEqual(['Initech audit']);
    });
  });

  it('marks a deal won from its menu, and lost after asking the reason', async () => {
    const s = dealServer({
      'POST /v1/commands/deal.win': json(200, { ...ACME, status: 'won', changes: [] }),
      'POST /v1/commands/deal.lose': json(200, { ...GLOBEX, status: 'lost', changes: [] }),
    });
    const { user } = show(s);
    await shown();
    await user.click(screen.getByRole('button', { name: 'Actions for Acme rollout' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Won' }));
    expect(await screen.findByText('“Acme rollout” marked as won')).toBeInTheDocument();
    const won = s.to('POST /v1/commands/deal.win')[0];
    expect(won?.body).toEqual({ dealId: ACME_DEAL });
    expect(won?.headers.get('If-Match')).toBe('"4"');

    await user.click(screen.getByRole('button', { name: 'Actions for Globex pilot' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Lost' }));
    const dialog = await screen.findByRole('dialog', { name: 'Mark “Globex pilot” as lost' });
    await user.click(within(dialog).getByRole('combobox', { name: 'Lost reason' }));
    await user.click(await screen.findByRole('option', { name: 'Price' }));
    await user.click(within(dialog).getByRole('button', { name: 'Mark as lost' }));
    expect(await screen.findByText('“Globex pilot” marked as lost')).toBeInTheDocument();
    const lost = s.to('POST /v1/commands/deal.lose')[0];
    expect(lost?.body).toEqual({ dealId: GLOBEX_DEAL, lostReasonId: LOST_PRICE });
    expect(lost?.headers.get('If-Match')).toBe('"2"');
  });

  it('says why a win was refused', async () => {
    const s = dealServer({ 'POST /v1/commands/deal.win': problem(409, 'version_conflict') });
    const { user } = show(s);
    await shown();
    await user.click(screen.getByRole('button', { name: 'Actions for Acme rollout' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Won' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Someone else changed this deal in the meantime',
    );
  });

  it('shows "Show more" for a column with more cards, and reads its next page', async () => {
    const more = {
      ...board(),
      stages: board().stages.map((c, i) => (i === 0 ? { ...c, count: 3, nextCursor: 'c2' } : c)),
    };
    const s = dealServer({
      [BOARD]: (sent) =>
        json(
          200,
          sent.query.get('stage') === LEAD
            ? {
                ...board(),
                stages: [
                  {
                    ...board().stages[0],
                    deals: [{ ...INITECH, id: 'more', title: 'Hooli', stageId: LEAD }],
                  },
                ],
              }
            : more,
        ),
    });
    const { user } = show(s);
    await shown();
    await user.click(within(column('Lead')).getByRole('button', { name: 'Show more in Lead' }));
    await waitFor(() => {
      expect(cardsIn('Lead')).toEqual(['Acme rollout', 'Globex pilot', 'Hooli']);
    });
    const page = s.to(BOARD).find((r) => r.query.get('stage') === LEAD);
    expect(page?.query.get('cursor')).toBe('c2');
    expect(within(column('Lead')).queryByRole('button', { name: 'Show more in Lead' })).toBeNull();
  });

  it('filters by owner and tags, kept in the address and sent with the board', async () => {
    const s = dealServer();
    const { user } = show(s, { path: `/deals?owner=user-max&tag=${encodeURIComponent('vip, eu')}` });
    await shown();
    const asked = s.to(BOARD)[0];
    expect(asked?.query.get('owner')).toBe('user-max');
    expect(asked?.query.getAll('tag')).toEqual(['vip', 'eu']);
    expect(screen.getByRole('searchbox', { name: /^Tags/ })).toHaveValue('vip, eu');
    await user.click(screen.getByRole('button', { name: 'Clear filters' }));
    await waitFor(() => {
      expect(window.location.search).toBe('');
    });
    expect(screen.getByRole('searchbox', { name: /^Tags/ })).toHaveValue('');

    await user.type(screen.getByRole('searchbox', { name: /^Tags/ }), 'renewal');
    await waitFor(() => {
      expect(new URLSearchParams(window.location.search).get('tag')).toBe('renewal');
    });
    await user.click(screen.getByRole('combobox', { name: 'Owner' }));
    await user.click(await screen.findByRole('option', { name: 'Max' }));
    await waitFor(() => {
      expect(s.to(BOARD).at(-1)?.query.get('owner')).toBe('user-max');
    });
  });

  it('shows the pipeline the address names, or the switcher line’s first', () => {
    const other = pipeline({ id: 'p2', name: 'Retainers', businessLineId: LINE_B.id });
    const all = [pipeline(), other];
    expect(choosePipeline(all, 'p2', 'all')?.id).toBe('p2');
    expect(choosePipeline(all, 'nope', LINE_B.id)?.id).toBe('p2');
    expect(choosePipeline(all, null, LINE_A.id)?.id).toBe(PIPELINE_ID);
    expect(choosePipeline(all, null, 'all')?.id).toBe(PIPELINE_ID);
    expect(choosePipeline([], null, 'all')).toBeUndefined();
    expect(filtersFrom(new URLSearchParams('tag=a,,b&owner=x'))).toEqual({ owner: 'x', tags: ['a', 'b'] });
    expect(filtersFrom(new URLSearchParams(''))).toEqual({ owner: undefined });
  });

  it('picks the neighbour above where a card lands', () => {
    const col = [{ id: 'a' }, { id: 'b' }, { id: 'c' }];
    expect(neighbours(col, 'x', 0)).toEqual({});
    expect(neighbours(col, 'x', 2)).toEqual({ afterDealId: 'b' });
    expect(neighbours(col, 'x', 9)).toEqual({ afterDealId: 'c' });
    expect(neighbours(col, 'a', 1)).toEqual({ afterDealId: 'b' });
    expect(neighbours(col, 'c', 0)).toEqual({});
    expect(neighbours(col, 'b', -1)).toEqual({});
  });

  it('offers "Add deal" on an empty board, and creates a deal with its value', async () => {
    const empty = board({ [LEAD]: [], [PROPOSAL]: [] });
    const s = dealServer({
      [BOARD]: json(200, empty),
      'POST /v1/commands/deal.create': json(200, { ...ACME, title: 'Big project' }),
    });
    const { user } = show(s);
    expect(
      await screen.findByRole('heading', { name: 'No deals in Consulting projects yet' }),
    ).toBeInTheDocument();
    // The header's and the empty state's: the empty state's is the last.
    const adds = screen.getAllByRole('button', { name: 'Add deal' });
    expect(adds).toHaveLength(2);
    await user.click(present(adds.at(-1)));
    const dialog = await screen.findByRole('dialog', { name: 'New deal in Consulting projects' });
    await user.click(within(dialog).getByRole('button', { name: 'Add deal' }));
    expect(within(dialog).getByText('Give the deal a title.')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/deal.create')).toHaveLength(0);

    await user.type(within(dialog).getByRole('textbox', { name: 'Title' }), 'Big project');
    await user.click(within(dialog).getByRole('combobox', { name: 'Stage' }));
    await user.click(await screen.findByRole('option', { name: 'Proposal' }));
    await user.click(within(dialog).getByRole('combobox', { name: 'Fee type' }));
    await user.click(await screen.findByRole('option', { name: 'Retainer' }));
    await user.type(within(dialog).getByRole('textbox', { name: 'Monthly fee' }), '5,000');
    await user.type(within(dialog).getByRole('textbox', { name: 'Retainer length in months' }), '6');
    const live = within(dialog).getByRole('region', { name: 'Value' });
    expect(within(live).getByText('€30,000.00')).toBeInTheDocument();
    expect(within(live).getByText('Weighted at 50%')).toBeInTheDocument();
    expect(within(live).getByText('€15,000.00')).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: 'Add deal' }));
    expect(await screen.findByText('“Big project” added')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/deal.create')[0]?.body).toEqual({
      pipelineId: PIPELINE_ID,
      stageId: PROPOSAL,
      title: 'Big project',
      ownerId: 'user-olive',
      motion: { feeType: 'retainer', monthlyFeeMinor: 500_000, retainerMonths: 6 },
    });
  });

  it('places the weighted total where each language puts it', async () => {
    show(dealServer(), { locale: 'fr' });
    await screen.findByRole('region', { name: 'Tableau de Consulting projects' });
    const amount = new Intl.NumberFormat('fr', { style: 'currency', currency: 'EUR' }).format(2000);
    expect(
      await within(column('Lead')).findByText(`pondéré\u202f: ${amount}`, { normalizer: (text) => text }),
    ).toBeInTheDocument();
  });

  it.each([
    [422, 'amount_out_of_range', 'This value is too large.'],
    [422, 'owner_no_line_access', 'The owner must be a member who can work in this business line.'],
    [409, 'pipeline_archived', "This pipeline is archived and can't be changed."],
  ])('says why deal.create was refused (%i %s) and keeps the dialog open', async (status, code, text) => {
    const s = dealServer({
      [BOARD]: json(200, board({ [LEAD]: [], [PROPOSAL]: [] })),
      'POST /v1/commands/deal.create': problem(status, code),
    });
    const { user } = show(s);
    await user.click(present((await screen.findAllByRole('button', { name: 'Add deal' })).at(0)));
    const dialog = await screen.findByRole('dialog', { name: 'New deal in Consulting projects' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Title' }), 'Big project');
    await user.click(within(dialog).getByRole('button', { name: 'Add deal' }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent(text);
    expect(screen.getByRole('dialog', { name: 'New deal in Consulting projects' })).toBeInTheDocument();
  });

  it('leads owners and admins to create a pipeline when there is none, and members to ask', async () => {
    show(dealServer({ 'GET /v1/pipelines': json(200, { pipelines: [] }) }));
    expect(await screen.findByRole('heading', { name: 'No pipeline yet' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Create a pipeline from a template' })).toHaveAttribute(
      'href',
      '/settings/pipelines',
    );
    expect(screen.queryByRole('button', { name: 'Add deal' })).toBeNull();
  });

  it('tells a member without a pipeline to ask an owner or admin', async () => {
    show(dealServer({ 'GET /v1/pipelines': json(200, { pipelines: [] }) }), { who: me('member') });
    expect(await screen.findByText(/Ask an owner or admin to create one/)).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Create a pipeline from a template' })).toBeNull();
  });

  it('shows the deals as a list, open ones by default, with a status filter', async () => {
    const s = dealServer({
      'GET /v1/deals': (sent) =>
        json(200, {
          deals: sent.query.get('status') === 'won' ? [{ ...ACME, status: 'won' }] : [ACME, INITECH],
          ...(sent.query.get('status') === 'open' && { nextCursor: 'n2' }),
        }),
    });
    const { user } = show(s, { path: '/deals?view=list' });
    const table = await screen.findByRole('table', { name: 'Deals of Consulting projects' });
    await waitFor(() => {
      expect(within(table).getByRole('link', { name: 'Acme rollout' })).toHaveAttribute(
        'href',
        `/deals/${ACME_DEAL}`,
      );
    });
    expect(within(table).getByText('Proposal')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'List' })).toHaveAttribute('aria-pressed', 'true');
    const asked = s.to('GET /v1/deals')[0];
    expect(asked?.query.get('pipeline')).toBe(PIPELINE_ID);
    expect(asked?.query.get('status')).toBe('open');
    expect(screen.getByRole('button', { name: 'Show more' })).toBeInTheDocument();

    await user.click(screen.getByRole('combobox', { name: 'Status' }));
    await user.click(await screen.findByRole('option', { name: 'Won' }));
    await waitFor(() => {
      expect(s.to('GET /v1/deals').at(-1)?.query.get('status')).toBe('won');
    });
    expect(new URLSearchParams(window.location.search).get('status')).toBe('won');

    await user.click(screen.getByRole('button', { name: 'Board' }));
    expect(await screen.findByRole('region', { name: 'Board of Consulting projects' })).toBeInTheDocument();
    expect(statusFrom(new URLSearchParams('status=all'))).toBeUndefined();
    expect(statusFrom(new URLSearchParams('status=bogus'))).toBe('open');
  });
});

describe('the deals board, dragged with the pointer', () => {
  // jsdom lays nothing out: each column's list and card gets the box a browser would give it, columns
  // 300 px apart, cards 60 px apart, and the drop zones in a row below (as ui/kanban/Board.test.tsx).
  beforeEach(() => {
    vi.spyOn(Element.prototype, 'getBoundingClientRect').mockImplementation(function (this: Element) {
      const box = (left: number, top: number, width: number, height: number) =>
        DOMRect.fromRect({ x: left, y: top, width, height });
      const lists = Array.from(document.querySelectorAll('section[aria-label^="Board"] ul'));
      if (this.tagName === 'UL') return box(lists.indexOf(this) * 300, 100, 280, 400);
      const list = this.parentElement;
      if (this.tagName === 'LI' && list !== null && lists.includes(list)) {
        const index = Array.from(list.children).indexOf(this);
        return box(lists.indexOf(list) * 300, 100 + index * 60, 280, 50);
      }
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

  const drag = async (element: Element, from: [number, number], to: [number, number]) => {
    fireEvent.mouseDown(element, { button: 0, clientX: from[0], clientY: from[1] });
    act(() => {
      fireEvent.mouseMove(document, { clientX: from[0] + 10, clientY: from[1] });
    });
    act(() => {
      fireEvent.mouseMove(document, { clientX: to[0], clientY: to[1] });
    });
    await act(async () => {
      fireEvent.mouseUp(document, { clientX: to[0], clientY: to[1] });
      await Promise.resolve();
    });
  };

  it('moves a dragged card to the stage it is dropped on', async () => {
    const s = dealServer({ 'POST /v1/commands/deal.move': json(200, { ...ACME, changes: [] }) });
    show(s);
    await shown();
    await drag(card('Acme rollout'), [10, 110], [620, 110]);
    await waitFor(() => {
      expect(moved(s)).toHaveLength(1);
    });
    expect(moved(s)[0]?.body).toEqual({ dealId: ACME_DEAL, stageId: NEGOTIATION });
  });

  it('shows Won and Lost while dragging; a card dropped on Lost asks for the reason', async () => {
    const s = dealServer();
    show(s);
    await shown();
    expect(screen.queryByText('Lost', { selector: 'div' })).toBeNull();
    await drag(card('Globex pilot'), [10, 170], [500, 640]);
    expect(await screen.findByRole('dialog', { name: 'Mark “Globex pilot” as lost' })).toBeInTheDocument();
    expect(moved(s)).toHaveLength(0);
  });

  it('marks a card dropped on Won as won', async () => {
    const s = dealServer({
      'POST /v1/commands/deal.win': json(200, { ...ACME, status: 'won', changes: [] }),
    });
    show(s);
    await shown();
    await drag(card('Acme rollout'), [10, 110], [50, 640]);
    await waitFor(() => {
      expect(s.to('POST /v1/commands/deal.win')).toHaveLength(1);
    });
    expect(s.to('POST /v1/commands/deal.win')[0]?.headers.get('If-Match')).toBe('"4"');
  });
});
