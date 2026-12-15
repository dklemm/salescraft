// docs/SPEC.md R-3.9.1 and R-5.1.19: Settings › Integrations' capture tokens: every token with its line,
// the end of it that recognises it, whether it works, its expiry and when it was last used; a new token
// shown once in a copy field with a ready `curl` example, then gone; revoking after asking; refusals said
// inline; the page only for owners and admins.
import { screen, waitFor, within } from '@testing-library/react';
import userEvent, { type UserEvent } from '@testing-library/user-event';

import type { Me } from '../../api/client';
import { fakeServer, json, LINE_A, LINE_B, LINE_OLD, me, problem, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { ToastProvider } from '../../ui/overlay';
import { pressOutside } from '../../ui/overlay/testing';
import { SettingsPage } from '../settings/Settings';
import { expiryOf, type CaptureToken, type CreatedCaptureToken } from './api';
import { Integrations } from './Integrations';

const TOKEN = `crmc_${'A'.repeat(39)}Wxyz`;

const BASE: CaptureToken = {
  id: 'tok-signup',
  name: 'Website signup form',
  businessLineId: LINE_A.id,
  allowDeals: false,
  tokenHint: 'k3Qa',
  createdAt: '2026-12-01T10:00:00Z',
  createdBy: { kind: 'user', id: 'user-olive' },
};
const ACTIVE: CaptureToken = {
  ...BASE,
  expiresAt: expiryOf('2099-03-31'),
  lastUsedAt: '2026-12-10T09:30:00Z',
};
const EXPIRED: CaptureToken = {
  ...ACTIVE,
  id: 'tok-old',
  name: 'Old landing page',
  tokenHint: 'Zz9_',
  expiresAt: '2026-06-01T00:00:00Z',
};
const REVOKED: CaptureToken = {
  ...BASE,
  id: 'tok-zapier',
  name: 'Zapier',
  businessLineId: LINE_B.id,
  tokenHint: 'p-0Q',
  revokedAt: '2026-12-05T10:00:00Z',
};

function created(over: Partial<CreatedCaptureToken> = {}): CreatedCaptureToken {
  return {
    id: 'tok-new',
    name: 'Webinar form',
    businessLineId: LINE_B.id,
    allowDeals: true,
    tokenHint: 'Wxyz',
    createdAt: '2026-12-15T10:00:00Z',
    createdBy: { kind: 'user', id: 'user-olive' },
    token: TOKEN,
    ...over,
  };
}

function server(tokens: CaptureToken[] = [ACTIVE, EXPIRED, REVOKED]): FakeServer {
  return fakeServer({
    'GET /v1/capture-tokens': json(200, { captureTokens: tokens }),
    'GET /v1/business-lines': json(200, { businessLines: [LINE_A, LINE_B, LINE_OLD] }),
    'POST /v1/commands/capture_token.create': json(200, created()),
    'POST /v1/commands/capture_token.revoke': json(200, { ...ACTIVE, revokedAt: '2026-12-15T11:00:00Z' }),
  });
}

function show(s = server(), who: Me = me()) {
  renderWith(
    <ToastProvider>
      <SettingsPage me={who}>
        <Integrations />
      </SettingsPage>
    </ToastProvider>,
    s.api,
    { path: '/settings/integrations' },
  );
  return { s, user: userEvent.setup() };
}

async function rows() {
  const table = await screen.findByRole('table', { name: 'Capture tokens' });
  await waitFor(() => {
    expect(table).not.toHaveAttribute('aria-busy');
  });
  return within(table).getAllByRole('row').slice(1);
}

async function choose(user: UserEvent, scope: HTMLElement, field: string, option: string) {
  await user.click(within(scope).getByRole('combobox', { name: field }));
  await user.click(await screen.findByRole('option', { name: option }));
}

function toasts() {
  return within(screen.getByRole('region', { name: 'Notifications (F8)' }))
    .queryAllByRole('listitem')
    .map((t) => t.textContent);
}

/** Opens "New capture token" (the section's button, also the empty state's). */
async function openNew(user: UserEvent) {
  const [button] = await screen.findAllByRole('button', { name: 'New capture token' });
  if (button === undefined) throw new Error('no "New capture token" button');
  await user.click(button);
  return screen.findByRole('dialog', { name: 'New capture token' });
}

/** Creates "Signup" in Consulting through the dialog: the dialog, still open or not. */
async function createSignup(user: UserEvent) {
  const dialog = await openNew(user);
  await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), 'Signup');
  await choose(user, dialog, 'Business line', 'Consulting');
  await user.click(within(dialog).getByRole('button', { name: 'Create token' }));
  return dialog;
}

