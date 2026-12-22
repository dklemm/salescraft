import { cleanup, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import type { Locale } from '../../i18n/locales';
import { keys } from '../../api/queries';
import { fakeServer, json, me, problem, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { browser } from './api';
import { CALLBACK_CODES } from './outcome';
import { Login } from './Login';

const PASSWORD = { mode: 'password', oidc: { displayName: 'Acme SSO' } } as const;
const OIDC = { mode: 'oidc', oidc: { displayName: 'Acme SSO' } } as const;

/**
 * The sign-in page once it has read how the workspace signs in (R-4.5.23): password mode unless told
 * otherwise. Resolves when the page shows its title.
 */
async function show(
  s: FakeServer,
  {
    methods = PASSWORD,
    path = '/login',
    locale = 'en-US',
  }: { methods?: object | null; path?: string; locale?: Locale } = {},
) {
  // null: the test answers GET /v1/auth/methods itself.
  if (methods !== null) s.on('GET /v1/auth/methods', json(200, methods));
  const rendered = renderWith(<Login />, s.api, { path, locale });
  await screen.findByRole('heading', { level: 1 });
  return rendered;
}

async function signIn(password = 'a long enough password') {
  const user = userEvent.setup();
  await user.type(screen.getByLabelText('Email'), 'olive@example.com');
  await user.type(screen.getByLabelText('Password'), password);
  await user.click(screen.getByRole('button', { name: 'Sign in' }));
}

// R-5.1.1: signing in, and what each refusal means.
describe('Login', () => {
  it('signs in, keeps who signed in, and goes to the workspace', async () => {
    const server = fakeServer({ 'POST /v1/auth/login': json(200, me()) });
    const { client } = await show(server);
    expect(screen.getByRole('heading', { name: 'Sign in' })).toBeInTheDocument();
    await signIn();
    await waitFor(() => {
      expect(window.location.pathname).toBe('/');
    });
    expect(server.to('POST /v1/auth/login')[0]?.body).toEqual({
      email: 'olive@example.com',
      password: 'a long enough password',
    });
    expect(client.getQueryData(keys.me)).toEqual(me());
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });

  it('says when the email or password is wrong', async () => {
    const server = fakeServer({ 'POST /v1/auth/login': problem(401, 'invalid_credentials') });
    await show(server);
    await signIn('the wrong password');
    expect(await screen.findByRole('alert')).toHaveTextContent('The email or password is incorrect.');
    expect(window.location.pathname).toBe('/login');
  });

  it('says to wait when there were too many attempts', async () => {
    const server = fakeServer({ 'POST /v1/auth/login': problem(429, 'too_many_attempts') });
    await show(server);
    await signIn();
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Too many attempts. Wait a few minutes, then try again.',
    );
  });

  it('says when the server cannot be reached', async () => {
    const server = fakeServer({ 'POST /v1/auth/login': () => Promise.reject(new TypeError('offline')) });
    await show(server);
    await signIn();
    expect(await screen.findByRole('alert')).toHaveTextContent("We can't reach the server.");
  });

  it('speaks the locale it is shown in', async () => {
    const server = fakeServer({ 'POST /v1/auth/login': problem(401, 'invalid_credentials') });
    await show(server, { locale: 'de-DE' });
    const user = userEvent.setup();
    await user.type(screen.getByLabelText('E-Mail-Adresse'), 'olive@example.com');
    await user.type(screen.getByLabelText('Passwort'), 'falsches Passwort');
    await user.click(screen.getByRole('button', { name: 'Anmelden' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('E-Mail-Adresse oder Passwort ist falsch.');
  });

  // design-system step 09: the page is built on the design system's components.
  it('shows the wordmark above a card titled by the page', async () => {
    await show(fakeServer());
    const main = screen.getByRole('main');
    // The product's name: docs/decisions/2026-12-19-the-product-is-called-salescraft.md.
    expect(within(main).getByText('SalesCraft')).toBeInTheDocument();
    expect(within(main).getByRole('heading', { level: 1, name: 'Sign in' })).toBeInTheDocument();
  });

  it('shows the password on request and hides it again', async () => {
    await show(fakeServer());
    const user = userEvent.setup();
    const password = screen.getByLabelText('Password');
    const reveal = screen.getByRole('button', { name: 'Show password' });
    expect(password).toHaveAttribute('type', 'password');
    expect(password).toHaveAttribute('autoComplete', 'current-password');
    expect(reveal).toHaveAttribute('aria-pressed', 'false');
    await user.click(reveal);
    expect(password).toHaveAttribute('type', 'text');
    expect(reveal).toHaveAttribute('aria-pressed', 'true');
    await user.click(reveal);
    expect(password).toHaveAttribute('type', 'password');
  });

  it('keeps the button busy while signing in, and sends once', async () => {
    let answer: (r: Response) => void = () => undefined;
    const server = fakeServer({
      'POST /v1/auth/login': () =>
        new Promise<Response>((resolve) => {
          answer = resolve;
        }),
    });
    await show(server);
    await signIn();
    const button = screen.getByRole('button', { name: 'Sign in' });
    await waitFor(() => {
      expect(button).toHaveAttribute('aria-busy', 'true');
    });
    expect(button).toHaveFocus();
    await userEvent.setup().click(button);
    expect(server.to('POST /v1/auth/login')).toHaveLength(1);
    answer(problem(401, 'invalid_credentials'));
    expect(await screen.findByRole('alert')).toHaveTextContent('The email or password is incorrect.');
    expect(button).not.toHaveAttribute('aria-busy');
  });

  it('links to the password reset', async () => {
    await show(fakeServer());
    expect(screen.getByRole('link', { name: 'Forgot your password?' })).toHaveAttribute(
      'href',
      '/forgot-password',
    );
  });

  it('shows no provider button in password mode, even with a provider set', async () => {
    await show(fakeServer());
    expect(screen.getByLabelText('Email')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Sign in with/ })).not.toBeInTheDocument();
  });

  it('says passwords are off, and shows the provider, when the workspace switched meanwhile', async () => {
    const server = fakeServer({ 'POST /v1/auth/login': problem(403, 'password_signin_disabled') });
    await show(server);
    server.on('GET /v1/auth/methods', json(200, OIDC));
    await signIn();
    expect(await screen.findByRole('button', { name: 'Sign in with Acme SSO' })).toBeInTheDocument();
    expect(screen.queryByLabelText('Password')).not.toBeInTheDocument();
    // What the person is told once the page has turned (R-5.1.1 "says so").
    expect(
      screen.getByText("This workspace signs in with Acme SSO. You don't need a password here."),
    ).toBeInTheDocument();
  });

  it('shows the password form when the methods cannot be read', async () => {
    const server = fakeServer({ 'GET /v1/auth/methods': () => Promise.reject(new TypeError('offline')) });
    await show(server, { methods: null });
    expect(screen.getByLabelText('Email')).toBeInTheDocument();
    expect(server.to('GET /v1/auth/methods')).toHaveLength(1);
  });
});

// R-4.5.18, R-5.1.1: in oidc mode the page offers only the provider.
describe('Login with the provider', () => {
  it('shows only "Sign in with <name>", and starts the sign-in there', async () => {
    const open = vi.spyOn(browser, 'open').mockImplementation(() => undefined);
    const server = fakeServer({
      'POST /v1/auth/oidc/start': json(200, { url: 'https://idp.example.com/authorize?state=s' }),
    });
    await show(server, { methods: OIDC });
    expect(screen.queryByLabelText('Email')).not.toBeInTheDocument();
    expect(screen.queryByLabelText('Password')).not.toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Forgot your password?' })).not.toBeInTheDocument();
    expect(
      screen.getByText("This workspace signs in with Acme SSO. You don't need a password here."),
    ).toBeInTheDocument();
    const button = screen.getByRole('button', { name: 'Sign in with Acme SSO' });
    await userEvent.setup().click(button);
    await waitFor(() => {
      expect(open).toHaveBeenCalledWith('https://idp.example.com/authorize?state=s');
    });
    expect(server.to('POST /v1/auth/oidc/start')[0]?.body).toEqual({ purpose: 'signin' });
    // Busy while the browser leaves.
    expect(button).toHaveAttribute('aria-busy', 'true');
  });

  it.each([
    ['oidc_unavailable', 503, "We can't reach the identity provider right now."],
    ['too_many_attempts', 429, 'Too many attempts.'],
    ['oidc_not_configured', 404, "Sign-in isn't set up for this workspace yet."],
  ])('says what a refused start (%s) means', async (code, status, text) => {
    const open = vi.spyOn(browser, 'open').mockImplementation(() => undefined);
    const server = fakeServer({ 'POST /v1/auth/oidc/start': problem(status, code) });
    await show(server, { methods: OIDC });
    await userEvent.setup().click(screen.getByRole('button', { name: 'Sign in with Acme SSO' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(text);
    expect(open).not.toHaveBeenCalled();
  });

  it('says so when the workspace has no provider to sign in with', async () => {
    await show(fakeServer(), { methods: { mode: 'oidc' } });
    expect(screen.getByRole('alert')).toHaveTextContent("Sign-in isn't set up for this workspace yet.");
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });

  it('speaks the locale it is shown in', async () => {
    await show(fakeServer(), { methods: OIDC, locale: 'de-CH' });
    expect(screen.getByRole('button', { name: 'Mit Acme SSO anmelden' })).toBeInTheDocument();
  });
});

// R-4.5.28: the callback sends a refusal back as /login?error=<code>; the page says it, in both modes.
describe('Login after a refused callback', () => {
  const messages: Record<string, string> = {
    oidc_not_allowed: "This workspace doesn't accept that account.",
    oidc_blocked: 'You were removed from this workspace.',
    oidc_invite_link_needed: `Open the link in your invitation email to join ${window.location.host}.`,
    oidc_failed: "Signing in with the identity provider didn't work.",
    oidc_unavailable: "We can't reach the identity provider right now.",
    password_mode: 'This workspace signs in with email and password again.',
    too_many_attempts: 'Too many attempts.',
    invite_not_found: "This invitation link isn't valid here.",
    invite_accepted: 'This invitation has already been accepted.',
    invite_revoked: 'This invitation was withdrawn.',
    invite_expired: 'This invitation has expired.',
    already_member: "You're already a member of this workspace.",
    identity_taken: 'That account at the identity provider is already linked to someone else.',
    identity_already_linked:
      'Your account is already linked to a different account at the identity provider.',
  };

  it('knows every code the callback sends', () => {
    expect(Object.keys(messages).sort()).toEqual([...CALLBACK_CODES].sort());
  });

  it.each(Object.entries(messages))(
    'says what %s means, and drops it from the address',
    async (code, text) => {
      await show(fakeServer(), { methods: OIDC, path: `/login?error=${code}` });
      expect(screen.getByRole('alert')).toHaveTextContent(text);
      expect(window.location.search).toBe('');
    },
  );

  it('says it above the password form too', async () => {
    await show(fakeServer(), { path: '/login?error=password_mode' });
    expect(screen.getByRole('alert')).toHaveTextContent(
      'This workspace signs in with email and password again.',
    );
    expect(screen.getByLabelText('Email')).toBeInTheDocument();
  });

  it('says something general for a code it does not know', async () => {
    await show(fakeServer(), { methods: OIDC, path: '/login?error=something_new' });
    expect(screen.getByRole('alert')).toHaveTextContent("Signing in didn't work. Try again.");
  });

  it('says it in the locale it is shown in', async () => {
    await show(fakeServer(), { methods: OIDC, path: '/login?error=oidc_blocked', locale: 'fr' });
    expect(screen.getByRole('alert')).toHaveTextContent('Vous avez été retiré de cet espace de travail.');
  });

  it('keeps the old refusal while the browser leaves, and replaces it with a new one', async () => {
    const open = vi.spyOn(browser, 'open').mockImplementation(() => undefined);
    const server = fakeServer({
      'POST /v1/auth/oidc/start': json(200, { url: 'https://idp.example.com/a' }),
    });
    await show(server, { methods: OIDC, path: '/login?error=oidc_failed' });
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Sign in with Acme SSO' }));
    await waitFor(() => {
      expect(open).toHaveBeenCalled();
    });
    expect(screen.getByRole('alert')).toHaveTextContent("Signing in with the identity provider didn't work.");
    cleanup();
    const refused = fakeServer({ 'POST /v1/auth/oidc/start': problem(429, 'too_many_attempts') });
    await show(refused, { methods: OIDC, path: '/login?error=oidc_failed' });
    await userEvent.setup().click(screen.getByRole('button', { name: 'Sign in with Acme SSO' }));
    await waitFor(() => {
      expect(screen.getByRole('alert')).toHaveTextContent('Too many attempts.');
    });
    expect(screen.getAllByRole('alert')).toHaveLength(1);
  });

  it('keeps the old refusal above the password form until the attempt is answered', async () => {
    const server = fakeServer({ 'POST /v1/auth/login': problem(401, 'invalid_credentials') });
    await show(server, { path: '/login?error=password_mode' });
    await signIn();
    await waitFor(() => {
      expect(screen.getByRole('alert')).toHaveTextContent('The email or password is incorrect.');
    });
    expect(screen.getAllByRole('alert')).toHaveLength(1);
  });

  // R-5.1.1: the refusal stays only until the next attempt has its own answer, also when that answer
  // turns the page to the other form.
  it('does not bring the old refusal back when a refused start turns the page to passwords', async () => {
    const server = fakeServer({ 'POST /v1/auth/oidc/start': problem(403, 'password_mode') });
    await show(server, { methods: OIDC, path: '/login?error=oidc_failed' });
    server.on('GET /v1/auth/methods', json(200, PASSWORD));
    await userEvent.setup().click(screen.getByRole('button', { name: 'Sign in with Acme SSO' }));
    expect(await screen.findByLabelText('Password')).toBeInTheDocument();
    expect(screen.queryByText("Signing in with the identity provider didn't work. Try again.")).toBeNull();
  });

  it('does not bring the old refusal back when a refused password turns the page to the provider', async () => {
    const server = fakeServer({ 'POST /v1/auth/login': problem(403, 'password_signin_disabled') });
    await show(server, { path: '/login?error=password_mode' });
    server.on('GET /v1/auth/methods', json(200, OIDC));
    await signIn();
    expect(await screen.findByRole('button', { name: 'Sign in with Acme SSO' })).toBeInTheDocument();
    expect(screen.queryByText('This workspace signs in with email and password again.')).toBeNull();
  });
});
