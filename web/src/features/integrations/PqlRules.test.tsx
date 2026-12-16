// docs/SPEC.md R-3.10.8 to R-3.10.10 and R-5.1.19: Settings › Integrations' PQL rules. A product's rules
// with their conditions in a sentence, score and status; the condition builder over the three kinds, with
// the preview of how many current leads a rule would match; a change sends only what changed, with the
// version read; deleting after asking; the toast counts the leads the evaluation changed.
import { screen, waitFor, within } from '@testing-library/react';
import userEvent, { type UserEvent } from '@testing-library/user-event';

import type { Schemas } from '../../api/client';
import { fakeServer, json, LINE_B, me, problem, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { ToastProvider } from '../../ui/overlay';
import { SettingsPage } from '../settings/Settings';
import { Integrations } from './Integrations';
import type { PqlRule } from './pql';

const APP: Schemas['Product'] = {
  id: '01900000-0000-7000-8000-0000000000f1',
  name: 'Acme App',
  businessLineId: LINE_B.id,
  version: 1,
  createdAt: '2026-12-01T10:00:00Z',
};

const TEAM: PqlRule = {
  id: '01900000-0000-7000-8000-0000000000d1',
  productId: APP.id,
  businessLineId: LINE_B.id,
  name: 'Activated team',
  score: 80,
  active: true,
  conditions: [
    { kind: 'event', type: 'activated' },
    { kind: 'property_at_least', type: 'usage', property: 'seats', value: '3' },
  ],
  version: 4,
  createdAt: '2026-12-01T10:00:00Z',
  updatedAt: '2026-12-01T10:00:00Z',
};
const BUSY: PqlRule = {
  ...TEAM,
  id: '01900000-0000-7000-8000-0000000000d2',
  name: 'Busy week',
  score: 40,
  active: false,
  conditions: [{ kind: 'count_at_least', type: 'report.exported', count: 5, withinDays: 7 }],
  version: 1,
};

const evaluation = (changed: number) => ({ leads: 12, changed });

function server(rules: PqlRule[] = [TEAM, BUSY]): FakeServer {
  return fakeServer({
    'GET /v1/capture-tokens': json(200, { captureTokens: [] }),
    'GET /v1/business-lines': json(200, { businessLines: [LINE_B] }),
    'GET /v1/products': json(200, { products: [APP] }),
    [`GET /v1/products/${APP.id}/ingest-keys`]: json(200, { ingestKeys: [] }),
    [`GET /v1/products/${APP.id}/pql-rules`]: json(200, { pqlRules: rules }),
    [`GET /v1/products/${APP.id}/pql-rules/preview`]: json(200, { leads: 12, matching: 5 }),
    'POST /v1/commands/pql_rule.create': (sent) =>
      json(200, { ...TEAM, id: 'new-rule', ...(sent.body as object), evaluation: evaluation(3) }),
    'POST /v1/commands/pql_rule.update': (sent) =>
      json(200, { ...TEAM, ...(sent.body as object), changes: [], evaluation: evaluation(1) }),
    'POST /v1/commands/pql_rule.delete': json(200, {
      ...TEAM,
      deletedAt: '2026-12-15T10:00:00Z',
      evaluation: evaluation(2),
    }),
  });
}

function show(s = server()) {
  renderWith(
    <ToastProvider>
      <SettingsPage me={me()}>
        <Integrations />
      </SettingsPage>
    </ToastProvider>,
    s.api,
    { path: '/settings/integrations' },
  );
  return { s, user: userEvent.setup() };
}

async function ruleRows() {
  const table = await screen.findByRole('table', { name: 'PQL rules of Acme App' });
  await waitFor(() => {
    expect(table).not.toHaveAttribute('aria-busy');
  });
  return within(table).getAllByRole('row').slice(1);
}

async function choose(user: UserEvent, scope: HTMLElement, field: string, option: string) {
  await user.click(within(scope).getByRole('combobox', { name: field }));
  await user.click(await screen.findByRole('option', { name: option }));
}

async function openNew(user: UserEvent) {
  const [button] = await screen.findAllByRole('button', { name: 'New PQL rule' });
  if (button === undefined) throw new Error('no "New PQL rule" button');
  await user.click(button);
  return screen.findByRole('dialog', { name: 'New PQL rule for Acme App' });
}

const condition = (dialog: HTMLElement, n: number) =>
  within(dialog).getByRole('group', { name: `Condition ${String(n)}` });

describe('PqlRules', () => {
  it('lists the rules with their conditions in a sentence, score and status', async () => {
    show();
    const cells = (await ruleRows()).map((r) =>
      within(r)
        .getAllByRole('cell')
        .slice(0, 4)
        .map((c) => c.textContent),
    );
    expect(cells).toEqual([
      [
        'Activated team',
        'ConditionsActivated and Used the product with seats of at least 3',
        'Score80',
        'StatusActive',
      ],
      ['Busy week', 'Conditions“report.exported” at least 5 times in 7 days', 'Score40', 'StatusOff'],
    ]);
  });

  // Regression: the closed rule dialog asked for a preview on load and re-rendered every 300 ms.
  it('asks for no preview until a rule’s dialog is opened', async () => {
    const { s, user } = show();
    await ruleRows();
    await new Promise((resolve) => setTimeout(resolve, 400));
    expect(s.to(`GET /v1/products/${APP.id}/pql-rules/preview`)).toEqual([]);
    const dialog = await openNew(user);
    expect(await within(dialog).findByText(/^Would match/)).toBeInTheDocument();
    expect(s.to(`GET /v1/products/${APP.id}/pql-rules/preview`)).toHaveLength(1);
  });

  it('says at the field which number is out of its range', async () => {
    const { s, user } = show();
    await ruleRows();
    const dialog = await openNew(user);
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), 'Out of range');
    await user.type(within(dialog).getByRole('textbox', { name: /^Score/ }), '50');
    const first = condition(dialog, 1);
    await choose(user, first, 'Condition', 'An event happened often');
    await user.type(within(first).getByRole('textbox', { name: 'At least this many times' }), '0');
    await user.type(within(first).getByRole('textbox', { name: 'Within this many days' }), '400');
    await user.click(within(dialog).getByRole('button', { name: 'Save rule' }));
    expect(
      within(first).getByRole('textbox', { name: 'At least this many times' }),
    ).toHaveAccessibleDescription('Enter a whole number from 1 to 1,000.');
    expect(within(first).getByRole('textbox', { name: 'Within this many days' })).toHaveAccessibleDescription(
      'Enter a whole number from 1 to 365.',
    );
    expect(s.to('POST /v1/commands/pql_rule.create')).toEqual([]);
  });

  it('builds a rule over the three kinds, previews it, and creates it', async () => {
    const { s, user } = show();
    await ruleRows();
    const dialog = await openNew(user);
    expect(dialog).toHaveTextContent('Conditions are checked when a new event arrives.');
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), ' Ready team ');
    await user.type(within(dialog).getByRole('textbox', { name: /^Score/ }), '90');

    // Condition 1: an event of a type of the product's own.
    const first = condition(dialog, 1);
    await choose(user, first, 'Event', 'Another event type');
    await user.type(within(first).getByRole('textbox', { name: /^Event type/ }), 'seat.added');

    // Condition 2: a property at least a value.
    await user.click(within(dialog).getByRole('button', { name: 'Add condition' }));
    const second = condition(dialog, 2);
    await choose(user, second, 'Condition', 'A property reached a value');
    await choose(user, second, 'Event', 'Used the product');
    await user.type(within(second).getByRole('textbox', { name: 'Property' }), 'seats');
    await user.type(within(second).getByRole('textbox', { name: 'At least' }), '12.5');

    // Condition 3: a count in a period.
    await user.click(within(dialog).getByRole('button', { name: 'Add condition' }));
    const third = condition(dialog, 3);
    await choose(user, third, 'Condition', 'An event happened often');
    await choose(user, third, 'Event', 'Activated');
    await user.type(within(third).getByRole('textbox', { name: 'At least this many times' }), '3');
    await user.type(within(third).getByRole('textbox', { name: 'Within this many days' }), '14');

    const conditions = [
      { kind: 'event', type: 'seat.added' },
      { kind: 'property_at_least', type: 'usage', property: 'seats', value: '12.5' },
      { kind: 'count_at_least', type: 'activated', count: 3, withinDays: 14 },
    ];
    // Asked for once the builder rests, with the conditions as pql_rule.create takes them.
    await waitFor(() => {
      const asked = s
        .to(`GET /v1/products/${APP.id}/pql-rules/preview`)
        .map((x) => x.query.get('conditions'));
      expect(asked.at(-1)).toBe(JSON.stringify(conditions));
    });
    expect(
      await within(dialog).findByText('Would match 5 of 12 new and qualified leads now.'),
    ).toBeInTheDocument();

    await user.click(within(dialog).getByRole('button', { name: 'Save rule' }));
    expect(await screen.findByText('Ready team saved. 3 leads changed.')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/pql_rule.create').map((x) => x.body)).toEqual([
      { productId: APP.id, name: 'Ready team', score: 90, active: true, conditions },
    ]);
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
  });

  it('says which fields are missing or no number, without sending', async () => {
    const { s, user } = show();
    await ruleRows();
    const dialog = await openNew(user);
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), 'Half done');
    await user.type(within(dialog).getByRole('textbox', { name: /^Score/ }), '120');
    const first = condition(dialog, 1);
    await choose(user, first, 'Condition', 'An event happened often');
    await user.type(within(first).getByRole('textbox', { name: 'At least this many times' }), 'three');
    await user.click(within(dialog).getByRole('button', { name: 'Save rule' }));
    expect(within(dialog).getByRole('textbox', { name: /^Score/ })).toHaveAccessibleDescription(
      /Enter a whole number from 1 to 100\./,
    );
    expect(
      within(first).getByRole('textbox', { name: 'At least this many times' }),
    ).toHaveAccessibleDescription('Enter a whole number.');
    expect(within(first).getByRole('textbox', { name: 'Within this many days' })).toHaveAccessibleDescription(
      'Fill this in.',
    );
    expect(s.to('POST /v1/commands/pql_rule.create')).toEqual([]);
    // A preview is asked for only while every condition is complete: the new rule's "Signed up" alone.
    const asked = s.to(`GET /v1/products/${APP.id}/pql-rules/preview`).map((x) => x.query.get('conditions'));
    expect(new Set(asked)).toEqual(new Set([JSON.stringify([{ kind: 'event', type: 'signup' }])]));
    expect(within(dialog).queryByText(/^Would match/)).toBeNull();
  });

  it('changes only what changed, with the version read', async () => {
    const { s, user } = show();
    await ruleRows();
    await user.click(screen.getByRole('button', { name: 'Actions for Activated team' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Edit' }));
    const dialog = await screen.findByRole('dialog', { name: 'Edit Activated team' });
    expect(within(condition(dialog, 2)).getByRole('textbox', { name: 'Property' })).toHaveValue('seats');
    const score = within(dialog).getByRole('textbox', { name: /^Score/ });
    await user.clear(score);
    await user.type(score, '85');
    await user.click(within(dialog).getByRole('checkbox', { name: 'Active: flag leads with this rule' }));
    await user.click(within(dialog).getByRole('button', { name: 'Save rule' }));
    expect(await screen.findByText('Activated team saved. 1 lead changed.')).toBeInTheDocument();
    const [sent] = s.to('POST /v1/commands/pql_rule.update');
    expect(sent?.body).toEqual({ ruleId: TEAM.id, score: 85, active: false });
    expect(sent?.headers.get('If-Match')).toBe('"4"');
  });

  it('removes a condition and sends the rest', async () => {
    const { s, user } = show();
    await ruleRows();
    await user.click(screen.getByRole('button', { name: 'Actions for Activated team' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Edit' }));
    const dialog = await screen.findByRole('dialog', { name: 'Edit Activated team' });
    await user.click(within(dialog).getByRole('button', { name: 'Remove condition 1' }));
    // The last one left cannot be removed.
    expect(within(dialog).queryByRole('button', { name: /^Remove condition/ })).toBeNull();
    await user.click(within(dialog).getByRole('button', { name: 'Save rule' }));
    await screen.findByText('Activated team saved. 1 lead changed.');
    expect(s.to('POST /v1/commands/pql_rule.update').map((x) => x.body)).toEqual([
      {
        ruleId: TEAM.id,
        conditions: [{ kind: 'property_at_least', type: 'usage', property: 'seats', value: '3' }],
      },
    ]);
  });

  it('says a refusal inline and stays open', async () => {
    const s = server();
    s.on('POST /v1/commands/pql_rule.update', problem(409, 'version_conflict'));
    const { user } = show(s);
    await ruleRows();
    await user.click(screen.getByRole('button', { name: 'Actions for Busy week' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Edit' }));
    const dialog = await screen.findByRole('dialog', { name: 'Edit Busy week' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), '!');
    await user.click(within(dialog).getByRole('button', { name: 'Save rule' }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent(
      'Someone else changed this rule in the meantime.',
    );
  });

  it('deletes a rule after asking', async () => {
    const { s, user } = show();
    await ruleRows();
    await user.click(screen.getByRole('button', { name: 'Actions for Busy week' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Delete' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Delete Busy week?' });
    expect(confirm).toHaveTextContent('Leads it flagged lose the flag unless another rule matches them.');
    await user.click(within(confirm).getByRole('button', { name: 'Delete rule' }));
    expect(await screen.findByText('Busy week deleted.')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/pql_rule.delete').map((x) => x.body)).toEqual([{ ruleId: BUSY.id }]);
  });

  // pql_rule.create never adds a rule to an archived product (R-3.10.8; docs/assumptions/inbound.md#a100),
  // so none is offered; its rules can still be edited or deleted.
  it('offers no new rule on an archived product, and says why', async () => {
    const s = server();
    s.on('GET /v1/products', json(200, { products: [{ ...APP, archivedAt: '2026-12-10T10:00:00Z' }] }));
    const { user } = show(s);
    expect(await ruleRows()).toHaveLength(2);
    const note =
      'This product is archived, so it takes no new rules. You can still edit or delete the ones it has.';
    expect(screen.getByText(note)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'New PQL rule' })).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Actions for Busy week' }));
    expect(await screen.findByRole('menuitem', { name: 'Edit' })).toBeInTheDocument();
  });

  it('offers no first rule on an archived product without rules', async () => {
    const s = server([]);
    s.on('GET /v1/products', json(200, { products: [{ ...APP, archivedAt: '2026-12-10T10:00:00Z' }] }));
    show(s);
    expect(await screen.findByRole('heading', { name: 'No PQL rules yet' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'New PQL rule' })).not.toBeInTheDocument();
  });

  it('starts an empty product at its first rule', async () => {
    show(server([]));
    expect(await screen.findByRole('heading', { name: 'No PQL rules yet' })).toBeInTheDocument();
  });
});