describe('CaptureTokens', () => {
  it('lists every token with its line, hint, status, expiry and last use', async () => {
    show();
    const cells = (await rows()).map((r) =>
      within(r)
        .getAllByRole('cell')
        .slice(0, 6)
        .map((c) => c.textContent),
    );
    // Each cell after the first carries its column's name too (the table's layout at phone width).
    expect(cells).toEqual([
      [
        'Website signup form',
        'Business lineConsulting',
        'Token…k3Qa',
        'StatusActive',
        'ExpiresMar 31, 2099',
        expect.stringMatching(/^Last usedDec 10, 2026, \d{1,2}:\d{2}\s[AP]M$/) as unknown as string,
      ],
      [
        'Old landing page',
        'Business lineConsulting',
        'Token…Zz9_',
        'StatusExpired',
        expect.stringMatching(/^Expires/) as unknown as string,
        expect.stringMatching(/^Last used/) as unknown as string,
      ],
      ['Zapier', 'Business lineProduct X', 'Token…p-0Q', 'StatusRevoked', 'ExpiresNever', 'Last usedNever'],
    ]);
    expect(screen.getByRole('link', { name: 'Integrations' })).toHaveAttribute('aria-current', 'page');
    // A revoked token offers nothing: it is revoked for good (R-3.9.1).
    expect(screen.getByRole('button', { name: 'Actions for Website signup form' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Actions for Zapier' })).toBeNull();
  });

  it('shows a new token once, in a copy field with a ready curl example', async () => {
    const { s, user } = show();
    const dialog = await openNew(user);
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), '  Webinar form ');
    await choose(user, dialog, 'Business line', 'Product X');
    await user.click(within(dialog).getByRole('checkbox', { name: 'May open deals instead of leads' }));
    await user.type(within(dialog).getByRole('textbox', { name: 'Last day it works' }), '2099-01-31');
    await user.click(within(dialog).getByRole('button', { name: 'Create token' }));

    const shown = await screen.findByRole('dialog', { name: 'Webinar form is ready' });
    expect(s.to('POST /v1/commands/capture_token.create').map((x) => x.body)).toEqual([
      {
        name: 'Webinar form',
        businessLineId: LINE_B.id,
        allowDeals: true,
        expiresAt: expiryOf('2099-01-31'),
      },
    ]);
    expect(screen.queryByRole('dialog', { name: 'New capture token' })).toBeNull();
    expect(shown).toHaveTextContent('This is the only time the token is shown.');
    const field = within(shown).getByRole('textbox', { name: 'Token' });
    expect(field).toHaveValue(TOKEN);
    expect(field).toHaveAttribute('readonly');
    const example = within(shown).getByRole('textbox', { name: 'Example' });
    const curl = (example as HTMLTextAreaElement).value;
    expect(curl).toContain(`curl -X POST '${window.location.origin}/v1/commands/capture.submit'`);
    expect(curl).toContain(`-H 'Authorization: Bearer ${TOKEN}'`);
    expect(curl).toContain("-H 'Idempotency-Key: ");
    expect(curl).toContain(`"businessLineId":"${LINE_B.id}"`);

    await user.click(within(shown).getByRole('button', { name: 'Copy token' }));
    expect(await navigator.clipboard.readText()).toBe(TOKEN);
    expect(within(shown).getByRole('button', { name: 'Copied' })).toBeInTheDocument();
    expect(within(shown).getAllByRole('status')[0]).toHaveTextContent('Copied to the clipboard.');
    await user.click(within(shown).getByRole('button', { name: 'Copy example' }));
    expect(await navigator.clipboard.readText()).toBe(curl);

    // Closed, the token is gone from the page; the list is read again and shows its hint only.
    await user.click(within(shown).getByRole('button', { name: 'Done' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(document.body.textContent).not.toContain(TOKEN);
    expect(s.to('GET /v1/capture-tokens').length).toBeGreaterThan(1);
  });

  it('says to copy by hand when the browser refuses, and keeps the token in its field', async () => {
    const s = server();
    s.on('POST /v1/commands/capture_token.create', json(200, created({ name: 'Signup' })));
    const { user } = show(s);
    await rows();
    vi.spyOn(navigator.clipboard, 'writeText').mockRejectedValue(
      new DOMException('denied', 'NotAllowedError'),
    );
    await createSignup(user);
    const shown = await screen.findByRole('dialog', { name: 'Signup is ready' });
    await user.click(within(shown).getByRole('button', { name: 'Copy token' }));
    await waitFor(() => {
      expect(within(shown).getAllByRole('status')[0]).toHaveTextContent(
        "Your browser didn't allow copying. Select the text and copy it yourself.",
      );
    });
    expect(within(shown).getByRole('button', { name: 'Copy token' })).toBeInTheDocument();
    expect(within(shown).getByRole('textbox', { name: 'Token' })).toHaveValue(TOKEN);
  });

  it('keeps the shown token open on a stray press outside; Esc closes it (inbound.md#a82)', async () => {
    const s = server();
    s.on('POST /v1/commands/capture_token.create', json(200, created({ name: 'Signup' })));
    const { user } = show(s);
    await rows();
    await createSignup(user);
    const shown = await screen.findByRole('dialog', { name: 'Signup is ready' });
    await pressOutside();
    expect(shown).toBeInTheDocument();
    expect(within(shown).getByRole('textbox', { name: 'Token' })).toHaveValue(TOKEN);
    await user.keyboard('{Escape}');
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(document.body.textContent).not.toContain(TOKEN);
  });

  it('sends no expiry when no last day is given, and the only line in use by default', async () => {
    const s = server([]);
    s.on('GET /v1/business-lines', json(200, { businessLines: [LINE_A, LINE_OLD] }));
    const { user } = show(s);
    expect(await screen.findByRole('heading', { name: 'No capture tokens yet' })).toBeInTheDocument();
    const dialog = await openNew(user);
    expect(within(dialog).getByRole('combobox', { name: 'Business line' })).toHaveTextContent('Consulting');
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), 'Signup');
    await user.click(within(dialog).getByRole('button', { name: 'Create token' }));
    await screen.findByRole('dialog', { name: 'Webinar form is ready' });
    expect(s.to('POST /v1/commands/capture_token.create').map((x) => x.body)).toEqual([
      { name: 'Signup', businessLineId: LINE_A.id, allowDeals: false },
    ]);
  });

  it('refuses a last day that is not a real day, or is past, without sending', async () => {
    const { s, user } = show();
    const dialog = await openNew(user);
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), 'Signup');
    await choose(user, dialog, 'Business line', 'Consulting');
    const day = within(dialog).getByRole('textbox', { name: 'Last day it works' });
    await user.type(day, '2099-02-30');
    expect(day).toHaveAccessibleDescription(/Enter a real date as year-month-day\./);
    await user.click(within(dialog).getByRole('button', { name: 'Create token' }));
    await user.clear(day);
    await user.type(day, '2020-01-01');
    expect(day).toHaveAccessibleDescription(/Choose today or a later day\./);
    await user.click(within(dialog).getByRole('button', { name: 'Create token' }));
    expect(s.to('POST /v1/commands/capture_token.create')).toEqual([]);
    expect(day).toHaveAttribute('aria-invalid', 'true');
  });

  it('says a refusal inline and stays open', async () => {
    const s = server();
    s.on('POST /v1/commands/capture_token.create', problem(422, 'business_line_archived'));
    const { user } = show(s);
    const dialog = await createSignup(user);
    expect(await within(dialog).findByRole('alert')).toHaveTextContent(
      'That business line is archived. Choose another one.',
    );
    expect(screen.queryByRole('dialog', { name: /is ready/ })).toBeNull();
  });

  it('says so when the answer holds no token (a replay)', async () => {
    const s = server();
    const replay = created();
    delete replay.token;
    s.on('POST /v1/commands/capture_token.create', json(200, replay));
    const { user } = show(s);
    await createSignup(user);
    const shown = await screen.findByRole('dialog', { name: 'Webinar form is ready' });
    expect(shown).toHaveTextContent("this answer doesn't include it any more");
    expect(within(shown).queryByRole('textbox')).toBeNull();
  });

  it('revokes a token after asking', async () => {
    const { s, user } = show();
    await rows();
    await user.click(screen.getByRole('button', { name: 'Actions for Website signup form' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Revoke' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Revoke Website signup form?' });
    expect(confirm).toHaveTextContent("Apps using it can no longer capture leads. This can't be undone.");
    await user.click(within(confirm).getByRole('button', { name: 'Revoke token' }));
    await waitFor(() => {
      expect(toasts()).toContain('Website signup form revoked.');
    });
    expect(s.to('POST /v1/commands/capture_token.revoke').map((x) => x.body)).toEqual([
      { tokenId: ACTIVE.id },
    ]);
  });

  it('keeps a refused revocation open, saying why', async () => {
    const s = server();
    s.on('POST /v1/commands/capture_token.revoke', problem(404, 'capture_token_not_found'));
    const { user } = show(s);
    await rows();
    await user.click(screen.getByRole('button', { name: 'Actions for Website signup form' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Revoke' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Revoke Website signup form?' });
    await user.click(within(confirm).getByRole('button', { name: 'Revoke token' }));
    expect(await within(confirm).findByRole('alert')).toHaveTextContent('That token no longer exists.');
  });

  it('is for owners and admins only', async () => {
    const s = server();
    show(s, me('member'));
    expect(
      await screen.findByRole('heading', { name: 'Settings are for owners and admins' }),
    ).toBeInTheDocument();
    expect(s.to('GET /v1/capture-tokens')).toEqual([]);
  });
});
