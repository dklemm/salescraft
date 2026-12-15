// docs/SPEC.md R-3.2.1, R-3.2.2 and R-5.1.8: the business lines settings: every line with its colour
// and currency, a new line with its first pipeline from a template, changes sent with If-Match and
// only what changed, archiving after asking, restoring; settings only for owners and admins.
import { screen, waitFor, within } from '@testing-library/react';
import userEvent, { type UserEvent } from '@testing-library/user-event';

import type { Me } from '../../api/client';
import { fakeServer, json, LINE_A, LINE_B, LINE_OLD, me, problem, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { ToastProvider } from '../../ui/overlay';
import { BusinessLines } from './BusinessLines';
import { SettingsPage } from './Settings';

/** The element at `index`, failing the test when there is none. */
function nth<T>(items: T[], index: number): T {
  const item = items[index];
  if (item === undefined) throw new Error(`no element at ${String(index)}`);
  return item;
}

const CURRENCIES = [
  { code: 'CHF', exponent: 2 },
  { code: 'EUR', exponent: 2 },
  { code: 'USD', exponent: 2 },
];

function server(lines = [LINE_A, LINE_B, LINE_OLD]): FakeServer {
  return fakeServer({
    'GET /v1/business-lines': json(200, { businessLines: lines }),
    'GET /v1/currencies': json(200, { currencies: CURRENCIES }),
    'POST /v1/commands/business_line.create': (s) =>
      json(200, { ...LINE_A, id: 'new-line', ...(s.body as object) }),
    'POST /v1/commands/business_line.update': json(200, { businessLine: LINE_A, changes: [] }),
    'POST /v1/commands/business_line.archive': json(200, { businessLine: LINE_B, changes: [] }),
    'POST /v1/commands/business_line.restore': json(200, { businessLine: LINE_OLD, changes: [] }),
  });
}

function show(s = server(), who: Me = me()) {
  renderWith(
    <ToastProvider>
      <SettingsPage me={who}>
        <BusinessLines />
      </SettingsPage>
    </ToastProvider>,
    s.api,
    { path: '/settings/lines' },
  );
  return { s, user: userEvent.setup() };
}

async function rows() {
  const table = await screen.findByRole('table', { name: 'Business lines' });
  await waitFor(() => {
    expect(table).not.toHaveAttribute('aria-busy');
  });
  return within(table).getAllByRole('row').slice(1);
}

function toasts() {
  return within(screen.getByRole('region', { name: 'Notifications (F8)' }))
    .queryAllByRole('listitem')
    .map((t) => t.textContent);
}

async function choose(user: UserEvent, scope: HTMLElement, field: string, option: string | RegExp) {
  await user.click(within(scope).getByRole('combobox', { name: field }));
  await user.click(await screen.findByRole('option', { name: option }));
}

async function rowAction(user: UserEvent, name: string, action: string) {
  await user.click(await screen.findByRole('button', { name: `Actions for ${name}` }));
  await user.click(await screen.findByRole('menuitem', { name: action }));
}

describe('BusinessLines', () => {
  it('lists every line with its colour and currency, archived ones marked', async () => {
    show();
    const cells = (await rows()).map((r) =>
      within(r)
        .getAllByRole('cell')
        .slice(0, 3)
        .map((c) => c.textContent),
    );
    // Each cell carries its column's name too (the table's layout at phone width).
    expect(cells).toEqual([
      ['Consulting ', 'ColorIndigo', 'Default currencyEUR'],
      ['Product X ', 'ColorTeal', 'Default currencyEUR'],
      ['Training Archived', 'ColorAmber', 'Default currencyEUR'],
    ]);
    expect(screen.getByRole('navigation', { name: 'Settings' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Business lines' })).toHaveAttribute('aria-current', 'page');
  });

  // R-5.1.12: the colour is shown, never alone: the swatch beside the colour's name, in the table and in
  // the picker, its value and its options alike.
  it('shows each colour as a swatch beside its name, in the table and the picker', async () => {
    const { user } = show();
    const swatch = (scope: HTMLElement) => scope.querySelector('[data-colour] [aria-hidden="true"]');
    const colourCell = (row: HTMLElement) => nth(within(row).getAllByRole('cell'), 1);
    const cells = (await rows()).map(colourCell);
    expect(cells.map((c) => c.querySelector('[data-colour]')?.getAttribute('data-colour'))).toEqual([
      'indigo',
      'teal',
      'amber',
    ]);
    for (const cell of cells) expect(swatch(cell)).not.toBeNull();
    await rowAction(user, 'Consulting', 'Edit');
    const dialog = await screen.findByRole('dialog', { name: /Consulting/ });
    const picker = within(dialog).getByRole('combobox', { name: 'Color' });
    expect(picker).toHaveTextContent('Indigo');
    expect(swatch(picker)).not.toBeNull();
    await user.click(picker);
    const options = await screen.findAllByRole('option');
    expect(options).toHaveLength(12);
    expect(options.map((o) => o.querySelector('[data-colour]')?.getAttribute('data-colour'))).toEqual([
      'indigo',
      'blue',
      'cyan',
      'teal',
      'green',
      'lime',
      'amber',
      'orange',
      'tomato',
      'pink',
      'violet',
      'brown',
    ]);
    expect(options.map((o) => o.textContent)).toContain('Teal (in use)');
    await user.keyboard('{Escape}');
  });

  it('creates a line with its first pipeline from a template in one step (R-3.2.2)', async () => {
    const { s, user } = show();
    await rows();
    await user.click(screen.getByRole('button', { name: 'New business line' }));
    const dialog = await screen.findByRole('dialog', { name: 'New business line' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), '  Training 2027 ');
    await choose(user, dialog, 'Color', 'Violet');
    await choose(user, dialog, 'Default currency', /^CHF/);
    expect(within(dialog).getByRole('radio', { name: 'General sales' })).toBeChecked();
    await user.click(within(dialog).getByRole('radio', { name: 'Consulting' }));
    await user.click(within(dialog).getByRole('button', { name: 'Create line' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
    expect(s.to('POST /v1/commands/business_line.create')[0]?.body).toEqual({
      name: 'Training 2027',
      colour: 'violet',
      defaultCurrency: 'CHF',
      pipelineTemplate: 'consulting',
    });
    expect(toasts()).toEqual(['Training 2027 created.']);
    // The lines, and the pipelines and lost reasons a template adds, are read again.
    await waitFor(() => {
      expect(s.to('GET /v1/business-lines').length).toBeGreaterThan(1);
    });
  });

  it('leaves the colour and currency to the server, and can create a line without a pipeline', async () => {
    const { s, user } = show();
    await rows();
    await user.click(screen.getByRole('button', { name: 'New business line' }));
    const dialog = await screen.findByRole('dialog', { name: 'New business line' });
    // A colour another line in use has is marked; the archived line's is free again.
    await user.click(within(dialog).getByRole('combobox', { name: 'Color' }));
    expect(await screen.findByRole('option', { name: 'Indigo (in use)' })).toBeInTheDocument();
    expect(screen.getByRole('option', { name: 'Amber' })).toBeInTheDocument();
    await user.keyboard('{Escape}');
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), 'Partners');
    await user.click(within(dialog).getByRole('radio', { name: 'No pipeline for now' }));
    await user.click(within(dialog).getByRole('button', { name: 'Create line' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/business_line.create')).toHaveLength(1);
    });
    expect(s.to('POST /v1/commands/business_line.create')[0]?.body).toEqual({ name: 'Partners' });
  });

  it('says a taken name in the dialog, which stays open', async () => {
    const s = server();
    s.on('POST /v1/commands/business_line.create', problem(409, 'business_line_name_taken'));
    const { user } = show(s);
    await rows();
    await user.click(screen.getByRole('button', { name: 'New business line' }));
    const dialog = await screen.findByRole('dialog', { name: 'New business line' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), 'Consulting');
    await user.click(within(dialog).getByRole('button', { name: 'Create line' }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent(
      "There's already a business line with this name.",
    );
    expect(toasts()).toEqual([]);
    // A new opening starts afresh.
    await user.click(within(dialog).getByRole('button', { name: 'Cancel' }));
    await user.click(screen.getByRole('button', { name: 'New business line' }));
    const again = await screen.findByRole('dialog', { name: 'New business line' });
    expect(within(again).getByRole('textbox', { name: 'Name' })).toHaveValue('');
    expect(within(again).queryByRole('alert')).not.toBeInTheDocument();
  });

  it('changes a line with the version it read, sending only what changed', async () => {
    const { s, user } = show();
    await rows();
    await rowAction(user, 'Consulting', 'Edit');
    const dialog = await screen.findByRole('dialog', { name: 'Edit Consulting' });
    expect(within(dialog).queryByRole('radiogroup')).not.toBeInTheDocument();
    await choose(user, dialog, 'Default currency', /^USD/);
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
    const [sent] = s.to('POST /v1/commands/business_line.update');
    expect(sent?.body).toEqual({ businessLineId: LINE_A.id, defaultCurrency: 'USD' });
    expect(sent?.headers.get('If-Match')).toBe('"1"');
    expect(toasts()).toEqual(['Consulting saved.']);
  });

  it('sends nothing when nothing changed', async () => {
    const { s, user } = show();
    await rows();
    await rowAction(user, 'Product X', 'Edit');
    const dialog = await screen.findByRole('dialog', { name: 'Edit Product X' });
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
    expect(s.to('POST /v1/commands/business_line.update')).toEqual([]);
    expect(toasts()).toEqual([]);
  });

  it('archives a line after asking, and restores an archived one', async () => {
    const { s, user } = show();
    await rows();
    await rowAction(user, 'Product X', 'Archive');
    const confirm = await screen.findByRole('alertdialog', { name: 'Archive Product X?' });
    await user.click(within(confirm).getByRole('button', { name: 'Archive' }));
    await waitFor(() => {
      expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
    });
    const [archived] = s.to('POST /v1/commands/business_line.archive');
    expect(archived?.body).toEqual({ businessLineId: LINE_B.id });
    expect(archived?.headers.get('If-Match')).toBe('"1"');

    await rowAction(user, 'Training', 'Restore');
    await waitFor(() => {
      expect(s.to('POST /v1/commands/business_line.restore')).toHaveLength(1);
    });
    expect(s.to('POST /v1/commands/business_line.restore')[0]?.headers.get('If-Match')).toBe('"2"');
    await waitFor(() => {
      expect(toasts()).toEqual(['Product X archived.', 'Training restored.']);
    });
  });

  it('says a refused archive in the confirmation, which stays open', async () => {
    const s = server();
    s.on('POST /v1/commands/business_line.archive', problem(409, 'version_conflict'));
    const { user } = show(s);
    await rows();
    await rowAction(user, 'Product X', 'Archive');
    const confirm = await screen.findByRole('alertdialog', { name: 'Archive Product X?' });
    await user.click(within(confirm).getByRole('button', { name: 'Archive' }));
    expect(await within(confirm).findByRole('alert')).toHaveTextContent('Someone else changed this');
  });

  it('starts a new workspace with an empty state that creates the first line', async () => {
    const { user } = show(server([]));
    expect(await screen.findByRole('heading', { name: 'No business lines yet' })).toBeInTheDocument();
    const buttons = screen.getAllByRole('button', { name: 'New business line' });
    expect(buttons).toHaveLength(2);
    await user.click(nth(buttons, 1));
    expect(await screen.findByRole('dialog', { name: 'New business line' })).toBeInTheDocument();
  });

  it('tells members the settings are for owners and admins', async () => {
    const s = server();
    show(s, me('member'));
    expect(
      await screen.findByRole('heading', { name: 'Settings are for owners and admins' }),
    ).toBeInTheDocument();
    expect(screen.queryByRole('table')).not.toBeInTheDocument();
    expect(s.to('GET /v1/business-lines')).toEqual([]);
  });
});
