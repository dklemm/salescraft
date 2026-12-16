import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { fakeServer, json, LINE_A, LINE_B, me, problem, type FakeServer } from '../test/fakeApi';
import { App } from './App';
import { preloadPages } from './lazy';

function signedIn(who = me('owner')): FakeServer {
  return fakeServer({
    'GET /v1/auth/me': json(200, who),
    'GET /v1/business-lines': json(200, { businessLines: [LINE_A, LINE_B] }),
    'GET /v1/members': json(200, { members: [] }),
    'GET /v1/invites': json(200, { invites: [] }),
    // Today, the home page (R-5.1.15): an empty day in a workspace still being set up.
    'GET /v1/today': json(200, { overdue: [], today: [], dealsWithoutNextActivity: [], rottingDeals: [] }),
    'GET /v1/pipelines': json(200, { pipelines: [] }),
    'GET /v1/people': json(200, { people: [] }),
    'GET /v1/deals': json(200, { deals: [] }),
    // Today's agent panels and the Approvals badge (R-5.1.15, R-5.1.24): nothing waiting, nothing new.
    'GET /v1/proposals': json(200, { proposals: [] }),
    'GET /v1/insights': json(200, { insights: [] }),
  });
}

function open(path: string, s: FakeServer) {
  window.history.replaceState(null, '', path);
  return render(<App api={s.api} locale="en-US" />);
}

// The pages load on first use (app/lazy.tsx; lazy.test.tsx tests that): loaded beforehand here, where
// tests go to them by key presses and clicks.
beforeAll(preloadPages);

