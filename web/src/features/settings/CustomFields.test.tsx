// docs/SPEC.md §3.8 and R-5.1.8: custom fields in the settings: one tab per entity type (in the
// address); a new field with a key made from its label, its type, scope and options; a change of label,
// required or options (never key or type), options archived rather than dropped; reorder within the
// scope; archive after asking.
import { screen, waitFor, within } from '@testing-library/react';
import userEvent, { type UserEvent } from '@testing-library/user-event';

import type { Schemas } from '../../api/client';
import { fakeServer, json, LINE_A, LINE_OLD, me, problem, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { ToastProvider } from '../../ui/overlay';
import { CustomFields } from './CustomFields';
import { SettingsPage } from './Settings';

/** The element at `index`, failing the test when there is none. */
function nth<T>(items: T[], index: number): T {
  const item = items[index];
  if (item === undefined) throw new Error(`no element at ${String(index)}`);
  return item;
}

function def(n: number, extra: Partial<Schemas['CustomField']>): Schemas['CustomField'] {
  return {
    id: `01900000-0000-7000-8000-0000000000f${String(n)}`,
    entityType: 'deal',
    key: `k${String(n)}`,
    label: `Field ${String(n)}`,
    type: 'text',
    options: [],
    position: n,
    required: false,
    version: 2,
    createdAt: '2026-12-01T10:00:00Z',
    ...extra,
  };
}

const SOURCE = def(1, {
  label: 'Source',
  key: 'source',
  type: 'single_select',
  options: [
    { key: 'web', label: 'Web' },
    { key: 'event', label: 'Event' },
  ],
});
const BUDGET = def(2, { label: 'Budget', key: 'budget', type: 'money', required: true });
const SEATS = def(3, { label: 'Seats', key: 'seats', type: 'number', businessLineId: LINE_A.id });
const BIRTHDAY = def(4, { label: 'Birthday', key: 'birthday', type: 'date', entityType: 'person' });

function server(): FakeServer {
  return fakeServer({
    'GET /v1/business-lines': json(200, { businessLines: [LINE_A] }),
    'GET /v1/custom-fields': json(200, { customFields: [BIRTHDAY, SOURCE, BUDGET, SEATS] }),
    'POST /v1/commands/custom_field.create': (s) => json(200, { ...SOURCE, ...(s.body as object) }),
    'POST /v1/commands/custom_field.update': json(200, { customField: SOURCE, changes: [] }),
    'POST /v1/commands/custom_field.reorder': json(200, { customFields: [] }),
    'POST /v1/commands/custom_field.archive': json(200, { customField: SOURCE, changes: [] }),
  });
}

function show(path = '/settings/fields?entity=deal', s = server()) {
  renderWith(
    <ToastProvider>
      <SettingsPage me={me()}>
        <CustomFields />
      </SettingsPage>
    </ToastProvider>,
    s.api,
    { path },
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

/** An archived field: listed only with ?archived=true; its key stays taken (R-3.8.2). */
const SCORE = def(5, {
  label: 'Lead score',
  key: 'lead_score',
  type: 'number',
  archivedAt: '2026-12-10T10:00:00Z',
});
/** A field of an archived line (LINE_OLD). */
const ROOMS = def(6, { label: 'Rooms', key: 'rooms', type: 'number', businessLineId: LINE_OLD.id });

/** The fake server answering the archived ones too when asked for them, as the API does. */
function withArchived(): FakeServer {
  const s = server();
  s.on('GET /v1/business-lines', (r) =>
    json(200, { businessLines: r.query.get('archived') === 'true' ? [LINE_A, LINE_OLD] : [LINE_A] }),
  );
  s.on('GET /v1/custom-fields', (r) =>
    json(200, {
      customFields:
        r.query.get('archived') === 'true'
          ? [BIRTHDAY, SOURCE, BUDGET, SEATS, ROOMS, SCORE]
          : [BIRTHDAY, SOURCE, BUDGET, SEATS, ROOMS],
    }),
  );
  return s;
}

describe('CustomFields', () => {
  it('suggests a key an archived field does not hold: archived keys stay taken (R-3.8.2)', async () => {
    const { user } = show('/settings/fields?entity=deal', withArchived());
    await screen.findByText('Source');
    await user.click(screen.getByRole('button', { name: 'New field' }));
    const dialog = await screen.findByRole('dialog', { name: 'New field for Deals' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), 'Lead score');
    expect(within(dialog).getByRole('textbox', { name: 'Key' })).toHaveValue('lead_score_2');
  });

  it('names the archived line of a field, marked archived, and offers new fields only lines in use', async () => {
    const { user } = show('/settings/fields?entity=deal', withArchived());
    const table = await screen.findByRole('table', { name: 'Custom fields of Deals' });
    const row = (await within(table).findByText('Rooms')).closest('tr');
    expect(row).not.toBeNull();
    await waitFor(() => {
      expect(row).toHaveTextContent(/Training\s*Archived/);
    });
    await user.click(screen.getByRole('button', { name: 'New field' }));
    const dialog = await screen.findByRole('dialog', { name: 'New field for Deals' });
    await user.click(within(dialog).getByRole('combobox', { name: 'Applies to' }));
    expect((await screen.findAllByRole('option')).map((o) => o.textContent)).toEqual([
      'Whole workspace',
      'Consulting',
    ]);
  });

  it('says a taken key in the dialog, which stays open (R-5.1.8)', async () => {
    const s = server();
    s.on('POST /v1/commands/custom_field.create', problem(409, 'custom_field_key_taken'));
    const { user } = show('/settings/fields?entity=deal', s);
    await screen.findByText('Source');
    await user.click(screen.getByRole('button', { name: 'New field' }));
    const dialog = await screen.findByRole('dialog', { name: 'New field for Deals' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), 'Deal size');
    await user.click(within(dialog).getByRole('button', { name: 'Create field' }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent(
      'This key is taken, or was used before. Choose another one.',
    );
    expect(screen.getByRole('dialog', { name: 'New field for Deals' })).toBeInTheDocument();
    expect(screen.queryByText('Deal size saved.')).not.toBeInTheDocument();
  });

  it('says a taken label when a change is refused, the dialog staying open', async () => {
    const s = server();
    s.on('POST /v1/commands/custom_field.update', problem(409, 'custom_field_label_taken'));
    const { user } = show('/settings/fields?entity=deal', s);
    await rowAction(user, 'Budget', 'Edit');
    const dialog = await screen.findByRole('dialog', { name: /Budget/ });
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), ' total');
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent('This name is already in use.');
    expect(screen.queryByText('Budget total saved.')).not.toBeInTheDocument();
  });

  it('shows the fields of the entity type in the address, with key, type and scope', async () => {
    show();
    expect(screen.getByRole('tab', { name: 'Deals' })).toHaveAttribute('aria-selected', 'true');
    const table = await screen.findByRole('table', { name: 'Custom fields of Deals' });
    await within(table).findByText('Source');
    const rows = within(table)
      .getAllByRole('row')
      .slice(1)
      .map((r) => r.textContent);
    expect(rows[0]).toMatch(/Source.*source.*One option.*Whole workspace/);
    expect(rows[1]).toMatch(/Budget Required.*budget.*Amount of money/);
    expect(rows[2]).toMatch(/Seats.*seats.*Number.*Consulting/);
  });

  it('keeps the chosen tab in the address', async () => {
    const { user } = show('/settings/fields');
    expect(screen.getByRole('tab', { name: 'People' })).toHaveAttribute('aria-selected', 'true');
    expect(await screen.findByText('Birthday')).toBeInTheDocument();
    await user.click(screen.getByRole('tab', { name: 'Organizations' }));
    expect(window.location.search).toBe('?entity=organisation');
    expect(
      await screen.findByRole('heading', { name: 'No custom fields for Organizations yet' }),
    ).toBeInTheDocument();
  });

  it('creates a select field for one line with options whose keys come from their labels', async () => {
    const { s, user } = show();
    await screen.findByText('Source');
    await user.click(screen.getByRole('button', { name: 'New field' }));
    const dialog = await screen.findByRole('dialog', { name: 'New field for Deals' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), 'Deal size');
    expect(within(dialog).getByRole('textbox', { name: 'Key' })).toHaveValue('deal_size');
    await user.click(within(dialog).getByRole('combobox', { name: 'Type' }));
    await user.click(await screen.findByRole('option', { name: 'Several options' }));
    await user.click(within(dialog).getByRole('combobox', { name: 'Applies to' }));
    await user.click(await screen.findByRole('option', { name: 'Consulting' }));
    await user.click(within(dialog).getByRole('button', { name: 'Add option' }));
    await user.type(within(dialog).getByRole('textbox', { name: 'Option 1' }), 'Small');
    await user.click(within(dialog).getByRole('button', { name: 'Add option' }));
    await user.type(within(dialog).getByRole('textbox', { name: 'Option 2' }), 'Very large');
    await user.click(within(dialog).getByRole('button', { name: 'Add option' }));
    await user.click(nth(within(dialog).getAllByRole('button', { name: 'Remove' }), 2));
    await user.click(within(dialog).getByRole('checkbox', { name: /^Required/ }));
    await user.click(within(dialog).getByRole('button', { name: 'Create field' }));
    expect((await sent(s, 'POST /v1/commands/custom_field.create'))?.body).toEqual({
      entityType: 'deal',
      key: 'deal_size',
      label: 'Deal size',
      type: 'multi_select',
      required: true,
      businessLineId: LINE_A.id,
      options: [
        { key: 'small', label: 'Small' },
        { key: 'very_large', label: 'Very large' },
      ],
    });
  });

  it('offers no line scope for people and organisations (R-3.8.1)', async () => {
    const { user } = show('/settings/fields?entity=person');
    await screen.findByText('Birthday');
    await user.click(screen.getByRole('button', { name: 'New field' }));
    const dialog = await screen.findByRole('dialog', { name: 'New field for People' });
    expect(within(dialog).queryByRole('combobox', { name: 'Applies to' })).not.toBeInTheDocument();
  });

  it('changes label, options and required with the version, archiving an option rather than dropping it', async () => {
    const { s, user } = show();
    await rowAction(user, 'Source', 'Edit');
    const dialog = await screen.findByRole('dialog', { name: 'Edit Source' });
    expect(within(dialog).queryByRole('textbox', { name: 'Key' })).not.toBeInTheDocument();
    expect(within(dialog).queryByRole('combobox', { name: 'Type' })).not.toBeInTheDocument();
    // Existing options cannot be removed, only archived.
    expect(within(dialog).queryByRole('button', { name: 'Remove' })).not.toBeInTheDocument();
    await user.click(nth(within(dialog).getAllByRole('checkbox', { name: 'Archived' }), 1));
    await user.click(within(dialog).getByRole('button', { name: 'Add option' }));
    await user.type(within(dialog).getByRole('textbox', { name: 'Option 3' }), 'Partner');
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    const update = await sent(s, 'POST /v1/commands/custom_field.update');
    expect(update?.body).toEqual({
      customFieldId: SOURCE.id,
      options: [
        { key: 'web', label: 'Web' },
        { key: 'event', label: 'Event', archived: true },
        { key: 'partner', label: 'Partner' },
      ],
    });
    expect(update?.headers.get('If-Match')).toBe('"2"');
  });

  it('sends nothing when an edit changed nothing', async () => {
    const { s, user } = show();
    await rowAction(user, 'Budget', 'Edit');
    const dialog = await screen.findByRole('dialog', { name: 'Edit Budget' });
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
    expect(s.to('POST /v1/commands/custom_field.update')).toEqual([]);
  });

  it('moves a field within its scope only', async () => {
    const { s, user } = show();
    await rowAction(user, 'Source', 'Move down');
    expect((await sent(s, 'POST /v1/commands/custom_field.reorder'))?.body).toEqual({
      entityType: 'deal',
      customFieldIds: [BUDGET.id, SOURCE.id],
    });
    // The line's only field has nowhere to move.
    await user.click(await screen.findByRole('button', { name: 'Actions for Seats' }));
    expect(await screen.findByRole('menuitem', { name: 'Move up' })).toHaveAttribute('aria-disabled', 'true');
    expect(screen.getByRole('menuitem', { name: 'Move down' })).toHaveAttribute('aria-disabled', 'true');
  });

  it('archives a field after asking', async () => {
    const { s, user } = show();
    await rowAction(user, 'Budget', 'Archive');
    const confirm = await screen.findByRole('alertdialog', { name: 'Archive the field Budget?' });
    await user.click(within(confirm).getByRole('button', { name: 'Archive' }));
    const archived = await sent(s, 'POST /v1/commands/custom_field.archive');
    expect(archived?.body).toEqual({ customFieldId: BUDGET.id });
  });
});
