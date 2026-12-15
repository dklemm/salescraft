// docs/SPEC.md R-3.2.3, R-3.2.7, R-3.7.1 and R-5.1.8: products, lost reasons and activity types in the
// settings: create, rename (If-Match), reorder, archive after asking; built-in types cannot change.
import { screen, waitFor, within } from '@testing-library/react';
import userEvent, { type UserEvent } from '@testing-library/user-event';
import fc from 'fast-check';
import type { ReactNode } from 'react';

import { fakeServer, json, LINE_A, LINE_B, LINE_OLD, me, problem, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { ToastProvider } from '../../ui/overlay';
import { ActivityTypes } from './ActivityTypes';
import { LostReasons } from './LostReasons';
import { keyFrom, moved, NAME_MAX } from './parts';
import { PROBABILITY, ROTTING_DAYS, wholeNumber } from './Pipelines';
import { Products } from './Products';
import { SettingsPage } from './Settings';

const PRODUCT = {
  id: '01900000-0000-7000-8000-0000000000c1',
  businessLineId: LINE_B.id,
  name: 'Analytics',
  version: 3,
  createdAt: '2026-12-01T10:00:00Z',
};
const reason = (n: number, label: string) => ({
  id: `01900000-0000-7000-8000-0000000000d${String(n)}`,
  label,
  position: n,
  version: 1,
  createdAt: '2026-12-01T10:00:00Z',
});
const REASONS = [reason(1, 'Price'), reason(2, 'Timing'), reason(3, 'Other')];
const TYPES = [
  { key: 'call', builtIn: true },
  { key: 'meeting', builtIn: true },
  {
    key: 'site_visit',
    builtIn: false,
    id: '01900000-0000-7000-8000-0000000000e1',
    label: 'Site visit',
    version: 4,
    createdAt: '2026-12-01T10:00:00Z',
  },
];

function server(): FakeServer {
  return fakeServer({
    'GET /v1/business-lines': json(200, { businessLines: [LINE_A, LINE_B] }),
    'GET /v1/products': json(200, { products: [PRODUCT] }),
    'GET /v1/lost-reasons': json(200, { lostReasons: REASONS }),
    'GET /v1/activity-types': json(200, { activityTypes: TYPES }),
    'POST /v1/commands/product.create': (s) => json(200, { ...PRODUCT, ...(s.body as object) }),
    'POST /v1/commands/product.update': json(200, { product: PRODUCT, changes: [] }),
    'POST /v1/commands/product.archive': json(200, { product: PRODUCT, changes: [] }),
    'POST /v1/commands/lost_reason.create': (s) => json(200, { ...REASONS[0], ...(s.body as object) }),
    'POST /v1/commands/lost_reason.update': json(200, { lostReason: REASONS[0], changes: [] }),
    'POST /v1/commands/lost_reason.reorder': json(200, { lostReasons: REASONS }),
    'POST /v1/commands/lost_reason.archive': json(200, { lostReason: REASONS[0], changes: [] }),
    'POST /v1/commands/activity_type.create': (s) => json(200, { ...TYPES[2], ...(s.body as object) }),
    'POST /v1/commands/activity_type.update': json(200, { activityType: TYPES[2], changes: [] }),
    'POST /v1/commands/activity_type.archive': json(200, { activityType: TYPES[2], changes: [] }),
  });
}

function show(ui: ReactNode, s = server()) {
  renderWith(
    <ToastProvider>
      <SettingsPage me={me()}>{ui}</SettingsPage>
    </ToastProvider>,
    s.api,
    { path: '/settings/products' },
  );
  return { s, user: userEvent.setup() };
}

async function rowAction(user: UserEvent, name: string, action: string) {
  await user.click(await screen.findByRole('button', { name: `Actions for ${name}` }));
  await user.click(await screen.findByRole('menuitem', { name: action }));
}

async function sent(s: FakeServer, route: string) {
  await waitFor(() => {
    expect(s.to(route).length).toBeGreaterThan(0);
  });
  return s.to(route).at(-1);
}

describe('Products', () => {
  it('lists products with their line, and creates one in a chosen line', async () => {
    const { s, user } = show(<Products />);
    const table = await screen.findByRole('table', { name: 'Products' });
    expect(await within(table).findByText('Analytics')).toBeInTheDocument();
    expect(within(table).getByText('Product X')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'New product' }));
    const dialog = await screen.findByRole('dialog', { name: 'New product' });
    await user.click(within(dialog).getByRole('combobox', { name: 'Business line' }));
    await user.click(await screen.findByRole('option', { name: 'Consulting' }));
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), ' Workshops ');
    await user.click(within(dialog).getByRole('button', { name: 'Create product' }));
    expect((await sent(s, 'POST /v1/commands/product.create'))?.body).toEqual({
      businessLineId: LINE_A.id,
      name: 'Workshops',
    });
  });

  it('renames and archives a product with its version', async () => {
    const { s, user } = show(<Products />);
    await rowAction(user, 'Analytics', 'Rename');
    const dialog = await screen.findByRole('dialog', { name: 'Rename Analytics' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), ' Pro');
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    const renamed = await sent(s, 'POST /v1/commands/product.update');
    expect(renamed?.body).toEqual({ productId: PRODUCT.id, name: 'Analytics Pro' });
    expect(renamed?.headers.get('If-Match')).toBe('"3"');

    await rowAction(user, 'Analytics', 'Archive');
    const confirm = await screen.findByRole('alertdialog', { name: 'Archive Analytics?' });
    await user.click(within(confirm).getByRole('button', { name: 'Archive' }));
    expect((await sent(s, 'POST /v1/commands/product.archive'))?.body).toEqual({ productId: PRODUCT.id });
  });

  it('says a taken name in the dialog', async () => {
    const s = server();
    s.on('POST /v1/commands/product.update', problem(409, 'product_name_taken'));
    const { user } = show(<Products />, s);
    await rowAction(user, 'Analytics', 'Rename');
    const dialog = await screen.findByRole('dialog', { name: 'Rename Analytics' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), '2');
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent(
      'This line already has a product with this name.',
    );
  });

  it('names the archived line of a product, marked archived, and offers new products only lines in use', async () => {
    const s = server();
    s.on('GET /v1/business-lines', (r) =>
      json(200, {
        businessLines: r.query.get('archived') === 'true' ? [LINE_A, LINE_B, LINE_OLD] : [LINE_A, LINE_B],
      }),
    );
    s.on('GET /v1/products', json(200, { products: [{ ...PRODUCT, businessLineId: LINE_OLD.id }] }));
    const { user } = show(<Products />, s);
    const table = await screen.findByRole('table', { name: 'Products' });
    const row = (await within(table).findByText('Analytics')).closest('tr');
    await waitFor(() => {
      expect(row).toHaveTextContent(/Training\s*Archived/);
    });
    await user.click(screen.getByRole('button', { name: 'New product' }));
    const dialog = await screen.findByRole('dialog', { name: 'New product' });
    await user.click(within(dialog).getByRole('combobox', { name: 'Business line' }));
    expect((await screen.findAllByRole('option')).map((o) => o.textContent)).toEqual([
      'Consulting',
      'Product X',
    ]);
  });

  it('names the first step when there is no product', async () => {
    const s = server();
    s.on('GET /v1/products', json(200, { products: [] }));
    show(<Products />, s);
    expect(await screen.findByRole('heading', { name: 'No products yet' })).toBeInTheDocument();
  });
});

