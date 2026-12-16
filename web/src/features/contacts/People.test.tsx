// docs/SPEC.md R-3.3.6 and R-5.1.10: the people and organisations lists (search and filters kept in the
// address, the switcher's line by default, a page at a time) and creating a record with the duplicate
// hint (R-3.3.2, R-3.3.3).
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import fc from 'fast-check';

import { LINE_A, LINE_B, json, me, problem } from '../../test/fakeApi';
import { Link } from '../../app/router';
import { countryName } from '../../i18n/format';
import { LOCALES } from '../../i18n/locales';
import { renderWith } from '../../test/render';
import { ToastProvider } from '../../ui/overlay';
import { SelectedLineContext } from '../shell/selectedLine';
import { ContactList, filtersFrom, narrowed } from './ContactList';
import {
  emptyOrganisation,
  emptyPerson,
  organisationCreateBody,
  organisationDraft,
  organisationUpdateBody,
  personCreateBody,
  personDraft,
  personUpdateBody,
} from './drafts';
import {
  ACME_ID,
  ANNA_ID,
  BEN_ID,
  contactServer,
  organisation,
  person,
  present,
  REL_ID,
  relationship,
} from './fixtures';
import { countries } from './labels';

const BEN = person({
  id: BEN_ID,
  name: 'Ben Ott',
  emails: ['ben@globex.example'],
  organisations: [],
  relationships: [],
  country: undefined,
  ownerId: undefined,
});

function show(kind: 'person' | 'organisation', s = contactServer(), { line = 'all', path = '/people' } = {}) {
  const user = userEvent.setup();
  const result = renderWith(
    <SelectedLineContext value={{ line, select: () => undefined }}>
      <ToastProvider>
        <ContactList kind={kind} me={me()} />
      </ToastProvider>
    </SelectedLineContext>,
    s.api,
    { path },
  );
  return { user, s, ...result };
}

