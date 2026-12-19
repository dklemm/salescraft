// docs/SPEC.md R-3.7.4, R-3.7.5, R-3.7.9 and R-5.1.11: a record's timeline: planned activities first
// (overdue marked; ticking one completes it and offers the next, in one activity.complete with
// If-Match), pinned notes, then the history: Markdown notes without raw HTML, done activities (unticking
// reopens), events as sentences with what changed and who did it (a member, an agent, the CRM).
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import type { Schemas } from '../../api/client';
import { LINE_A, LINE_B, json, me, member, problem } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { ToastProvider } from '../../ui/overlay';
import {
  ACME_ID,
  ANNA_ID,
  contactServer,
  MEMBERS,
  organisation,
  withOverrides,
  type Overrides,
  present,
} from '../contacts/fixtures';
import type { Subject } from './api';
import { sentenceOf } from './events';
import { noteUrl } from './Markdown';
import { Timeline } from './Timeline';

const SUBJECT: Subject = { type: 'person', id: ANNA_ID };
const olive = { kind: 'user' as const, id: 'user-olive', name: 'Olive Owner' };
const max = { kind: 'user' as const, id: 'user-max', name: 'Max' };

function activity(extra: Overrides<Schemas['Activity']> = {}): Schemas['Activity'] {
  return withOverrides(
    {
      id: 'act-1',
      type: 'call',
      subject: 'Call back',
      body: '',
      dueDate: '2026-12-10',
      due: 'overdue',
      done: false,
      assigneeId: 'user-olive',
      personId: ANNA_ID,
      version: 3,
      createdAt: '2026-12-01T10:00:00Z',
      createdBy: { kind: 'user', id: 'user-olive' },
    } satisfies Schemas['Activity'],
    extra,
  );
}

function note(extra: Partial<Schemas['Note']> = {}): Schemas['Note'] {
  return {
    id: 'note-1',
    body: 'Plain words',
    author: { kind: 'user', id: 'user-olive' },
    pinned: false,
    personId: ANNA_ID,
    version: 2,
    createdAt: '2026-12-12T09:00:00Z',
    ...extra,
  };
}

function event(command: string, extra: Partial<Schemas['Event']> = {}): Schemas['Event'] {
  return { id: `ev-${command}`, command, changes: [], entities: [{ type: 'person', id: ANNA_ID }], ...extra };
}

const MARKDOWN =
  '**Bold** and [site](https://example.com) and [bad](javascript:alert(1)) <b>raw</b> ![pixel](https://t.example/p.gif)';

const PAGE = {
  planned: [
    activity(),
    activity({
      id: 'act-2',
      subject: 'Send offer',
      due: 'today',
      dueDate: undefined,
      dueAt: '2026-12-15T13:30:00Z',
    }),
  ],
  pinned: [note({ id: 'note-pinned', body: 'Pinned words', pinned: true })],
  items: [
    {
      kind: 'note',
      at: '2026-12-14T09:00:00Z',
      actor: max,
      note: note({ id: 'note-2', body: MARKDOWN, author: { kind: 'user', id: 'user-max' } }),
    },
    {
      kind: 'activity',
      at: '2026-12-13T09:00:00Z',
      actor: olive,
      activity: activity({
        id: 'act-done',
        subject: 'Intro call',
        done: true,
        due: 'done',
        doneAt: '2026-12-13T09:00:00Z',
      }),
    },
    {
      kind: 'event',
      at: '2026-12-12T09:00:00Z',
      actor: olive,
      event: event('person.update', {
        changes: [
          { field: 'title', from: 'Sales', to: 'CEO' },
          { field: 'country', from: null, to: 'DE' },
          { field: 'ownerId', from: 'user-olive', to: 'user-max' },
          { field: 'phones', from: [{ number: '+1 1' }], to: [] },
        ],
      }),
    },
    {
      kind: 'event',
      at: '2026-12-11T09:00:00Z',
      actor: { kind: 'agent', id: 'agent-1' },
      event: event('relationship.create', {
        entities: [
          { type: 'relationship', id: 'r1', businessLine: LINE_A.id },
          { type: 'person', id: ANNA_ID },
        ],
        changes: [{ field: 'status', from: null, to: 'prospect' }],
      }),
    },
    {
      kind: 'event',
      at: '2026-12-10T09:00:00Z',
      actor: { kind: 'system' },
      event: event('person.link_organisation', {
        entities: [
          { type: 'person', id: ANNA_ID },
          { type: 'organisation', id: ACME_ID },
        ],
      }),
    },
  ],
  nextCursor: 'older',
};

function server(page: unknown = PAGE) {
  return contactServer({
    'GET /v1/timeline': (r) =>
      r.query.get('cursor') === 'older'
        ? json(200, {
            planned: [],
            pinned: [],
            items: [
              { kind: 'event', at: '2026-11-01T09:00:00Z', actor: olive, event: event('person.create') },
            ],
          })
        : json(200, page),
    [`GET /v1/organisations/${ACME_ID}`]: json(200, organisation()),
    'GET /v1/activity-types': json(200, {
      activityTypes: [
        { key: 'call', builtIn: true },
        { key: 'meeting', builtIn: true },
      ],
    }),
    'POST /v1/commands/activity.complete': json(200, { ...activity(), changes: [] }),
    'POST /v1/commands/activity.reopen': json(200, { ...activity(), changes: [] }),
    'POST /v1/commands/note.pin': json(200, { ...note(), changes: [] }),
    'POST /v1/commands/note.delete': json(200, { ...note(), changes: [] }),
    'POST /v1/commands/note.update': json(200, { ...note(), changes: [] }),
  });
}