describe('LostReasons', () => {
  it('adds, relabels, reorders and archives reasons', async () => {
    const { s, user } = show(<LostReasons />);
    const table = await screen.findByRole('table', { name: 'Lost reasons' });
    expect(await within(table).findByText('Timing')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'New reason' }));
    const dialog = await screen.findByRole('dialog', { name: 'New lost reason' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Reason' }), 'Went quiet');
    await user.click(within(dialog).getByRole('button', { name: 'Add reason' }));
    expect((await sent(s, 'POST /v1/commands/lost_reason.create'))?.body).toEqual({ label: 'Went quiet' });

    await rowAction(user, 'Other', 'Move up');
    expect((await sent(s, 'POST /v1/commands/lost_reason.reorder'))?.body).toEqual({
      lostReasonIds: [REASONS[0]?.id, REASONS[2]?.id, REASONS[1]?.id],
    });

    await rowAction(user, 'Price', 'Rename');
    const rename = await screen.findByRole('dialog', { name: 'Rename Price' });
    await user.clear(within(rename).getByRole('textbox', { name: 'Reason' }));
    await user.type(within(rename).getByRole('textbox', { name: 'Reason' }), 'Too expensive');
    await user.click(within(rename).getByRole('button', { name: 'Save' }));
    expect((await sent(s, 'POST /v1/commands/lost_reason.update'))?.body).toEqual({
      lostReasonId: REASONS[0]?.id,
      label: 'Too expensive',
    });

    await rowAction(user, 'Timing', 'Archive');
    const confirm = await screen.findByRole('alertdialog', { name: 'Archive Timing?' });
    await user.click(within(confirm).getByRole('button', { name: 'Archive' }));
    expect((await sent(s, 'POST /v1/commands/lost_reason.archive'))?.body).toEqual({
      lostReasonId: REASONS[1]?.id,
    });
  });

  it('takes a name of at most 100 characters (docs/SPEC.md §4)', async () => {
    const { user } = show(<LostReasons />);
    await screen.findByText('Timing');
    await user.click(screen.getByRole('button', { name: 'New reason' }));
    const dialog = await screen.findByRole('dialog', { name: 'New lost reason' });
    const box = within(dialog).getByRole('textbox', { name: 'Reason' });
    await user.type(box, 'x'.repeat(NAME_MAX + 1));
    expect(box).toHaveValue('x'.repeat(100));
  });

  it('names the first step when there is no reason', async () => {
    const s = server();
    s.on('GET /v1/lost-reasons', json(200, { lostReasons: [] }));
    show(<LostReasons />, s);
    expect(await screen.findByRole('heading', { name: 'No lost reasons yet' })).toBeInTheDocument();
  });
});