describe('People', () => {
  // inbound/12 (R-5.1.10, R-5.1.20): the header links to the import of a file of the list's kind, into
  // the line the list shows; every member may import (permission data).
  it('links its header to the import of people or organisations into the line shown', async () => {
    show('person', contactServer({ 'GET /v1/people': json(200, { people: [] }) }), { line: LINE_A.id });
    expect(await screen.findByRole('link', { name: 'Import a CSV' })).toHaveAttribute(
      'href',
      `/import?kind=people&line=${LINE_A.id}`,
    );
  });

  it('links the organisations header to their import, with no line under "All lines"', async () => {
    show('organisation', contactServer({ 'GET /v1/organisations': json(200, { organisations: [] }) }), {
      path: '/organisations',
    });
    expect(await screen.findByRole('link', { name: 'Import a CSV' })).toHaveAttribute(
      'href',
      '/import?kind=organisations',
    );
  });

  it('lists people with their email, organisation, lines, owner and country', async () => {
    const s = contactServer({ 'GET /v1/people': json(200, { people: [person(), BEN] }) });
    show('person', s);
    const anna = await screen.findByRole('link', { name: 'Anna Berg' });
    expect(anna).toHaveAttribute('href', `/people/${ANNA_ID}`);
    const row = anna.closest('tr');
    expect(row).not.toBeNull();
    const cells = within(row as HTMLElement);
    expect(cells.getByText('anna@acme.example')).toBeInTheDocument();
    expect(cells.getByRole('link', { name: 'Acme AG' })).toHaveAttribute('href', `/organisations/${ACME_ID}`);
    expect(await cells.findByText('Consulting: Customer')).toBeInTheDocument();
    expect(await cells.findByText('Olive')).toBeInTheDocument();
    expect(cells.getByText('Switzerland')).toBeInTheDocument();
    expect(s.to('GET /v1/people')[0]?.query.get('limit')).toBe('50');
  });

  // inbound/14 (R-5.1.10, inbound#a146): a person ingest or a form created without the required
  // person fields is marked in the list with what they miss; one who has them, or an optional field
  // left empty, is not.
  it('marks the people missing required fields, naming them', async () => {
    const field = (key: string, label: string, required: boolean) => ({
      id: `cf-${key}`,
      entityType: 'person' as const,
      key,
      label,
      type: 'text' as const,
      options: [],
      position: 1,
      required,
      version: 1,
      createdAt: '2026-12-01T10:00:00Z',
    });
    const s = contactServer({
      'GET /v1/people': json(200, {
        people: [
          person({ custom: { tier: 'gold' } }),
          { ...BEN, custom: { industry: 'Retail', region: 'EMEA' } },
        ],
      }),
      'GET /v1/custom-fields': (sent) =>
        json(200, {
          customFields:
            sent.query.get('entityType') === 'person'
              ? [
                  field('industry', 'Industry', true),
                  field('region', 'Sales region', true),
                  field('tier', 'Tier', false),
                ]
              : [],
        }),
    });
    show('person', s);
    const row = (name: string) => screen.getByRole('link', { name }).closest('tr') as HTMLElement;
    await screen.findByRole('link', { name: 'Anna Berg' });
    expect(
      await within(row('Anna Berg')).findByText('Missing: Industry and Sales region'),
    ).toBeInTheDocument();
    expect(within(row('Ben Ott')).queryByText(/^Missing/)).not.toBeInTheDocument();
  });

  // R-5.1.9, R-5.1.12: a line in a table is shown with its colour; "do not contact" keeps its danger badge.
  it("shows each relationship in its line's colour", async () => {
    const anna = person({
      relationships: [
        relationship(),
        relationship({ id: `${REL_ID}-b`, businessLineId: LINE_B.id, status: 'do_not_contact' }),
      ],
    });
    const s = contactServer({ 'GET /v1/people': json(200, { people: [anna] }) });
    show('person', s);
    const row = (await screen.findByRole('link', { name: 'Anna Berg' })).closest('tr') as HTMLElement;
    const customer = (await within(row).findByText('Consulting: Customer')).parentElement;
    expect(customer).toHaveAttribute('data-colour', LINE_A.colour);
    expect(customer?.className).toMatch(/badge/);
    const blocked = within(row).getByText(/^Product X: /).parentElement;
    expect(blocked).toHaveAttribute('data-colour', LINE_B.colour);
    expect(blocked?.className).toMatch(/inline/);
    expect(blocked?.parentElement?.className).toMatch(/danger/);
  });

  // R-5.1.9: a line the reader cannot see is "Not available", as LineName says it, never a bare
  // placeholder; it has no colour to show.
  it('names a relationship in a line the reader cannot see as not available', async () => {
    const anna = person({
      relationships: [relationship({ businessLineId: '01900000-0000-7000-8000-0000000000ff' })],
    });
    const s = contactServer({ 'GET /v1/people': json(200, { people: [anna] }) });
    show('person', s);
    const row = (await screen.findByRole('link', { name: 'Anna Berg' })).closest('tr') as HTMLElement;
    const hidden = await within(row).findByText('Not available: Customer');
    expect(hidden.closest('[data-colour]')).toBeNull();
  });

  // Regression (review web-crm#3): while the lines load, a relationship's line is not yet known, which is
  // not "Not available" (R-5.1.9 keeps that for a line the reader cannot see).
  it('names no line as not available while the lines are still loading', async () => {
    let release: () => void = () => undefined;
    const held = new Promise<void>((resolve) => {
      release = resolve;
    });
    const s = contactServer({
      'GET /v1/people': json(200, { people: [person()] }),
      // Asked twice (with and without the archived lines): each request gets its own answer.
      'GET /v1/business-lines': () => held.then(() => json(200, { businessLines: [LINE_A, LINE_B] })),
    });
    show('person', s);
    const row = (await screen.findByRole('link', { name: 'Anna Berg' })).closest('tr') as HTMLElement;
    expect(within(row).getByText('…: Customer')).toBeInTheDocument();
    expect(within(row).queryByText(/Not available/)).toBeNull();
    act(() => {
      release();
    });
    expect(await within(row).findByText('Consulting: Customer')).toBeInTheDocument();
    expect(within(row).queryByText(/Not available/)).toBeNull();
  });

  it('searches as one types, after a pause, and keeps the term in the address', async () => {
    const s = contactServer({ 'GET /v1/people': json(200, { people: [] }) });
    const { user } = show('person', s);
    await user.type(screen.getByRole('searchbox', { name: 'Search by name or email' }), 'ann');
    await waitFor(() => {
      expect(s.to('GET /v1/people').at(-1)?.query.get('q')).toBe('ann');
    });
    expect(window.location.search).toBe('?q=ann');
    expect(s.to('GET /v1/people').some((r) => r.query.get('q') === 'a')).toBe(false);
  });

  it('empties the search when the address drops it, and does not write the old term back', async () => {
    const s = contactServer({ 'GET /v1/people': json(200, { people: [] }) });
    const user = userEvent.setup();
    renderWith(
      <SelectedLineContext value={{ line: 'all', select: () => undefined }}>
        <ToastProvider>
          <Link to="/people">People</Link>
          <ContactList kind="person" me={me()} />
        </ToastProvider>
      </SelectedLineContext>,
      s.api,
      { path: '/people' },
    );
    const box = screen.getByRole('searchbox', { name: 'Search by name or email' });
    await user.type(box, 'anna');
    await waitFor(() => {
      expect(window.location.search).toBe('?q=anna');
    });
    await user.click(screen.getByRole('link', { name: 'People' }));
    await waitFor(() => {
      expect(box).toHaveValue('');
    });
    // Longer than the pause: the old term would have been written back by now.
    await act(() => new Promise((resolve) => setTimeout(resolve, 300)));
    expect(window.location.search).toBe('');
    expect(box).toHaveValue('');
    expect(s.to('GET /v1/people').at(-1)?.query.has('q')).toBe(false);
  });

  it('clears a search with Clear filters without asking for the old term again', async () => {
    const s = contactServer({ 'GET /v1/people': json(200, { people: [] }) });
    const { user } = show('person', s);
    await user.type(screen.getByRole('searchbox', { name: 'Search by name or email' }), 'zz');
    const clear = await screen.findByRole('button', { name: 'Clear filters' });
    const asked = s.to('GET /v1/people').length;
    await user.click(clear);
    await act(() => new Promise((resolve) => setTimeout(resolve, 300)));
    expect(window.location.search).toBe('?line=all');
    expect(screen.getByRole('searchbox', { name: 'Search by name or email' })).toHaveValue('');
    expect(
      s
        .to('GET /v1/people')
        .slice(asked)
        .every((r) => !r.query.has('q')),
    ).toBe(true);
  });

  it('narrows by line, status, owner, country and deleted ones, each kept in the address', async () => {
    const s = contactServer({ 'GET /v1/people': json(200, { people: [] }) });
    const { user } = show('person', s);
    await user.click(await screen.findByRole('combobox', { name: 'Business line' }));
    await user.click(await screen.findByRole('option', { name: 'Consulting' }));
    await user.click(screen.getByRole('combobox', { name: 'Status' }));
    await user.click(await screen.findByRole('option', { name: 'Customer' }));
    await user.click(screen.getByRole('combobox', { name: 'Owner' }));
    await user.click(await screen.findByRole('option', { name: 'Olive' }));
    await user.click(screen.getByRole('combobox', { name: 'Country' }));
    await user.click(await screen.findByRole('option', { name: 'Switzerland' }));
    await user.click(screen.getByRole('checkbox', { name: 'Show deleted' }));
    await waitFor(() => {
      const q = s.to('GET /v1/people').at(-1)?.query;
      expect(q?.get('businessLine')).toBe(LINE_A.id);
      expect(q?.get('status')).toBe('customer');
      expect(q?.get('owner')).toBe('user-olive');
      expect(q?.get('country')).toBe('CH');
      expect(q?.get('deleted')).toBe('true');
    });
    const url = new URLSearchParams(window.location.search);
    expect(Object.fromEntries(url)).toEqual({
      line: LINE_A.id,
      status: 'customer',
      owner: 'user-olive',
      country: 'CH',
      deleted: '1',
    });
    // No match: the empty state says so and clears the filters, the switcher's line included.
    expect(await screen.findByText('No matches')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Clear filters' }));
    expect(window.location.search).toBe('?line=all');
    await waitFor(() => {
      expect(s.to('GET /v1/people').at(-1)?.query.has('businessLine')).toBe(false);
    });
  });

  it('follows the line the switcher shows unless the address names one', async () => {
    const s = contactServer({ 'GET /v1/people': json(200, { people: [] }) });
    show('person', s, { line: LINE_A.id });
    await waitFor(() => {
      expect(s.to('GET /v1/people')[0]?.query.get('businessLine')).toBe(LINE_A.id);
    });
    expect(await screen.findByRole('combobox', { name: 'Business line' })).toHaveTextContent('Consulting');
  });

  it('offers the first person in its empty state', async () => {
    show('person', contactServer({ 'GET /v1/people': json(200, { people: [] }) }));
    expect(await screen.findByText('No people yet')).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: 'New person' })).toHaveLength(2);
  });

  it('reads the next page with "Show more"', async () => {
    const s = contactServer({
      'GET /v1/people': (r) =>
        r.query.get('cursor') === 'p2'
          ? json(200, { people: [BEN] })
          : json(200, { people: [person()], nextCursor: 'p2' }),
    });
    const { user } = show('person', s);
    await user.click(await screen.findByRole('button', { name: 'Show more' }));
    expect(await screen.findByRole('link', { name: 'Ben Ott' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Anna Berg' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Show more' })).not.toBeInTheDocument();
  });

  it('says a failed list', async () => {
    show('person', contactServer({ 'GET /v1/people': problem(500, 'internal', { traceId: 'tr-1' }) }));
    expect(await screen.findByRole('alert')).toHaveTextContent('tr-1');
  });

  it('creates a person and opens their page', async () => {
    const s = contactServer({
      'GET /v1/people': json(200, { people: [] }),
      'POST /v1/commands/person.create': json(200, { ...BEN, created: true }),
    });
    const { user } = show('person', s);
    await user.click(present(screen.getAllByRole('button', { name: 'New person' })[0]));
    const dialog = await screen.findByRole('dialog', { name: 'New person' });
    // Pasted, not typed key by key: typing ~45 characters made this test the slowest in the suite
    // (about 4.5 s under coverage, at Vitest's 5 s limit). Typing is covered by the tests below.
    const fill = async (name: string, text: string) => {
      await user.click(within(dialog).getByRole('textbox', { name }));
      await user.paste(text);
    };
    await fill('Name', ' Ben Ott ');
    await fill('Email 1', 'ben@globex.example');
    await fill('Phone 1', '+1 555 0100');
    await fill('Type of phone 1', 'mobile');
    await user.click(within(dialog).getByRole('button', { name: 'Create person' }));
    await waitFor(() => {
      expect(window.location.pathname).toBe(`/people/${BEN_ID}`);
    });
    expect(s.to('POST /v1/commands/person.create')[0]?.body).toEqual({
      name: 'Ben Ott',
      emails: ['ben@globex.example'],
      phones: [{ number: '+1 555 0100', label: 'mobile' }],
      ownerId: 'user-olive',
    });
    expect(await screen.findByText('Ben Ott added')).toBeInTheDocument();
  });

  it('says "Already in the CRM" while an address the CRM has is typed', async () => {
    const s = contactServer({
      'GET /v1/people': (r) =>
        json(200, { people: r.query.get('q') === 'anna@acme.example' ? [person()] : [] }),
    });
    const { user } = show('person', s);
    await user.click(present(screen.getAllByRole('button', { name: 'New person' })[0]));
    const dialog = await screen.findByRole('dialog', { name: 'New person' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Email 1' }), ' Anna@Acme.example');
    const hint = await within(dialog).findByRole('status');
    expect(hint).toHaveTextContent('Already in the CRM: Anna Berg');
    expect(within(hint).getByRole('link', { name: 'Anna Berg' })).toHaveAttribute(
      'href',
      `/people/${ANNA_ID}`,
    );
    expect(s.to('GET /v1/people').at(-1)?.query.get('deleted')).toBe('true');
  });

  it('shows the existing person when the server answers one instead of a new one', async () => {
    const s = contactServer({
      'GET /v1/people': json(200, { people: [] }),
      'POST /v1/commands/person.create': json(200, { ...person(), created: false }),
    });
    const { user } = show('person', s);
    await user.click(present(screen.getAllByRole('button', { name: 'New person' })[0]));
    const dialog = await screen.findByRole('dialog', { name: 'New person' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), 'Anna');
    await user.click(within(dialog).getByRole('button', { name: 'Create person' }));
    expect(await within(dialog).findByRole('link', { name: 'Anna Berg' })).toBeInTheDocument();
    expect(window.location.pathname).toBe('/people');
  });

  it('links a deleted holder of the address instead of the refusal', async () => {
    const gone = person({ deletedAt: '2026-12-10T10:00:00Z' });
    const s = contactServer({
      'GET /v1/people': (r) => json(200, { people: r.query.get('deleted') === 'true' ? [gone] : [] }),
      'POST /v1/commands/person.create': problem(409, 'person_deleted'),
    });
    const { user } = show('person', s);
    await user.click(present(screen.getAllByRole('button', { name: 'New person' })[0]));
    const dialog = await screen.findByRole('dialog', { name: 'New person' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), 'Anna');
    await user.type(within(dialog).getByRole('textbox', { name: 'Email 1' }), 'anna@acme.example');
    expect(await within(dialog).findByRole('status')).toHaveTextContent(
      'Already in the CRM, but deleted. Open their page to restore them: Anna Berg',
    );
    await user.click(within(dialog).getByRole('button', { name: 'Create person' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/person.create')).toHaveLength(1);
    });
    expect(within(dialog).queryByRole('alert')).not.toBeInTheDocument();
  });

  it('says the refusal of a deleted holder the hint has not found', async () => {
    const s = contactServer({
      'GET /v1/people': json(200, { people: [] }),
      'POST /v1/commands/person.create': problem(409, 'person_deleted'),
    });
    const { user } = show('person', s);
    await user.click(present(screen.getAllByRole('button', { name: 'New person' })[0]));
    const dialog = await screen.findByRole('dialog', { name: 'New person' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), 'Anna');
    await user.click(within(dialog).getByRole('button', { name: 'Create person' }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent(
      'A deleted person has this email address. Restore them instead.',
    );
  });

  it('adds and removes address rows', async () => {
    const { user } = show('person', contactServer({ 'GET /v1/people': json(200, { people: [] }) }));
    await user.click(present(screen.getAllByRole('button', { name: 'New person' })[0]));
    const dialog = await screen.findByRole('dialog', { name: 'New person' });
    await user.click(within(dialog).getByRole('button', { name: 'Add email' }));
    expect(within(dialog).getByRole('textbox', { name: 'Email 2' })).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: 'Remove Email 2' }));
    expect(within(dialog).queryByRole('textbox', { name: 'Email 2' })).not.toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: 'Add phone' }));
    await user.click(within(dialog).getByRole('button', { name: 'Remove Phone 2' }));
    expect(within(dialog).queryByRole('textbox', { name: 'Phone 2' })).not.toBeInTheDocument();
  });
});

