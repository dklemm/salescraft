import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import type { Me } from '../../api/client';
import { fakeServer, json, me, member, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { CommandProvider } from '../../ui/command';
import type { Locale } from '../../i18n/locales';
import { Home } from './Home';

const OLIVE = member('Olive', 'owner', undefined, 'user-olive');
const INVITE = {
  id: 'inv-1',
  email: 'ivy@example.com',
  role: 'member',
  access: { allLines: true, businessLines: [] },
  createdAt: '2026-12-14T10:00:00Z',
  expiresAt: '2099-12-21T10:00:00Z',
};

function server({ members = [OLIVE], invites = [] as unknown[] } = {}): FakeServer {
  return fakeServer({
    'GET /v1/members': json(200, { members }),
    'GET /v1/invites': json(200, { invites }),
  });
}

function renderHome(s: FakeServer, who: Me = me(), locale: Locale = 'en-US') {
  return renderWith(
    <CommandProvider apple={false}>
      <Home me={who} />
    </CommandProvider>,
    s.api,
    { locale },
  );
}

const steps = () => within(screen.getByRole('list')).getAllByRole('listitem');

// docs/SPEC.md R-5.1.2: Home is a getting-started page until the CRM's own views come
// (docs/assumptions/design-system.md#a7).
describe('Home', () => {
  it('welcomes the reader and lists the first steps', async () => {
    renderHome(server());
    expect(screen.getByRole('heading', { level: 1, name: 'Welcome, Olive Owner' })).toBeInTheDocument();
    expect(screen.getByText('A few first steps to get Acme going.')).toBeInTheDocument();
    expect(screen.getByRole('heading', { level: 2, name: 'Getting started' })).toBeInTheDocument();
    expect(steps().map((s) => within(s).getByRole('heading', { level: 3 }).textContent)).toEqual([
      'Invite your team',
      'Get around with the keyboard',
    ]);
    // Alone and no one invited: the step is still to do.
    const invite = await screen.findByRole('link', { name: 'Invite people' });
    expect(invite).toHaveAttribute('href', '/members');
    expect(screen.queryByText('Done')).not.toBeInTheDocument();
  });

  it('marks inviting the team done once there is another member', async () => {
    renderHome(server({ members: [OLIVE, member('Ada', 'member')] }));
    expect(await screen.findByText('Done')).toBeInTheDocument();
    expect(screen.getByText('Someone besides you has joined or been invited.')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'See members' })).toHaveAttribute('href', '/members');
    expect(screen.queryByRole('link', { name: 'Invite people' })).not.toBeInTheDocument();
  });

  it('marks inviting the team done once someone is invited', async () => {
    renderHome(server({ invites: [INVITE] }));
    expect(await screen.findByText('Done')).toBeInTheDocument();
  });

  // Assumed 2026-12-15, not confirmed (docs/assumptions/design-system.md): an expired invitation lets
  // nobody in, so it does not count as "invited" (R-5.1.2).
  it('keeps inviting the team to do when the only invitation has expired', async () => {
    const s = server({ invites: [{ ...INVITE, expiresAt: '2026-12-01T10:00:00Z' }] });
    renderHome(s);
    await waitFor(() => {
      expect(s.to('GET /v1/invites')).toHaveLength(1);
    });
    expect(await screen.findByRole('link', { name: 'Invite people' })).toHaveAttribute('href', '/members');
    expect(screen.queryByText('Done')).not.toBeInTheDocument();
  });

  it('leads to the members page', async () => {
    renderHome(server());
    await userEvent.setup().click(await screen.findByRole('link', { name: 'Invite people' }));
    expect(window.location.pathname).toBe('/members');
  });

  it('does not offer inviting to a member, who may not invite, nor ask for the invitations', async () => {
    const s = server();
    renderHome(s, me('member'));
    expect(steps().map((s) => within(s).getByRole('heading', { level: 3 }).textContent)).toEqual([
      'Get around with the keyboard',
    ]);
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Open search' })).toBeInTheDocument();
    });
    expect(s.to('GET /v1/invites')).toEqual([]);
    expect(s.to('GET /v1/members')).toEqual([]);
  });

  it('points at the palette with its keys, and opens it and the shortcut list', async () => {
    renderHome(server());
    const user = userEvent.setup();
    const step = steps()[1];
    if (step === undefined) throw new Error('no palette step');
    expect(step).toHaveTextContent('Press these keys anywhere to search or jump to a page: CtrlK');
    await user.click(within(step).getByRole('button', { name: 'Open search' }));
    expect(await screen.findByRole('dialog', { name: 'Search or jump to' })).toBeInTheDocument();
    await user.keyboard('{Escape}');
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
    await user.click(within(step).getByRole('button', { name: 'All shortcuts' }));
    expect(await screen.findByRole('dialog', { name: 'Keyboard shortcuts' })).toBeInTheDocument();
  });

  it('speaks the reader’s language', async () => {
    renderHome(server(), me('owner'), 'fr');
    expect(screen.getByRole('heading', { level: 1, name: 'Bienvenue, Olive Owner' })).toBeInTheDocument();
    expect(screen.getByRole('heading', { level: 2, name: 'Pour bien démarrer' })).toBeInTheDocument();
    expect(await screen.findByRole('link', { name: 'Inviter des personnes' })).toBeInTheDocument();
  });
});