describe('ActivityTypes', () => {
  it('lists the built-in types in the language, without actions, then the workspace’s own', async () => {
    show(<ActivityTypes />);
    const table = await screen.findByRole('table', { name: 'Activity types' });
    expect(await within(table).findByText('Call')).toBeInTheDocument();
    expect(within(table).getAllByText('Built-in')).toHaveLength(2);
    expect(screen.queryByRole('button', { name: 'Actions for Call' })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Actions for Site visit' })).toBeInTheDocument();
  });

  it('creates a type with a key made from its label, which can be changed', async () => {
    const { s, user } = show(<ActivityTypes />);
    await screen.findByText('Site visit');
    await user.click(screen.getByRole('button', { name: 'New activity type' }));
    const dialog = await screen.findByRole('dialog', { name: 'New activity type' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), 'Démo call');
    expect(within(dialog).getByRole('textbox', { name: 'Key' })).toHaveValue('demo_call');
    await user.click(within(dialog).getByRole('button', { name: 'Create type' }));
    expect((await sent(s, 'POST /v1/commands/activity_type.create'))?.body).toEqual({
      label: 'Démo call',
      key: 'demo_call',
    });
  });

  it('suggests a key an archived type does not hold: archived keys stay taken (R-3.7.1)', async () => {
    const s = server();
    s.on('GET /v1/activity-types', (r) =>
      json(200, {
        activityTypes:
          r.query.get('archived') === 'true'
            ? [
                ...TYPES,
                { ...TYPES[2], id: '01900000-0000-7000-8000-0000000000e2', key: 'demo', label: 'Demo' },
              ]
            : TYPES,
      }),
    );
    const { user } = show(<ActivityTypes />, s);
    await screen.findByText('Site visit');
    await user.click(screen.getByRole('button', { name: 'New activity type' }));
    const dialog = await screen.findByRole('dialog', { name: 'New activity type' });
    await waitFor(() => {
      expect(s.to('GET /v1/activity-types').some((r) => r.query.get('archived') === 'true')).toBe(true);
    });
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), 'Demo');
    expect(within(dialog).getByRole('textbox', { name: 'Key' })).toHaveValue('demo_2');
  });

  it('says a taken key in the dialog, which stays open (R-5.1.8)', async () => {
    const s = server();
    s.on('POST /v1/commands/activity_type.create', problem(409, 'activity_type_key_taken'));
    const { user } = show(<ActivityTypes />, s);
    await screen.findByText('Site visit');
    await user.click(screen.getByRole('button', { name: 'New activity type' }));
    const dialog = await screen.findByRole('dialog', { name: 'New activity type' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), 'Lunch');
    await user.click(within(dialog).getByRole('button', { name: 'Create type' }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent(
      'This key is taken, or was used before. Choose another one.',
    );
    expect(screen.getByRole('dialog', { name: 'New activity type' })).toBeInTheDocument();
    expect(screen.queryByText('Lunch created.')).not.toBeInTheDocument();
  });

  it('keeps a key the person typed when the label changes', async () => {
    const { s, user } = show(<ActivityTypes />);
    await screen.findByText('Site visit');
    await user.click(screen.getByRole('button', { name: 'New activity type' }));
    const dialog = await screen.findByRole('dialog', { name: 'New activity type' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), 'Lunch');
    const key = within(dialog).getByRole('textbox', { name: 'Key' });
    await user.clear(key);
    await user.type(key, 'meal');
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), ' meeting');
    expect(key).toHaveValue('meal');
    await user.click(within(dialog).getByRole('button', { name: 'Create type' }));
    expect((await sent(s, 'POST /v1/commands/activity_type.create'))?.body).toEqual({
      label: 'Lunch meeting',
      key: 'meal',
    });
  });

  it('renames and archives a type of the workspace', async () => {
    const { s, user } = show(<ActivityTypes />);
    await rowAction(user, 'Site visit', 'Rename');
    const dialog = await screen.findByRole('dialog', { name: 'Rename Site visit' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), 's');
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    const renamed = await sent(s, 'POST /v1/commands/activity_type.update');
    expect(renamed?.body).toEqual({ activityTypeId: TYPES[2]?.id, label: 'Site visits' });
    expect(renamed?.headers.get('If-Match')).toBe('"4"');
    await rowAction(user, 'Site visit', 'Archive');
    const confirm = await screen.findByRole('alertdialog', { name: 'Archive Site visit?' });
    await user.click(within(confirm).getByRole('button', { name: 'Archive' }));
    expect((await sent(s, 'POST /v1/commands/activity_type.archive'))?.body).toEqual({
      activityTypeId: TYPES[2]?.id,
    });
  });
});

