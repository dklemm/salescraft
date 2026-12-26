import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { fakeServer, json, LINE_A, LINE_B, me, problem, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { keys } from '../../api/queries';
import { listed } from '../approvals/fixtures';
import { browser } from '../auth/api';
import { NAV, isCurrent, visibleNav } from './nav';
import { NotFound } from './NotFound';
import { useSelectedLine } from './selectedLine';
import { Shell } from './Shell';

function LineProbe() {
  const { line } = useSelectedLine();
  return <output aria-label="Scoped to">{line}</output>;
}

function server(): FakeServer {
  return fakeServer({
    'GET /v1/business-lines': json(200, { businessLines: [LINE_A, LINE_B] }),
  });
}

function renderShell(s: FakeServer, { path = '/', apple = false } = {}) {
  return renderWith(
    <Shell me={me()} apple={apple}>
      <h1>The page</h1>
    </Shell>,
    s.api,
    { path },
  );
}

function nthItem(items: HTMLElement[], index: number): HTMLElement {
  const item = items[index];
  if (item === undefined) throw new Error(`no item at ${String(index)}`);
  return item;
}

const sidebar = () => screen.getByRole('complementary', { name: 'Workspace' });

async function openPalette(user: ReturnType<typeof userEvent.setup>) {
  await user.click(within(sidebar()).getByRole('button', { name: /^Search or jump to/ }));
  return screen.findByRole('dialog', { name: 'Search or jump to' });
}

async function runCommand(user: ReturnType<typeof userEvent.setup>, label: string) {
  const palette = await openPalette(user);
  await user.type(within(palette).getByRole('combobox'), label);
  await user.click(await within(palette).findByRole('option', { name: new RegExp(`^${label}`) }));
  await waitFor(() => {
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });
}

// docs/SPEC.md R-5.1.2 (the shell), R-5.1.4 (the theme switch), R-5.1.5 (the palette and shortcuts).
describe('Shell', () => {
  it('has a sidebar with the workspace, the line switcher, search, the pages and the user menu', async () => {
    renderShell(server(), { path: '/members' });
    const side = sidebar();
    expect(within(side).getByText('Acme')).toBeInTheDocument();
    expect(await within(side).findByRole('button', { name: /, business line$/ })).toHaveTextContent(
      'All lines',
    );
    const search = within(side).getByRole('button', { name: /^Search or jump to/ });
    expect(search).toHaveTextContent('Search or jump to…CtrlK');
    expect(search).toHaveAttribute('aria-keyshortcuts', 'Control+K');
    const nav = within(side).getByRole('navigation', { name: 'Main' });
    const links = within(nav).getAllByRole('link');
    // R-5.1.2 (crm-core/09): the pages with a route, Settings for owners and admins. People and
    // Organisations come from features/contacts/routes.tsx (crm-core/10), Deals from
    // features/deals/routes.tsx (crm-core/11). Today, the home page, from features/today/routes.tsx
    // (crm-core/12, R-5.1.15), named Today. Leads, the inbox, from features/leads/routes.tsx (inbound/03,
    // R-5.1.18), after Today. Lists from features/lists/routes.tsx (inbound/12, R-5.1.21), after
    // Organizations. Approvals from features/approvals/routes.tsx (agents/11, R-5.1.24), after Lists.
    // Insights from features/insights/routes.tsx (agents/12, R-5.1.26), after Approvals. Reports from
    // features/reports/routes.tsx (reports/06, R-5.1.27), after Insights.
    expect(links.map((l) => l.textContent)).toEqual([
      'Today',
      'Leads',
      'Deals',
      'People',
      'Organizations',
      'Lists',
      'Approvals',
      'Insights',
      'Reports',
      'Members',
      'Settings',
    ]);
    expect(links.map((l) => l.getAttribute('href'))).toEqual([
      '/',
      '/leads',
      '/deals',
      '/people',
      '/organisations',
      '/lists',
      '/approvals',
      '/insights',
      '/reports',
      '/members',
      '/settings',
    ]);
    expect(within(nav).getByRole('link', { name: 'Members' })).toHaveAttribute('aria-current', 'page');
    expect(within(nav).getByRole('link', { name: 'Today' })).not.toHaveAttribute('aria-current');
    expect(within(side).getByRole('button', { name: /, account menu$/ })).toHaveTextContent('Olive Owner');
    expect(screen.getByRole('main')).toHaveTextContent('The page');
  });

  // WCAG 2.5.3 (label in name; axe label-content-name-mismatch, found by web/e2e/a11y.spec.ts): the
  // switcher's and the user menu's names start with the text they show, whichever line is chosen.
  it('names the line switcher and the user menu by the text they show', async () => {
    renderShell(server());
    const user = userEvent.setup();
    const switcher = await within(sidebar()).findByRole('button', { name: /, business line$/ });
    expect(switcher).toHaveAccessibleName('All lines, business line');
    expect(switcher).toHaveTextContent(/^All lines$/);
    await runCommand(user, 'Switch to Product X');
    expect(within(sidebar()).getByRole('button', { name: /, business line$/ })).toHaveAccessibleName(
      'Product X, business line',
    );
    // The user menu is named by its content, not an aria-label: axe reads the avatar's initials as
    // visible text, so an aria-label ("Olive Owner, account menu") would not contain "OO Olive Owner".
    const account = within(sidebar()).getByRole('button', { name: /, account menu$/ });
    expect(account).not.toHaveAttribute('aria-label');
    expect(account).not.toHaveAttribute('aria-labelledby');
    expect(account).toHaveAccessibleName('Olive Owner, account menu');
    expect(within(account).getByText('Olive Owner')).toBeVisible();
  });

  // R-5.1.12: each line in the switcher with its colour's dot beside its name, the chosen one on the
  // button too; "All lines" has none.
  it('shows each line’s colour beside its name in the line switcher', async () => {
    renderShell(server());
    const user = userEvent.setup();
    const button = await within(sidebar()).findByRole('button', { name: /, business line$/ });
    expect(button.querySelector('[data-colour]')).toBeNull();
    await user.click(button);
    const items = await screen.findAllByRole('menuitemradio');
    expect(
      items.map((i) => [i.textContent, i.querySelector('[data-colour]')?.getAttribute('data-colour')]),
    ).toEqual([
      ['All lines', undefined],
      ['Consulting', 'indigo'],
      ['Product X', 'teal'],
    ]);
    expect(nthItem(items, 2).querySelector('[data-colour] [aria-hidden="true"]')).not.toBeNull();
    await user.click(nthItem(items, 2));
    await waitFor(() => {
      expect(button).toHaveTextContent('Product X');
    });
    expect(button.querySelector('[data-colour]')).toHaveAttribute('data-colour', 'teal');
  });

  it('shows ⌘ on Apple platforms', () => {
    renderShell(server(), { apple: true });
    const search = within(sidebar()).getByRole('button', { name: /^Search or jump to/ });
    expect(search).toHaveTextContent('⌘K');
    expect(search).toHaveAttribute('aria-keyshortcuts', 'Meta+K');
  });

  it('has the toast viewport', () => {
    renderShell(server());
    expect(screen.getByRole('region', { name: 'Notifications (F8)' })).toBeInTheDocument();
  });

  it('switches the theme from the user menu, kept on this browser', async () => {
    renderShell(server());
    const user = userEvent.setup();
    const chooseTheme = async (name: string) => {
      await user.click(within(sidebar()).getByRole('button', { name: /, account menu$/ }));
      // By keyboard: jsdom has no layout for the pointer's path into the submenu.
      const theme = await screen.findByRole('menuitem', { name: 'Theme' });
      act(() => {
        theme.focus();
      });
      await user.keyboard('{ArrowRight}');
      const item = await screen.findByRole('menuitemradio', { name });
      act(() => {
        item.focus();
      });
      await user.keyboard('{Enter}');
      await waitFor(() => {
        expect(screen.queryByRole('menu')).not.toBeInTheDocument();
      });
    };
    await chooseTheme('Dark');
    expect(document.documentElement).toHaveAttribute('data-theme', 'dark');
    expect(window.localStorage.getItem('crm.theme')).toBe('dark');
    await chooseTheme('System');
    expect(document.documentElement).not.toHaveAttribute('data-theme');
    expect(window.localStorage.getItem('crm.theme')).toBeNull();
  });

  it('opens the sidebar as a drawer from the slim top bar, and closes it on the way to a page', async () => {
    renderShell(server());
    const user = userEvent.setup();
    const bar = screen.getByRole('banner');
    expect(within(bar).getByText('Acme')).toBeInTheDocument();
    await user.click(within(bar).getByRole('button', { name: 'Open the menu' }));
    const drawer = await screen.findByRole('dialog', { name: 'Acme' });
    expect(within(drawer).getByRole('button', { name: /, business line$/ })).toBeInTheDocument();
    expect(within(drawer).getByRole('button', { name: /, account menu$/ })).toBeInTheDocument();
    await user.click(within(drawer).getByRole('link', { name: 'Members' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
    expect(window.location.pathname).toBe('/members');
  });

  it('closes the drawer before opening the palette from it', async () => {
    renderShell(server());
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Open the menu' }));
    const drawer = await screen.findByRole('dialog', { name: 'Acme' });
    await user.click(within(drawer).getByRole('button', { name: /^Search or jump to/ }));
    await screen.findByRole('dialog', { name: 'Search or jump to' });
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
  });

  it('lists its commands in the palette, by group', async () => {
    renderShell(server());
    const user = userEvent.setup();
    const palette = await openPalette(user);
    const group = (name: string) =>
      within(within(palette).getByRole('group', { name }))
        .getAllByRole('option')
        .map((o) => o.textContent);
    expect(group('Pages')).toEqual([
      'Go to TodayGthenH',
      'Go to LeadsGthenL',
      'Go to DealsGthenD',
      'Go to PeopleGthenP',
      'Go to OrganizationsGthenO',
      'Go to ListsGthenI',
      'Go to ApprovalsGthenA',
      'Go to InsightsGthenN',
      'Go to ReportsGthenR',
      'Go to MembersGthenM',
      'Go to SettingsGthenS',
      // Settings › Agents, for owners and admins, without a letter of its own (agents/11, R-5.1.23).
      'Go to Agents',
      // Settings › Outreach likewise (agents/12, R-5.1.25).
      'Go to Outreach rules',
    ]);
    await waitFor(() => {
      expect(group('Business line')).toEqual([
        'Show all business lines',
        'Switch to Consulting',
        'Switch to Product X',
      ]);
    });
    expect(group('Theme')).toEqual(["Use the system's theme", 'Use the light theme', 'Use the dark theme']);
    expect(group('Language')).toHaveLength(12);
    expect(group('Language')).toContain('Change the language to français');
    expect(group('Account')).toEqual(['Sign out']);
  });

  it('goes to Settings › Agents from the palette', async () => {
    renderShell(server());
    await runCommand(userEvent.setup(), 'Go to Agents');
    expect(window.location.pathname).toBe('/settings/agents');
  });

  it('goes to Settings › Outreach from the palette', async () => {
    renderShell(server());
    await runCommand(userEvent.setup(), 'Go to Outreach rules');
    expect(window.location.pathname).toBe('/settings/outreach');
  });

  // R-5.1.2: the views below the switcher are scoped to the line it shows. A chosen line that drops out
  // of the list (archived, or the person's access to it removed) scopes nothing any more.
  it('falls back to all lines, for the switcher and the pages, when the chosen line leaves the list', async () => {
    const s = server();
    const { client } = renderWith(
      <Shell me={me()} apple={false}>
        <LineProbe />
      </Shell>,
      s.api,
    );
    const user = userEvent.setup();
    const button = await within(sidebar()).findByRole('button', { name: /, business line$/ });
    await user.click(button);
    await user.click(await screen.findByRole('menuitemradio', { name: 'Product X' }));
    await waitFor(() => {
      expect(button).toHaveTextContent('Product X');
    });
    expect(screen.getByRole('status', { name: 'Scoped to' })).toHaveTextContent(LINE_B.id);
    s.on('GET /v1/business-lines', json(200, { businessLines: [LINE_A] }));
    await act(() => client.invalidateQueries({ queryKey: keys.businessLines }));
    await waitFor(() => {
      expect(button).toHaveAccessibleName('All lines, business line');
    });
    expect(screen.getByRole('status', { name: 'Scoped to' })).toHaveTextContent('all');
    // The line coming back (access given back, or unarchived) does not re-scope to it: the person's
    // last visible choice was "All lines".
    s.on('GET /v1/business-lines', json(200, { businessLines: [LINE_A, LINE_B] }));
    await act(() => client.invalidateQueries({ queryKey: keys.businessLines }));
    await user.click(button);
    expect(await screen.findByRole('menuitemradio', { name: 'Product X' })).toBeInTheDocument();
    await user.keyboard('{Escape}');
    expect(button).toHaveAccessibleName('All lines, business line');
    expect(screen.getByRole('status', { name: 'Scoped to' })).toHaveTextContent('all');
  });

  it('switches the business line from the palette', async () => {
    renderShell(server());
    const user = userEvent.setup();
    await within(sidebar()).findByRole('button', { name: /, business line$/ });
    await runCommand(user, 'Switch to Product X');
    expect(within(sidebar()).getByRole('button', { name: /, business line$/ })).toHaveTextContent(
      'Product X',
    );
    await runCommand(user, 'Show all business lines');
    expect(within(sidebar()).getByRole('button', { name: /, business line$/ })).toHaveTextContent(
      'All lines',
    );
  });

  it('switches the theme from the palette', async () => {
    renderShell(server());
    const user = userEvent.setup();
    await runCommand(user, 'Use the light theme');
    expect(document.documentElement).toHaveAttribute('data-theme', 'light');
    expect(window.localStorage.getItem('crm.theme')).toBe('light');
  });

  it('changes the language from the palette and saves it as their setting', async () => {
    const s = server();
    s.on('POST /v1/commands/user.set_locale', json(200, { ...me().user, locale: 'nl' }));
    renderShell(s);
    const user = userEvent.setup();
    await runCommand(user, 'Change the language to Nederlands');
    expect(await screen.findByRole('link', { name: 'Leden' })).toBeInTheDocument();
    await waitFor(() => {
      expect(s.to('POST /v1/commands/user.set_locale').map((r) => r.body)).toEqual([{ locale: 'nl' }]);
    });
  });

  it('says when a language chosen in the palette could not be saved', async () => {
    const s = server();
    s.on('POST /v1/commands/user.set_locale', problem(500, 'internal', { traceId: 't-4' }));
    renderShell(s);
    await runCommand(userEvent.setup(), 'Change the language to Nederlands');
    expect(await within(screen.getByRole('main')).findByRole('alert')).toHaveTextContent('t-4');
  });

  it('signs out from the palette', async () => {
    const s = server();
    s.on('POST /v1/auth/logout', json(204));
    renderShell(s);
    await runCommand(userEvent.setup(), 'Sign out');
    await waitFor(() => {
      expect(window.location.pathname).toBe('/login');
    });
    expect(s.to('POST /v1/auth/logout')).toHaveLength(1);
  });

  // R-4.5.27: in password mode, once the workspace has a provider, anyone links their identity at it
  // from the user menu.
  describe('linking the provider from the user menu', () => {
    async function openMenu() {
      const user = userEvent.setup();
      await user.click(within(sidebar()).getByRole('button', { name: /, account menu$/ }));
      await screen.findByRole('menuitem', { name: 'Sign out' });
      return user;
    }

    it('offers "Link your <name> account" and starts the link', async () => {
      const open = vi.spyOn(browser, 'open').mockImplementation(() => undefined);
      const s = server();
      s.on('GET /v1/auth/methods', json(200, { mode: 'password', oidc: { displayName: 'Acme SSO' } }));
      s.on('POST /v1/auth/oidc/start', json(200, { url: 'https://idp.example.com/authorize?state=s' }));
      renderShell(s);
      await waitFor(() => {
        expect(s.to('GET /v1/auth/methods')).toHaveLength(1);
      });
      const user = await openMenu();
      await user.click(await screen.findByRole('menuitem', { name: 'Link your Acme SSO account' }));
      await waitFor(() => {
        expect(open).toHaveBeenCalledWith('https://idp.example.com/authorize?state=s');
      });
      expect(s.to('POST /v1/auth/oidc/start')[0]?.body).toEqual({ purpose: 'link' });
    });

    it('says when the provider cannot be reached', async () => {
      const s = server();
      s.on('GET /v1/auth/methods', json(200, { mode: 'password', oidc: { displayName: 'Acme SSO' } }));
      s.on('POST /v1/auth/oidc/start', problem(503, 'oidc_unavailable'));
      renderShell(s);
      const user = await openMenu();
      await user.click(await screen.findByRole('menuitem', { name: 'Link your Acme SSO account' }));
      expect(await within(screen.getByRole('main')).findByRole('alert')).toHaveTextContent(
        "We can't reach the identity provider right now.",
      );
    });

    it.each([
      ['without a provider', { mode: 'password' }],
      ['in oidc mode', { mode: 'oidc', oidc: { displayName: 'Acme SSO' } }],
    ])('is not offered %s', async (_, methods) => {
      const s = server();
      s.on('GET /v1/auth/methods', json(200, methods));
      renderShell(s);
      await waitFor(() => {
        expect(s.to('GET /v1/auth/methods')).toHaveLength(1);
      });
      await openMenu();
      expect(screen.queryByRole('menuitem', { name: /^Link your/ })).not.toBeInTheDocument();
    });
  });

  it('goes to the pages with g then their letter, and lists the shortcuts with ?', async () => {
    renderShell(server());
    const user = userEvent.setup();
    await user.keyboard('gm');
    expect(window.location.pathname).toBe('/members');
    await user.keyboard('gh');
    expect(window.location.pathname).toBe('/');
    await user.keyboard('?');
    const overview = await screen.findByRole('dialog', { name: 'Keyboard shortcuts' });
    expect(overview).toHaveTextContent('Go to TodayGthenH');
    expect(overview).toHaveTextContent('Go to MembersGthenM');
  });

  it('speaks the reader’s language', () => {
    renderWith(
      <Shell me={me()} apple={false}>
        <p>x</p>
      </Shell>,
      server().api,
      { locale: 'de-CH' },
    );
    expect(screen.getByRole('complementary', { name: 'Arbeitsbereich' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /^Suchen oder direkt öffnen/ })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Mitglieder' })).toBeInTheDocument();
  });
});

describe('NotFound', () => {
  it('says the page does not exist and leads home', async () => {
    renderWith(<NotFound />, fakeServer().api, { path: '/nowhere' });
    expect(screen.getByRole('heading', { name: 'Page not found' })).toBeInTheDocument();
    await userEvent.setup().click(screen.getByRole('link', { name: 'Go to the home page' }));
    expect(window.location.pathname).toBe('/');
  });
});

// R-5.1.2, R-5.1.18: Leads carries the number of new leads in the line the switcher shows.
describe('the new-leads badge', () => {
  const counts = (businessLineId: string, fresh: number) => ({
    businessLineId,
    new: fresh,
    qualified: 2,
    disqualified: 0,
    converted: 1,
    newPql: 0,
  });

  // Two lines with new leads, so a badge that counted only the first line could not pass; a third with
  // none, where the badge hides.
  const events = { ...LINE_B, id: '01900000-0000-7000-8000-00000000000d', name: 'Events' };
  it('counts every line under "All lines", only the chosen one otherwise, and hides at none', async () => {
    const s = server();
    s.on('GET /v1/business-lines', json(200, { businessLines: [LINE_A, LINE_B, events] }));
    s.on(
      'GET /v1/leads/counts',
      json(200, { counts: [counts(LINE_A.id, 3), counts(LINE_B.id, 2), counts(events.id, 0)] }),
    );
    renderShell(s);
    const nav = within(sidebar()).getByRole('navigation', { name: 'Main' });
    expect(await within(nav).findByRole('link', { name: 'Leads, 5 new' })).toHaveAttribute('href', '/leads');
    const user = userEvent.setup();
    await runCommand(user, 'Switch to Product X');
    expect(await within(nav).findByRole('link', { name: 'Leads, 2 new' })).toHaveTextContent('Leads2');
    await runCommand(user, 'Switch to Events');
    await waitFor(() => {
      expect(within(nav).getByRole('link', { name: 'Leads' })).toHaveTextContent(/^Leads$/);
    });
    await runCommand(user, 'Switch to Consulting');
    expect(await within(nav).findByRole('link', { name: 'Leads, 3 new' })).toHaveTextContent('Leads3');
  });

  // .agents/review-context.md "localisation": numbers go through Intl, so the badge groups digits as
  // the screen reader's text beside it does.
  it('groups the count as the reader’s locale does', async () => {
    const s = server();
    s.on('GET /v1/leads/counts', json(200, { counts: [counts(LINE_A.id, 1234)] }));
    renderWith(
      <Shell me={me()} apple={false}>
        <p>x</p>
      </Shell>,
      s.api,
      { locale: 'de-CH' },
    );
    const nav = within(screen.getByRole('complementary', { name: 'Arbeitsbereich' })).getByRole('navigation');
    const link = await within(nav).findByRole('link', { name: /1['’]234 neu$/ });
    // The visible badge, beside the hidden text.
    expect(within(link).getByText(/^1['’]234$/)).toHaveAttribute('aria-hidden', 'true');
  });

  it('shows nothing when the counts cannot be read', async () => {
    const s = server();
    s.on('GET /v1/leads/counts', problem(500, 'internal'));
    renderShell(s);
    const nav = within(sidebar()).getByRole('navigation', { name: 'Main' });
    await waitFor(() => {
      expect(s.to('GET /v1/leads/counts').length).toBeGreaterThan(0);
    });
    expect(within(nav).getByRole('link', { name: 'Leads' })).toHaveTextContent(/^Leads$/);
  });
});

// R-5.1.2, R-5.1.24: Approvals carries the number of proposals waiting for a decision.
describe('the pending-proposals badge', () => {
  it('counts the waiting proposals, says "99+" past what it reads, and hides at none', async () => {
    const s = server();
    s.on('GET /v1/proposals', json(200, { proposals: [listed({ id: 'p1' }), listed({ id: 'p2' })] }));
    renderShell(s);
    const nav = within(sidebar()).getByRole('navigation', { name: 'Main' });
    expect(await within(nav).findByRole('link', { name: 'Approvals, 2 waiting' })).toHaveTextContent(
      'Approvals2',
    );
    // Only the pending ones are asked for.
    expect(s.to('GET /v1/proposals')[0]?.query.get('status')).toBe('pending');
  });

  it('says there are more than it read', async () => {
    const s = server();
    s.on('GET /v1/proposals', json(200, { proposals: [listed()], nextCursor: 'next' }));
    renderShell(s);
    const nav = within(sidebar()).getByRole('navigation', { name: 'Main' });
    expect(await within(nav).findByRole('link', { name: 'Approvals, 99+ waiting' })).toHaveTextContent(
      'Approvals99+',
    );
  });

  it('shows nothing when none wait or they cannot be read', async () => {
    const s = server();
    s.on('GET /v1/proposals', problem(500, 'internal'));
    renderShell(s);
    await waitFor(() => {
      expect(s.to('GET /v1/proposals').length).toBeGreaterThan(0);
    });
    const nav = within(sidebar()).getByRole('navigation', { name: 'Main' });
    expect(within(nav).getByRole('link', { name: 'Approvals' })).toHaveTextContent(/^Approvals$/);
  });
});

describe('nav', () => {
  it('marks a page current on its own path and the paths below it, Today only on its own', () => {
    expect(isCurrent('/', '/')).toBe(true);
    expect(isCurrent('/', '/members')).toBe(false);
    expect(isCurrent('/members', '/members')).toBe(true);
    expect(isCurrent('/members', '/members/m-1')).toBe(true);
    expect(isCurrent('/members', '/membership')).toBe(false);
  });

  it('gives every page its own path and its own shortcut letter', () => {
    expect(new Set(NAV.map((p) => p.to)).size).toBe(NAV.length);
    expect(new Set(NAV.map((p) => p.key)).size).toBe(NAV.length);
  });

  it('shows the pages the app has a route for that the role may open (R-5.1.2)', () => {
    const all = () => true;
    expect(visibleNav('owner', all).map((p) => p.to)).toEqual([
      '/',
      '/leads',
      '/deals',
      '/people',
      '/organisations',
      '/lists',
      '/approvals',
      '/insights',
      '/reports',
      '/members',
      '/settings',
    ]);
    expect(visibleNav('member', all).map((p) => p.to)).not.toContain('/settings');
    expect(visibleNav('admin', (path) => path !== '/deals').map((p) => p.to)).not.toContain('/deals');
  });

  it('leaves Settings out of a member’s sidebar and palette', async () => {
    renderWith(
      <Shell me={me('member')} apple={false}>
        <p>x</p>
      </Shell>,
      server().api,
    );
    const nav = within(sidebar()).getByRole('navigation', { name: 'Main' });
    expect(
      within(nav)
        .getAllByRole('link')
        .map((l) => l.textContent),
    ).toEqual([
      'Today',
      'Leads',
      'Deals',
      'People',
      'Organizations',
      'Lists',
      'Approvals',
      'Insights',
      'Reports',
      'Members',
    ]);
    const user = userEvent.setup();
    await user.keyboard('gs');
    expect(window.location.pathname).toBe('/');
    // Nor do the palette's pages offer Settings or Settings › Agents (R-5.1.5, R-5.1.23).
    const palette = await openPalette(user);
    const pages = within(within(palette).getByRole('group', { name: 'Pages' }))
      .getAllByRole('option')
      .map((o) => o.textContent);
    expect(pages).toContain('Go to ApprovalsGthenA');
    expect(pages).not.toContain('Go to SettingsGthenS');
    expect(pages).not.toContain('Go to Agents');
    expect(pages).not.toContain('Go to Outreach rules');
  });
});
