// docs/SPEC.md R-3.6.5 and docs/assumptions/crm-core.md#a2: marking a deal lost asks for one of the
// workspace's lost reasons (required) and an optional comment, and sends one deal.lose with the version
// read (If-Match); a refusal is said in the dialog, which stays open.
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { json, me, problem, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { ToastProvider } from '../../ui/overlay';
import { ACME, ACME_DEAL, dealServer, LOST_PRICE } from './fixtures';
import { COMMENT_MAX, LostDialog } from './LostDialog';

function show(s: FakeServer = dealServer(), who = me()) {
  const user = userEvent.setup();
  const onOpenChange = vi.fn();
  renderWith(
    <ToastProvider>
      <LostDialog deal={ACME} me={who} open onOpenChange={onOpenChange} />
    </ToastProvider>,
    s.api,
    { path: `/deals/${ACME_DEAL}` },
  );
  return { user, onOpenChange };
}

const dialog = () => screen.getByRole('dialog', { name: 'Mark “Acme rollout” as lost' });
const lost = (s: FakeServer) => s.to('POST /v1/commands/deal.lose');

async function choose(user: ReturnType<typeof userEvent.setup>, reason: string) {
  await user.click(within(dialog()).getByRole('combobox', { name: 'Lost reason' }));
  await user.click(await screen.findByRole('option', { name: reason }));
}

describe('LostDialog', () => {
  it('needs a reason before it sends anything', async () => {
    const s = dealServer();
    const { user } = show(s);
    await waitFor(() => {
      expect(within(dialog()).getByRole('combobox', { name: 'Lost reason' })).toBeEnabled();
    });
    await user.click(within(dialog()).getByRole('button', { name: 'Mark as lost' }));
    expect(within(dialog()).getByText('Choose why the deal was lost.')).toBeInTheDocument();
    expect(lost(s)).toHaveLength(0);
  });

  it('sends the reason and the comment, trimmed, with the version read, then closes with a toast', async () => {
    const s = dealServer({
      'POST /v1/commands/deal.lose': json(200, { ...ACME, status: 'lost', changes: [] }),
    });
    const { user, onOpenChange } = show(s);
    await choose(user, 'Price');
    const comment = within(dialog()).getByRole('textbox', { name: /^Comment/ });
    expect(comment).toHaveAttribute('maxlength', String(COMMENT_MAX));
    await user.type(comment, '  Went with a cheaper offer  ');
    await user.click(within(dialog()).getByRole('button', { name: 'Mark as lost' }));
    expect(await screen.findByText('“Acme rollout” marked as lost')).toBeInTheDocument();
    expect(onOpenChange).toHaveBeenCalledWith(false);
    const sent = lost(s)[0];
    expect(sent?.body).toEqual({
      dealId: ACME_DEAL,
      lostReasonId: LOST_PRICE,
      comment: 'Went with a cheaper offer',
    });
    expect(sent?.headers.get('If-Match')).toBe('"4"');
  });

  it('leaves out a blank comment', async () => {
    const s = dealServer({
      'POST /v1/commands/deal.lose': json(200, { ...ACME, status: 'lost', changes: [] }),
    });
    const { user } = show(s);
    await choose(user, 'Timing');
    await user.type(within(dialog()).getByRole('textbox', { name: /^Comment/ }), '   ');
    await user.click(within(dialog()).getByRole('button', { name: 'Mark as lost' }));
    await waitFor(() => {
      expect(lost(s)).toHaveLength(1);
    });
    expect(lost(s)[0]?.body).toEqual({
      dealId: ACME_DEAL,
      lostReasonId: '01900000-0000-7000-8000-0000000000aa',
    });
  });

  it.each([
    ['lost_reason_archived', 409, 'That lost reason is no longer in use. Choose another.'],
    ['deal_closed', 409, 'This deal is won or lost. Reopen it first.'],
    [
      'version_conflict',
      409,
      'Someone else changed this deal in the meantime. Reload the page and try again.',
    ],
  ])('says %s in the dialog, which stays open', async (code, status, message) => {
    const s = dealServer({ 'POST /v1/commands/deal.lose': problem(status, code) });
    const { user, onOpenChange } = show(s);
    await choose(user, 'Price');
    await user.click(within(dialog()).getByRole('button', { name: 'Mark as lost' }));
    expect(await within(dialog()).findByRole('alert')).toHaveTextContent(message);
    expect(onOpenChange).not.toHaveBeenCalledWith(false);
  });

  it('says when there are no lost reasons, and leads owners and admins to the settings', async () => {
    show(dealServer({ 'GET /v1/lost-reasons': json(200, { lostReasons: [] }) }));
    expect(await within(dialog()).findByText(/There are no lost reasons yet/)).toBeInTheDocument();
    expect(within(dialog()).getByRole('link', { name: 'Add them in the settings' })).toHaveAttribute(
      'href',
      '/settings/lost-reasons',
    );
  });

  it('offers members no settings link', async () => {
    show(dealServer({ 'GET /v1/lost-reasons': json(200, { lostReasons: [] }) }), me('member'));
    expect(await within(dialog()).findByText(/There are no lost reasons yet/)).toBeInTheDocument();
    expect(within(dialog()).queryByRole('link')).toBeNull();
  });
});
