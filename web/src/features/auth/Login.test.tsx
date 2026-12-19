import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { keys } from '../../api/queries';
import { fakeServer, json, me, problem } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { Login } from './Login';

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
    const { client } = renderWith(<Login />, server.api, { path: '/login' });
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
    renderWith(<Login />, server.api, { path: '/login' });
    await signIn('the wrong password');
    expect(await screen.findByRole('alert')).toHaveTextContent('The email or password is incorrect.');
    expect(window.location.pathname).toBe('/login');
  });

  it('says to wait when there were too many attempts', async () => {
    const server = fakeServer({ 'POST /v1/auth/login': problem(429, 'too_many_attempts') });
    renderWith(<Login />, server.api, { path: '/login' });
    await signIn();
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Too many attempts. Wait a few minutes, then try again.',
    );
  });

  it('says when the server cannot be reached', async () => {
    const server = fakeServer({ 'POST /v1/auth/login': () => Promise.reject(new TypeError('offline')) });
    renderWith(<Login />, server.api, { path: '/login' });
    await signIn();
    expect(await screen.findByRole('alert')).toHaveTextContent("We can't reach the server.");
  });

  it('speaks the locale it is shown in', async () => {
    const server = fakeServer({ 'POST /v1/auth/login': problem(401, 'invalid_credentials') });
    renderWith(<Login />, server.api, { path: '/login', locale: 'de-DE' });
    const user = userEvent.setup();
    await user.type(screen.getByLabelText('E-Mail-Adresse'), 'olive@example.com');
    await user.type(screen.getByLabelText('Passwort'), 'falsches Passwort');
    await user.click(screen.getByRole('button', { name: 'Anmelden' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('E-Mail-Adresse oder Passwort ist falsch.');
  });

  // design-system step 09: the page is built on the design system's components.
  it('shows the wordmark above a card titled by the page', () => {
    renderWith(<Login />, fakeServer().api, { path: '/login' });
    const main = screen.getByRole('main');
    // The product's name: docs/decisions/2026-12-19-the-product-is-called-salescraft.md.
    expect(within(main).getByText('SalesCraft')).toBeInTheDocument();
    expect(within(main).getByRole('heading', { level: 1, name: 'Sign in' })).toBeInTheDocument();
  });

  it('shows the password on request and hides it again', async () => {
    renderWith(<Login />, fakeServer().api, { path: '/login' });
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
    renderWith(<Login />, server.api, { path: '/login' });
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

  it('links to the password reset', () => {
    renderWith(<Login />, fakeServer().api, { path: '/login' });
    expect(screen.getByRole('link', { name: 'Forgot your password?' })).toHaveAttribute(
      'href',
      '/forgot-password',
    );
  });
});