describe('settings parts', () => {
  it('makes keys of the API’s form from labels in any language', () => {
    expect(keyFrom('Größe des Teams')).toBe('grosse_des_teams');
    expect(keyFrom('  Déjà vu!  ')).toBe('deja_vu');
    expect(keyFrom('2nd contact')).toBe('f_2nd_contact');
    expect(keyFrom('日本')).toBe('f');
    expect(keyFrom('Size', ['size', 'size_2'])).toBe('size_3');
    expect(keyFrom('x'.repeat(100))).toMatch(/^[a-z][a-z0-9_]{0,62}$/);
    // Letters NFKD leaves whole are written out, and capitals are lowered first (ẞ is ß).
    expect(keyFrom('Første møde')).toBe('foerste_moede');
    expect(keyFrom('Næste skridt')).toBe('naeste_skridt');
    expect(keyFrom('STRAẞE')).toBe('strasse');
    expect(keyFrom('Łódź')).toBe('lodz');
    expect(keyFrom('Œuvre')).toBe('oeuvre');
  });

  const KEY = /^[a-z][a-z0-9_]{0,62}$/;
  const key = fc.stringMatching(KEY);

  it('always makes a key of the API’s form, never one taken (property)', () => {
    fc.assert(
      fc.property(
        fc.string({ unit: 'grapheme', maxLength: 120 }),
        fc.array(key, { maxLength: 20 }),
        fc.constantFrom('f', 'field', 'option', 'type'),
        (label, taken, prefix) => {
          const made = keyFrom(label, taken, prefix);
          expect(made).toMatch(KEY);
          expect(taken).not.toContain(made);
        },
      ),
      { numRuns: 1000 },
    );
  });

  it('keeps a label that is already a key as it is, unless it is taken (property)', () => {
    fc.assert(
      fc.property(fc.stringMatching(/^[a-z][a-z0-9]{0,20}(_[a-z0-9]{1,10}){0,3}$/), (label) => {
        expect(keyFrom(label)).toBe(label);
        expect(keyFrom(label, [label])).not.toBe(label);
      }),
    );
  });

  it('moves an id by one place, keeping every id (property)', () => {
    fc.assert(
      fc.property(
        fc.uniqueArray(fc.string(), { minLength: 1, maxLength: 20 }),
        fc.nat(),
        fc.constantFrom(-1 as const, 1 as const),
        (ids, n, delta) => {
          const index = n % ids.length;
          const next = moved(ids, index, delta);
          expect([...next].sort()).toEqual([...ids].sort());
          const to = Math.min(Math.max(index + delta, 0), ids.length - 1);
          expect(next[to]).toBe(ids[index]);
        },
      ),
    );
  });

  it('reads a whole number exactly when it is within the bounds (property)', () => {
    const bounds = fc.constantFrom(PROBABILITY, ROTTING_DAYS);
    fc.assert(
      fc.property(bounds, fc.integer({ min: -50, max: 9999 }), ({ min, max }, n) => {
        expect(wholeNumber(String(n), min, max)).toBe(n >= min && n <= max ? n : null);
        expect(wholeNumber(` ${String(n)} `, min, max)).toBe(n >= min && n <= max ? n : null);
      }),
    );
    expect(wholeNumber('1.5', 0, 100)).toBeNull();
    expect(wholeNumber('', 0, 100)).toBeNull();
  });

  it('moves an id up or down, staying within the list', () => {
    expect(moved(['a', 'b', 'c'], 0, 1)).toEqual(['b', 'a', 'c']);
    expect(moved(['a', 'b', 'c'], 2, -1)).toEqual(['a', 'c', 'b']);
    expect(moved(['a', 'b', 'c'], 0, -1)).toEqual(['a', 'b', 'c']);
    expect(moved(['a', 'b', 'c'], 2, 1)).toEqual(['a', 'b', 'c']);
  });
});
