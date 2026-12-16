// docs/SPEC.md R-3.10.1 to R-3.10.3 and R-5.1.19: Settings › Integrations' ingest keys. The products to
// choose from (the first at first, `?product=` kept); a product's keys, revoked ones too, with the end of
// the secret, status, last use and creation; a new key shown once with its id, its secret, how requests
// are signed and examples in shell and Node that sign with it; revoking after asking; refusals inline.
import { screen, waitFor, within } from '@testing-library/react';
import userEvent, { type UserEvent } from '@testing-library/user-event';

import type { Schemas } from '../../api/client';
import { fakeServer, json, LINE_A, LINE_B, me, problem, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { ToastProvider } from '../../ui/overlay';
import { pressOutside } from '../../ui/overlay/testing';
import { SettingsPage } from '../settings/Settings';
import { nodeExample, sampleBody, shellExample, type CreatedSigningKey, type SigningKey } from './ingest';
import { Integrations } from './Integrations';

const SECRET = `crmi_${'B'.repeat(39)}Qrst`;

const APP: Schemas['Product'] = {
  id: '01900000-0000-7000-8000-0000000000f1',
  name: 'Acme App',
  businessLineId: LINE_B.id,
  version: 1,
  createdAt: '2026-12-01T10:00:00Z',
};
const ACADEMY: Schemas['Product'] = {
  id: '01900000-0000-7000-8000-0000000000f2',
  name: 'Academy',
  businessLineId: LINE_A.id,
  version: 1,
  createdAt: '2026-12-02T10:00:00Z',
};

const PROD: SigningKey = {
  id: '01900000-0000-7000-8000-0000000000e1',
  productId: APP.id,
  name: 'Production backend',
  secretHint: 'k3Qa',
  createdAt: '2026-12-01T10:00:00Z',
  lastUsedAt: '2026-12-10T09:30:00Z',
};
const OLD: SigningKey = {
  id: '01900000-0000-7000-8000-0000000000e2',
  productId: APP.id,
  name: 'Staging',
  secretHint: 'Zz9_',
  createdAt: '2026-11-01T10:00:00Z',
  revokedAt: '2026-12-05T10:00:00Z',
};
const CREATED: CreatedSigningKey = {
  id: '01900000-0000-7000-8000-0000000000e3',
  productId: APP.id,
  name: 'New backend',
  secretHint: 'Qrst',
  createdAt: '2026-12-15T10:00:00Z',
  secret: SECRET,
};

function server(): FakeServer {
  return fakeServer({
    'GET /v1/capture-tokens': json(200, { captureTokens: [] }),
    'GET /v1/business-lines': json(200, { businessLines: [LINE_A, LINE_B] }),
    'GET /v1/products': json(200, { products: [APP, ACADEMY] }),
    [`GET /v1/products/${APP.id}/ingest-keys`]: json(200, { ingestKeys: [PROD, OLD] }),
    [`GET /v1/products/${ACADEMY.id}/ingest-keys`]: json(200, { ingestKeys: [] }),
    [`GET /v1/products/${APP.id}/pql-rules`]: json(200, { pqlRules: [] }),
    [`GET /v1/products/${ACADEMY.id}/pql-rules`]: json(200, { pqlRules: [] }),
    'POST /v1/commands/ingest_key.create': json(200, CREATED),
    'POST /v1/commands/ingest_key.revoke': json(200, { ...PROD, revokedAt: '2026-12-15T11:00:00Z' }),
  });
}

function show(s = server(), path = '/settings/integrations') {
  renderWith(
    <ToastProvider>
      <SettingsPage me={me()}>
        <Integrations />
      </SettingsPage>
    </ToastProvider>,
    s.api,
    { path },
  );
  return { s, user: userEvent.setup() };
}

async function keyRows(product = 'Acme App') {
  const table = await screen.findByRole('table', { name: `Ingest keys of ${product}` });
  await waitFor(() => {
    expect(table).not.toHaveAttribute('aria-busy');
  });
  return within(table).getAllByRole('row').slice(1);
}

async function createKey(user: UserEvent) {
  const [button] = await screen.findAllByRole('button', { name: 'New ingest key' });
  if (button === undefined) throw new Error('no "New ingest key" button');
  await user.click(button);
  const dialog = await screen.findByRole('dialog', { name: 'New ingest key' });
  await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), ' New backend ');
  await user.click(within(dialog).getByRole('button', { name: 'Create key' }));
  return dialog;
}