describe('Organisations', () => {
  it('lists organisations with their domain', async () => {
    const s = contactServer({ 'GET /v1/organisations': json(200, { organisations: [organisation()] }) });
    show('organisation', s, { path: '/organisations' });
    const acme = await screen.findByRole('link', { name: 'Acme AG' });
    expect(acme).toHaveAttribute('href', `/organisations/${ACME_ID}`);
    expect(within(acme.closest('tr') as HTMLElement).getByText('acme.example')).toBeInTheDocument();
    expect(screen.getByRole('searchbox', { name: 'Search by name or domain' })).toBeInTheDocument();
  });

  it('links a deleted organisation that has the domain, saying it of an organisation', async () => {
    const gone = organisation({ deletedAt: '2026-12-10T10:00:00Z' });
    const s = contactServer({
      'GET /v1/organisations': (r) =>
        json(200, { organisations: r.query.get('deleted') === 'true' ? [gone] : [] }),
    });
    const { user } = show('organisation', s, { path: '/organisations' });
    await user.click(present(screen.getAllByRole('button', { name: 'New organization' })[0]));
    const dialog = await screen.findByRole('dialog', { name: 'New organization' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Domain 1' }), 'acme.example');
    expect(await within(dialog).findByRole('status')).toHaveTextContent(
      'Already in the CRM, but deleted. Open its page to restore it: Acme AG',
    );
  });

  it('creates an organisation with its address and size, and hints at a domain the CRM has', async () => {
    const s = contactServer({
      'GET /v1/organisations': (r) =>
        json(200, { organisations: r.query.get('q') === 'acme.example' ? [organisation()] : [] }),
      'POST /v1/commands/organisation.create': json(200, {
        ...organisation({ id: 'new-org', name: 'Initech' }),
        created: true,
      }),
    });
    const { user } = show('organisation', s, { path: '/organisations' });
    await user.click(present(screen.getAllByRole('button', { name: 'New organization' })[0]));
    const dialog = await screen.findByRole('dialog', { name: 'New organization' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Domain 1' }), 'acme.example');
    expect(await within(dialog).findByRole('status')).toHaveTextContent('Already in the CRM: Acme AG');
    await user.clear(within(dialog).getByRole('textbox', { name: 'Domain 1' }));
    await user.type(within(dialog).getByRole('textbox', { name: 'Domain 1' }), 'initech.example');
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), 'Initech');
    await user.type(within(dialog).getByRole('textbox', { name: 'City' }), 'Austin');
    await user.click(within(dialog).getByRole('combobox', { name: 'Size' }));
    await user.click(await screen.findByRole('option', { name: '11-50 employees' }));
    await user.click(within(dialog).getByRole('button', { name: 'Create organization' }));
    await waitFor(() => {
      expect(window.location.pathname).toBe('/organisations/new-org');
    });
    expect(s.to('POST /v1/commands/organisation.create')[0]?.body).toEqual({
      name: 'Initech',
      domains: ['initech.example'],
      city: 'Austin',
      size: '11-50',
      ownerId: 'user-olive',
    });
  });
});

describe('filters', () => {
  it('reads the address, the switcher’s line when it names none', () => {
    expect(filtersFrom(new URLSearchParams(''), 'all')).toEqual({
      q: undefined,
      businessLine: undefined,
      status: undefined,
      owner: undefined,
      country: undefined,
      deleted: false,
    });
    expect(filtersFrom(new URLSearchParams(''), 'L1').businessLine).toBe('L1');
    expect(filtersFrom(new URLSearchParams('line=all'), 'L1').businessLine).toBeUndefined();
    expect(filtersFrom(new URLSearchParams('status=nonsense'), 'all').status).toBeUndefined();
    expect(narrowed(filtersFrom(new URLSearchParams('q=%20'), 'all'))).toBe(false);
    expect(narrowed(filtersFrom(new URLSearchParams('deleted=1'), 'all'))).toBe(true);
  });

  it('names countries in the locale, by name, never a user-assigned code', () => {
    const list = countries('de-DE');
    expect(list.find((c) => c.code === 'CH')?.name).toBe('Schweiz');
    expect(list.some((c) => c.code === 'XK' || c.code === 'ZZ' || c.code === 'QO' || c.code === 'AA')).toBe(
      false,
    );
    const names = list.map((c) => c.name);
    expect(names).toEqual([...names].sort(new Intl.Collator('de-DE').compare));
    expect(countries('de-DE')).toBe(list);
    expect(countryName('en-US', 'DE')).toBe('Germany');
  });

  // Regression (agents/12): Intl also names deprecated aliases (DD Germany, FX France, UK United Kingdom,
  // SU Russia), which listed those countries twice under codes the server does not know.
  it('names each country once, by its own code, never a deprecated alias', () => {
    const list = countries('en-US');
    for (const alias of ['DD', 'FX', 'UK', 'SU', 'YU', 'ZR', 'BU', 'TP']) {
      expect(list.some((c) => c.code === alias)).toBe(false);
    }
    expect(list.filter((c) => c.name === 'Germany').map((c) => c.code)).toEqual(['DE']);
    expect(list.filter((c) => c.name === 'France').map((c) => c.code)).toEqual(['FR']);
    const names = list.map((c) => c.name);
    expect(new Set(names).size).toBe(names.length);
  });

  // Regression: Intl names regions that are no officially assigned code (EU, UN, the Canary Islands…),
  // which the server refuses. Every code offered is one of the server's own list.
  it('offers only codes the server accepts, in every locale', () => {
    const source = readFileSync(join(process.cwd(), '../server/internal/contact/countries.go'), 'utf8');
    const block = /var countries = strings\.Fields\(`([^`]*)`\)/.exec(source)?.[1] ?? '';
    const accepted = new Set(block.split(/\s+/).filter((c) => c !== ''));
    expect(accepted.size).toBe(249);
    for (const locale of LOCALES) {
      const offered = countries(locale).map((c) => c.code);
      expect(offered.filter((code) => !accepted.has(code))).toEqual([]);
    }
  });
});

describe('drafts', () => {
  const text = fc.string({ maxLength: 12 });

  it('send nothing for a record whose form did not change (property)', () => {
    fc.assert(
      fc.property(
        text,
        fc.array(fc.emailAddress(), { maxLength: 3 }),
        fc.option(text, { nil: undefined }),
        (name, emails, title) => {
          const p = person({ name, emails, title });
          expect(personUpdateBody(p, personDraft(p))).toBeNull();
          const o = organisation({ name, domains: emails, industry: title });
          expect(organisationUpdateBody(o, organisationDraft(o))).toBeNull();
        },
      ),
    );
  });

  it('send only the fields that changed, a removed owner as the nil id and a cleared value as null', () => {
    const p = person({ custom: { tier: 'gold' } });
    const d = {
      ...personDraft(p),
      title: '',
      ownerId: null,
      emails: ['anna@acme.example', ''],
      custom: { tier: null },
    };
    expect(personUpdateBody(p, d)).toEqual({
      personId: ANNA_ID,
      title: '',
      ownerId: '00000000-0000-0000-0000-000000000000',
      custom: { tier: null },
    });
    const o = organisation();
    expect(organisationUpdateBody(o, { ...organisationDraft(o), size: '', city: ' Basel ' })).toEqual({
      organisationId: ACME_ID,
      city: 'Basel',
      size: '',
    });
  });

  it('leave empty fields out of a create', () => {
    expect(personCreateBody({ ...emptyPerson(null), name: ' A ' }, null)).toEqual({ name: 'A' });
    expect(
      personCreateBody(
        { ...emptyPerson('u'), name: 'A', country: 'DE', title: 'X', custom: { a: 1, b: null } },
        'o',
      ),
    ).toEqual({
      name: 'A',
      title: 'X',
      country: 'DE',
      ownerId: 'u',
      organisationId: 'o',
      custom: { a: 1 },
    });
    expect(
      organisationCreateBody({
        ...emptyOrganisation(null),
        name: 'B',
        street: ' ',
        region: 'ZH',
        industry: 'X',
        country: 'CH',
        custom: { a: 'x' },
      }),
    ).toEqual({
      name: 'B',
      region: 'ZH',
      industry: 'X',
      country: 'CH',
      custom: { a: 'x' },
    });
  });
});
