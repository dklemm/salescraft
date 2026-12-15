// docs/SPEC.md R-3.6.2 to R-3.6.7 and R-5.1.14 (docs/proposals/crm-core.md §3.5, §5): a deal's page. Its
// header (title, line, pipeline, value, status), the stage bar (pressing a stage moves the deal with its
// version), won / lost / reopen, the value with the motion's fields and a motion form whose value is live
// and whose inputs follow the fee type, the details edited with only what changed, the people with their
// roles, delete and restore, and a deal that cannot be found.
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { json, me, problem, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { ToastProvider } from '../../ui/overlay';
import { ANNA_ID, organisation, person } from '../contacts/fixtures';
import { sameMotion } from './DealDialogs';
import { DealDetail } from './DealDetail';
import { dealDraft, dealUpdateBody } from './DealFields';
import { ACME, ACME_DEAL, dealServer, LOST_PRICE, pipeline, PROPOSAL } from './fixtures';
import { rescale, rescaleMotion } from './motionValue';

const DEAL = `GET /v1/deals/${ACME_DEAL}`;

const retainer = {
  ...ACME,
  motion: {
    feeType: 'retainer' as const,
    monthlyFeeMinor: 200_000,
    retainerMonths: 6,
    expectedStart: '2027-01-04',
  },
  valueMinor: 1_200_000,
  weightedValueMinor: 120_000,
  winProbability: 10,
  expectedCloseDate: '2027-02-15',
  tags: ['eu', 'pilot'],
  organisationId: '01900000-0000-7000-8000-0000000000b1',
  people: [
    { personId: ANNA_ID, name: 'Anna Berg', role: 'decision_maker' as const },
    { personId: 'p-ben', name: 'Ben Ode', role: 'champion' as const, deleted: true },
  ],
};

function show(s: FakeServer = dealServer({ [DEAL]: json(200, retainer) }), who = me()) {
  const user = userEvent.setup();
  renderWith(
    <ToastProvider>
      <DealDetail me={who} id={ACME_DEAL} />
    </ToastProvider>,
    s.api,
    { path: `/deals/${ACME_DEAL}` },
  );
  return { user, s };
}

const panel = (name: string) => screen.getByRole('region', { name });
const updates = (s: FakeServer) => s.to('POST /v1/commands/deal.update');

describe('DealDetail', () => {
  it('shows the deal: header, stage bar, value with its motion, details and people', async () => {
    show();
    expect(await screen.findByRole('heading', { level: 1, name: 'Acme rollout' })).toBeInTheDocument();
    expect(await screen.findByText('Consulting projects')).toBeInTheDocument();
    expect(screen.getAllByText('Open').length).toBeGreaterThan(0);

    const stages = screen.getByRole('navigation', { name: 'Stages' });
    expect(
      within(stages)
        .getAllByRole('button')
        .map((b) => b.textContent),
    ).toEqual(['Lead', 'Proposal', 'Negotiation']);
    expect(within(stages).getByRole('button', { name: 'Lead' })).toHaveAttribute('aria-current', 'step');

    const value = panel('Value');
    await waitFor(() => {
      expect(within(value).getAllByText('€12,000.00').length).toBeGreaterThan(0);
    });
    expect(within(value).getByText('Weighted at 10%')).toBeInTheDocument();
    expect(within(value).getByText('€1,200.00')).toBeInTheDocument();
    expect(within(value).getByText('Retainer')).toBeInTheDocument();
    expect(within(value).getByText('€2,000.00')).toBeInTheDocument();
    expect(within(value).getByText('Jan 4, 2027')).toBeInTheDocument();

    const details = panel('Details');
    expect(within(details).getByRole('link', { name: 'Acme AG' })).toHaveAttribute(
      'href',
      '/organisations/01900000-0000-7000-8000-0000000000b1',
    );
    expect(within(details).getByText('Olive')).toBeInTheDocument();
    expect(within(details).getByText('Feb 15, 2027')).toBeInTheDocument();
    expect(within(details).getByText('pilot')).toBeInTheDocument();
    expect(within(details).getByText('Overdue: Dec 10, 2026')).toBeInTheDocument();

    const people = panel('People');
    expect(within(people).getByRole('link', { name: 'Anna Berg' })).toHaveAttribute(
      'href',
      `/people/${ANNA_ID}`,
    );
    expect(within(people).getByText('Decision maker')).toBeInTheDocument();
    expect(within(people).getByText('Champion')).toBeInTheDocument();
    expect(within(people).getByText('Deleted')).toBeInTheDocument();

    expect(screen.getByRole('region', { name: 'Add to the timeline' })).toBeInTheDocument();
  });

  it('moves the deal to a stage pressed in the stage bar, with its version', async () => {
    const s = dealServer({
      [DEAL]: json(200, retainer),
      'POST /v1/commands/deal.move': json(200, { ...retainer, stageId: PROPOSAL, changes: [] }),
    });
    const { user } = show(s);
    const stages = await screen.findByRole('navigation', { name: 'Stages' });
    await user.click(within(stages).getByRole('button', { name: 'Proposal' }));
    expect(await screen.findByText('Moved to Proposal')).toBeInTheDocument();
    const sent = s.to('POST /v1/commands/deal.move')[0];
    expect(sent?.body).toEqual({ dealId: ACME_DEAL, stageId: PROPOSAL });
    expect(sent?.headers.get('If-Match')).toBe('"4"');
    await user.click(within(stages).getByRole('button', { name: 'Lead' }));
    expect(s.to('POST /v1/commands/deal.move')).toHaveLength(1);
  });

  it('says why a stage move was refused', async () => {
    const s = dealServer({
      [DEAL]: json(200, retainer),
      'POST /v1/commands/deal.move': problem(409, 'version_conflict'),
    });
    const { user } = show(s);
    const stages = await screen.findByRole('navigation', { name: 'Stages' });
    await user.click(within(stages).getByRole('button', { name: 'Negotiation' }));
    expect(await within(stages).findByRole('alert')).toHaveTextContent('Someone else changed this deal');
  });

  it('marks an open deal won, or lost with a reason', async () => {
    const s = dealServer({
      [DEAL]: json(200, retainer),
      'POST /v1/commands/deal.win': json(200, { ...retainer, status: 'won', changes: [] }),
      'POST /v1/commands/deal.lose': json(200, { ...retainer, status: 'lost', changes: [] }),
    });
    const { user } = show(s);
    await user.click(await screen.findByRole('button', { name: 'Won' }));
    expect(await screen.findByText('“Acme rollout” marked as won')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/deal.win')[0]?.headers.get('If-Match')).toBe('"4"');

    await user.click(screen.getByRole('button', { name: 'Lost' }));
    const dialog = await screen.findByRole('dialog', { name: 'Mark “Acme rollout” as lost' });
    await user.click(within(dialog).getByRole('combobox', { name: 'Lost reason' }));
    await user.click(await screen.findByRole('option', { name: 'Price' }));
    await user.click(within(dialog).getByRole('button', { name: 'Mark as lost' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/deal.lose')[0]?.body).toEqual({
        dealId: ACME_DEAL,
        lostReasonId: LOST_PRICE,
      });
    });
  });

  it('shows a lost deal’s reason and comment, keeps its stages still, and reopens it', async () => {
    const closed = {
      ...retainer,
      status: 'lost' as const,
      lostAt: '2026-12-12T10:00:00Z',
      lostReasonId: LOST_PRICE,
      lostComment: 'Budget moved to next year',
    };
    const s = dealServer({
      [DEAL]: json(200, closed),
      'POST /v1/commands/deal.reopen': json(200, { ...retainer, changes: [] }),
    });
    const { user } = show(s);
    expect(await screen.findByText(/Lost on Dec 12, 2026\./)).toBeInTheDocument();
    await waitFor(() => {
      expect(screen.getByText(/Reason: Price\./)).toBeInTheDocument();
    });
    expect(screen.getByText('Budget moved to next year')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Won' })).toBeNull();
    for (const b of within(screen.getByRole('navigation', { name: 'Stages' })).getAllByRole('button')) {
      expect(b).toBeDisabled();
    }
    expect(screen.queryByText('Next step')).toBeNull();
    await user.click(screen.getByRole('button', { name: 'Reopen' }));
    expect(await screen.findByText('“Acme rollout” reopened')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/deal.reopen')[0]?.headers.get('If-Match')).toBe('"4"');
  });

  it('shows when a won deal was won', async () => {
    show(dealServer({ [DEAL]: json(200, { ...retainer, status: 'won', wonAt: '2026-12-14T09:00:00Z' }) }));
    expect(await screen.findByText('Won on Dec 14, 2026.')).toBeInTheDocument();
  });

  it('edits the value with the fee type’s inputs and the value live, and sends the whole motion', async () => {
    const s = dealServer({
      [DEAL]: json(200, retainer),
      'POST /v1/commands/deal.update': json(200, { ...retainer, changes: [] }),
    });
    const { user } = show(s);
    await user.click(await screen.findByRole('button', { name: 'Edit value' }));
    const dialog = await screen.findByRole('dialog', { name: 'Value of Acme rollout' });
    const live = within(dialog).getByRole('region', { name: 'Value' });
    await waitFor(() => {
      expect(within(live).getByText('€12,000.00')).toBeInTheDocument();
    });
    expect(within(dialog).getByRole('textbox', { name: 'Monthly fee' })).toHaveValue('2,000.00');

    await user.click(within(dialog).getByRole('combobox', { name: 'Fee type' }));
    await user.click(await screen.findByRole('option', { name: 'Time and materials' }));
    expect(within(dialog).queryByRole('textbox', { name: 'Monthly fee' })).toBeNull();
    expect(
      within(live).getByText('Still needed for the value: Rate and Estimated days or hours.'),
    ).toBeInTheDocument();
    await user.type(within(dialog).getByRole('textbox', { name: 'Rate' }), '1,200');
    await user.type(within(dialog).getByRole('textbox', { name: /^Estimated days or hours/ }), '12.5');
    expect(within(live).getByText('€15,000.00')).toBeInTheDocument();
    expect(within(live).getByText('€1,500.00')).toBeInTheDocument();

    await user.type(within(dialog).getByRole('textbox', { name: /^Estimated days or hours/ }), '55');
    expect(within(dialog).getByText('Enter a number with at most two decimal places.')).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(updates(s)).toHaveLength(0);
    await user.type(
      within(dialog).getByRole('textbox', { name: /^Estimated days or hours/ }),
      '{Backspace}{Backspace}',
    );

    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(await screen.findByText('Value saved')).toBeInTheDocument();
    const sent = updates(s)[0];
    expect(sent?.body).toEqual({
      dealId: ACME_DEAL,
      motion: {
        feeType: 'time_and_materials',
        rateMinor: 120_000,
        estimatedUnits: '12.5',
        expectedStart: '2027-01-04',
      },
    });
    expect(sent?.headers.get('If-Match')).toBe('"4"');
  });

  it('sends nothing when the value was not changed', async () => {
    const s = dealServer({ [DEAL]: json(200, retainer) });
    const { user } = show(s);
    await user.click(await screen.findByRole('button', { name: 'Edit value' }));
    const dialog = await screen.findByRole('dialog', { name: 'Value of Acme rollout' });
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(updates(s)).toHaveLength(0);
  });

  it('shows ARR and TCV live for a SaaS deal, and carries amounts to another currency', async () => {
    const saas = {
      ...retainer,
      motionType: 'saas_sales' as const,
      motion: { mrrMinor: 100_000 },
      valueMinor: 1_200_000,
    };
    const s = dealServer({
      [DEAL]: json(200, saas),
      'GET /v1/pipelines': json(200, { pipelines: [pipeline({ motionType: 'saas_sales' })] }),
      'POST /v1/commands/deal.update': json(200, { ...saas, changes: [] }),
    });
    const { user } = show(s);
    expect(await screen.findByText('Annual recurring revenue')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Edit value' }));
    const dialog = await screen.findByRole('dialog', { name: 'Value of Acme rollout' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Term in months' }), '24');
    const live = within(dialog).getByRole('region', { name: 'Value' });
    expect(within(live).getByText('Total contract value')).toBeInTheDocument();
    expect(within(live).getByText('€24,000.00')).toBeInTheDocument();

    await user.click(within(dialog).getByRole('combobox', { name: 'Currency' }));
    await user.click(await screen.findByRole('option', { name: /^JPY/ }));
    await waitFor(() => {
      expect(within(dialog).getByRole('textbox', { name: 'MRR' })).toHaveValue('1,000');
    });
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(updates(s)).toHaveLength(1);
    });
    expect(updates(s)[0]?.body).toEqual({
      dealId: ACME_DEAL,
      motion: { mrrMinor: 1000, termMonths: 24 },
      currency: 'JPY',
    });
  });

  it('edits the details, sending only what changed', async () => {
    const s = dealServer({
      [DEAL]: json(200, retainer),
      'POST /v1/commands/deal.update': json(200, { ...retainer, changes: [] }),
    });
    const { user } = show(s);
    await user.click(await screen.findByRole('button', { name: 'Edit' }));
    const dialog = await screen.findByRole('dialog', { name: 'Edit Acme rollout' });
    const title = within(dialog).getByRole('textbox', { name: 'Title' });
    await user.clear(title);
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(within(dialog).getByText('Give the deal a title.')).toBeInTheDocument();
    await user.type(title, 'Acme rollout, phase 2');
    const tags = within(dialog).getByRole('textbox', { name: /^Tags/ });
    await user.clear(tags);
    await user.type(tags, 'eu');
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(await screen.findByText('Changes saved')).toBeInTheDocument();
    const sent = updates(s)[0];
    expect(sent?.body).toEqual({ dealId: ACME_DEAL, title: 'Acme rollout, phase 2', tags: ['eu'] });
    expect(sent?.headers.get('If-Match')).toBe('"4"');
  });

  it('builds deal.update from a draft with only what changed', () => {
    const draft = dealDraft(retainer);
    expect(dealUpdateBody(retainer, draft)).toBeNull();
    expect(dealUpdateBody(retainer, { ...draft, tags: 'pilot,  eu ' })).toEqual({
      dealId: ACME_DEAL,
      tags: ['pilot', 'eu'],
    });
    expect(dealUpdateBody(retainer, { ...draft, tags: 'eu, pilot' })).toBeNull();
    expect(
      dealUpdateBody(retainer, {
        ...draft,
        organisationId: null,
        ownerId: null,
        expectedCloseDate: undefined,
      }),
    ).toEqual({
      dealId: ACME_DEAL,
      organisationId: '00000000-0000-0000-0000-000000000000',
      ownerId: '00000000-0000-0000-0000-000000000000',
      expectedCloseDate: '',
    });
    expect(dealUpdateBody(retainer, { ...draft, custom: { budget: 'yes' } })).toEqual({
      dealId: ACME_DEAL,
      custom: { budget: 'yes' },
    });
    expect(sameMotion({ seats: 1 }, { seats: 1 })).toBe(true);
    expect(sameMotion({ seats: 1 }, {})).toBe(false);
    expect(rescale(1234, 2, 0)).toBe(12);
    expect(rescale(1250, 2, 0)).toBe(12);
    expect(rescale(1350, 2, 0)).toBe(14);
    expect(rescale(12, 0, 3)).toBe(12_000);
    expect(rescaleMotion({ mrrMinor: 100, plan: 'x' }, 2, 2)).toEqual({ mrrMinor: 100, plan: 'x' });
  });

  it('adds a person with a role, changes a role and removes a person, each with the version', async () => {
    const s = dealServer({
      [DEAL]: json(200, retainer),
      'GET /v1/people': json(200, { people: [person({ id: 'p-cara', name: 'Cara Diaz' })] }),
      'GET /v1/people/p-cara': json(200, person({ id: 'p-cara', name: 'Cara Diaz' })),
      'POST /v1/commands/deal.add_person': json(200, { ...retainer, changes: [] }),
      'POST /v1/commands/deal.remove_person': json(200, { ...retainer, changes: [] }),
    });
    const { user } = show(s);
    await user.click(await screen.findByRole('button', { name: 'Add person' }));
    const dialog = await screen.findByRole('dialog', { name: 'Add a person to the deal' });
    await user.click(within(dialog).getByRole('button', { name: 'Add' }));
    expect(within(dialog).getByText('Choose a person.')).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: /^Person/ }));
    await user.type(await screen.findByRole('searchbox', { name: 'Find a person' }), 'car');
    await user.click(await screen.findByRole('button', { name: 'Cara Diaz' }));
    await user.click(within(dialog).getByRole('combobox', { name: 'Role' }));
    await user.click(await screen.findByRole('option', { name: 'Influencer' }));
    await user.click(within(dialog).getByRole('button', { name: 'Add' }));
    expect(await screen.findByText('Person added')).toBeInTheDocument();
    const added = s.to('POST /v1/commands/deal.add_person')[0];
    expect(added?.body).toEqual({ dealId: ACME_DEAL, personId: 'p-cara', role: 'influencer' });
    expect(added?.headers.get('If-Match')).toBe('"4"');

    await user.click(screen.getByRole('button', { name: 'Actions for Anna Berg' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Change role' }));
    const roles = await screen.findByRole('dialog', { name: 'Role of Anna Berg' });
    await user.click(within(roles).getByRole('combobox', { name: 'Role' }));
    await user.click(await screen.findByRole('option', { name: 'Blocker' }));
    await user.click(within(roles).getByRole('button', { name: 'Save' }));
    expect(await screen.findByText('Role saved')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/deal.add_person')[1]?.body).toEqual({
      dealId: ACME_DEAL,
      personId: ANNA_ID,
      role: 'blocker',
    });

    await user.click(screen.getByRole('button', { name: 'Actions for Ben Ode' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Remove from deal' }));
    expect(await screen.findByText('Ben Ode removed from the deal')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/deal.remove_person')[0]?.body).toEqual({
      dealId: ACME_DEAL,
      personId: 'p-ben',
    });
  });

  it('says why removing a person was refused', async () => {
    const s = dealServer({
      [DEAL]: json(200, retainer),
      'POST /v1/commands/deal.remove_person': problem(409, 'deal_deleted'),
    });
    const { user } = show(s);
    await user.click(await screen.findByRole('button', { name: 'Actions for Anna Berg' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Remove from deal' }));
    expect(await within(panel('People')).findByRole('alert')).toHaveTextContent(
      'This deal is deleted. Restore it first.',
    );
  });

  it('deletes a deal after asking, and a deleted deal offers only Restore', async () => {
    const s = dealServer({
      [DEAL]: json(200, retainer),
      'POST /v1/commands/deal.delete': json(200, { ...retainer, changes: [] }),
    });
    const { user } = show(s);
    await user.click(await screen.findByRole('button', { name: 'More actions' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Delete' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Delete “Acme rollout”?' });
    await user.click(within(confirm).getByRole('button', { name: 'Delete' }));
    expect(await screen.findByText('“Acme rollout” deleted')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/deal.delete')[0]?.headers.get('If-Match')).toBe('"4"');
  });

  it('shows a deleted deal with Restore and nothing to change', async () => {
    const s = dealServer({
      [DEAL]: json(200, { ...retainer, deletedAt: '2026-12-13T10:00:00Z' }),
      'POST /v1/commands/deal.restore': json(200, { ...retainer, changes: [] }),
    });
    const { user } = show(s);
    expect(await screen.findByText('Deleted on Dec 13, 2026.')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Edit value' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Add person' })).toBeNull();
    expect(screen.queryByRole('region', { name: 'Add to the timeline' })).toBeNull();
    await user.click(screen.getByRole('button', { name: 'Restore' }));
    expect(await screen.findByText('“Acme rollout” restored')).toBeInTheDocument();
  });

  it('says a deal cannot be found', async () => {
    show(dealServer({ [DEAL]: problem(404, 'deal_not_found') }));
    expect(await screen.findByRole('heading', { name: 'Deal not found' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Back to the deals' })).toHaveAttribute('href', '/deals');
  });

  it('shows a deal of an organisation that is not linked by name', async () => {
    show(
      dealServer({
        [DEAL]: json(200, { ...retainer, organisationId: undefined }),
        'GET /v1/organisations/x': json(200, organisation()),
      }),
    );
    await screen.findByRole('heading', { name: 'Details' });
    expect(within(panel('Details')).queryByRole('link')).toBeNull();
  });
  it('shows each stage’s win probability in the stage bar (R-5.1.14), also on a closed deal', async () => {
    show(dealServer({ [DEAL]: json(200, { ...retainer, status: 'won', wonAt: '2026-12-14T09:00:00Z' }) }));
    const stages = await screen.findByRole('navigation', { name: 'Stages' });
    expect(
      within(stages)
        .getAllByRole('listitem')
        .map((item) => item.textContent),
    ).toEqual(['Lead10%', 'Proposal50%', 'Negotiation80%']);
  });

  it('shows seats and months grouped as the reader’s locale writes numbers', async () => {
    const saas = {
      ...retainer,
      motionType: 'saas_sales' as const,
      motion: { mrrMinor: 100_000, seats: 1_500_000, termMonths: 24 },
    };
    show(
      dealServer({
        [DEAL]: json(200, saas),
        'GET /v1/pipelines': json(200, { pipelines: [pipeline({ motionType: 'saas_sales' })] }),
      }),
    );
    expect(
      await within(await screen.findByRole('region', { name: 'Value' })).findByText('1,500,000'),
    ).toBeInTheDocument();
    expect(within(panel('Value')).getByText('24')).toBeInTheDocument();
  });

  // Regression: an input that leaves the form (another fee type) kept its invalid flag, so Save sent
  // nothing and said nothing.
  it('forgets an invalid input of the fee type left behind, and saves the new one', async () => {
    const s = dealServer({
      [DEAL]: json(200, retainer),
      'POST /v1/commands/deal.update': json(200, { ...retainer, changes: [] }),
    });
    const { user } = show(s);
    await user.click(await screen.findByRole('button', { name: 'Edit value' }));
    const dialog = await screen.findByRole('dialog', { name: 'Value of Acme rollout' });
    const months = within(dialog).getByRole('textbox', { name: 'Retainer length in months' });
    await user.clear(months);
    await user.type(months, 'abc');
    expect(within(dialog).getByText('Enter a whole number from 1 to 600.')).toBeInTheDocument();
    await user.click(within(dialog).getByRole('combobox', { name: 'Fee type' }));
    await user.click(await screen.findByRole('option', { name: 'Fixed fee' }));
    await user.type(within(dialog).getByRole('textbox', { name: 'Fixed fee' }), '9,000');
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(updates(s)).toHaveLength(1);
    });
    expect(updates(s)[0]?.body).toEqual({
      dealId: ACME_DEAL,
      motion: { feeType: 'fixed', fixedFeeMinor: 900_000, expectedStart: '2027-01-04' },
    });
  });

  // Regression: an amount typed invalid and then carried to another currency kept its invalid flag.
  it('forgets an invalid amount when another currency is chosen', async () => {
    const saas = { ...retainer, motionType: 'saas_sales' as const, motion: { mrrMinor: 100_000 } };
    const s = dealServer({
      [DEAL]: json(200, saas),
      'GET /v1/pipelines': json(200, { pipelines: [pipeline({ motionType: 'saas_sales' })] }),
      'POST /v1/commands/deal.update': json(200, { ...saas, changes: [] }),
    });
    const { user } = show(s);
    await user.click(await screen.findByRole('button', { name: 'Edit value' }));
    const dialog = await screen.findByRole('dialog', { name: 'Value of Acme rollout' });
    await user.type(within(dialog).getByRole('textbox', { name: 'MRR' }), 'x');
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(updates(s)).toHaveLength(0);
    await user.click(within(dialog).getByRole('combobox', { name: 'Currency' }));
    await user.click(await screen.findByRole('option', { name: /^JPY/ }));
    await waitFor(() => {
      expect(within(dialog).getByRole('textbox', { name: 'MRR' })).toHaveValue('1,000');
    });
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(updates(s)).toHaveLength(1);
    });
    expect(updates(s)[0]?.body).toEqual({ dealId: ACME_DEAL, motion: { mrrMinor: 1000 }, currency: 'JPY' });
  });

  describe('the motion form’s inputs (R-3.4.1)', () => {
    async function editSaas(s: FakeServer) {
      const { user } = show(s);
      await user.click(await screen.findByRole('button', { name: 'Edit value' }));
      return { user, dialog: await screen.findByRole('dialog', { name: 'Value of Acme rollout' }) };
    }
    const saasServer = (motion: Record<string, unknown> = { mrrMinor: 100_000 }) => {
      const saas = { ...retainer, motionType: 'saas_sales' as const, motion };
      return dealServer({
        [DEAL]: json(200, saas),
        'GET /v1/pipelines': json(200, { pipelines: [pipeline({ motionType: 'saas_sales' })] }),
        'POST /v1/commands/deal.update': json(200, { ...saas, changes: [] }),
      });
    };

    it('takes a term of 600 months and refuses 601', async () => {
      const s = saasServer();
      const { user, dialog } = await editSaas(s);
      const term = within(dialog).getByRole('textbox', { name: 'Term in months' });
      await user.type(term, '601');
      expect(within(dialog).getByText('Enter a whole number from 1 to 600.')).toBeInTheDocument();
      await user.click(within(dialog).getByRole('button', { name: 'Save' }));
      expect(updates(s)).toHaveLength(0);
      await user.clear(term);
      await user.type(term, '600');
      expect(within(dialog).queryByText('Enter a whole number from 1 to 600.')).toBeNull();
      await user.click(within(dialog).getByRole('button', { name: 'Save' }));
      await waitFor(() => {
        expect(updates(s)).toHaveLength(1);
      });
      expect(updates(s)[0]?.body).toEqual({
        dealId: ACME_DEAL,
        motion: { mrrMinor: 100_000, termMonths: 600 },
      });
    });

    it('takes 10,000,000 seats and refuses one more, or none', async () => {
      const { user, dialog } = await editSaas(saasServer());
      const seats = within(dialog).getByRole('textbox', { name: 'Seats' });
      await user.type(seats, '10000001');
      expect(within(dialog).getByText('Enter a whole number from 1 to 10000000.')).toBeInTheDocument();
      await user.clear(seats);
      await user.type(seats, '0');
      expect(within(dialog).getByText('Enter a whole number from 1 to 10000000.')).toBeInTheDocument();
      await user.clear(seats);
      await user.type(seats, '10000000');
      expect(within(dialog).queryByText('Enter a whole number from 1 to 10000000.')).toBeNull();
    });

    it('refuses estimated units with more than two places or ten whole digits', async () => {
      const s = dealServer({
        [DEAL]: json(200, {
          ...retainer,
          motion: { feeType: 'time_and_materials' as const, rateMinor: 100_000 },
        }),
      });
      const { user } = show(s);
      await user.click(await screen.findByRole('button', { name: 'Edit value' }));
      const dialog = await screen.findByRole('dialog', { name: 'Value of Acme rollout' });
      const units = within(dialog).getByRole('textbox', { name: /^Estimated days or hours/ });
      await user.type(units, '1.234');
      expect(within(dialog).getByText('Enter a number with at most two decimal places.')).toBeInTheDocument();
      await user.click(within(dialog).getByRole('button', { name: 'Save' }));
      expect(updates(s)).toHaveLength(0);
      await user.clear(units);
      await user.type(units, '12345678901');
      expect(within(dialog).getByText('Enter a number with at most two decimal places.')).toBeInTheDocument();
      await user.clear(units);
      await user.type(units, '1234567890.25');
      expect(within(dialog).queryByText('Enter a number with at most two decimal places.')).toBeNull();
    });

    it('refuses a date that is not a real year-month-day', async () => {
      const s = saasServer();
      const { user, dialog } = await editSaas(s);
      await user.type(within(dialog).getByRole('textbox', { name: /^Trial start/ }), '2027-13-01');
      expect(within(dialog).getByText('Enter a real date as year-month-day.')).toBeInTheDocument();
      await user.click(within(dialog).getByRole('button', { name: 'Save' }));
      expect(updates(s)).toHaveLength(0);
    });

    it('says a value whose ARR passes 10^15 is too large', async () => {
      const { user, dialog } = await editSaas(saasServer({}));
      await user.type(within(dialog).getByRole('textbox', { name: 'MRR' }), '100,000,000,000,000');
      const live = within(dialog).getByRole('region', { name: 'Value' });
      expect(await within(live).findByRole('alert')).toHaveTextContent('This value is too large.');
    });
  });

  describe('says why a command was refused and keeps the dialog open', () => {
    it.each([
      [409, 'version_conflict', 'Someone else changed this deal in the meantime.'],
      [422, 'owner_no_line_access', 'The owner must be a member who can work in this business line.'],
    ])('deal.update of the details: %i %s', async (status, code, text) => {
      const s = dealServer({
        [DEAL]: json(200, retainer),
        'POST /v1/commands/deal.update': problem(status, code),
      });
      const { user } = show(s);
      await user.click(await screen.findByRole('button', { name: 'Edit' }));
      const dialog = await screen.findByRole('dialog', { name: 'Edit Acme rollout' });
      await user.type(within(dialog).getByRole('textbox', { name: 'Title' }), ' 2');
      await user.click(within(dialog).getByRole('button', { name: 'Save' }));
      expect(await within(dialog).findByRole('alert')).toHaveTextContent(text);
      expect(screen.getByRole('dialog', { name: 'Edit Acme rollout' })).toBeInTheDocument();
    });

    it.each([
      [409, 'version_conflict', 'Someone else changed this deal in the meantime.'],
      [422, 'unknown_currency', 'Choose a currency from the list.'],
      [422, 'product_archived', 'That product is no longer offered. Choose another.'],
    ])('deal.update of the value: %i %s', async (status, code, text) => {
      const s = dealServer({
        [DEAL]: json(200, retainer),
        'POST /v1/commands/deal.update': problem(status, code),
      });
      const { user } = show(s);
      await user.click(await screen.findByRole('button', { name: 'Edit value' }));
      const dialog = await screen.findByRole('dialog', { name: 'Value of Acme rollout' });
      const months = within(dialog).getByRole('textbox', { name: 'Retainer length in months' });
      await user.clear(months);
      await user.type(months, '7');
      await user.click(within(dialog).getByRole('button', { name: 'Save' }));
      expect(await within(dialog).findByRole('alert')).toHaveTextContent(text);
      expect(screen.getByRole('dialog', { name: 'Value of Acme rollout' })).toBeInTheDocument();
    });

    it.each([
      [422, 'person_deleted', 'That person or organization no longer exists, or was deleted.'],
      [409, 'deal_deleted', 'This deal is deleted. Restore it first.'],
    ])('deal.add_person: %i %s', async (status, code, text) => {
      const s = dealServer({
        [DEAL]: json(200, retainer),
        'POST /v1/commands/deal.add_person': problem(status, code),
      });
      const { user } = show(s);
      await user.click(await screen.findByRole('button', { name: 'Actions for Anna Berg' }));
      await user.click(await screen.findByRole('menuitem', { name: 'Change role' }));
      const dialog = await screen.findByRole('dialog', { name: 'Role of Anna Berg' });
      await user.click(within(dialog).getByRole('combobox', { name: 'Role' }));
      await user.click(await screen.findByRole('option', { name: 'Blocker' }));
      await user.click(within(dialog).getByRole('button', { name: 'Save' }));
      expect(await within(dialog).findByRole('alert')).toHaveTextContent(text);
      expect(screen.getByRole('dialog', { name: 'Role of Anna Berg' })).toBeInTheDocument();
    });

    it.each([
      [409, 'version_conflict', 'Someone else changed this deal in the meantime.'],
      [409, 'deal_deleted', 'This deal is deleted. Restore it first.'],
    ])('deal.reopen: %i %s', async (status, code, text) => {
      const s = dealServer({
        [DEAL]: json(200, { ...retainer, status: 'won', wonAt: '2026-12-14T09:00:00Z' }),
        'POST /v1/commands/deal.reopen': problem(status, code),
      });
      const { user } = show(s);
      await user.click(await screen.findByRole('button', { name: 'Reopen' }));
      expect(await screen.findByRole('alert')).toHaveTextContent(text);
    });

    it.each([
      [409, 'version_conflict', 'Someone else changed this deal in the meantime.'],
      [409, 'pipeline_archived', "This pipeline is archived and can't be changed."],
    ])('deal.restore: %i %s', async (status, code, text) => {
      const s = dealServer({
        [DEAL]: json(200, { ...retainer, deletedAt: '2026-12-13T10:00:00Z' }),
        'POST /v1/commands/deal.restore': problem(status, code),
      });
      const { user } = show(s);
      await user.click(await screen.findByRole('button', { name: 'Restore' }));
      expect(await screen.findByRole('alert')).toHaveTextContent(text);
    });

    it.each([
      [409, 'version_conflict', 'Someone else changed this deal in the meantime.'],
      [404, 'deal_not_found', "This deal no longer exists, or you can't see it."],
    ])('deal.delete: %i %s', async (status, code, text) => {
      const s = dealServer({
        [DEAL]: json(200, retainer),
        'POST /v1/commands/deal.delete': problem(status, code),
      });
      const { user } = show(s);
      await user.click(await screen.findByRole('button', { name: 'More actions' }));
      await user.click(await screen.findByRole('menuitem', { name: 'Delete' }));
      const confirm = await screen.findByRole('alertdialog', { name: 'Delete “Acme rollout”?' });
      await user.click(within(confirm).getByRole('button', { name: 'Delete' }));
      expect(await within(confirm).findByRole('alert')).toHaveTextContent(text);
      expect(screen.getByRole('alertdialog', { name: 'Delete “Acme rollout”?' })).toBeInTheDocument();
    });
  });
});
