// docs/SPEC.md R-5.1.16 (docs/proposals/crm-core.md §3.5): the palette searches the CRM as one types
// (GET /v1/search once typing pauses for 150 ms; R-3.3.9), the people, organisations and deals found
// grouped by kind, Enter or a click opening the record; and quick add: "New deal / person / organization
// / activity" in the palette and on `c` then `d`, `p`, `o` or `a`, each opening its dialog.
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import type { Me } from '../../api/client';
import { json, LINE_A, LINE_B, me, problem, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { CommandProvider } from '../../ui/command';
import { ToastProvider } from '../../ui/overlay';
import { ACME_ID, ANNA_ID, contactServer, person } from '../contacts/fixtures';
import { ACME_DEAL, GLOBEX_DEAL, pipeline } from '../deals/fixtures';
import { SelectedLineContext } from '../shell/selectedLine';
import { QuickAddProvider } from './QuickAdd';
import { SearchPalette } from './SearchPalette';

const FOUND = {
  people: [{ id: ANNA_ID, name: 'Anna Berg', email: 'anna@acme.example' }],
  organisations: [{ id: ACME_ID, name: 'Acme AG', domain: 'acme.example' }],
  deals: [
    { id: ACME_DEAL, title: 'Acme rollout', status: 'open', businessLineId: LINE_A.id, pipelineId: 'p' },
    { id: GLOBEX_DEAL, title: 'Acme pilot', status: 'won', businessLineId: LINE_A.id, pipelineId: 'p' },
  ],
};

function server(routes: Parameters<typeof contactServer>[0] = {}): FakeServer {
  return contactServer({
    'GET /v1/search': json(200, FOUND),
    'GET /v1/pipelines': json(200, { pipelines: [pipeline()] }),
    'GET /v1/products': json(200, { products: [] }),
    ...routes,
  });
}

function show(s: FakeServer, { who = me(), line = 'all' }: { who?: Me; line?: string } = {}) {
  const user = userEvent.setup();
  const result = renderWith(
    <SelectedLineContext value={{ line, select: () => undefined }}>
      <ToastProvider>
        <CommandProvider apple={false}>
          <SearchPalette />
          <QuickAddProvider me={who}>
            <p>The page</p>
          </QuickAddProvider>
        </CommandProvider>
      </ToastProvider>
    </SelectedLineContext>,
    s.api,
  );
  return { user, ...result };
}

async function openPalette(user: ReturnType<typeof userEvent.setup>) {
  await user.keyboard('{Control>}k{/Control}');
  const palette = await screen.findByRole('dialog', { name: 'Search or jump to' });
  return { palette, field: within(palette).getByRole('combobox') };
}

const options = (palette: HTMLElement, group: string) =>
  within(within(palette).getByRole('group', { name: group }))
    .getAllByRole('option')
    .map((o) => o.textContent);

describe('SearchPalette', () => {
  it('finds people, organisations and deals as one types, grouped by kind, asking once typing pauses', async () => {
    const s = server();
    const { user } = show(s);
    const { palette, field } = await openPalette(user);
    // A near spelling: the server finds what the palette's own matching would not.
    await user.type(field, 'acem');
    await waitFor(() => {
      expect(within(palette).getByRole('group', { name: 'People' })).toBeInTheDocument();
    });
    expect(options(palette, 'People')).toEqual(['Anna Berg']);
    expect(options(palette, 'Organizations')).toEqual(['Acme AG']);
    // A closed deal says how it ended.
    expect(options(palette, 'Deals')).toEqual(['Acme rollout', 'Acme pilot (Won)']);
    // One request, for what was typed once typing paused.
    expect(s.to('GET /v1/search').map((r) => r.query.get('q'))).toEqual(['acem']);
  });

  it('opens a record with Enter or a click', async () => {
    const s = server();
    const { user } = show(s);
    let { palette, field } = await openPalette(user);
    await user.type(field, 'anna');
    const anna = await within(palette).findByRole('option', { name: 'Anna Berg' });
    await user.click(anna);
    await waitFor(() => {
      expect(window.location.pathname).toBe(`/people/${ANNA_ID}`);
    });
    ({ palette, field } = await openPalette(user));
    await user.type(field, 'acme rollout');
    await within(palette).findByRole('option', { name: 'Acme rollout' });
    await waitFor(() => {
      expect(within(palette).getAllByRole('option', { selected: true })[0]).toHaveTextContent('Acme rollout');
    });
    await user.keyboard('{Enter}');
    await waitFor(() => {
      expect(window.location.pathname).toBe(`/deals/${ACME_DEAL}`);
    });
  });

  it('shows no results for an empty field, also after reopening', async () => {
    const s = server();
    const { user } = show(s);
    let { palette, field } = await openPalette(user);
    await user.type(field, 'anna');
    await within(palette).findByRole('option', { name: 'Anna Berg' });
    await user.clear(field);
    await waitFor(() => {
      expect(within(palette).queryByRole('option', { name: 'Anna Berg' })).not.toBeInTheDocument();
    });
    await user.type(field, 'anna');
    await within(palette).findByRole('option', { name: 'Anna Berg' });
    await user.keyboard('{Escape}');
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
    ({ palette, field } = await openPalette(user));
    expect(field).toHaveValue('');
    expect(within(palette).queryByRole('option', { name: 'Anna Berg' })).not.toBeInTheDocument();
  });

  // Regression (review web-crm#1): the last answer stays while the next is on its way, but it is not an
  // answer for the new text (R-5.1.16: the results are what GET /v1/search finds for what is typed; an
  // empty field shows none, also when the palette opens again), so Enter must not open one of its records
  // that does not match it.
  it('does not let an earlier answer stand for new text while the new one is on its way', async () => {
    const s = server({
      'GET /v1/search': (sent) =>
        sent.query.get('q') === 'anna' ? json(200, FOUND) : new Promise<Response>(() => undefined),
    });
    const { user } = show(s);
    let { palette, field } = await openPalette(user);
    await user.type(field, 'anna');
    await within(palette).findByRole('option', { name: 'Anna Berg' });
    await user.keyboard('{Escape}');
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
    ({ palette, field } = await openPalette(user));
    // A letter in none of Anna's words, Enter before any answer for it.
    await user.type(field, 'q');
    expect(within(palette).queryByRole('option', { name: 'Anna Berg' })).not.toBeInTheDocument();
    await user.keyboard('{Enter}');
    await waitFor(() => {
      expect(s.to('GET /v1/search').map((r) => r.query.get('q'))).toEqual(['anna', 'q']);
    });
    expect(within(palette).queryByRole('option', { name: 'Anna Berg' })).not.toBeInTheDocument();
    expect(window.location.pathname).toBe('/');
  });

  it('keeps an answer that still matches while the next is on its way', async () => {
    const s = server({
      'GET /v1/search': (sent) =>
        sent.query.get('q') === 'annab' ? new Promise<Response>(() => undefined) : json(200, FOUND),
    });
    const { user } = show(s);
    const { palette, field } = await openPalette(user);
    await user.type(field, 'anna');
    await within(palette).findByRole('option', { name: 'Anna Berg' });
    await user.type(field, 'b');
    await waitFor(() => {
      expect(s.to('GET /v1/search').map((r) => r.query.get('q'))).toContain('annab');
    });
    expect(within(palette).getByRole('option', { name: 'Anna Berg' })).toBeInTheDocument();
  });

  it('lists no results but keeps its commands when the search fails', async () => {
    const s = server({ 'GET /v1/search': problem(500, 'internal') });
    const { user } = show(s);
    const { palette, field } = await openPalette(user);
    await user.type(field, 'new');
    await waitFor(() => {
      expect(s.to('GET /v1/search').map((r) => r.query.get('q'))).toEqual(['new']);
    });
    await waitFor(() => {
      expect(within(palette).getByRole('option', { name: /^New person/ })).toBeInTheDocument();
    });
    expect(within(palette).queryByRole('group', { name: 'People' })).not.toBeInTheDocument();
    expect(within(palette).queryByRole('group', { name: 'Deals' })).not.toBeInTheDocument();
  });

  it('sends what is typed without spaces around it or control characters', async () => {
    const s = server();
    const { user } = show(s);
    const { palette, field } = await openPalette(user);
    await user.type(field, '   ');
    await user.type(field, ' ben ');
    await within(palette).findByRole('option', { name: 'Anna Berg' });
    expect(s.to('GET /v1/search').map((r) => r.query.get('q'))).toEqual(['ben']);
  });
});

describe('Quick add', () => {
  it('lists the quick-add commands in the palette, with their shortcuts', async () => {
    const { user } = show(server());
    const { palette } = await openPalette(user);
    expect(options(palette, 'Create')).toEqual([
      'New dealCthenD',
      'New personCthenP',
      'New organizationCthenO',
      'New activityCthenA',
    ]);
    await user.click(within(palette).getByRole('option', { name: /^New person/ }));
    expect(await screen.findByRole('dialog', { name: 'New person' })).toBeInTheDocument();
  });

  it('opens each dialog with c then its letter', async () => {
    const { user } = show(server());
    for (const [keys, title] of [
      ['cp', 'New person'],
      ['co', 'New organization'],
      ['ca', 'New activity'],
      ['cd', 'New deal in Consulting projects'],
    ] as const) {
      await user.keyboard(keys);
      const dialog = await screen.findByRole('dialog', { name: title });
      await user.click(within(dialog).getByRole('button', { name: 'Cancel' }));
      await waitFor(() => {
        expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
      });
    }
  });

  it('asks which pipeline a new deal goes into when the line shown has several', async () => {
    const other = pipeline({ id: 'p-2', name: 'Retainers' });
    const elsewhere = pipeline({ id: 'p-3', name: 'Partner deals', businessLineId: LINE_B.id });
    const { user } = show(
      server({ 'GET /v1/pipelines': json(200, { pipelines: [pipeline(), other, elsewhere] }) }),
      {
        line: LINE_A.id,
      },
    );
    await user.keyboard('cd');
    const ask = await screen.findByRole('dialog', { name: 'New deal' });
    await user.click(within(ask).getByRole('combobox', { name: 'Pipeline' }));
    const choices = screen.getAllByRole('option').map((o) => o.textContent);
    expect(choices).toEqual(['Consulting projects (Consulting)', 'Retainers (Consulting)']);
    await user.click(screen.getByRole('option', { name: 'Retainers (Consulting)' }));
    await user.click(within(ask).getByRole('button', { name: 'Continue' }));
    expect(await screen.findByRole('dialog', { name: 'New deal in Retainers' })).toBeInTheDocument();
  });

  it('says a deal needs a pipeline, and leads owners and admins to set one up', async () => {
    const { user } = show(server({ 'GET /v1/pipelines': json(200, { pipelines: [] }) }));
    await user.keyboard('cd');
    const dialog = await screen.findByRole('dialog', { name: 'No pipeline yet' });
    expect(dialog).toHaveTextContent('Create a business line with its pipeline first.');
    await user.click(within(dialog).getByRole('link', { name: 'Create a business line' }));
    expect(window.location.pathname).toBe('/settings/lines');
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
  });

  // Regression (review web-crm#2): pipelines that failed to load are not "none".
  it('says why when the pipelines cannot be loaded, and sends no one to set one up', async () => {
    const { user } = show(server({ 'GET /v1/pipelines': problem(500, 'internal') }));
    await user.keyboard('cd');
    const dialog = await screen.findByRole('dialog', { name: 'New deal' });
    expect(within(dialog).getByRole('alert')).toHaveTextContent('Something went wrong. Please try again.');
    expect(dialog).not.toHaveTextContent('No pipeline yet');
    expect(within(dialog).queryByRole('link')).not.toBeInTheDocument();
    // The footer's Close (the dialog's corner button has the same name).
    const close = within(dialog).getAllByRole('button', { name: 'Close' }).at(-1);
    if (close === undefined) throw new Error('no Close button');
    await user.click(close);
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
  });

  it('tells a member without a pipeline to ask for one', async () => {
    const { user } = show(server({ 'GET /v1/pipelines': json(200, { pipelines: [] }) }), {
      who: me('member'),
    });
    await user.keyboard('cd');
    const dialog = await screen.findByRole('dialog', { name: 'No pipeline yet' });
    expect(dialog).toHaveTextContent('Ask an owner or admin to set one up.');
    expect(within(dialog).queryByRole('link')).not.toBeInTheDocument();
  });

  it('adds an activity about a person, and asks for a person or an organization first', async () => {
    const s = server({
      'GET /v1/people': json(200, { people: [person()] }),
      'POST /v1/commands/activity.create': json(201, { id: 'act-9' }),
    });
    const { user } = show(s);
    await user.keyboard('ca');
    const dialog = await screen.findByRole('dialog', { name: 'New activity' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Subject' }), 'Call Anna');
    await user.click(within(dialog).getByRole('button', { name: 'Add activity' }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent('Choose a person or an organization.');
    expect(s.to('POST /v1/commands/activity.create')).toHaveLength(0);

    await user.click(within(dialog).getByRole('button', { name: /^Person/ }));
    await user.type(await screen.findByRole('searchbox', { name: 'Find a person' }), 'anna');
    await user.click(await screen.findByRole('button', { name: 'Anna Berg' }));
    await user.click(within(dialog).getByRole('button', { name: 'Add activity' }));
    expect(await screen.findByText('Activity added: Call Anna')).toBeInTheDocument();
    const [sent] = s.to('POST /v1/commands/activity.create');
    expect(sent?.body).toMatchObject({
      type: 'call',
      subject: 'Call Anna',
      personId: ANNA_ID,
      assigneeId: 'user-olive',
    });
    expect(sent?.body).not.toHaveProperty('organisationId');
  });

  it('shows why the server refused a new activity and keeps the dialog open', async () => {
    const s = server({
      'GET /v1/people': json(200, { people: [person()] }),
      'POST /v1/commands/activity.create': problem(422, 'person_deleted'),
    });
    const { user } = show(s);
    await user.keyboard('ca');
    const dialog = await screen.findByRole('dialog', { name: 'New activity' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Subject' }), 'Call Anna');
    await user.click(within(dialog).getByRole('button', { name: /^Person/ }));
    await user.type(await screen.findByRole('searchbox', { name: 'Find a person' }), 'anna');
    await user.click(await screen.findByRole('button', { name: 'Anna Berg' }));
    await user.click(within(dialog).getByRole('button', { name: 'Add activity' }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent(
      'This record is deleted. Restore it first.',
    );
    expect(screen.getByRole('dialog', { name: 'New activity' })).toBeInTheDocument();
    expect(screen.queryByText(/^Activity added/)).not.toBeInTheDocument();
    expect(s.to('POST /v1/commands/activity.create')).toHaveLength(1);
  });
});
