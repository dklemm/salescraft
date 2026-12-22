import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { fakeServer, json, me, problem } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { AcceptInvite } from './AcceptInvite';
import { ForgotPassword } from './ForgotPassword';
import { SetPassword } from './SetPassword';

const TOKEN = 'tok_abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG';

// R-5.1.1: the pages before sign-in.
describe('ForgotPassword', () => {
  it('asks for a link and says the same whatever the email', async () => {
    const s = fakeServer({ 'POST /v1/auth/password-reset/request': json(202) });
    renderWith(<ForgotPassword />, s.api, { path: '/forgot-password' });
    const user = userEvent.setup();
    await user.type(screen.getByLabelText('Email'), 'olive@example.com');
    await user.click(screen.getByRole('button', { name: 'Send link' }));
    expect(await screen.findByRole('status')).toHaveTextContent('If olive@example.com has an account here');
    expect(s.to('POST /v1/auth/password-reset/request')[0]?.body).toEqual({ email: 'olive@example.com' });
  });

  it('keeps the button busy while the link is asked for', async () => {
    let answer: (r: Response) => void = () => undefined;
    const s = fakeServer({
      'POST /v1/auth/password-reset/request': () =>
        new Promise<Response>((resolve) => {
          answer = resolve;
        }),
    });
    renderWith(<ForgotPassword />, s.api, { path: '/forgot-password' });
    const user = userEvent.setup();
    await user.type(screen.getByLabelText('Email'), 'olive@example.com');
    await user.click(screen.getByRole('button', { name: 'Send link' }));
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Send link' })).toHaveAttribute('aria-busy', 'true');
    });
    answer(json(202));
    expect(await screen.findByRole('status')).toHaveTextContent('If olive@example.com has an account here');
    expect(screen.queryByRole('button', { name: 'Send link' })).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Back to sign in' })).toHaveAttribute('href', '/login');
  });

  it('says when the server cannot be reached', async () => {
    const s = fakeServer({
      'POST /v1/auth/password-reset/request': () => Promise.reject(new TypeError('offline')),
    });
    renderWith(<ForgotPassword />, s.api, { path: '/forgot-password' });
    const user = userEvent.setup();
    await user.type(screen.getByLabelText('Email'), 'olive@example.com');
    await user.click(screen.getByRole('button', { name: 'Send link' }));
    expect(await screen.findByRole('alert')).toHaveTextContent("We can't reach the server.");
  });
});