describe('IngestKeys', () => {
  it('lists the first product’s keys with their hint, status, last use and creation', async () => {
    const { s } = show();
    const cells = (await keyRows()).map((r) =>
      within(r)
        .getAllByRole('cell')
        .slice(0, 4)
        .map((c) => c.textContent),
    );
    expect(cells).toEqual([
      [
        'Production backend',
        'Secret…k3Qa',
        'StatusActive',
        expect.stringMatching(/^Last usedDec 10, 2026/) as unknown as string,
      ],
      ['Staging', 'Secret…Zz9_', 'StatusRevoked', 'Last usedNever'],
    ]);
    expect(screen.getByRole('combobox', { name: 'Product' })).toHaveTextContent('Acme App · Product X');
    expect(screen.getByRole('button', { name: 'Actions for Production backend' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Actions for Staging' })).toBeNull();
    expect(s.to(`GET /v1/products/${ACADEMY.id}/ingest-keys`)).toEqual([]);
  });

  it('shows another product’s keys once chosen, and keeps the choice in the address', async () => {
    const { s, user } = show();
    await keyRows();
    await user.click(screen.getByRole('combobox', { name: 'Product' }));
    await user.click(await screen.findByRole('option', { name: 'Academy · Consulting' }));
    expect(await screen.findByRole('heading', { name: 'No ingest keys yet' })).toBeInTheDocument();
    expect(window.location.search).toBe(`?product=${ACADEMY.id}`);
    expect(s.to(`GET /v1/products/${ACADEMY.id}/ingest-keys`)).toHaveLength(1);
  });

  it('opens on the product the address names', async () => {
    show(server(), `/settings/integrations?product=${ACADEMY.id}`);
    expect(await screen.findByRole('table', { name: 'Ingest keys of Academy' })).toBeInTheDocument();
  });

  it('shows a new key once, with its id, its secret and examples that sign with it', async () => {
    const { s, user } = show();
    await keyRows();
    await createKey(user);
    const shown = await screen.findByRole('dialog', { name: 'New backend is ready' });
    expect(s.to('POST /v1/commands/ingest_key.create').map((x) => x.body)).toEqual([
      { productId: APP.id, name: 'New backend' },
    ]);
    expect(shown).toHaveTextContent('This is the only time the secret is shown.');
    expect(shown).toHaveTextContent('HMAC-SHA256 of the timestamp, a dot and the raw body');
    expect(within(shown).getByRole('textbox', { name: 'Key ID' })).toHaveValue(CREATED.id);
    expect(within(shown).getByRole('textbox', { name: 'Secret' })).toHaveValue(SECRET);
    expect(within(shown).getByRole('textbox', { name: 'Shell example' })).toHaveValue(
      shellExample(window.location.origin, CREATED.id, SECRET),
    );
    expect(within(shown).getByRole('textbox', { name: 'Node example' })).toHaveValue(
      nodeExample(window.location.origin, CREATED.id, SECRET),
    );
    await user.click(within(shown).getByRole('button', { name: 'Copy secret' }));
    expect(await navigator.clipboard.readText()).toBe(SECRET);

    // A stray press outside keeps it; Done closes it, and the secret is gone from the page.
    await pressOutside();
    expect(shown).toBeInTheDocument();
    await user.click(within(shown).getByRole('button', { name: 'Done' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(document.body.textContent).not.toContain(SECRET);
    expect(s.to(`GET /v1/products/${APP.id}/ingest-keys`).length).toBeGreaterThan(1);
  });

  it('says so when the answer holds no secret (a replay)', async () => {
    const s = server();
    const replay: Partial<typeof CREATED> = { ...CREATED };
    delete replay.secret;
    s.on('POST /v1/commands/ingest_key.create', json(200, replay));
    const { user } = show(s);
    await keyRows();
    await createKey(user);
    const shown = await screen.findByRole('dialog', { name: 'New backend is ready' });
    expect(shown).toHaveTextContent("this answer doesn't include its secret any more");
    expect(within(shown).queryByRole('textbox')).toBeNull();
  });

  it.each([
    ['ingest_key_limit', 409, 'This product already has two keys in use. Revoke one first.'],
    ['ingest_not_configured', 409, 'its operator has to set CRM_INGEST_KEY first.'],
    ['product_archived', 409, 'That product is archived.'],
  ])('says a refusal (%s) inline and stays open', async (code, status, text) => {
    const s = server();
    s.on('POST /v1/commands/ingest_key.create', problem(status, code));
    const { user } = show(s);
    await keyRows();
    const dialog = await createKey(user);
    expect(await within(dialog).findByRole('alert')).toHaveTextContent(text);
    expect(screen.queryByRole('dialog', { name: /is ready/ })).toBeNull();
  });

  it('revokes a key after asking', async () => {
    const { s, user } = show();
    await keyRows();
    await user.click(screen.getByRole('button', { name: 'Actions for Production backend' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Revoke' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Revoke Production backend?' });
    expect(confirm).toHaveTextContent('Events the product signs with it are refused from now on.');
    await user.click(within(confirm).getByRole('button', { name: 'Revoke key' }));
    expect(await screen.findByText('Production backend revoked.')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/ingest_key.revoke').map((x) => x.body)).toEqual([{ keyId: PROD.id }]);
  });

  // docs/assumptions/inbound.md: an archived product's keys still sign (R-3.10.3), so it is offered too,
  // after those in use and marked, and its keys can be revoked.
  it('offers archived products after those in use, so their keys can be revoked', async () => {
    const s = server();
    const OLD_APP: Schemas['Product'] = { ...APP, archivedAt: '2026-12-10T10:00:00Z' };
    s.on('GET /v1/products', json(200, { products: [OLD_APP, ACADEMY] }));
    const { user } = show(s);
    expect(await screen.findByRole('table', { name: 'Ingest keys of Academy' })).toBeInTheDocument();
    expect(s.to('GET /v1/products').map((x) => x.query.get('archived'))).toEqual(['true']);
    await user.click(screen.getByRole('combobox', { name: 'Product' }));
    const options = (await screen.findAllByRole('option')).map((o) => o.textContent);
    expect(options).toEqual(['Academy · Consulting', 'Acme App · Product X (archived)']);
    await user.click(screen.getByRole('option', { name: 'Acme App · Product X (archived)' }));
    await keyRows();
    await user.click(screen.getByRole('button', { name: 'Actions for Production backend' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Revoke' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Revoke Production backend?' });
    await user.click(within(confirm).getByRole('button', { name: 'Revoke key' }));
    expect(await screen.findByText('Production backend revoked.')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/ingest_key.revoke').map((x) => x.body)).toEqual([{ keyId: PROD.id }]);
  });

  // An archived product takes no new key (R-3.10.1: ingest_key.create is 409 product_archived), so none
  // is offered, for a product with keys or without; what it has can still be revoked.
  it('offers no new key on an archived product, and says why', async () => {
    const s = server();
    const OLD_APP: Schemas['Product'] = { ...APP, archivedAt: '2026-12-10T10:00:00Z' };
    const OLD_ACADEMY: Schemas['Product'] = { ...ACADEMY, archivedAt: '2026-12-10T10:00:00Z' };
    s.on('GET /v1/products', json(200, { products: [OLD_APP, OLD_ACADEMY] }));
    const { user } = show(s);
    expect(await keyRows()).toHaveLength(2);
    const note = 'This product is archived, so it takes no new keys. You can still revoke the ones it has.';
    expect(screen.getByText(note)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'New ingest key' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'New PQL rule' })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Actions for Production backend' })).toBeInTheDocument();
    await user.click(screen.getByRole('combobox', { name: 'Product' }));
    await user.click(await screen.findByRole('option', { name: 'Academy · Consulting (archived)' }));
    expect(await screen.findByRole('heading', { name: 'No ingest keys yet' })).toBeInTheDocument();
    expect(
      screen.queryByText("Create one for the product's backend.", { exact: false }),
    ).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'New ingest key' })).not.toBeInTheDocument();
  });

  it('leads to the products settings when there is no product', async () => {
    const s = server();
    s.on('GET /v1/products', json(200, { products: [] }));
    show(s);
    expect(await screen.findByRole('heading', { name: 'No products yet' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Add a product' })).toHaveAttribute('href', '/settings/products');
    expect(screen.queryByRole('table', { name: /Ingest keys/ })).toBeNull();
  });
});

describe('the signing examples', () => {
  const origin = 'https://acme.crm.example';
  it('send the sample body to the endpoint with the key’s id, signed as R-3.10.3 says', () => {
    const shell = shellExample(origin, CREATED.id, SECRET);
    expect(shell).toContain(`curl -X POST '${origin}/ingest/v1/events'`);
    expect(shell).toContain(`-H 'X-CRM-Key-Id: ${CREATED.id}'`);
    expect(shell).toContain(`openssl dgst -sha256 -hmac '${SECRET}'`);
    expect(shell).toContain(`printf '%s.%s' "$ts" "$body"`);
    expect(shell).toContain(`body='${sampleBody()}'`);
    // Every line after the signature's continues the curl command but the last.
    const curl = shell.split('\n').slice(3);
    expect(curl.slice(0, -1).every((l) => l.endsWith(' \\'))).toBe(true);

    const node = nodeExample(origin, CREATED.id, SECRET);
    expect(node).toContain(`const secret = '${SECRET}';`);
    expect(node).toContain(`fetch('${origin}/ingest/v1/events'`);
    expect(node).toContain(`'X-CRM-Key-Id': '${CREATED.id}'`);
    expect(node).toContain("createHmac('sha256', secret).update(`${timestamp}.${body}`).digest('hex')");
  });

  it('sign the body the endpoint reads: the one the Node example sends is the sample body', () => {
    const node = nodeExample(origin, CREATED.id, SECRET);
    const literal = /const body = JSON\.stringify\((.*)\);/.exec(node)?.[1] ?? '';
    expect(JSON.stringify(JSON.parse(literal))).toBe(sampleBody());
    const body = JSON.parse(sampleBody()) as { events: unknown[] };
    expect(body.events).toHaveLength(1);
  });
});