function show(s = server(), who = me(), readOnly = false) {
  const user = userEvent.setup();
  renderWith(
    <ToastProvider>
      <Timeline subject={SUBJECT} me={who} readOnly={readOnly} />
    </ToastProvider>,
    s.api,
  );
  return { user, s };
}

const GONE = "This no longer exists, or you can't see it. Reload the page.";

const section = (name: string) => present(screen.getByRole('heading', { name }).closest('section'));

describe('Timeline', () => {
  it('shows planned activities first, overdue and today marked, then pinned notes and the history', async () => {
    const { s } = show();
    const planned = await screen.findByRole('heading', { name: 'Planned' });
    const headings = screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent);
    expect(headings).toEqual(['Planned', 'Pinned', 'History']);
    const call = within(section('Planned')).getByRole('article', { name: 'Call back' });
    expect(call).toHaveTextContent('Call · Dec 10, 2026');
    expect(within(call).getByText('Overdue')).toBeInTheDocument();
    expect(await within(call).findByText(/Olive/)).toBeInTheDocument();
    expect(within(section('Planned')).getByRole('article', { name: 'Send offer' })).toHaveTextContent(
      'Today',
    );
    expect(within(section('Pinned')).getByText('Pinned words')).toBeInTheDocument();
    expect(planned).toBeInTheDocument();
    const query = s.to('GET /v1/timeline')[0]?.query;
    expect(query?.get('entityType')).toBe('person');
    expect(query?.get('entityId')).toBe(ANNA_ID);
    expect(query?.get('tz')).toBe(Intl.DateTimeFormat().resolvedOptions().timeZone);
  });

  it('renders a note’s Markdown without raw HTML, unsafe links or images', async () => {
    show();
    const bold = await screen.findByText('Bold');
    expect(bold.tagName).toBe('STRONG');
    const history = section('History');
    expect(within(history).getByRole('link', { name: 'site' })).toHaveAttribute(
      'href',
      'https://example.com',
    );
    expect(within(history).getByRole('link', { name: 'site' })).toHaveAttribute(
      'rel',
      'noopener noreferrer nofollow',
    );
    expect(within(history).queryByRole('link', { name: 'bad' })).not.toBeInTheDocument();
    expect(history).toHaveTextContent('and bad <b>raw</b>');
    expect(history.querySelector('b')).toBeNull();
    expect(history).toHaveTextContent('<b>raw</b>');
    expect(history.querySelector('img')).toBeNull();
    expect(within(history).getByText('Note by Max', { exact: false })).toBeInTheDocument();
  });

  it('tells events as sentences, with what changed and who did it', async () => {
    show();
    await screen.findByRole('heading', { name: 'History' });
    const history = section('History');
    expect(
      await within(history).findByText('Olive Owner edited this person', { exact: false }),
    ).toBeInTheDocument();
    const [changes] = within(history).getAllByRole('list', { name: 'Changes' });
    if (changes === undefined) throw new Error('no changes listed');
    expect(changes).toHaveTextContent('Title: Sales → CEO');
    expect(changes).toHaveTextContent('Country: none → Germany');
    await waitFor(() => {
      expect(changes).toHaveTextContent('Owner: Olive → Max');
    });
    expect(changes).toHaveTextContent('Phones: +1 1 → none');
    expect(
      await within(history).findByText(/An agent added the relationship with Consulting/),
    ).toBeInTheDocument();
    expect(history).toHaveTextContent('Status: none → Prospect');
    expect(within(history).getByText('Agent')).toBeInTheDocument();
    // The system actor is named after the product (docs/decisions/2026-12-19-the-product-is-called-salescraft.md).
    expect(within(history).getByText(/SalesCraft linked a person to an organization/)).toBeInTheDocument();
    expect(within(history).getByText('System')).toBeInTheDocument();
    expect(await within(history).findByRole('link', { name: 'Acme AG' })).toHaveAttribute(
      'href',
      `/organisations/${ACME_ID}`,
    );
    expect(within(history).getByText('Call done by Olive Owner', { exact: false })).toBeInTheDocument();
  });

  it('names every field of a person, organisation and deal change, with values as people read them', async () => {
    const BEN_ID = 'p-ben';
    const PIPE = 'pipe-1';
    const page = {
      planned: [],
      pinned: [],
      items: [
        {
          kind: 'event',
          at: '2026-12-12T09:00:00Z',
          actor: olive,
          event: event('person.restore', {
            changes: [
              { field: 'deletedAt', from: '2026-12-10T09:12:33Z', to: null },
              // A code Intl can't name (an old event's) is shown as it is, never breaking the history.
              { field: 'country', from: 'X1', to: 'CH' },
            ],
          }),
        },
        {
          kind: 'event',
          at: '2026-12-11T09:00:00Z',
          actor: olive,
          event: event('person.link_organisation', {
            changes: [
              {
                field: 'organisations',
                from: [],
                to: [{ organisationId: ACME_ID, name: 'Acme AG', primary: true }],
              },
            ],
          }),
        },
        {
          kind: 'event',
          at: '2026-12-10T09:00:00Z',
          actor: olive,
          event: event('deal.update', {
            entities: [
              { type: 'deal', id: 'd-1' },
              { type: 'person', id: ANNA_ID },
            ],
            changes: [
              { field: 'organisationId', from: null, to: ACME_ID },
              { field: 'currency', from: 'EUR', to: 'CHF' },
              { field: 'valueMinor', from: 100, to: 200 },
              { field: 'pipelineId', from: null, to: PIPE },
              { field: 'lostReasonId', from: null, to: 'lr-1' },
              { field: 'lostComment', from: '', to: 'Too pricey' },
              { field: 'rank', from: 'a0', to: 'a1' },
              { field: 'status', from: 'open', to: 'lost' },
              { field: `people.${BEN_ID}`, from: null, to: 'decision_maker' },
              { field: 'motion.feeType', from: 'fixed', to: 'retainer' },
              { field: 'motion.productId', from: null, to: 'prod-1' },
              { field: 'motion.fixedFeeMinor', from: 100, to: null },
            ],
          }),
        },
      ],
    };
    const s = server(page);
    s.on('GET /v1/pipelines', json(200, { pipelines: [{ id: PIPE, name: 'Consulting sales', stages: [] }] }));
    s.on('GET /v1/lost-reasons', json(200, { lostReasons: [{ id: 'lr-1', label: 'Price' }] }));
    s.on('GET /v1/products', json(200, { products: [{ id: 'prod-1', name: 'Pro plan' }] }));
    s.on(`GET /v1/people/${BEN_ID}`, json(200, { id: BEN_ID, name: 'Ben Ott' }));
    show(s);
    await screen.findByRole('heading', { name: 'History' });
    const history = section('History');
    await waitFor(() => {
      expect(history).toHaveTextContent('Deleted on: Dec 10, 2026');
    });
    expect(history).toHaveTextContent('Country: X1 → Switzerland');
    expect(history).toHaveTextContent('Organizations: none → Acme AG');
    await waitFor(() => {
      expect(history).toHaveTextContent('Organization: none → Acme AG');
    });
    expect(history).toHaveTextContent('Currency: EUR → CHF');
    expect(history).toHaveTextContent('Value');
    expect(history).not.toHaveTextContent('100');
    await waitFor(() => {
      expect(history).toHaveTextContent('Pipeline: none → Consulting sales');
    });
    await waitFor(() => {
      expect(history).toHaveTextContent('Lost reason: none → Price');
    });
    expect(history).toHaveTextContent('Comment on the loss: none → Too pricey');
    expect(history).toHaveTextContent('Position on the board');
    expect(history).not.toHaveTextContent('a0');
    expect(history).toHaveTextContent('Status: Open → Lost');
    await waitFor(() => {
      expect(history).toHaveTextContent('Role of Ben Ott: none → Decision maker');
    });
    expect(history).toHaveTextContent('Fee type: Fixed fee → Retainer');
    await waitFor(() => {
      expect(history).toHaveTextContent('Product: none → Pro plan');
    });
    expect(history).toHaveTextContent('Fixed fee');
    expect(history).not.toHaveTextContent(/organisationId|deletedAt|motion\.|people\.|\{"/);
  });

  it('reads older history on request', async () => {
    const { user } = show();
    await user.click(await screen.findByRole('button', { name: 'Show older' }));
    expect(await screen.findByText(/Olive Owner added this person/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Show older' })).not.toBeInTheDocument();
  });

  it('completes an activity and schedules the next one in one command, with its version', async () => {
    const { user, s } = show();
    await user.click(await screen.findByRole('checkbox', { name: 'Mark “Call back” as done' }));
    const dialog = await screen.findByRole('dialog', { name: 'Schedule the next one?' });
    expect(dialog).toHaveTextContent('“Call back” will be marked as done.');
    // The next one starts with the completed one's type and assignee.
    expect(within(dialog).getByRole('combobox', { name: 'Type' })).toHaveTextContent('Call');
    await user.type(within(dialog).getByRole('textbox', { name: 'Subject' }), 'Follow up');
    const date = within(dialog).getByRole('textbox', { name: 'Due date' });
    await user.clear(date);
    await user.type(date, '2026-12-20');
    await user.click(within(dialog).getByRole('button', { name: 'Complete and schedule' }));
    expect(await screen.findByText('Activity completed and next one scheduled')).toBeInTheDocument();
    const [sent] = s.to('POST /v1/commands/activity.complete');
    expect(sent?.body).toEqual({
      activityId: 'act-1',
      next: { type: 'call', subject: 'Follow up', dueDate: '2026-12-20', assigneeId: 'user-olive' },
    });
    expect(sent?.headers.get('If-Match')).toBe('"3"');
  });

  it('completes without a next one, and asks for a real date before scheduling', async () => {
    const { user, s } = show();
    await user.click(await screen.findByRole('checkbox', { name: 'Mark “Call back” as done' }));
    const dialog = await screen.findByRole('dialog', { name: 'Schedule the next one?' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Subject' }), 'Next');
    const date = within(dialog).getByRole('textbox', { name: 'Due date' });
    await user.clear(date);
    await user.type(date, '2026-02-30');
    await user.click(within(dialog).getByRole('button', { name: 'Complete and schedule' }));
    expect(within(dialog).getByText('Enter a real date as year-month-day.')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/activity.complete')).toHaveLength(0);
    await user.click(within(dialog).getByRole('button', { name: 'Just complete' }));
    expect(await screen.findByText('Activity completed')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/activity.complete')[0]?.body).toEqual({ activityId: 'act-1' });
  });

  it('says a refused completion in the dialog', async () => {
    const s = server();
    s.on('POST /v1/commands/activity.complete', problem(409, 'version_conflict'));
    const { user } = show(s);
    await user.click(await screen.findByRole('checkbox', { name: 'Mark “Call back” as done' }));
    const dialog = await screen.findByRole('dialog', { name: 'Schedule the next one?' });
    await user.click(within(dialog).getByRole('button', { name: 'Just complete' }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent('Someone else changed this');
  });

  it('reopens a done activity when it is unticked', async () => {
    const { user, s } = show();
    await user.click(await screen.findByRole('checkbox', { name: 'Mark “Intro call” as not done' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/activity.reopen')[0]?.body).toEqual({ activityId: 'act-done' });
    });
    expect(s.to('POST /v1/commands/activity.reopen')[0]?.headers.get('If-Match')).toBe('"3"');
  });

  it('pins and unpins notes, edits its author’s own and deletes after asking', async () => {
    const { user, s } = show();
    await screen.findByRole('heading', { name: 'Pinned' });
    const pinned = section('Pinned');
    await user.click(await within(pinned).findByRole('button', { name: 'Note actions' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Unpin' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/note.pin')[0]?.body).toEqual({ noteId: 'note-pinned', pinned: false });
    });
    await user.click(within(pinned).getByRole('button', { name: 'Note actions' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Edit' }));
    const dialog = await screen.findByRole('dialog', { name: 'Edit note' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Note' }), ' more');
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/note.update')[0]?.body).toEqual({
        noteId: 'note-pinned',
        body: 'Pinned words more',
      });
    });
    expect(s.to('POST /v1/commands/note.update')[0]?.headers.get('If-Match')).toBe('"2"');

    // Max's note: an owner may delete it, but only Max edits it.
    const history = section('History');
    const [maxMenu] = within(history).getAllByRole('button', { name: 'Note actions' });
    await user.click(present(maxMenu));
    expect(screen.queryByRole('menuitem', { name: 'Edit' })).not.toBeInTheDocument();
    await user.click(await screen.findByRole('menuitem', { name: 'Delete note' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Delete this note?' });
    await user.click(within(confirm).getByRole('button', { name: 'Delete note' }));
    expect(await screen.findByText('Note deleted')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/note.delete')[0]?.body).toEqual({ noteId: 'note-2' });
  });

  it('offers a member no deleting of someone else’s note', async () => {
    const { user } = show(server(), me('member', { id: 'user-zoe' }));
    const history = await screen.findByRole('heading', { name: 'History' });
    const [maxMenu] = within(present(history.closest('section'))).getAllByRole('button', {
      name: 'Note actions',
    });
    await user.click(present(maxMenu));
    expect(await screen.findByRole('menuitem', { name: 'Pin' })).toBeInTheDocument();
    expect(screen.queryByRole('menuitem', { name: 'Delete note' })).not.toBeInTheDocument();
  });

  it('changes nothing on a deleted record', async () => {
    show(server(), me(), true);
    expect(await screen.findByRole('checkbox', { name: 'Mark “Call back” as done' })).toBeDisabled();
    expect(screen.queryByRole('button', { name: 'Note actions' })).not.toBeInTheDocument();
  });

  it('says an empty history and nothing planned', async () => {
    show(server({ planned: [], pinned: [], items: [] }));
    expect(await screen.findByText('No history yet')).toBeInTheDocument();
    expect(screen.getByText('Nothing planned. Add an activity above.')).toBeInTheDocument();
  });

  it('names an integration (a capture token or an ingest key) as one, never as a member or the CRM', async () => {
    const page = {
      planned: [],
      plannedMore: false,
      pinned: [],
      pinnedMore: false,
      items: [
        {
          kind: 'event',
          at: '2026-12-12T09:00:00Z',
          actor: { kind: 'integration', id: 'token-1' },
          event: event('person.create'),
        },
      ],
    };
    show(server(page));
    const history = await screen.findByRole('heading', { name: 'History' });
    const list = present(history.closest('section'));
    expect(await within(list).findByText(/^An integration /)).toBeInTheDocument();
    expect(within(list).getByText('Integration')).toBeInTheDocument();
    expect(list).not.toHaveTextContent('A former member');
    expect(list).not.toHaveTextContent('System');
  });

  it('names the people and organisations an event named from the event, reading no record', async () => {
    const BEN_ID = 'p-ben';
    const page = {
      planned: [],
      plannedMore: false,
      pinned: [],
      pinnedMore: false,
      items: [
        {
          kind: 'event',
          at: '2026-12-12T09:00:00Z',
          actor: olive,
          event: event('deal.update', {
            entities: [
              { type: 'deal', id: 'd-1' },
              { type: 'person', id: ANNA_ID, name: 'Anna Berg' },
              { type: 'person', id: BEN_ID, name: 'Ben Ott' },
              { type: 'organisation', id: ACME_ID, name: 'Acme AG' },
            ],
            changes: [
              { field: 'organisationId', from: null, to: ACME_ID },
              { field: `people.${BEN_ID}`, from: null, to: 'champion' },
            ],
          }),
        },
      ],
    };
    const s = server(page);
    show(s);
    const history = await screen.findByRole('heading', { name: 'History' });
    const list = present(history.closest('section'));
    expect(await within(list).findByRole('link', { name: 'Ben Ott' })).toHaveAttribute(
      'href',
      `/people/${BEN_ID}`,
    );
    expect(within(list).getByRole('link', { name: 'Acme AG' })).toHaveAttribute(
      'href',
      `/organisations/${ACME_ID}`,
    );
    expect(list).toHaveTextContent('Organization: none → Acme AG');
    expect(list).toHaveTextContent('Role of Ben Ott: none → Champion');
    expect(s.sent.filter((r) => /^\/v1\/(people|organisations)\//.test(r.path))).toEqual([]);
  });

  it('names a lost reason, product and pipeline archived since, and says so while they load', async () => {
    const PIPE = 'pipe-old';
    const page = {
      planned: [],
      plannedMore: false,
      pinned: [],
      pinnedMore: false,
      items: [
        {
          kind: 'event',
          at: '2026-12-10T09:00:00Z',
          actor: olive,
          event: event('deal.update', {
            entities: [{ type: 'deal', id: 'd-1' }],
            changes: [
              { field: 'pipelineId', from: null, to: PIPE },
              { field: 'lostReasonId', from: null, to: 'lr-old' },
              { field: 'motion.productId', from: null, to: 'prod-old' },
            ],
          }),
        },
      ],
    };
    const gate: { open?: () => void } = {};
    const held = new Promise<void>((resolve) => {
      gate.open = resolve;
    });
    // Archived ones only with archived=true, as the API lists them.
    const archivedToo =
      <T,>(key: string, active: T[], all: T[]) =>
      async (r: { query: URLSearchParams }) => {
        await held;
        return json(200, { [key]: r.query.get('archived') === 'true' ? all : active });
      };
    const s = server(page);
    s.on('GET /v1/pipelines', archivedToo('pipelines', [], [{ id: PIPE, name: 'Old sales', stages: [] }]));
    s.on('GET /v1/lost-reasons', archivedToo('lostReasons', [], [{ id: 'lr-old', label: 'Price' }]));
    s.on('GET /v1/products', archivedToo('products', [], [{ id: 'prod-old', name: 'Legacy plan' }]));
    show(s);
    const history = await screen.findByRole('heading', { name: 'History' });
    const list = present(history.closest('section'));
    await waitFor(() => {
      expect(list).toHaveTextContent('Pipeline: none → Loading…');
    });
    expect(list).toHaveTextContent('Lost reason: none → Loading…');
    expect(list).toHaveTextContent('Product: none → Loading…');
    expect(list).not.toHaveTextContent('Not available');
    gate.open?.();
    await waitFor(() => {
      expect(list).toHaveTextContent('Pipeline: none → Old sales');
    });
    expect(list).toHaveTextContent('Lost reason: none → Price');
    expect(list).toHaveTextContent('Product: none → Legacy plan');
  });

  it('says when the planned activities or pinned notes are more than it shows', async () => {
    show(server({ ...PAGE, plannedMore: true, pinnedMore: true }));
    expect(
      await screen.findByText('Only the first 2 planned activities are shown, soonest due first.'),
    ).toBeInTheDocument();
    expect(screen.getByText('Only the 1 newest pinned notes are shown.')).toBeInTheDocument();
  });

  it('says nothing of the kind when it shows them all', async () => {
    show(server({ ...PAGE, plannedMore: false, pinnedMore: false }));
    await screen.findByRole('heading', { name: 'Pinned' });
    expect(screen.queryByText(/Only the/)).not.toBeInTheDocument();
  });

  it('assigns the next activity to the reader when the assignee may no longer work in its line', async () => {
    const s = server({
      ...PAGE,
      planned: [activity({ assigneeId: 'user-bob', businessLineId: LINE_A.id, dealId: 'd-1' })],
    });
    s.on(
      'GET /v1/members',
      json(200, {
        members: [...MEMBERS, member('Bob', 'member', { allLines: false, businessLines: [LINE_B.id] })],
      }),
    );
    const { user } = show(s);
    await user.click(await screen.findByRole('checkbox', { name: 'Mark “Call back” as done' }));
    const dialog = await screen.findByRole('dialog', { name: 'Schedule the next one?' });
    await waitFor(() => {
      expect(within(dialog).getByRole('combobox', { name: 'Assigned to' })).toHaveTextContent('Olive');
    });
    await user.type(within(dialog).getByRole('textbox', { name: 'Subject' }), 'Follow up');
    await user.click(within(dialog).getByRole('button', { name: 'Complete and schedule' }));
    expect(await screen.findByText('Activity completed and next one scheduled')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/activity.complete')[0]?.body).toMatchObject({
      next: { assigneeId: 'user-olive' },
    });
  });

  it('keeps the assignee the reader picks', async () => {
    const s = server();
    const { user } = show(s);
    await user.click(await screen.findByRole('checkbox', { name: 'Mark “Call back” as done' }));
    const dialog = await screen.findByRole('dialog', { name: 'Schedule the next one?' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Subject' }), 'Follow up');
    await user.click(within(dialog).getByRole('combobox', { name: 'Assigned to' }));
    await user.click(await screen.findByRole('option', { name: 'Max' }));
    await user.click(within(dialog).getByRole('button', { name: 'Complete and schedule' }));
    expect(await screen.findByText('Activity completed and next one scheduled')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/activity.complete')[0]?.body).toMatchObject({
      next: { assigneeId: 'user-max' },
    });
  });

  it('says a refused reopening beside the activity', async () => {
    const s = server();
    s.on('POST /v1/commands/activity.reopen', problem(409, 'activity_deleted'));
    const { user } = show(s);
    await user.click(await screen.findByRole('checkbox', { name: 'Mark “Intro call” as not done' }));
    const done = screen.getByRole('article', { name: 'Intro call' });
    expect(await within(done).findByRole('alert')).toHaveTextContent(GONE);
  });

  it('says a refused pin beside the note', async () => {
    const s = server();
    s.on('POST /v1/commands/note.pin', problem(409, 'note_deleted'));
    const { user } = show(s);
    await screen.findByRole('heading', { name: 'Pinned' });
    const pinned = section('Pinned');
    await user.click(await within(pinned).findByRole('button', { name: 'Note actions' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Unpin' }));
    expect(await within(pinned).findByRole('alert')).toHaveTextContent(GONE);
  });

  it.each([
    [403, 'forbidden', 'You don’t have permission to do that.'],
    [409, 'note_deleted', GONE],
  ])('keeps the note editor open on a refusal (%i %s), saying it', async (status, code, text) => {
    const s = server();
    s.on('POST /v1/commands/note.update', problem(status, code));
    const { user } = show(s);
    await screen.findByRole('heading', { name: 'Pinned' });
    await user.click(await within(section('Pinned')).findByRole('button', { name: 'Note actions' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Edit' }));
    const dialog = await screen.findByRole('dialog', { name: 'Edit note' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Note' }), ' more');
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent(text.replace('’', "'"));
    expect(screen.getByRole('dialog', { name: 'Edit note' })).toBeInTheDocument();
  });

  it('keeps asking about deleting a note when it is refused, saying why', async () => {
    const s = server();
    s.on('POST /v1/commands/note.delete', problem(409, 'note_deleted'));
    const { user } = show(s);
    const history = await screen.findByRole('heading', { name: 'History' });
    const [maxMenu] = within(present(history.closest('section'))).getAllByRole('button', {
      name: 'Note actions',
    });
    await user.click(present(maxMenu));
    await user.click(await screen.findByRole('menuitem', { name: 'Delete note' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Delete this note?' });
    await user.click(within(confirm).getByRole('button', { name: 'Delete note' }));
    expect(await within(confirm).findByRole('alert')).toHaveTextContent(GONE);
    expect(screen.getByRole('alertdialog', { name: 'Delete this note?' })).toBeInTheDocument();
  });

  it('says a failed timeline', async () => {
    const s = server();
    s.on('GET /v1/timeline', problem(500, 'internal'));
    show(s);
    expect(await screen.findByRole('alert')).toHaveTextContent('Something went wrong');
  });
});

describe('sentenceOf', () => {
  const on = (command: string, entities: Schemas['EntityRef'][] = [{ type: 'person', id: ANNA_ID }]) =>
    sentenceOf({ command, entities }, SUBJECT);

  it('says "this" for the record the timeline is about, "a" for another', () => {
    expect(on('person.create')).toEqual({ key: 'created', values: { what: 'thisPerson' } });
    expect(on('person.update', [{ type: 'person', id: 'other' }])).toEqual({
      key: 'edited',
      values: { what: 'person' },
    });
    expect(on('organisation.delete', [{ type: 'organisation', id: ACME_ID }])).toEqual({
      key: 'deleted',
      values: { what: 'organisation' },
    });
    expect(on('deal.restore', [{ type: 'deal', id: 'd' }])).toEqual({
      key: 'restored',
      values: { what: 'deal' },
    });
    expect(
      sentenceOf({ command: 'deal.win', entities: [{ type: 'deal', id: 'd' }] }, { type: 'deal', id: 'd' }),
    ).toEqual({
      key: 'dealWon',
      values: { what: 'thisDeal' },
    });
  });

  it('names merges, links, relationships and the deal commands, and falls back to the command', () => {
    expect(on('organisation.merge').key).toBe('merged');
    expect(on('person.merge').values).toEqual({ kind: 'person' });
    expect(on('person.unlink_organisation').key).toBe('unlinked');
    expect(on('relationship.update', [{ type: 'relationship', id: 'r', businessLine: 'L' }])).toEqual({
      key: 'relationshipChanged',
      values: { line: 'L' },
    });
    expect(on('relationship.delete').values).toEqual({ line: '' });
    for (const [command, key] of [
      ['deal.move', 'dealMoved'],
      ['deal.lose', 'dealLost'],
      ['deal.reopen', 'dealReopened'],
      ['deal.add_person', 'dealPersonAdded'],
      ['deal.remove_person', 'dealPersonRemoved'],
    ] as const) {
      expect(on(command).key).toBe(key);
    }
    expect(on('workspace.rename')).toEqual({ key: 'other', values: { command: 'workspace.rename' } });
  });

  it('links only http(s) and mailto in notes', () => {
    expect(noteUrl('https://example.com/a')).toBe('https://example.com/a');
    expect(noteUrl('mailto:a@example.com')).toBe('mailto:a@example.com');
    expect(noteUrl('javascript:alert(1)')).toBe('');
    expect(noteUrl('/people/1')).toBe('');
    expect(noteUrl('data:text/html,x')).toBe('');
  });
});

// docs/SPEC.md R-3.13.9, R-5.1.11 and docs/proposals/agents.md §3.8 (task agents/15): a change an agent
// made is "by <agent>", one a person approved "approved by <person>", on every timeline; the history's
// audit trail reads the `history` query agents use.
describe('Timeline: agents and the audit trail', () => {
  const AGENT = {
    id: 'agent-1',
    name: 'Triage',
    description: '',
    allLines: true,
    businessLines: [],
    status: 'active',
    version: 1,
    createdAt: '2026-12-01T10:00:00Z',
    createdBy: { kind: 'user', id: 'user-olive' },
  } satisfies Schemas['Agent'];

  const approved: Schemas['TimelineItem'] = {
    kind: 'event',
    at: '2026-12-12T09:00:00Z',
    actor: { kind: 'agent', id: AGENT.id },
    event: event('person.update', {
      approvedBy: 'user-max',
      changes: [{ field: 'title', from: 'Sales', to: 'CEO' }],
    }),
  };
  const byAgent: Schemas['TimelineItem'] = {
    kind: 'event',
    at: '2026-12-11T09:00:00Z',
    actor: { kind: 'agent', id: AGENT.id },
    event: event('person.restore', { id: 'ev-auto' }),
  };
  const byGone: Schemas['TimelineItem'] = {
    kind: 'event',
    at: '2026-12-10T09:00:00Z',
    actor: { kind: 'agent', id: AGENT.id },
    event: event('person.create', { id: 'ev-gone', approvedBy: 'user-left' }),
  };

  function history(extra: Overrides<Schemas['HistoryEvent']> = {}): Schemas['HistoryEvent'] {
    return withOverrides(
      {
        id: 'h-1',
        command: 'person.update',
        occurredAt: '2026-12-12T09:00:00Z',
        actor: { kind: 'agent', id: AGENT.id },
        approvedBy: 'user-max',
        changes: [{ field: 'title', from: 'Sales', to: 'CEO' }],
        entities: [{ type: 'person', id: ANNA_ID, name: 'Anna' }],
      } satisfies Schemas['HistoryEvent'],
      extra,
    );
  }

  /** The audit trail's entries (each lists its changes in a list of its own). */
  const entries = (trail: HTMLElement) => Array.from(trail.querySelectorAll(':scope > li'));

  function agentServer(routes: Parameters<typeof contactServer>[0] = {}) {
    return contactServer({
      'GET /v1/timeline': json(200, { planned: [], pinned: [], items: [approved, byAgent, byGone] }),
      'GET /v1/agents': json(200, { agents: [AGENT] }),
      'GET /v1/analysis/history': (r) =>
        r.query.get('cursor') === 'older'
          ? json(200, {
              events: [history({ id: 'h-3', command: 'note.create', actor: olive, changes: [] })],
            })
          : json(200, {
              events: [
                history(),
                history({
                  id: 'h-2',
                  command: 'person.restore',
                  approvedBy: undefined,
                  changes: [],
                  occurredAt: '2026-12-11T09:00:00Z',
                }),
              ],
              nextCursor: 'older',
            }),
      ...routes,
    });
  }

  it('names the agent and who approved its change, for an owner or admin', async () => {
    const { s } = show(agentServer());
    await screen.findByRole('heading', { name: 'History' });
    const history = section('History');
    expect(await within(history).findByText(/^Triage edited this person/)).toBeInTheDocument();
    const [edited, restored, created] = within(history).getAllByRole('article');
    expect(edited).toHaveTextContent('Approved by Max');
    expect(edited).toHaveTextContent('Title: Sales → CEO');
    expect(within(present(edited)).getByText('Agent')).toBeInTheDocument();
    // An agent's own change (auto) has no approver.
    expect(restored).toHaveTextContent('Triage restored this person');
    expect(restored).not.toHaveTextContent('Approved by');
    // An approver no longer a member is named as one.
    expect(created).toHaveTextContent('Approved by a former member');
    expect(s.to('GET /v1/agents')).toHaveLength(1);
    // The history query is read only once the audit trail is opened.
    expect(s.to('GET /v1/analysis/history')).toHaveLength(0);
  });

  it('names an agent as one for a member, who may not list the agents, and still says who approved', async () => {
    const { s } = show(agentServer(), me('member'));
    await screen.findByRole('heading', { name: 'History' });
    const history = section('History');
    const edited = await within(history).findByText(/^An agent edited this person/);
    expect(present(edited.closest('article'))).toHaveTextContent('Approved by Max');
    expect(s.to('GET /v1/agents')).toHaveLength(0);
  });

  it('shows the audit trail from the history query: by whom, approved by whom, what changed', async () => {
    const { user, s } = show(agentServer());
    await screen.findByRole('heading', { name: 'History' });
    await user.click(screen.getByRole('tab', { name: 'Audit trail' }));
    const trail = await screen.findByRole('list', { name: 'Audit trail' });
    const query = s.to('GET /v1/analysis/history')[0]?.query;
    expect(query?.get('entityType')).toBe('person');
    expect(query?.get('entityId')).toBe(ANNA_ID);
    expect(query?.get('limit')).toBe('50');
    const [first, second] = entries(trail);
    expect(first).toHaveTextContent('Edit a person');
    expect(first).toHaveTextContent('By Triage, approved by Max');
    expect(first).toHaveTextContent('Title: Sales → CEO');
    expect(second).toHaveTextContent('Restore a person');
    expect(second).toHaveTextContent('By Triage ·');
    expect(second).not.toHaveTextContent('approved by');

    await user.click(within(present(trail.parentElement)).getByRole('button', { name: 'Show older' }));
    await waitFor(() => {
      expect(entries(trail)).toHaveLength(3);
    });
    expect(s.to('GET /v1/analysis/history')[1]?.query.get('cursor')).toBe('older');
    // Notes and activities are in the audit trail too, by their author.
    expect(entries(trail)[2]).toHaveTextContent('Write a note');
    expect(entries(trail)[2]).toHaveTextContent('By Olive Owner');
  });

  it('says "by an agent" in the audit trail where the reader may not read its name', async () => {
    const { user } = show(agentServer(), me('member'));
    await screen.findByRole('heading', { name: 'History' });
    await user.click(screen.getByRole('tab', { name: 'Audit trail' }));
    const trail = await screen.findByRole('list', { name: 'Audit trail' });
    const [first] = entries(trail);
    expect(first).toHaveTextContent('By an agent, approved by Max');
  });

  it('says when nothing is recorded in the audit trail', async () => {
    const empty = show(agentServer({ 'GET /v1/analysis/history': json(200, { events: [] }) }));
    await screen.findByRole('heading', { name: 'History' });
    await empty.user.click(screen.getByRole('tab', { name: 'Audit trail' }));
    expect(await screen.findByRole('heading', { name: 'Nothing recorded yet' })).toBeInTheDocument();
  });

  it('leaves the approver unnamed, not "a former member", while the member list loads or fails', async () => {
    let answer: (r: Response) => void = () => undefined;
    const members = new Promise<Response>((resolve) => {
      answer = resolve;
    });
    const { user } = show(agentServer({ 'GET /v1/members': () => members }));
    await screen.findByRole('heading', { name: 'History' });
    const history = section('History');
    const edited = await within(history).findByText(/^Triage edited this person/);
    const entry = present(edited.closest('article'));
    expect(entry).not.toHaveTextContent('former member');
    expect(entry).not.toHaveTextContent('Approved by');
    await user.click(screen.getByRole('tab', { name: 'Audit trail' }));
    const trail = await screen.findByRole('list', { name: 'Audit trail' });
    expect(entries(trail)[0]).toHaveTextContent('By Triage ·');
    expect(entries(trail)[0]).not.toHaveTextContent('former member');
    // Once the list is read, the approver is named, and one no longer listed is a former member.
    answer(json(200, { members: MEMBERS }));
    await waitFor(() => {
      expect(entries(trail)[0]).toHaveTextContent('By Triage, approved by Max');
    });
  });

  it('leaves the approver unnamed where the member list could not be read', async () => {
    show(agentServer({ 'GET /v1/members': problem(503, 'unavailable') }));
    await screen.findByRole('heading', { name: 'History' });
    const history = section('History');
    const edited = await within(history).findByText(/^Triage edited this person/);
    const created = within(history).getAllByRole('article')[2];
    expect(present(edited.closest('article'))).not.toHaveTextContent('Approved by');
    expect(created).not.toHaveTextContent('former member');
  });

  it('names an agent with an empty name as an agent', async () => {
    const { user } = show(agentServer({ 'GET /v1/agents': json(200, { agents: [{ ...AGENT, name: '' }] }) }));
    await screen.findByRole('heading', { name: 'History' });
    await user.click(screen.getByRole('tab', { name: 'Audit trail' }));
    const trail = await screen.findByRole('list', { name: 'Audit trail' });
    await waitFor(() => {
      expect(entries(trail)[0]).toHaveTextContent('By an agent, approved by Max');
    });
    expect(entries(trail)[0]).not.toHaveTextContent('By ,');
  });

  // The product's name, SalesCraft (docs/decisions/2026-12-19-the-product-is-called-salescraft.md).
  it('says "By SalesCraft" for the changes the CRM makes itself', async () => {
    const { user } = show(
      agentServer({
        'GET /v1/analysis/history': json(200, {
          events: [history({ actor: { kind: 'system' }, approvedBy: undefined })],
        }),
      }),
    );
    await screen.findByRole('heading', { name: 'History' });
    await user.click(screen.getByRole('tab', { name: 'Audit trail' }));
    const trail = await screen.findByRole('list', { name: 'Audit trail' });
    expect(entries(trail)[0]).toHaveTextContent('By SalesCraft ·');
  });

  it('keeps the events already read when "Show older" fails, and says so above them', async () => {
    const { user } = show(
      agentServer({
        'GET /v1/analysis/history': (r) =>
          r.query.get('cursor') === 'older'
            ? problem(503, 'analysis_timeout')
            : json(200, {
                events: [history(), history({ id: 'h-2', approvedBy: undefined })],
                nextCursor: 'older',
              }),
      }),
    );
    await screen.findByRole('heading', { name: 'History' });
    await user.click(screen.getByRole('tab', { name: 'Audit trail' }));
    const trail = await screen.findByRole('list', { name: 'Audit trail' });
    await user.click(within(present(trail.parentElement)).getByRole('button', { name: 'Show older' }));
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(entries(screen.getByRole('list', { name: 'Audit trail' }))).toHaveLength(2);
  });

  it('says a failed read of the audit trail', async () => {
    const { user } = show(agentServer({ 'GET /v1/analysis/history': problem(503, 'analysis_timeout') }));
    await screen.findByRole('heading', { name: 'History' });
    await user.click(screen.getByRole('tab', { name: 'Audit trail' }));
    expect(await screen.findByRole('alert')).toBeInTheDocument();
  });
});
