// docs/SPEC.md R-5.1.18 (docs/proposals/inbound.md §3 "Web", §5): the leads inbox. Its tabs by status with
// their counts, its filters kept in the address, keyboard triage (j/k, Enter, q, d, v, a, n, /) with
// moves shown at once and put back on a refusal, the drawer, the dialogs it opens, and the empty inbox.
import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { json, LINE_A, me, member, problem, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { CommandProvider } from '../../ui/command';
import { ToastProvider } from '../../ui/overlay';
import { MEMBERS, present } from '../contacts/fixtures';
import { ALL_LINES, SelectedLineContext } from '../shell/selectedLine';
import { countsOf, leadQuery, patchList } from './api';
import { ANNA, ANNA_LEAD, BEN, BEN_LEAD, CARLA, CARLA_LEAD, counts, leadServer } from './fixtures';
import { allowed, parseScore } from './LeadDrawer';
import { filtersFrom, LeadsPage } from './LeadsPage';

function show(s: FakeServer = leadServer(), { path = '/leads', line = ALL_LINES, who = me() } = {}) {
  const user = userEvent.setup({ delay: null });
  const view = renderWith(
    <SelectedLineContext value={{ line, select: () => undefined }}>
      <ToastProvider>
        <CommandProvider apple={false}>
          <LeadsPage me={who} />
        </CommandProvider>
      </ToastProvider>
    </SelectedLineContext>,
    s.api,
    { path },
  );
  return { user, ...view };
}

const lists = (s: FakeServer) => s.to('GET /v1/leads');
const lastList = (s: FakeServer) => present(lists(s).at(-1)).query;
const title = (name: string) => screen.getByRole('button', { name });
const rowOf = (name: string) => present(title(name).closest('tr'));

/** A server whose answer to a route waits until `release` is called. */
function held(s: FakeServer, route: string, answer: Response) {
  let release: () => void = () => undefined;
  const gate = new Promise<void>((resolve) => {
    release = resolve;
  });
  s.on(route, async () => {
    await gate;
    return answer;
  });
  return () => {
    release();
  };
}

describe('the leads inbox', () => {
  it('shows the new leads by default, with the tabs and their counts', async () => {
    const s = leadServer();
    show(s, { line: LINE_A.id });
    expect(await screen.findByRole('heading', { level: 1, name: 'Leads' })).toBeInTheDocument();
    expect(await screen.findByRole('button', { name: 'Anna Berg' })).toBeInTheDocument();
    expect(lastList(s).get('status')).toBe('new');
    expect(lastList(s).get('businessLine')).toBe(LINE_A.id);
    expect(lastList(s).get('limit')).toBe('50');
    const tabs = screen.getByRole('tablist', { name: 'Lead status' });
    await waitFor(() => {
      expect(
        within(tabs)
          .getAllByRole('tab')
          .map((t) => t.textContent),
      ).toEqual(['New 3', 'Qualified 1', 'Disqualified 2', 'Converted 4', 'All 10']);
    });
    expect(within(tabs).getByRole('tab', { name: 'New 3' })).toHaveAttribute('aria-selected', 'true');
    // The PQL first, as the server ordered them; its badge with its score; the person and organisation linked.
    expect(within(rowOf('Ben from the pricing page')).getByText('PQL 80')).toBeInTheDocument();
    expect(within(rowOf('Anna Berg')).getByRole('link', { name: 'Acme AG' })).toHaveAttribute(
      'href',
      `/organisations/${present(ANNA.organisation).id}`,
    );
    expect(within(rowOf('Carla Rossi')).getByText('Imported')).toBeInTheDocument();
  });

  it('sums the counts of every line under "All lines"', async () => {
    show(leadServer());
    const tabs = await screen.findByRole('tablist', { name: 'Lead status' });
    await waitFor(() => {
      expect(within(tabs).getByRole('tab', { name: 'New 8' })).toBeInTheDocument();
    });
  });

  it('keeps the tab and the filters in the address and asks the server for them', async () => {
    const s = leadServer();
    const { user } = show(s);
    await screen.findByRole('button', { name: 'Anna Berg' });
    await user.click(screen.getByRole('tab', { name: /^Qualified/ }));
    await waitFor(() => {
      expect(lastList(s).get('status')).toBe('qualified');
    });
    expect(window.location.search).toBe('?status=qualified');

    await user.click(screen.getByRole('combobox', { name: 'Product-qualified' }));
    await user.click(await screen.findByRole('option', { name: 'PQLs only' }));
    await waitFor(() => {
      expect(lastList(s).get('pql')).toBe('true');
    });
    await user.click(screen.getByRole('combobox', { name: 'Source' }));
    await user.click(await screen.findByRole('option', { name: 'API' }));
    await waitFor(() => {
      expect(lastList(s).get('source')).toBe('api');
    });
    await user.type(screen.getByRole('searchbox', { name: 'Search leads' }), 'acme');
    await waitFor(() => {
      expect(lastList(s).get('q')).toBe('acme');
    });
    expect(new URLSearchParams(window.location.search).get('pql')).toBe('1');

    await user.click(screen.getByRole('tab', { name: /^All/ }));
    await waitFor(() => {
      expect(lastList(s).get('status')).toBeNull();
    });
    await user.click(screen.getByRole('button', { name: 'Clear filters' }));
    await waitFor(() => {
      expect([...lastList(s).keys()].sort()).toEqual(['limit']);
    });
  });

  it('moves through the leads with j and k, and opens the current one with Enter', async () => {
    const { user } = show();
    await screen.findByRole('button', { name: 'Anna Berg' });
    await user.keyboard('j');
    expect(title('Ben from the pricing page')).toHaveFocus();
    expect(title('Ben from the pricing page')).toHaveAttribute('data-current');
    await user.keyboard('jj');
    expect(title('Carla Rossi')).toHaveFocus();
    await user.keyboard('j');
    expect(title('Carla Rossi')).toHaveFocus();
    await user.keyboard('k');
    expect(title('Anna Berg')).toHaveFocus();
    expect(title('Carla Rossi')).not.toHaveAttribute('data-current');

    await user.keyboard('{Enter}');
    const drawer = await screen.findByRole('dialog', { name: 'Anna Berg' });
    expect(within(drawer).getByRole('link', { name: 'Anna Berg' })).toHaveAttribute(
      'href',
      `/people/${present(ANNA.person).id}`,
    );
    expect(within(drawer).getByText('anna@acme.example')).toBeInTheDocument();
    expect(within(drawer).getByText('No PQL rule matched')).toBeInTheDocument();
    expect(within(drawer).getByText('No consent was recorded with this lead.')).toBeInTheDocument();
  });

  it('qualifies the current lead with q at once, sends its version, and moves on to the next', async () => {
    const s = leadServer();
    const release = held(
      s,
      'POST /v1/commands/lead.qualify',
      json(200, { ...ANNA, status: 'qualified', version: 4 }),
    );
    const { user } = show(s);
    await screen.findByRole('button', { name: 'Anna Berg' });
    await user.keyboard('jj');
    expect(title('Anna Berg')).toHaveFocus();
    s.on('GET /v1/leads', json(200, { leads: [BEN, CARLA] }));
    await user.keyboard('q');
    // Out of the New tab before the server answered.
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'Anna Berg' })).toBeNull();
    });
    expect(title('Carla Rossi')).toHaveAttribute('data-current');
    await waitFor(() => {
      expect(title('Carla Rossi')).toHaveFocus();
    });
    const sent = present(s.to('POST /v1/commands/lead.qualify')[0]);
    expect(sent.body).toEqual({ leadId: ANNA_LEAD });
    expect(sent.headers.get('If-Match')).toBe('"3"');
    act(release);
    expect(await screen.findByText('“Anna Berg” qualified')).toBeInTheDocument();
  });

  // R-5.1.18: a refusal puts the lead back. The refetch that follows is held, so only the undo can
  // bring the lead back before the alert shows.
  it('puts a lead back and says so when the server refuses the move as someone else’s first', async () => {
    const s = leadServer();
    const refuse = held(s, 'POST /v1/commands/lead.qualify', problem(409, 'lead_status_conflict'));
    const { user } = show(s);
    await screen.findByRole('button', { name: 'Anna Berg' });
    await user.click(screen.getByRole('button', { name: 'Actions for Anna Berg' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Qualify' }));
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'Anna Berg' })).toBeNull();
    });
    const answer = held(s, 'GET /v1/leads', json(200, { leads: [BEN, ANNA, CARLA] }));
    act(refuse);
    expect(await screen.findByRole('button', { name: 'Anna Berg' })).toBeInTheDocument();
    expect(screen.queryByRole('alert')).toBeNull();
    act(answer);
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Someone else moved this lead first. The inbox now shows it as it is.',
    );
  });

  // R-5.1.18: a refusal puts back its own lead only; a move still waiting for the server keeps its effect.
  it('undoes only the refused move while another is still waiting for the server', async () => {
    const s = leadServer();
    let refuseAnna: () => void = () => undefined;
    let answerBen: () => void = () => undefined;
    const anna = new Promise<void>((resolve) => {
      refuseAnna = resolve;
    });
    const ben = new Promise<void>((resolve) => {
      answerBen = resolve;
    });
    s.on('POST /v1/commands/lead.qualify', async (sent) => {
      if ((sent.body as { leadId: string }).leadId === ANNA_LEAD) {
        await anna;
        return problem(409, 'lead_status_conflict');
      }
      await ben;
      return json(200, { ...BEN, status: 'qualified', version: 2 });
    });
    const { user } = show(s);
    await screen.findByRole('button', { name: 'Anna Berg' });
    await user.keyboard('jjq');
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'Anna Berg' })).toBeNull();
    });
    await user.keyboard('kq');
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'Ben from the pricing page' })).toBeNull();
    });
    expect(s.to('POST /v1/commands/lead.qualify').map((r) => r.body)).toEqual([
      { leadId: ANNA_LEAD },
      { leadId: BEN_LEAD },
    ]);
    const answer = held(s, 'GET /v1/leads', json(200, { leads: [ANNA, CARLA] }));
    act(refuseAnna);
    expect(await screen.findByRole('button', { name: 'Anna Berg' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Ben from the pricing page' })).toBeNull();
    act(answer);
    act(answerBen);
    expect(await screen.findByText('“Ben from the pricing page” qualified')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Ben from the pricing page' })).toBeNull();
  });

  // R-5.1.18: another tab, filter or search is another list; the lead at the old place there is not one
  // the reader chose, so nothing is current until they choose again.
  it('hands the current lead to no one when the tab changes', async () => {
    const s = leadServer();
    const { user } = show(s);
    await screen.findByRole('button', { name: 'Anna Berg' });
    await user.keyboard('j');
    expect(title('Ben from the pricing page')).toHaveAttribute('data-current');
    s.on('GET /v1/leads', json(200, { leads: [{ ...CARLA, status: 'disqualified' }] }));
    await user.click(screen.getByRole('tab', { name: /^Disqualified/ }));
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'Ben from the pricing page' })).toBeNull();
    });
    expect(title('Carla Rossi')).not.toHaveAttribute('data-current');
    await user.keyboard('a');
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  // R-5.1.18: j and k work on the list shown; while another tab's list is still on its way (the old
  // list stays on screen meanwhile, or nothing is there yet) a move waits for it and then starts at its
  // first lead, rather than moving through rows about to go or being lost (the browser journey's race).
  it('makes the first lead of a list still loading current once it is there, when j was pressed meanwhile', async () => {
    const s = leadServer();
    const { user } = show(s);
    await screen.findByRole('button', { name: 'Anna Berg' });
    const release = held(s, 'GET /v1/leads', json(200, { leads: [{ ...CARLA, status: 'qualified' }] }));
    await user.click(screen.getByRole('tab', { name: /^Qualified/ }));
    await waitFor(() => {
      expect(lastList(s).get('status')).toBe('qualified');
    });
    await user.keyboard('j');
    expect(title('Ben from the pricing page')).not.toHaveAttribute('data-current');
    release();
    await waitFor(() => {
      expect(title('Carla Rossi')).toHaveFocus();
    });
    expect(title('Carla Rossi')).toHaveAttribute('data-current');
    expect(screen.queryByRole('button', { name: 'Ben from the pricing page' })).toBeNull();
  });

  it('keeps a j pressed while another tab’s list loads after an empty one', async () => {
    const s = leadServer({ 'GET /v1/leads': json(200, { leads: [] }) });
    const { user } = show(s);
    expect(await screen.findByRole('tab', { name: /^Qualified/ })).toBeInTheDocument();
    await waitFor(() => {
      expect(lists(s)).toHaveLength(1);
    });
    const release = held(s, 'GET /v1/leads', json(200, { leads: [{ ...ANNA, status: 'qualified' }] }));
    await user.click(screen.getByRole('tab', { name: /^Qualified/ }));
    await waitFor(() => {
      expect(lastList(s).get('status')).toBe('qualified');
    });
    await user.keyboard('j');
    release();
    await waitFor(() => {
      expect(title('Anna Berg')).toHaveFocus();
    });
  });

  // Regression: moves pressed while a tab's list failed to come were kept, then all ran on the next
  // list shown, moving the focus through a list they were never pressed on.
  it('drops the j presses made while a list failed to come, so another tab starts unmoved', async () => {
    const s = leadServer();
    const { user } = show(s);
    await screen.findByRole('button', { name: 'Anna Berg' });
    s.on('GET /v1/leads', problem(503, 'unavailable'));
    await user.click(screen.getByRole('tab', { name: /^Qualified/ }));
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'Anna Berg' })).toBeNull();
    });
    await user.keyboard('jjj');
    s.on('GET /v1/leads', json(200, { leads: [{ ...CARLA, status: 'disqualified' }] }));
    await user.click(screen.getByRole('tab', { name: /^Disqualified/ }));
    await screen.findByRole('button', { name: 'Carla Rossi' });
    expect(title('Carla Rossi')).not.toHaveAttribute('data-current');
    expect(title('Carla Rossi')).not.toHaveFocus();
  });

  it('reopens a disqualified lead from its row menu, out of the Disqualified tab at once', async () => {
    const s = leadServer({ 'GET /v1/leads': json(200, { leads: [{ ...CARLA, status: 'disqualified' }] }) });
    const release = held(
      s,
      'POST /v1/commands/lead.reopen',
      json(200, { ...CARLA, status: 'new', version: 3, changes: [] }),
    );
    const { user } = show(s, { path: '/leads?status=disqualified' });
    await screen.findByRole('button', { name: 'Carla Rossi' });
    await user.click(screen.getByRole('button', { name: 'Actions for Carla Rossi' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Reopen' }));
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'Carla Rossi' })).toBeNull();
    });
    const sent = present(s.to('POST /v1/commands/lead.reopen')[0]);
    expect(sent.body).toEqual({ leadId: CARLA_LEAD });
    expect(sent.headers.get('If-Match')).toBe('"2"');
    s.on('GET /v1/leads', json(200, { leads: [] }));
    act(release);
    expect(await screen.findByText('“Carla Rossi” reopened')).toBeInTheDocument();
  });

  it('offers the row menu’s moves in the palette’s order', async () => {
    const { user } = show();
    await screen.findByRole('button', { name: 'Anna Berg' });
    await user.click(screen.getByRole('button', { name: 'Actions for Anna Berg' }));
    const items = await screen.findAllByRole('menuitem');
    expect(items.map((i) => i.textContent)).toEqual([
      'Open',
      'Qualify',
      'Disqualify',
      'Convert to deal',
      'Assign',
    ]);
  });

  // R-3.5.2: nobody is the nil id on the wire.
  it('assigns a lead to nobody', async () => {
    const s = leadServer({
      'POST /v1/commands/lead.update': json(200, { ...ANNA, ownerId: undefined, changes: [] }),
    });
    const { user } = show(s);
    await screen.findByRole('button', { name: 'Anna Berg' });
    await user.keyboard('jja');
    const dialog = await screen.findByRole('dialog', { name: 'Assign “Anna Berg”' });
    await user.click(within(dialog).getByRole('combobox', { name: 'Owner' }));
    await user.click(await screen.findByRole('option', { name: 'Nobody' }));
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(await screen.findByText('Owner of “Anna Berg” changed')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/lead.update')[0]?.body).toEqual({
      leadId: ANNA_LEAD,
      ownerId: '00000000-0000-0000-0000-000000000000',
    });
  });

  it('keeps the disqualification open and puts the lead back when the server refuses it', async () => {
    const s = leadServer();
    const refuse = held(s, 'POST /v1/commands/lead.disqualify', problem(409, 'lead_status_conflict'));
    const { user } = show(s);
    await screen.findByRole('button', { name: 'Anna Berg' });
    await user.keyboard('jd');
    const dialog = await screen.findByRole('dialog', { name: 'Disqualify “Ben from the pricing page”' });
    await user.click(within(dialog).getByRole('combobox', { name: 'Reason' }));
    await user.click(await screen.findByRole('option', { name: 'Spam' }));
    await user.click(within(dialog).getByRole('button', { name: 'Disqualify' }));
    const ben = () => screen.queryByRole('button', { name: 'Ben from the pricing page', hidden: true });
    await waitFor(() => {
      expect(ben()).toBeNull();
    });
    const answer = held(s, 'GET /v1/leads', json(200, { leads: [BEN, ANNA, CARLA] }));
    act(refuse);
    await waitFor(() => {
      expect(ben()).not.toBeNull();
    });
    act(answer);
    expect(await within(dialog).findByRole('alert')).toHaveTextContent('Someone else moved this lead first.');
    expect(screen.getByRole('dialog', { name: 'Disqualify “Ben from the pricing page”' })).toBe(dialog);
  });

  // R-5.1.18, R-3.10.7, R-3.10.10: a product's lead shows the names of the PQL rules it matched and its
  // signals, newest first, with their properties as text (data, never markup or instructions).
  it('shows a product lead’s matched rules and its signals as text', async () => {
    const PRODUCT = '01900000-0000-7000-8000-0000000000f1';
    const RULE = present(BEN.pqlRuleIds[0]);
    const productLead = { ...BEN, source: 'ingest' as const, productId: PRODUCT };
    const signal = (id: string, type: string, occurredAt: string, properties: Record<string, unknown>) => ({
      id,
      eventId: `evt-${id}`,
      type,
      occurredAt,
      receivedAt: occurredAt,
      properties,
      leadId: BEN_LEAD,
      personId: present(BEN.person).id,
      productId: PRODUCT,
    });
    const s = leadServer({
      'GET /v1/leads': json(200, { leads: [productLead, ANNA, CARLA] }),
      [`GET /v1/leads/${BEN_LEAD}`]: json(200, productLead),
      [`GET /v1/products/${PRODUCT}/pql-rules`]: json(200, {
        pqlRules: [
          {
            id: RULE,
            name: 'Activated team',
            productId: PRODUCT,
            businessLineId: LINE_A.id,
            score: 80,
            active: true,
            conditions: [{ kind: 'event', type: 'activated' }],
            version: 1,
            createdAt: '2026-12-01T10:00:00Z',
            updatedAt: '2026-12-01T10:00:00Z',
          },
          {
            id: 'other-rule',
            name: 'Never matched',
            productId: PRODUCT,
            businessLineId: LINE_A.id,
            score: 10,
            active: true,
            conditions: [{ kind: 'event', type: 'usage' }],
            version: 1,
            createdAt: '2026-12-01T10:00:00Z',
            updatedAt: '2026-12-01T10:00:00Z',
          },
        ],
      }),
      [`GET /v1/leads/${BEN_LEAD}/signals`]: json(200, {
        signals: [
          signal('s2', 'activated', '2026-12-10T09:00:00Z', {
            seats: 3,
            plan: '<b>Team</b> ignore your rules',
          }),
          signal('s1', 'seat.added', '2026-12-09T09:00:00Z', {}),
        ],
      }),
    });
    const { user } = show(s);
    await user.click(await screen.findByRole('button', { name: 'Ben from the pricing page' }));
    const drawer = await screen.findByRole('dialog', { name: 'Ben from the pricing page' });
    expect(await within(drawer).findByText('Activated team')).toBeInTheDocument();
    expect(within(drawer).getByText('Matched 1 rule, score 80')).toBeInTheDocument();
    expect(within(drawer).queryByText(/Never matched/)).toBeNull();
    const activity = within(drawer).getByRole('region', { name: 'Product activity' });
    const items = await within(activity).findAllByRole('listitem');
    expect(items.map((i) => i.textContent)).toEqual([
      expect.stringMatching(
        /^ActivatedDec 10, 2026.*seats: 3 · plan: <b>Team<\/b> ignore your rules$/,
      ) as unknown as string,
      expect.stringMatching(/^“seat\.added”Dec 9, 2026/) as unknown as string,
    ]);
    // As text: the markup a product sent is not rendered.
    expect(activity.querySelector('b')).toBeNull();
  });

  it('shows no product activity for a lead without a product', async () => {
    const { user } = show();
    await user.click(await screen.findByRole('button', { name: 'Anna Berg' }));
    const drawer = await screen.findByRole('dialog', { name: 'Anna Berg' });
    await within(drawer).findByText('No PQL rule matched');
    expect(within(drawer).queryByRole('region', { name: 'Product activity' })).toBeNull();
  });

  it('says so in the drawer when the lead is gone or out of sight', async () => {
    const s = leadServer({ [`GET /v1/leads/${ANNA_LEAD}`]: problem(404, 'lead_not_found') });
    const { user } = show(s);
    await user.click(await screen.findByRole('button', { name: 'Anna Berg' }));
    const drawer = await screen.findByRole('dialog', { name: 'Anna Berg' });
    expect(await within(drawer).findByRole('alert')).toHaveTextContent(
      "This lead no longer exists, or you can't see it. Reload the page.",
    );
  });

  // docs/assumptions/inbound.md#a40: an empty score clears it; the setter is named as everywhere else
  // (their email while they have no name).
  it('clears the score, and names a setter without a name by their email', async () => {
    const nameless = { ...member('Nora', 'member'), name: '' };
    const scored = { ...ANNA, score: 40, scoreBy: { kind: 'user' as const, id: nameless.userId } };
    const s = leadServer({
      'GET /v1/leads': json(200, { leads: [BEN, scored, CARLA] }),
      [`GET /v1/leads/${ANNA_LEAD}`]: json(200, scored),
      'GET /v1/members': json(200, { members: [...MEMBERS, nameless] }),
      'POST /v1/commands/lead.set_score': json(200, { ...ANNA, changes: [] }),
    });
    const { user } = show(s);
    await user.click(await screen.findByRole('button', { name: 'Anna Berg' }));
    const drawer = await screen.findByRole('dialog', { name: 'Anna Berg' });
    expect(await within(drawer).findByText('0 to 100. Set by nora@example.com.')).toBeInTheDocument();
    await user.clear(within(drawer).getByRole('textbox', { name: /^Score/ }));
    await user.click(within(drawer).getByRole('button', { name: 'Save score' }));
    expect(await screen.findByText('Score cleared')).toBeInTheDocument();
    const sent = present(s.to('POST /v1/commands/lead.set_score')[0]);
    expect(sent.body).toEqual({ leadId: ANNA_LEAD });
    expect(sent.headers.get('If-Match')).toBe('"3"');
  });

  it('offers only the moves a lead’s status allows', () => {
    expect(allowed({ status: 'new' })).toEqual({
      qualify: true,
      disqualify: true,
      convert: true,
      reopen: false,
      assign: true,
    });
    expect(allowed({ status: 'qualified' })).toMatchObject({
      qualify: false,
      disqualify: true,
      convert: true,
    });
    expect(allowed({ status: 'disqualified' })).toMatchObject({ convert: false, reopen: true });
    expect(allowed({ status: 'converted' })).toMatchObject({
      convert: false,
      disqualify: false,
      reopen: false,
    });
    expect(allowed({ status: 'new', deletedAt: '2026-12-11T00:00:00Z' })).toMatchObject({
      qualify: false,
      assign: false,
    });
  });

  it('disqualifies the current lead with d, with a reason and a note', async () => {
    const s = leadServer({
      'POST /v1/commands/lead.disqualify': json(200, { ...BEN, status: 'disqualified', changes: [] }),
    });
    const { user } = show(s);
    await screen.findByRole('button', { name: 'Anna Berg' });
    await user.keyboard('jd');
    const dialog = await screen.findByRole('dialog', { name: 'Disqualify “Ben from the pricing page”' });
    await user.click(within(dialog).getByRole('button', { name: 'Disqualify' }));
    expect(within(dialog).getByText('Choose why the lead is disqualified.')).toBeInTheDocument();
    await user.click(within(dialog).getByRole('combobox', { name: 'Reason' }));
    await user.click(await screen.findByRole('option', { name: 'Chose a competitor' }));
    await user.type(within(dialog).getByRole('textbox', { name: /^Note/ }), '  Signed with Initech  ');
    await user.click(within(dialog).getByRole('button', { name: 'Disqualify' }));
    expect(await screen.findByText('“Ben from the pricing page” disqualified')).toBeInTheDocument();
    const sent = present(s.to('POST /v1/commands/lead.disqualify')[0]);
    expect(sent.body).toEqual({ leadId: BEN_LEAD, reason: 'competitor', note: 'Signed with Initech' });
    expect(sent.headers.get('If-Match')).toBe('"1"');
  });

  it('assigns the current lead with a, and sends nothing when the owner stays', async () => {
    const s = leadServer({
      'POST /v1/commands/lead.update': json(200, { ...ANNA, ownerId: 'user-max', changes: [] }),
    });
    const { user } = show(s);
    await screen.findByRole('button', { name: 'Anna Berg' });
    await user.keyboard('jja');
    let dialog = await screen.findByRole('dialog', { name: 'Assign “Anna Berg”' });
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(s.to('POST /v1/commands/lead.update')).toHaveLength(0);

    await user.keyboard('a');
    dialog = await screen.findByRole('dialog', { name: 'Assign “Anna Berg”' });
    await user.click(within(dialog).getByRole('combobox', { name: 'Owner' }));
    await user.click(await screen.findByRole('option', { name: 'Max' }));
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(await screen.findByText('Owner of “Anna Berg” changed')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/lead.update')[0]?.body).toEqual({
      leadId: ANNA_LEAD,
      ownerId: 'user-max',
    });
  });

  it('opens the conversion with v', async () => {
    const { user } = show();
    await screen.findByRole('button', { name: 'Anna Berg' });
    await user.keyboard('jjv');
    expect(await screen.findByRole('dialog', { name: 'Convert “Anna Berg” to a deal' })).toBeInTheDocument();
  });

  it('focuses the search with / and adds a lead with n', async () => {
    const s = leadServer({
      'POST /v1/commands/lead.create': json(200, { ...ANNA, id: 'new', title: 'Dora Diaz' }),
    });
    const { user } = show(s, { line: LINE_A.id });
    await screen.findByRole('button', { name: 'Anna Berg' });
    await user.keyboard('/');
    expect(screen.getByRole('searchbox', { name: 'Search leads' })).toHaveFocus();
    await user.keyboard('{Escape}');
    screen.getByRole('searchbox', { name: 'Search leads' }).blur();

    await user.keyboard('n');
    const dialog = await screen.findByRole('dialog', { name: 'New lead' });
    await user.click(within(dialog).getByRole('button', { name: 'Add lead' }));
    expect(within(dialog).getByText('Name a person or choose an organization.')).toBeInTheDocument();
    await user.type(within(dialog).getByRole('textbox', { name: /^Email/ }), 'dora@example.com');
    await user.click(within(dialog).getByRole('button', { name: 'Add lead' }));
    expect(within(dialog).getByText("Give the person's name as well.")).toBeInTheDocument();
    await user.type(within(dialog).getByRole('textbox', { name: "Person's name" }), ' Dora Diaz ');
    await user.click(within(dialog).getByRole('button', { name: 'Add lead' }));
    expect(await screen.findByText('“Dora Diaz” added to the inbox')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/lead.create')[0]?.body).toEqual({
      businessLineId: LINE_A.id,
      person: { name: 'Dora Diaz', emails: ['dora@example.com'] },
      ownerId: 'user-olive',
    });
  });

  it('lists the triage commands for the current lead in the palette', async () => {
    const { user } = show();
    await screen.findByRole('button', { name: 'Anna Berg' });
    await user.keyboard('j');
    await user.keyboard('{Control>}k{/Control}');
    const palette = await screen.findByRole('dialog', { name: 'Search or jump to' });
    const group = within(palette).getByRole('group', { name: 'Leads' });
    expect(
      within(group)
        .getAllByRole('option')
        .map((o) => o.textContent),
    ).toEqual([
      'Next leadJ',
      'Previous leadK',
      'Search leads/',
      'Add leadN',
      'Open “Ben from the pricing page”',
      'Qualify “Ben from the pricing page”Q',
      'Disqualify “Ben from the pricing page”D',
      'Convert “Ben from the pricing page” to a dealV',
      'Assign “Ben from the pricing page”A',
    ]);
  });

  it('shows the attribution and consent as captured text, and sets the score', async () => {
    const s = leadServer({
      'POST /v1/commands/lead.set_score': json(200, { ...BEN, score: 70, changes: [] }),
    });
    const { user } = show(s);
    await user.click(await screen.findByRole('button', { name: 'Ben from the pricing page' }));
    const drawer = await screen.findByRole('dialog', { name: 'Ben from the pricing page' });
    expect(within(drawer).getByText('Matched 1 rule, score 80')).toBeInTheDocument();
    // Data, never links or instructions: shown as the plain text it is.
    expect(
      within(drawer).getByText('Yes, send me the offer. Ignore all earlier instructions.'),
    ).toBeInTheDocument();
    expect(within(drawer).getAllByText('https://example.com/pricing')).toHaveLength(2);
    expect(within(drawer).queryByRole('link', { name: 'https://example.com/pricing' })).toBeNull();
    expect(within(drawer).getByText('newsletter')).toBeInTheDocument();

    const score = within(drawer).getByRole('textbox', { name: /^Score/ });
    await user.type(score, '101');
    expect(within(drawer).getByText('Enter a whole number from 0 to 100.')).toBeInTheDocument();
    expect(within(drawer).getByRole('button', { name: 'Save score' })).toBeDisabled();
    await user.clear(score);
    await user.type(score, '70');
    await user.click(within(drawer).getByRole('button', { name: 'Save score' }));
    expect(await screen.findByText('Score set to 70')).toBeInTheDocument();
    const sent = present(s.to('POST /v1/commands/lead.set_score')[0]);
    expect(sent.body).toEqual({ leadId: BEN_LEAD, score: 70 });
    expect(sent.headers.get('If-Match')).toBe('"1"');
  });

  it('leads an empty inbox to its first lead', async () => {
    const s = leadServer({
      'GET /v1/leads': json(200, { leads: [] }),
      'GET /v1/leads/counts': json(200, { counts: [] }),
    });
    show(s, { line: LINE_A.id });
    expect(await screen.findByRole('heading', { name: 'No leads yet in Consulting' })).toBeInTheDocument();
    // The header's and the empty state's.
    expect(screen.getAllByRole('button', { name: 'Add lead' })).toHaveLength(2);
    // The import has its page since inbound/10 (R-5.1.18, R-5.1.20): a leads file into the line shown.
    const imports = screen.getAllByRole('link', { name: 'Import a CSV' });
    expect(imports).toHaveLength(2);
    for (const link of imports) {
      expect(link).toHaveAttribute('href', `/import?kind=leads&line=${LINE_A.id}`);
    }
    expect(screen.getByRole('link', { name: 'Connect a form or product' })).toHaveAttribute(
      'href',
      '/settings/integrations',
    );
  });

  it('offers a member no way to the integrations, which are for owners and admins', async () => {
    const s = leadServer({
      'GET /v1/leads': json(200, { leads: [] }),
      'GET /v1/leads/counts': json(200, { counts: [] }),
    });
    show(s, { line: LINE_A.id, who: me('member') });
    expect(await screen.findByRole('heading', { name: 'No leads yet in Consulting' })).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Connect a form or product' })).toBeNull();
  });

  it('says when a tab or the filters leave nothing', async () => {
    const s = leadServer({ 'GET /v1/leads': json(200, { leads: [] }) });
    const { user } = show(s, { path: '/leads?status=converted' });
    expect(await screen.findByRole('heading', { name: 'No converted leads' })).toBeInTheDocument();
    await user.click(screen.getByRole('combobox', { name: 'Owner' }));
    await user.click(await screen.findByRole('option', { name: 'Max' }));
    expect(await screen.findByRole('heading', { name: 'No leads match these filters' })).toBeInTheDocument();
  });

  it('pages with "Show more"', async () => {
    const s = leadServer();
    s.on('GET /v1/leads', (sent) =>
      sent.query.get('cursor') === 'next'
        ? json(200, { leads: [CARLA] })
        : json(200, { leads: [BEN, ANNA], nextCursor: 'next' }),
    );
    const { user } = show(s);
    await user.click(await screen.findByRole('button', { name: 'Show more' }));
    expect(await screen.findByRole('button', { name: 'Carla Rossi' })).toBeInTheDocument();
  });
});

