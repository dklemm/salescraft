// docs/SPEC.md R-5.1.28 (Settings › Sign-in), R-4.5.19, R-4.5.23 and R-4.5.31: the provider form with
// its write-only secret, the redirect URI, the empty-domains warning, "Save and check" (save, then the
// link flow), the owner's mode switch whose confirmation says what will happen before OK, the server's
// refusals said where they happened, and the outcome the callback sends back.
import { screen, waitFor, within } from '@testing-library/react';
import userEvent, { type UserEvent } from '@testing-library/user-event';

import type { Me, Schemas } from '../../api/client';
import { fakeServer, json, LINE_A, LINE_B, me, problem, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { ToastProvider } from '../../ui/overlay';
import { browser } from '../auth/api';
import { SettingsPage } from './Settings';
import { LinkOutcome, SignIn } from './SignIn';

type Settings = Schemas['SignInSettings'];
type Provider = Schemas['SignInProvider'];

const REDIRECT = 'https://acme.crm.example.com/v1/auth/oidc/callback';

const PROVIDER: Provider = {
  displayName: 'Acme SSO',
  issuer: 'https://idp.example.com/realms/acme',
  clientId: 'crm',
  hasClientSecret: true,
  secretReadable: true,
  allowedDomains: ['example.com', 'example.org'],
  newcomerAccess: { allLines: false, businessLines: [] },
  version: 3,
  createdAt: '2026-12-22T10:00:00Z',
};

function settings(over: Partial<Settings> = {}, provider: Partial<Provider> | null = {}): Settings {
  return {
    mode: 'password',
    redirectUri: REDIRECT,
    ...(provider === null ? {} : { provider: { ...PROVIDER, ...provider } }),
    ...over,
  };
}

function server(answer: Settings = settings()): FakeServer {
  return fakeServer({
    'GET /v1/settings/sign-in': json(200, answer),
    'GET /v1/business-lines': json(200, { businessLines: [LINE_A, LINE_B] }),
    'POST /v1/commands/oidc_provider.set': (s) =>
      json(200, { ...PROVIDER, ...(s.body as object), version: 4 }),
    'POST /v1/commands/workspace.set_sign_in_mode': (s) =>
      json(200, { mode: (s.body as { mode: string }).mode, version: 2, endedSessions: 2 }),
    'POST /v1/auth/oidc/start': json(200, { url: 'https://idp.example.com/authorize?state=s' }),
  });
}

function show(s = server(), who: Me = me('owner'), path = '/settings/sign-in') {
  const { client } = renderWith(
    <ToastProvider>
      <SettingsPage me={who} forMembers={<LinkOutcome />}>
        <SignIn me={who} />
      </SettingsPage>
    </ToastProvider>,
    s.api,
    { path },
  );
  const user = userEvent.setup();
  return { s, user, client };
}

/** The provider form, once the settings were read. */
async function form() {
  const field = await screen.findByLabelText('Name on the button');
  const card = field.closest('form');
  if (card === null) throw new Error('no provider form');
  return card;
}

function toasts() {
  const region = screen.getByRole('region', { name: 'Notifications (F8)' });
  return within(region)
    .queryAllByRole('listitem')
    .map((toast) => toast.textContent);
}

async function retype(user: UserEvent, field: HTMLElement, text: string) {
  await user.clear(field);
  if (text !== '') await user.type(field, text);
}

describe('Settings › Sign-in', () => {
  describe('the provider form', () => {
    it('sets up a provider: the whole provider, no version, the newcomers’ lines', async () => {
      const { s, user } = show(server(settings({}, null)));
      const f = await form();
      expect(within(f).getByLabelText('Redirect URI')).toHaveValue(REDIRECT);
      expect(within(f).getByRole('button', { name: 'Copy redirect URI' })).toBeInTheDocument();
      await user.type(within(f).getByLabelText('Name on the button'), 'Acme SSO');
      await user.type(within(f).getByLabelText('Issuer URL'), 'https://idp.example.com/realms/acme');
      await user.type(within(f).getByLabelText('Client ID'), 'crm');
      await user.type(within(f).getByLabelText('Client secret'), 's3cret');
      await user.type(within(f).getByLabelText('Allowed email domains'), 'example.com, example.org');
      // Newcomers get no lines unless chosen (R-4.5.18).
      expect(within(f).getByRole('radio', { name: 'Only selected business lines' })).toBeChecked();
      await user.click(within(f).getByRole('checkbox', { name: 'Consulting' }));
      await user.click(within(f).getByRole('button', { name: 'Save' }));
      await waitFor(() => {
        expect(s.to('POST /v1/commands/oidc_provider.set')).toHaveLength(1);
      });
      const sent = s.to('POST /v1/commands/oidc_provider.set')[0];
      expect(sent?.body).toEqual({
        displayName: 'Acme SSO',
        issuer: 'https://idp.example.com/realms/acme',
        clientId: 'crm',
        clientSecret: 's3cret',
        allowedDomains: ['example.com', 'example.org'],
        newcomerAccess: { allLines: false, businessLines: [LINE_A.id] },
      });
      expect(sent?.headers.get('If-Match')).toBeNull();
      await waitFor(() => {
        expect(toasts()).toContain('Identity provider saved.');
      });
    });

    it('lets newcomers have no lines at all, or all of them', async () => {
      const { s, user } = show();
      const f = await form();
      expect(within(f).getByRole('radio', { name: 'Only selected business lines' })).toBeChecked();
      for (const box of await within(f).findAllByRole('checkbox')) expect(box).not.toBeChecked();
      await user.click(within(f).getByRole('radio', { name: 'All business lines, including future ones' }));
      await user.click(within(f).getByRole('button', { name: 'Save' }));
      await waitFor(() => {
        expect(s.to('POST /v1/commands/oidc_provider.set')[0]?.body).toMatchObject({
          newcomerAccess: { allLines: true },
        });
      });
    });

    it('keeps the stored secret: the field starts empty, and an empty one is not sent', async () => {
      const { s, user } = show();
      const f = await form();
      const secret = within(f).getByLabelText('Client secret');
      expect(secret).toHaveValue('');
      expect(secret).toHaveAccessibleDescription(
        'Stored Leave empty to keep the stored secret, or enter a new one.',
      );
      await retype(user, within(f).getByLabelText('Name on the button'), 'Acme login');
      await user.click(within(f).getByRole('button', { name: 'Save' }));
      await waitFor(() => {
        expect(s.to('POST /v1/commands/oidc_provider.set')).toHaveLength(1);
      });
      const sent = s.to('POST /v1/commands/oidc_provider.set')[0];
      expect(sent?.body).not.toHaveProperty('clientSecret');
      expect(sent?.body).toMatchObject({
        displayName: 'Acme login',
        allowedDomains: ['example.com', 'example.org'],
      });
      expect(sent?.headers.get('If-Match')).toBe('"3"');
    });

    // R-5.1.28: a version conflict is shown in the form, so Save sends the version the form was built from.
    it('sends the version the form was read at, after a background refetch', async () => {
      const s = server();
      const { user, client } = show(s);
      const f = await form();
      // Another admin changes the domains; a refetch (a regained focus, say) reads their version.
      s.on(
        'GET /v1/settings/sign-in',
        json(200, settings({}, { allowedDomains: ['example.com', 'example.net'], version: 4 })),
      );
      await client.invalidateQueries({ queryKey: ['sign-in-settings'] });
      expect(s.to('GET /v1/settings/sign-in')).toHaveLength(2);
      await retype(user, within(f).getByLabelText('Name on the button'), 'Acme login');
      await user.click(within(f).getByRole('button', { name: 'Save' }));
      await waitFor(() => {
        expect(s.to('POST /v1/commands/oidc_provider.set')).toHaveLength(1);
      });
      expect(s.to('POST /v1/commands/oidc_provider.set')[0]?.headers.get('If-Match')).toBe('"3"');
    });

    // R-4.5.19 stores the domains normalised; R-5.1.28: Save sends nothing when nothing changed.
    it('shows what was stored after a save, so saving again sends nothing', async () => {
      const s = server();
      s.on('POST /v1/commands/oidc_provider.set', (r) => {
        const body = r.body as Schemas['SetProviderInput'];
        const allowedDomains = (body.allowedDomains ?? []).map((d) => d.toLowerCase()).sort();
        return json(200, { ...PROVIDER, ...body, allowedDomains, version: 4 });
      });
      const { user } = show(s);
      const f = await form();
      const domains = within(f).getByLabelText('Allowed email domains');
      await retype(user, domains, 'B.com, a.com');
      await user.click(within(f).getByRole('button', { name: 'Save' }));
      await waitFor(() => {
        expect(toasts()).toContain('Identity provider saved.');
      });
      expect(domains).toHaveValue('a.com, b.com');
      await user.click(within(f).getByRole('button', { name: 'Save' }));
      expect(s.to('POST /v1/commands/oidc_provider.set')).toHaveLength(1);
    });

    it('keeps password managers from filling the secret with a saved password', async () => {
      show();
      const f = await form();
      expect(within(f).getByLabelText('Client secret')).toHaveAttribute('autocomplete', 'new-password');
    });

    it('takes a button name as long as the server does, and no longer (R-4.5.19)', async () => {
      const { user } = show();
      const f = await form();
      const name = within(f).getByLabelText('Name on the button');
      await retype(user, name, 'x'.repeat(61));
      expect(name).toHaveValue('x'.repeat(60));
    });

    it('asks for the secret again when it no longer opens under the server’s key', async () => {
      show(server(settings({}, { secretReadable: false })));
      const f = await form();
      expect(within(f).getByLabelText('Client secret')).toHaveAccessibleDescription(
        "Enter again The stored secret can no longer be read because the server's key has changed. Enter it again.",
      );
    });

    it('says a public client needs no secret', async () => {
      show(server(settings({}, { hasClientSecret: false, secretReadable: false })));
      const f = await form();
      expect(within(f).getByLabelText('Client secret')).toHaveAccessibleDescription(
        'Leave empty if the provider gave you no secret (a public client).',
      );
    });

    it('warns while the allowed domains are empty', async () => {
      const { user } = show(server(settings({}, { allowedDomains: [] })));
      const f = await form();
      const warning =
        'With no domains, anyone the provider lets in can join with any verified email address.';
      expect(within(f).getByRole('note')).toHaveTextContent(warning);
      await user.type(within(f).getByLabelText('Allowed email domains'), 'example.com');
      expect(within(f).queryByRole('note')).not.toBeInTheDocument();
    });

    it('sends nothing, and says nothing, when nothing changed', async () => {
      const { s, user } = show();
      const f = await form();
      await user.click(within(f).getByRole('button', { name: 'Save' }));
      expect(s.to('POST /v1/commands/oidc_provider.set')).toEqual([]);
      expect(toasts()).toEqual([]);
    });

    it.each([
      ['oidc_issuer_mismatch', 422, "The provider's discovery document gives a different issuer."],
      ['oidc_issuer_unreachable', 422, "We couldn't read the provider's discovery document at this issuer"],
      ['business_line_not_found', 404, 'no longer exists'],
      ['version_conflict', 409, 'Someone else changed this in the meantime.'],
      ['sign_in_mode_oidc', 409, "the issuer and client ID can't change"],
    ])(
      'shows the server’s refusal (%s) in the form, which keeps what was typed',
      async (code, status, text) => {
        const s = server();
        s.on('POST /v1/commands/oidc_provider.set', problem(status, code));
        const { user } = show(s);
        const f = await form();
        await retype(user, within(f).getByLabelText('Issuer URL'), 'https://idp.example.com/realms/acme/');
        await user.click(within(f).getByRole('button', { name: 'Save' }));
        expect(await within(f).findByRole('alert')).toHaveTextContent(text);
        expect(within(f).getByLabelText('Issuer URL')).toHaveValue('https://idp.example.com/realms/acme/');
      },
    );

    it('keeps the issuer and client ID as they are in oidc mode', async () => {
      show(server(settings({ mode: 'oidc' })));
      const f = await form();
      for (const label of ['Issuer URL', 'Client ID']) {
        expect(within(f).getByLabelText(label)).toBeDisabled();
        expect(within(f).getByLabelText(label)).toHaveAccessibleDescription(
          'To change this, switch sign-in back to passwords first.',
        );
      }
      expect(within(f).getByLabelText('Name on the button')).toBeEnabled();
    });
  });

  describe('Save and check', () => {
    it('saves what changed, then starts the link with the provider', async () => {
      const open = vi.spyOn(browser, 'open').mockImplementation(() => undefined);
      const { s, user } = show();
      const f = await form();
      await retype(user, within(f).getByLabelText('Client secret'), 'n3w');
      await user.click(within(f).getByRole('button', { name: 'Save and check' }));
      await waitFor(() => {
        expect(open).toHaveBeenCalledWith('https://idp.example.com/authorize?state=s');
      });
      expect(s.to('POST /v1/commands/oidc_provider.set')[0]?.body).toMatchObject({ clientSecret: 'n3w' });
      expect(s.to('POST /v1/auth/oidc/start')[0]?.body).toEqual({ purpose: 'link' });
      // Saved before the start.
      const order = s.sent.map((r) => r.path).filter((p) => p.includes('oidc'));
      expect(order).toEqual(['/v1/commands/oidc_provider.set', '/v1/auth/oidc/start']);
    });

    it('only starts the link when nothing changed', async () => {
      const open = vi.spyOn(browser, 'open').mockImplementation(() => undefined);
      const { s, user } = show();
      const f = await form();
      await user.click(within(f).getByRole('button', { name: 'Save and check' }));
      await waitFor(() => {
        expect(open).toHaveBeenCalled();
      });
      expect(s.to('POST /v1/commands/oidc_provider.set')).toEqual([]);
    });

    it('does not start the link when saving was refused', async () => {
      const open = vi.spyOn(browser, 'open').mockImplementation(() => undefined);
      const s = server();
      s.on('POST /v1/commands/oidc_provider.set', problem(422, 'oidc_issuer_mismatch'));
      const { user } = show(s);
      const f = await form();
      await retype(user, within(f).getByLabelText('Name on the button'), 'Other');
      await user.click(within(f).getByRole('button', { name: 'Save and check' }));
      expect(await within(f).findByRole('alert')).toHaveTextContent('gives a different issuer');
      expect(s.to('POST /v1/auth/oidc/start')).toEqual([]);
      expect(open).not.toHaveBeenCalled();
    });

    it('says when the provider cannot be reached for the check', async () => {
      const s = server();
      s.on('POST /v1/auth/oidc/start', problem(503, 'oidc_unavailable'));
      const { user } = show(s);
      const f = await form();
      await user.click(within(f).getByRole('button', { name: 'Save and check' }));
      expect(await within(f).findByRole('alert')).toHaveTextContent(
        "We can't reach the identity provider right now.",
      );
    });
  });

  describe('the sign-in method', () => {
    it('is switched by owners only', async () => {
      show(server(), me('admin'));
      await form();
      expect(screen.getByText('Only an owner can switch the sign-in method.')).toBeInTheDocument();
      expect(screen.queryByRole('button', { name: /^Switch to/ })).not.toBeInTheDocument();
    });

    it('needs a provider before switching to one', async () => {
      show(server(settings({}, null)));
      await form();
      expect(
        screen.getByText('To switch to an identity provider, set it up below first.'),
      ).toBeInTheDocument();
      expect(screen.queryByRole('button', { name: /^Switch to/ })).not.toBeInTheDocument();
    });

    it('says what switching to the provider will do before OK, then switches with the version read', async () => {
      const { s, user } = show();
      await form();
      await user.click(screen.getByRole('button', { name: 'Switch to Acme SSO' }));
      const dialog = await screen.findByRole('alertdialog', { name: 'Switch sign-in to Acme SSO?' });
      // An address is in one of the allowed domains (docs/SPEC.md R-4.5.27): "or", not "and".
      expect(dialog).toHaveTextContent(
        'Passwords stop working. People sign in with Acme SSO. Everyone Acme SSO lets in with a verified email address in example.com or example.org can join. Everyone else signed in with a password is signed out.',
      );
      // Nothing changes until OK (§5.1).
      expect(s.to('POST /v1/commands/workspace.set_sign_in_mode')).toEqual([]);
      await user.click(within(dialog).getByRole('button', { name: 'Switch to Acme SSO' }));
      await waitFor(() => {
        expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
      });
      const sent = s.to('POST /v1/commands/workspace.set_sign_in_mode')[0];
      expect(sent?.body).toEqual({ mode: 'oidc' });
      expect(sent?.headers.get('If-Match')).toBe('"1"');
      expect(toasts()).toContain('Sign-in switched to Acme SSO. 2 password sessions were ended.');
    });

    it('says anyone the provider lets in can join when no domains are allowed', async () => {
      const { user } = show(server(settings({}, { allowedDomains: [] })));
      await form();
      await user.click(screen.getByRole('button', { name: 'Switch to Acme SSO' }));
      expect(await screen.findByRole('alertdialog')).toHaveTextContent(
        'Everyone Acme SSO lets in with a verified email address can join, whatever its domain.',
      );
    });

    it('says what switching back to passwords will do', async () => {
      const { s, user } = show(server(settings({ mode: 'oidc' })));
      await form();
      expect(
        screen.getByText("People sign in with Acme SSO. Passwords don't work in this workspace."),
      ).toBeInTheDocument();
      await user.click(screen.getByRole('button', { name: 'Switch to passwords' }));
      const dialog = await screen.findByRole('alertdialog', { name: 'Switch sign-in back to passwords?' });
      expect(dialog).toHaveTextContent(
        'People sign in with their email address and password again. Anyone without a password sets one by resetting it from the sign-in page. Whoever is signed in with Acme SSO stays signed in until their session ends, within 24 hours.',
      );
      await user.click(within(dialog).getByRole('button', { name: 'Switch to passwords' }));
      await waitFor(() => {
        expect(toasts()).toContain('Sign-in switched back to passwords.');
      });
      expect(s.to('POST /v1/commands/workspace.set_sign_in_mode')[0]?.body).toEqual({ mode: 'password' });
    });

    it('keeps the question open with the reason when the owner is not linked yet', async () => {
      const s = server();
      s.on('POST /v1/commands/workspace.set_sign_in_mode', problem(409, 'owner_not_linked'));
      const { user } = show(s);
      await form();
      await user.click(screen.getByRole('button', { name: 'Switch to Acme SSO' }));
      const dialog = await screen.findByRole('alertdialog');
      await user.click(within(dialog).getByRole('button', { name: 'Switch to Acme SSO' }));
      expect(await within(dialog).findByRole('alert')).toHaveTextContent(
        "Check the provider first: Save and check links your account to it, so you can't lock yourself out.",
      );
      expect(screen.getByRole('alertdialog')).toBeInTheDocument();
    });

    it.each([
      ['oidc_not_configured', 404, 'Set up the identity provider first.'],
      ['version_conflict', 409, 'Someone else changed this in the meantime.'],
    ])(
      'keeps the question open with the reason when the switch is refused (%s)',
      async (code, status, text) => {
        const s = server();
        s.on('POST /v1/commands/workspace.set_sign_in_mode', problem(status, code));
        const { user } = show(s);
        await form();
        await user.click(screen.getByRole('button', { name: 'Switch to Acme SSO' }));
        const dialog = await screen.findByRole('alertdialog');
        await user.click(within(dialog).getByRole('button', { name: 'Switch to Acme SSO' }));
        expect(await within(dialog).findByRole('alert')).toHaveTextContent(text);
        expect(screen.getByRole('alertdialog')).toBeInTheDocument();
      },
    );
  });

  describe('the outcome of a link', () => {
    it('says the account is linked', async () => {
      show(server(), me('owner'), '/settings/sign-in?linked=1');
      // Not the only status on the page: the copy button announces in one too.
      expect(await screen.findByText('Your account is now linked to Acme SSO.')).toHaveAttribute(
        'role',
        'status',
      );
      expect(window.location.search).toBe('');
    });

    it.each([
      ['identity_taken', 'That account at the identity provider is already linked to someone else.'],
      [
        'identity_already_linked',
        'Your account is already linked to a different account at the identity provider.',
      ],
      ['oidc_not_allowed', "This workspace doesn't accept that account."],
      ['oidc_failed', "Signing in with the identity provider didn't work."],
    ])('says what %s means', async (code, text) => {
      show(server(), me('owner'), `/settings/sign-in?error=${code}`);
      await form();
      expect(screen.getAllByRole('alert')[0]).toHaveTextContent(text);
    });

    it('shows a member who linked from the user menu how it went, with no settings', async () => {
      const s = server();
      show(s, me('member'), '/settings/sign-in?linked=1');
      expect(await screen.findByRole('status')).toHaveTextContent(
        'Your account is now linked to the identity provider.',
      );
      expect(screen.getByText('Settings are for owners and admins')).toBeInTheDocument();
      expect(s.to('GET /v1/settings/sign-in')).toEqual([]);
    });

    it('tells a member who linked from the user menu why it failed, with no settings', async () => {
      const s = server();
      show(s, me('member'), '/settings/sign-in?error=identity_taken');
      expect(await screen.findByRole('alert')).toHaveTextContent(
        'That account at the identity provider is already linked to someone else.',
      );
      expect(window.location.search).toBe('');
      expect(s.to('GET /v1/settings/sign-in')).toEqual([]);
    });
  });

  it('speaks the reader’s language', async () => {
    renderWith(
      <ToastProvider>
        <SignIn me={me('owner')} />
      </ToastProvider>,
      server().api,
      { path: '/settings/sign-in', locale: 'de-DE' },
    );
    expect(await screen.findByLabelText('Name auf der Schaltfläche')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Zu Acme SSO wechseln' })).toBeInTheDocument();
  });
});