describe('SetPassword', () => {
  it('sets a new password with the link, signs in, and drops the token from the address', async () => {
    const s = fakeServer({ 'POST /v1/auth/password-reset/confirm': json(200, me()) });
    renderWith(<SetPassword mode="reset" />, s.api, { path: `/reset-password#token=${TOKEN}` });
    expect(window.location.hash).toBe('');
    const user = userEvent.setup();
    await user.type(screen.getByLabelText('New password'), 'a long enough password');
    await user.click(screen.getByRole('button', { name: 'Save password' }));
    await waitFor(() => {
      expect(window.location.pathname).toBe('/');
    });
    expect(s.to('POST /v1/auth/password-reset/confirm')[0]?.body).toEqual({
      token: TOKEN,
      password: 'a long enough password',
    });
  });

  // The server names where the input broke its rules (docs/SPEC.md §5.3: invalid_input with
  // errors[].location); a short password is body.password.
  const atPassword = { errors: [{ location: 'body.password', message: 'expected length >= 12' }] };
  it.each([
    ['password_link_invalid', 404, {}, 'This link no longer works.'],
    ['invalid_input', 422, atPassword, 'Your password must be 12 to 128 characters long.'],
    ['too_many_attempts', 429, {}, 'The server is busy right now.'],
    // R-4.5.32: a link from before the switch to oidc mode is refused.
    ['password_signin_disabled', 403, {}, 'This workspace no longer uses passwords.'],
  ])('says what %s means', async (code, status, extra, text) => {
    const s = fakeServer({ 'POST /v1/auth/password-reset/confirm': problem(status, code, extra) });
    renderWith(<SetPassword mode="set" />, s.api, { path: `/set-password#token=${TOKEN}` });
    expect(screen.getByRole('heading', { name: 'Set your password' })).toBeInTheDocument();
    const user = userEvent.setup();
    await user.type(screen.getByLabelText('New password'), 'short');
    await user.click(screen.getByRole('button', { name: 'Save password' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(text);
  });

  // R-4.5.32: in oidc mode a new link would never arrive, so the page points to sign-in instead.
  it('points to sign-in, not to a new link, when the workspace no longer uses passwords', async () => {
    const s = fakeServer({
      'POST /v1/auth/password-reset/confirm': problem(403, 'password_signin_disabled'),
    });
    renderWith(<SetPassword mode="reset" />, s.api, { path: `/reset-password#token=${TOKEN}` });
    expect(screen.getByRole('link', { name: 'Request a new link' })).toBeInTheDocument();
    const user = userEvent.setup();
    await user.type(screen.getByLabelText('New password'), 'a long enough password');
    await user.click(screen.getByRole('button', { name: 'Save password' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'This workspace no longer uses passwords. Sign in with its identity provider instead.',
    );
    expect(screen.getByRole('link', { name: 'Go to sign in' })).toHaveAttribute('href', '/login');
    expect(screen.queryByRole('link', { name: 'Request a new link' })).not.toBeInTheDocument();
  });

  it('describes the new password by its rule and lets it be shown', async () => {
    renderWith(<SetPassword mode="reset" />, fakeServer().api, { path: `/reset-password#token=${TOKEN}` });
    expect(screen.getByRole('heading', { level: 1, name: 'Choose a new password' })).toBeInTheDocument();
    const password = screen.getByLabelText('New password');
    expect(password).toHaveAccessibleDescription('12 to 128 characters.');
    expect(password).toHaveAttribute('autoComplete', 'new-password');
    await userEvent.setup().click(screen.getByRole('button', { name: 'Show password' }));
    expect(password).toHaveAttribute('type', 'text');
  });

  it('says when the link has no token', () => {
    renderWith(<SetPassword mode="reset" />, fakeServer().api, { path: '/reset-password' });
    expect(screen.getByRole('alert')).toHaveTextContent('This link is incomplete.');
    expect(screen.getByRole('link', { name: 'Request a new link' })).toHaveAttribute(
      'href',
      '/forgot-password',
    );
  });
});

describe('AcceptInvite', () => {
  it('accepts with a name and a password and signs in', async () => {
    const s = fakeServer({ 'POST /v1/auth/invites/accept': json(200, me('member')) });
    renderWith(<AcceptInvite />, s.api, { path: `/accept-invite#token=${TOKEN}` });
    const user = userEvent.setup();
    await user.type(screen.getByLabelText('Your name'), '  Ivy  ');
    await user.type(screen.getByLabelText('Password'), 'a long enough password');
    await user.click(screen.getByRole('button', { name: 'Accept invitation' }));
    await waitFor(() => {
      expect(window.location.pathname).toBe('/');
    });
    expect(s.to('POST /v1/auth/invites/accept')[0]?.body).toEqual({
      token: TOKEN,
      password: 'a long enough password',
      name: 'Ivy',
    });
  });

  it('accepts without a name (an existing account)', async () => {
    const s = fakeServer({ 'POST /v1/auth/invites/accept': json(200, me('member')) });
    renderWith(<AcceptInvite />, s.api, { path: `/accept-invite#token=${TOKEN}` });
    const user = userEvent.setup();
    await user.type(screen.getByLabelText('Password'), 'my existing password');
    await user.click(screen.getByRole('button', { name: 'Accept invitation' }));
    await waitFor(() => {
      expect(s.to('POST /v1/auth/invites/accept')).toHaveLength(1);
    });
    expect(s.to('POST /v1/auth/invites/accept')[0]?.body).toEqual({
      token: TOKEN,
      password: 'my existing password',
    });
  });

  it.each([
    ['invite_expired', 409, 'This invitation has expired.'],
    ['invite_revoked', 409, 'This invitation was withdrawn.'],
    ['invite_accepted', 409, 'already been accepted'],
    ['already_member', 409, "You're already a member"],
    ['invite_not_found', 404, "This invitation link isn't valid here."],
    ['invalid_credentials', 401, 'already has an account'],
    ['version_conflict', 409, 'Your account changed'],
    ['too_many_attempts', 429, 'Too many attempts.'],
    ['internal', 500, 'Something went wrong.'],
  ])('says what %s means', async (code, status, text) => {
    const s = fakeServer({ 'POST /v1/auth/invites/accept': problem(status, code) });
    renderWith(<AcceptInvite />, s.api, { path: `/accept-invite#token=${TOKEN}` });
    const user = userEvent.setup();
    await user.type(screen.getByLabelText('Password'), 'a long enough password');
    await user.click(screen.getByRole('button', { name: 'Accept invitation' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(text);
  });

  // Regression: an over-long name or token is invalid_input too, and is no password problem.
  it.each([
    [
      'the password',
      [{ location: 'body.password', message: 'expected length >= 12' }],
      'Your password must be',
    ],
    ['the name', [{ location: 'body.name', message: 'expected length <= 200' }], 'Check your entries'],
    ['the token', [{ location: 'body.token', message: 'expected length <= 64' }], 'Check your entries'],
  ])('says invalid_input at %s in its own words', async (_, errors, text) => {
    const s = fakeServer({ 'POST /v1/auth/invites/accept': problem(422, 'invalid_input', { errors }) });
    renderWith(<AcceptInvite />, s.api, { path: `/accept-invite#token=${TOKEN}` });
    const user = userEvent.setup();
    await user.type(screen.getByLabelText('Password'), 'a long enough password');
    await user.click(screen.getByRole('button', { name: 'Accept invitation' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(text);
  });

  it('describes the password field and keeps the button busy while accepting', async () => {
    let answer: (r: Response) => void = () => undefined;
    const s = fakeServer({
      'POST /v1/auth/invites/accept': () =>
        new Promise<Response>((resolve) => {
          answer = resolve;
        }),
    });
    renderWith(<AcceptInvite />, s.api, { path: `/accept-invite#token=${TOKEN}` });
    expect(screen.getByLabelText('Password')).toHaveAccessibleDescription(
      '12 to 128 characters. Already have an account? Enter its password.',
    );
    const user = userEvent.setup();
    await user.type(screen.getByLabelText('Password'), 'a long enough password');
    const button = screen.getByRole('button', { name: 'Accept invitation' });
    await user.click(button);
    await waitFor(() => {
      expect(button).toHaveAttribute('aria-busy', 'true');
    });
    await user.click(button);
    expect(s.to('POST /v1/auth/invites/accept')).toHaveLength(1);
    answer(problem(409, 'invite_expired'));
    expect(await screen.findByRole('alert')).toHaveTextContent('This invitation has expired.');
    expect(button).not.toHaveAttribute('aria-busy');
  });

  it('keeps the name within what the server takes', () => {
    renderWith(<AcceptInvite />, fakeServer().api, { path: `/accept-invite#token=${TOKEN}` });
    expect(screen.getByLabelText('Your name')).toHaveAttribute('maxLength', '200');
  });

  it('quotes the trace id of a failure', async () => {
    const s = fakeServer({
      'POST /v1/auth/invites/accept': problem(500, 'internal', { traceId: 'trace-123' }),
    });
    renderWith(<AcceptInvite />, s.api, { path: `/accept-invite#token=${TOKEN}` });
    const user = userEvent.setup();
    await user.type(screen.getByLabelText('Password'), 'a long enough password');
    await user.click(screen.getByRole('button', { name: 'Accept invitation' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Something went wrong. Please try again. Reference: trace-123',
    );
  });

  it('says when the link has no token', () => {
    renderWith(<AcceptInvite />, fakeServer().api, { path: '/accept-invite' });
    expect(screen.getByRole('alert')).toHaveTextContent('This link is incomplete.');
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });
});