// R-5.1.1 (signed out goes to /login), R-5.1.2 (the shell), R-5.2.1 (the person's own locale).
describe('App', () => {
  // R-5.1.22: an MCP client sends the browser to the consent page; signed out, the person signs in
  // first and comes back to it.
  it('comes back to the consent page after sign-in', async () => {
    const request = '01900000-0000-7000-8000-0000000000aa';
    const s = fakeServer({
      'GET /v1/auth/me': problem(401, 'unauthenticated'),
      'POST /v1/auth/login': json(200, me('owner')),
      [`GET /v1/oauth/requests/${request}`]: json(200, {
        id: request,
        clientId: 'https://claude.ai/oauth/mcp-oauth-client-metadata',
        clientKind: 'metadata_document',
        clientName: 'Claude',
        redirectUri: 'https://claude.ai/api/mcp/auth_callback',
        redirectHost: 'claude.ai',
        scopes: ['crm:read'],
        expiresAt: '2099-12-16T10:10:00Z',
      }),
      'GET /v1/agents': json(200, { agents: [] }),
      'GET /v1/business-lines': json(200, { businessLines: [LINE_A] }),
    });
    open(`/connect#request=${request}`, s);
    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeInTheDocument();
    const user = userEvent.setup();
    await user.type(screen.getByRole('textbox', { name: 'Email' }), 'olive@example.com');
    await user.type(screen.getByLabelText('Password'), 'correct horse battery');
    await user.click(screen.getByRole('button', { name: 'Sign in' }));
    expect(await screen.findByRole('heading', { name: 'Connect an app', level: 1 })).toBeInTheDocument();
    expect(window.location.pathname + window.location.hash).toBe(`/connect#request=${request}`);
    expect(await screen.findByText('claude.ai')).toBeInTheDocument();
    expect(sessionStorage.getItem('crm.returnTo')).toBeNull();
  });

  it('sends someone who is not signed in to the sign-in page', async () => {
    open('/members', fakeServer({ 'GET /v1/auth/me': problem(401, 'unauthenticated') }));
    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeInTheDocument();
    expect(window.location.pathname).toBe('/login');
  });

  // R-5.1.2 (rewritten by docs/proposals/design-system.md step 8): the shell is a left sidebar, no
  // longer a top bar. R-5.1.15 (crm-core step 12): Today is the home page, named Today in the navigation.
  it('shows the workspace shell to someone signed in', async () => {
    open('/', signedIn());
    expect(
      await screen.findByRole('heading', { name: 'Welcome, Olive Owner', level: 1 }),
    ).toBeInTheDocument();
    const sidebar = screen.getByRole('complementary', { name: 'Workspace' });
    expect(within(sidebar).getByText('Acme')).toBeInTheDocument();
    expect(within(sidebar).getByRole('link', { name: 'Today' })).toHaveAttribute('aria-current', 'page');
    // The first-run checklist shows once the workspace is known to be empty.
    expect(
      await within(screen.getByRole('main')).findByRole('heading', { name: 'Getting started', level: 2 }),
    ).toBeInTheDocument();
    expect(document.documentElement.lang).toBe('en-US');
  });

  it('goes to a page with its shortcut, g then the letter', async () => {
    open('/', signedIn());
    await screen.findByRole('heading', { name: 'Welcome, Olive Owner' });
    await userEvent.setup().keyboard('gm');
    expect(await screen.findByRole('heading', { name: 'Members', level: 1 })).toBeInTheDocument();
    expect(window.location.pathname).toBe('/members');
  });

  it('runs the shell commands from the palette', async () => {
    open('/nowhere', signedIn());
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: /Search or jump to/ }));
    const palette = await screen.findByRole('dialog', { name: 'Search or jump to' });
    await user.type(within(palette).getByRole('combobox'), 'go to today');
    await user.click(await within(palette).findByRole('option', { name: /^Go to Today/ }));
    expect(await screen.findByRole('heading', { name: 'Welcome, Olive Owner' })).toBeInTheDocument();
    expect(window.location.pathname).toBe('/');
  });

  it('navigates without reloading, and back', async () => {
    open('/', signedIn());
    const user = userEvent.setup();
    await user.click(await screen.findByRole('link', { name: 'Members' }));
    expect(await screen.findByRole('heading', { name: 'Members', level: 1 })).toBeInTheDocument();
    expect(window.location.pathname).toBe('/members');
    window.history.back();
    expect(await screen.findByRole('heading', { name: 'Welcome, Olive Owner' })).toBeInTheDocument();
  });

  // Regression (crm-core/12, found by web/e2e/crm-core/contacts.spec.ts): the error boundary that starts
  // each page afresh was around the shell, so every page change built a new shell, dropping the chosen
  // business line (R-5.1.2: it lasts while the app is open) and any toast a page had just shown.
  it('keeps the chosen business line as the pages change', async () => {
    open('/', signedIn());
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'All lines, business line' }));
    await user.click(await screen.findByRole('menuitemradio', { name: 'Product X' }));
    expect(await screen.findByRole('button', { name: 'Product X, business line' })).toBeInTheDocument();
    await user.click(screen.getByRole('link', { name: 'Members' }));
    expect(await screen.findByRole('heading', { name: 'Members', level: 1 })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Product X, business line' })).toBeInTheDocument();
  });

  // Review web#2 and web#3: a page that fails keeps the shell around its error, adds no second main
  // landmark, is reported once, and the next page renders again.
  it('shows a failing page’s error inside the shell, and renders the next page', async () => {
    // React logs the error it caught; that log is expected here.
    const logged = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    const s = signedIn();
    s.on('POST /v1/client-errors', json(204));
    // An answer of an unexpected shape: Today cannot render its lists.
    s.on('GET /v1/today', json(200, {}));
    open('/', s);
    const main = await screen.findByRole('main');
    expect(await within(main).findByRole('alert')).toHaveTextContent(
      'Something went wrong. Please try again.',
    );
    expect(screen.getAllByRole('main')).toHaveLength(1);
    const sidebar = screen.getByRole('complementary', { name: 'Workspace' });
    await waitFor(() => {
      expect(s.to('POST /v1/client-errors').map((r) => (r.body as { kind: string }).kind)).toEqual([
        'render',
      ]);
    });
    await userEvent.setup().click(within(sidebar).getByRole('link', { name: 'Members' }));
    expect(await screen.findByRole('heading', { name: 'Members', level: 1 })).toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    expect(logged).toHaveBeenCalled();
  });

  // Review web#1: the shell's own parts (the palette's results, the quick-add dialogs) fail outside the
  // page's boundary; the app's boundary then shows the error, and going to another page renders it again.
  it('renders the app again on the next page after the shell itself failed', async () => {
    const logged = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    const s = signedIn();
    s.on('POST /v1/client-errors', json(204));
    // A search result of an unexpected shape: a person without a name breaks the palette.
    s.on('GET /v1/search', json(200, { people: [{ id: 'p-1' }], organisations: [], deals: [] }));
    open('/', s);
    const user = userEvent.setup();
    await user.click(await screen.findByRole('link', { name: 'Members' }));
    await screen.findByRole('heading', { name: 'Members', level: 1 });
    await user.click(screen.getByRole('button', { name: /Search or jump to/ }));
    const palette = await screen.findByRole('dialog', { name: 'Search or jump to' });
    await user.type(within(palette).getByRole('combobox'), 'anna');
    expect(await screen.findByRole('alert')).toHaveTextContent('Something went wrong. Please try again.');
    expect(screen.queryByRole('complementary', { name: 'Workspace' })).not.toBeInTheDocument();
    await waitFor(() => {
      expect(s.to('POST /v1/client-errors').map((r) => (r.body as { kind: string }).kind)).toEqual([
        'render',
      ]);
    });
    act(() => {
      window.history.back();
    });
    expect(
      await screen.findByRole('heading', { name: 'Welcome, Olive Owner', level: 1 }),
    ).toBeInTheDocument();
    expect(screen.getByRole('complementary', { name: 'Workspace' })).toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    expect(logged).toHaveBeenCalled();
  });

  it('has a page for paths it does not know', async () => {
    open('/nowhere', signedIn());
    expect(await screen.findByRole('heading', { name: 'Page not found' })).toBeInTheDocument();
  });

  it('says when the address names no workspace', async () => {
    open('/', fakeServer({ 'GET /v1/auth/me': problem(404, 'workspace_not_found') }));
    expect(await screen.findByRole('alert')).toHaveTextContent("There's no workspace at this address.");
  });

  it("speaks the signed-in person's own language", async () => {
    open('/', signedIn(me('owner', { locale: 'de-DE' })));
    expect(await screen.findByRole('heading', { name: 'Willkommen, Olive Owner' })).toBeInTheDocument();
    expect(document.documentElement.lang).toBe('de-DE');
  });

  it('switches the language from the user menu and saves it as their setting', async () => {
    const s = signedIn();
    s.on('POST /v1/commands/user.set_locale', json(200, { ...me().user, locale: 'fr' }));
    open('/', s);
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: /, account menu$/ }));
    // By keyboard: jsdom has no layout for the pointer's path into the submenu.
    const language = await screen.findByRole('menuitem', { name: 'Language' });
    act(() => {
      language.focus();
    });
    await user.keyboard('{ArrowRight}');
    const french = await screen.findByRole('menuitemradio', { name: 'français' });
    act(() => {
      french.focus();
    });
    await user.keyboard('{Enter}');
    expect(await screen.findByRole('heading', { name: 'Bienvenue, Olive Owner' })).toBeInTheDocument();
    await waitFor(() => {
      expect(s.to('POST /v1/commands/user.set_locale').map((r) => r.body)).toEqual([{ locale: 'fr' }]);
    });
    expect(window.localStorage.getItem('crm.locale')).toBe('fr');
  });

  it('signs out from the user menu', async () => {
    const s = signedIn();
    s.on('POST /v1/auth/logout', json(204));
    open('/', s);
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: /, account menu$/ }));
    s.on('GET /v1/auth/me', problem(401, 'unauthenticated'));
    await user.click(await screen.findByRole('menuitem', { name: 'Sign out' }));
    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeInTheDocument();
    expect(s.to('POST /v1/auth/logout')).toHaveLength(1);
  });

  it('switches the business line from the lines the person may see', async () => {
    open('/', signedIn());
    const user = userEvent.setup();
    const switcher = await screen.findByRole('button', { name: /, business line$/ });
    expect(switcher).toHaveTextContent('All lines');
    await user.click(switcher);
    const items = await screen.findAllByRole('menuitemradio');
    expect(items.map((i) => i.textContent)).toEqual(['All lines', 'Consulting', 'Product X']);
    await user.click(screen.getByRole('menuitemradio', { name: 'Product X' }));
    expect(await screen.findByRole('button', { name: /, business line$/ })).toHaveTextContent('Product X');
  });

  it('says so when there are no business lines yet', async () => {
    const s = signedIn();
    s.on('GET /v1/business-lines', json(200, { businessLines: [] }));
    open('/', s);
    await userEvent.setup().click(await screen.findByRole('button', { name: /, business line$/ }));
    expect(await screen.findByRole('menuitem', { name: 'No business lines yet' })).toHaveAttribute(
      'aria-disabled',
      'true',
    );
  });

  it('serves the pages before sign-in without asking who is signed in first', async () => {
    const s = fakeServer({ 'GET /v1/auth/me': problem(401, 'unauthenticated') });
    open('/forgot-password', s);
    expect(screen.getByRole('heading', { name: 'Reset your password' })).toBeInTheDocument();
    await userEvent.setup().click(screen.getByRole('link', { name: 'Back to sign in' }));
    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeInTheDocument();
  });

  // R-5.1.1: a session that ends while a page is open (expired, or ended by a password reset
  // elsewhere) answers 401 to the next request, whatever it is; the app then goes to sign-in.
  it('goes to sign-in when any request finds the session ended', async () => {
    const s = signedIn();
    s.on(
      'GET /v1/invites',
      json(200, {
        invites: [
          {
            id: 'inv-1',
            email: 'ivy@example.com',
            role: 'member',
            access: { allLines: true, businessLines: [] },
            createdAt: '2026-12-14T10:00:00Z',
            expiresAt: '2099-12-21T10:00:00Z',
          },
        ],
      }),
    );
    s.on('POST /v1/commands/invite.revoke', problem(401, 'unauthenticated'));
    open('/members', s);
    const user = userEvent.setup();
    await user.click(
      await screen.findByRole('button', { name: 'Revoke the invitation for ivy@example.com' }),
    );
    // Revoking asks first (R-5.1.3).
    await user.click(await screen.findByRole('button', { name: 'Revoke invitation' }));
    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeInTheDocument();
    expect(window.location.pathname).toBe('/login');
  });

  it('says when the language could not be saved', async () => {
    const s = signedIn();
    s.on('POST /v1/commands/user.set_locale', problem(500, 'internal'));
    open('/', s);
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: /, account menu$/ }));
    const language = await screen.findByRole('menuitem', { name: 'Language' });
    act(() => {
      language.focus();
    });
    await user.keyboard('{ArrowRight}');
    const french = await screen.findByRole('menuitemradio', { name: 'français' });
    act(() => {
      french.focus();
    });
    await user.keyboard('{Enter}');
    // The setting was not saved: the person is told, and the page keeps their saved language.
    expect(await screen.findByRole('alert')).toHaveTextContent('Something went wrong. Please try again.');
    expect(screen.getByRole('heading', { name: 'Welcome, Olive Owner' })).toBeInTheDocument();
  });

  it('says when signing out failed, and stays', async () => {
    const s = signedIn();
    s.on('POST /v1/auth/logout', problem(500, 'internal', { traceId: 't-9' }));
    open('/', s);
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: /, account menu$/ }));
    await user.click(await screen.findByRole('menuitem', { name: 'Sign out' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Reference: t-9');
    expect(window.location.pathname).toBe('/');
    expect(screen.getByRole('heading', { name: 'Welcome, Olive Owner' })).toBeInTheDocument();
  });

  // CLAUDE.md "Observable, with quiet logs": failures no server log has seen are reported.
  it('reports errors nothing caught', async () => {
    const s = signedIn();
    s.on('POST /v1/client-errors', json(204));
    open('/', s);
    await screen.findByRole('heading', { name: 'Welcome, Olive Owner' });
    window.dispatchEvent(new ErrorEvent('error', { error: new TypeError('x is undefined'), message: 'x' }));
    // The same error again, and an event without its error (the browser's ResizeObserver notice),
    // send nothing more.
    window.dispatchEvent(new ErrorEvent('error', { error: new TypeError('x is undefined'), message: 'x' }));
    window.dispatchEvent(
      new ErrorEvent('error', { message: 'ResizeObserver loop completed with undelivered notifications.' }),
    );
    const rejected = new Event('unhandledrejection') as Event & { reason: unknown };
    rejected.reason = new Error('lost');
    window.dispatchEvent(rejected);
    await waitFor(() => {
      expect(s.to('POST /v1/client-errors').map((r) => r.body)).toEqual([
        { kind: 'unhandled', name: 'TypeError', message: 'x is undefined', path: '/' },
        { kind: 'unhandled', name: 'Error', message: 'lost', path: '/' },
      ]);
    });
  });

  // docs/SPEC.md §5.3: what the CSP blocked is reported while the app runs, and no longer once it is gone.
  it('reports CSP violations', async () => {
    const s = signedIn();
    s.on('POST /v1/client-errors', json(204));
    const { unmount } = open('/', s);
    await screen.findByRole('heading', { name: 'Welcome, Olive Owner' });
    const violation = (blockedURI: string) =>
      Object.assign(new Event('securitypolicyviolation', { bubbles: true }), {
        effectiveDirective: 'style-src-elem',
        blockedURI,
      });
    document.dispatchEvent(violation('inline'));
    unmount();
    document.dispatchEvent(violation('https://elsewhere.example/a.css'));
    await waitFor(() => {
      expect(s.to('POST /v1/client-errors').map((r) => r.body)).toEqual([
        { kind: 'csp', name: 'style-src-elem', message: 'inline', path: '/' },
      ]);
    });
  });

  it('reports an answer that is no answer of the API, not the problems the server logged', async () => {
    const s = signedIn();
    s.on('POST /v1/client-errors', json(204));
    s.on('GET /v1/members', new Response('<html>bad gateway</html>', { status: 502 }));
    s.on('GET /v1/invites', problem(500, 'internal', { traceId: 't-1' }));
    open('/members', s);
    await waitFor(
      () => {
        expect(screen.getAllByRole('alert')).toHaveLength(2);
      },
      { timeout: 10_000 },
    );
    const reports = s.to('POST /v1/client-errors').map((r) => r.body);
    expect(reports).toEqual([
      { kind: 'network', name: 'ApiError', message: '502 network', path: '/members', status: 502 },
    ]);
  }, 15_000);
});