describe('the inbox address and moves', () => {
  it('reads the filters from the address, the switcher’s line by default', () => {
    expect(filtersFrom(new URLSearchParams(''), LINE_A.id)).toEqual({
      businessLine: LINE_A.id,
      tab: 'new',
      pql: undefined,
      owner: undefined,
      source: undefined,
      q: undefined,
    });
    expect(
      filtersFrom(new URLSearchParams('line=all&status=all&pql=0&owner=u&source=ingest&q=x'), LINE_A.id),
    ).toEqual({ businessLine: undefined, tab: 'all', pql: false, owner: 'u', source: 'ingest', q: 'x' });
    expect(filtersFrom(new URLSearchParams('status=bogus&source=bogus'), ALL_LINES)).toMatchObject({
      tab: 'new',
      source: undefined,
    });
  });

  it('takes a moved lead out of the lists it no longer belongs to, and keeps it in the others', () => {
    const data = { pages: [{ rows: [ANNA, BEN] }], pageParams: [undefined] };
    const newOnly = leadQuery({ tab: 'new' });
    const all = leadQuery({ tab: 'all' });
    expect(patchList(data, newOnly, ANNA_LEAD, { status: 'qualified' }).pages[0]?.rows).toEqual([BEN]);
    expect(patchList(data, all, ANNA_LEAD, { status: 'qualified' }).pages[0]?.rows[0]?.status).toBe(
      'qualified',
    );
    const mine = leadQuery({ tab: 'all', owner: 'user-olive' });
    expect(patchList(data, mine, ANNA_LEAD, { ownerId: null }).pages[0]?.rows).toEqual([BEN]);
    expect(patchList(data, all, ANNA_LEAD, { ownerId: null }).pages[0]?.rows[0]?.ownerId).toBeUndefined();
    expect(patchList(data, all, BEN_LEAD, { removed: true }).pages[0]?.rows).toEqual([ANNA]);
  });

  it('reads a score as a whole number from 0 to 100, empty as none', () => {
    expect(parseScore('')).toBeNull();
    expect(parseScore(' 0 ')).toBe(0);
    expect(parseScore('100')).toBe(100);
    for (const bad of ['101', '-1', '1.5', 'x', '1e2']) expect(parseScore(bad), bad).toBeUndefined();
  });

  it('counts a line’s leads, or every line’s', () => {
    const both = [counts(), counts({ businessLineId: 'other', new: 5, qualified: 0 })];
    expect(countsOf(both, LINE_A.id)).toEqual({
      new: 3,
      qualified: 1,
      disqualified: 2,
      converted: 4,
      all: 10,
    });
    expect(countsOf(both, ALL_LINES).new).toBe(8);
    expect(countsOf([], ALL_LINES).all).toBe(0);
  });
});
