// docs/SPEC.md R-3.3.1 to R-3.3.7 and R-5.1.10: a person's and an organisation's page: details, who
// works where, relationships per line, deals, edit (only what changed, If-Match), delete and restore.
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { LINE_A, LINE_B, json, me, problem } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { ToastProvider } from '../../ui/overlay';
import { parseTags } from '../records/updates';
import { relationshipUpdateBody } from './Relationships';
import {
  ACME_ID,
  ANNA_ID,
  contactServer,
  deal,
  DEAL_ID,
  organisation,
  person,
  REL_ID,
  relationship,
  present,
} from './fixtures';
import { OrganisationDetail } from './OrganisationDetail';
import { PersonDetail } from './PersonDetail';

const ANNA_PATH = `GET /v1/people/${ANNA_ID}`;

function show(s = contactServer({ [ANNA_PATH]: json(200, person()) }), who = me()) {
  const user = userEvent.setup();
  renderWith(
    <ToastProvider>
      <PersonDetail me={who} id={ANNA_ID} />
    </ToastProvider>,
    s.api,
    { path: `/people/${ANNA_ID}` },
  );
  return { user, s };
}

function showOrganisation(routes: Parameters<typeof contactServer>[0] = {}) {
  const user = userEvent.setup();
  const server = contactServer({
    [`GET /v1/organisations/${ACME_ID}`]: json(200, organisation()),
    ...routes,
  });
  renderWith(
    <ToastProvider>
      <OrganisationDetail me={me()} id={ACME_ID} />
    </ToastProvider>,
    server.api,
    { path: `/organisations/${ACME_ID}` },
  );
  return { user, server };
}

const panel = (name: string) => present(screen.getByRole('heading', { name }).closest('section'));

describe('PersonDetail', () => {
  it('shows the person: details, organisations, lines and deals', async () => {
    const s = contactServer({
      [ANNA_PATH]: json(200, person()),
      'GET /v1/deals': json(200, {
        deals: [deal({ status: 'won', title: 'Old deal', id: 'd-old' }), deal()],
      }),
    });
    show(s);
    expect(await screen.findByRole('heading', { level: 1, name: 'Anna Berg' })).toBeInTheDocument();
    expect(screen.getByText('Head of sales · Acme AG')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'anna@acme.example' })).toHaveAttribute(
      'href',
      'mailto:anna@acme.example',
    );
    expect(screen.getByText('+41 44 000 00 00 (work)')).toBeInTheDocument();
    expect(screen.getByText('Switzerland')).toBeInTheDocument();
    const orgs = panel('Organizations');
    expect(within(orgs).getByRole('link', { name: 'Acme AG' })).toHaveAttribute(
      'href',
      `/organisations/${ACME_ID}`,
    );
    expect(within(orgs).getByText('Main')).toBeInTheDocument();
    expect(within(orgs).getByText('CSO')).toBeInTheDocument();
    const lines = panel('Business lines');
    expect(await within(lines).findByRole('heading', { name: 'Consulting' })).toBeInTheDocument();
    expect(within(lines).getByText('Customer')).toBeInTheDocument();
    expect(within(lines).getByText('Existing customer')).toBeInTheDocument();
    expect(within(lines).getByText('vip')).toBeInTheDocument();
    const deals = panel('Deals');
    const links = await within(deals).findAllByRole('link');
    expect(links.map((l) => l.textContent)).toEqual(['Pilot project', 'Old deal']);
    expect(links[0]).toHaveAttribute('href', `/deals/${DEAL_ID}`);
    expect(await within(deals).findAllByText('€12,000.00')).toHaveLength(2);
    expect(within(deals).getByText('Won')).toBeInTheDocument();
    expect(s.to('GET /v1/deals')[0]?.query.get('person')).toBe(ANNA_ID);
    expect(s.to('GET /v1/timeline')[0]?.query.get('entityType')).toBe('person');
  });

  it('shows every open deal, also those past the first page, and the closed ones with Show more', async () => {
    const open = (n: number) => deal({ id: `d-open-${String(n)}`, title: `Open ${String(n)}` });
    const s = contactServer({
      [ANNA_PATH]: json(200, person()),
      // Newest first (R-3.6.8): the first page of all deals holds only closed ones.
      'GET /v1/deals': (sent) => {
        const cursor = sent.query.get('cursor');
        if (sent.query.get('status') === 'open') {
          return cursor === null
            ? json(200, { deals: [open(1)], nextCursor: 'o2' })
            : json(200, { deals: [open(2)] });
        }
        return cursor === null
          ? json(200, { deals: [deal({ id: 'd-won', title: 'Won one', status: 'won' })], nextCursor: 'c2' })
          : json(200, { deals: [open(1), deal({ id: 'd-lost', title: 'Lost one', status: 'lost' })] });
      },
    });
    const { user } = show(s);
    await screen.findByRole('heading', { level: 1, name: 'Anna Berg' });
    const deals = panel('Deals');
    await waitFor(() => {
      expect(
        within(deals)
          .getAllByRole('link')
          .map((l) => l.textContent),
      ).toEqual(['Open 1', 'Open 2', 'Won one']);
    });
    await user.click(within(deals).getByRole('button', { name: 'Show more' }));
    await waitFor(() => {
      expect(
        within(deals)
          .getAllByRole('link')
          .map((l) => l.textContent),
      ).toEqual(['Open 1', 'Open 2', 'Won one', 'Lost one']);
    });
    expect(within(deals).queryByRole('button', { name: 'Show more' })).not.toBeInTheDocument();
  });

  it('skips pages of all deals that hold only open ones, so Show more always adds closed deals', async () => {
    const open = (n: number) => deal({ id: `d-open-${String(n)}`, title: `Open ${String(n)}` });
    const s = contactServer({
      [ANNA_PATH]: json(200, person()),
      'GET /v1/deals': (sent) => {
        if (sent.query.get('status') === 'open') return json(200, { deals: [open(1), open(2)] });
        // Newest first (R-3.6.8): the pages of all deals start with the open ones.
        switch (sent.query.get('cursor')) {
          case null:
            return json(200, { deals: [open(1)], nextCursor: 'c2' });
          case 'c2':
            return json(200, { deals: [open(2)], nextCursor: 'c3' });
          case 'c3':
            return json(200, {
              deals: [deal({ id: 'd-won', title: 'Won one', status: 'won' })],
              nextCursor: 'c4',
            });
          case 'c4':
            return json(200, { deals: [open(1)], nextCursor: 'c5' });
          default:
            return json(200, { deals: [deal({ id: 'd-lost', title: 'Lost one', status: 'lost' })] });
        }
      },
    });
    const { user } = show(s);
    await screen.findByRole('heading', { level: 1, name: 'Anna Berg' });
    const deals = panel('Deals');
    const titles = () =>
      within(deals)
        .getAllByRole('link')
        .map((l) => l.textContent);
    await waitFor(() => {
      expect(titles()).toEqual(['Open 1', 'Open 2', 'Won one']);
    });
    await user.click(within(deals).getByRole('button', { name: 'Show more' }));
    await waitFor(() => {
      expect(titles()).toEqual(['Open 1', 'Open 2', 'Won one', 'Lost one']);
    });
    expect(within(deals).queryByRole('button', { name: 'Show more' })).not.toBeInTheDocument();
  });

  it('says a person who does not exist, with a way back', async () => {
    show(contactServer({ [ANNA_PATH]: problem(404, 'person_not_found') }));
    expect(await screen.findByText('Person not found')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Back to people' })).toHaveAttribute('href', '/people');
  });

  // inbound/14 (R-5.1.10, inbound#a146): ingest and capture.submit create people without the
  // required person fields; the page says "Missing" beside each such field (an optional one stays
  // "Not set"), and the editor names them and asks for them before it saves.
  describe('a person missing required fields', () => {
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
    const FIELDS = [
      field('industry', 'Industry', true),
      field('region', 'Sales region', true),
      field('tier', 'Tier', false),
    ];
    const server = (custom: Record<string, unknown>) =>
      contactServer({
        [ANNA_PATH]: json(200, person({ custom })),
        'GET /v1/custom-fields': (sent) =>
          json(200, { customFields: sent.query.get('entityType') === 'person' ? FIELDS : [] }),
        'POST /v1/commands/person.update': json(200, {
          ...person({ custom: { industry: 'Retail', region: 'EMEA' } }),
          changes: [],
        }),
      });
    const detail = (term: string) =>
      present(screen.getByText(term, { selector: 'dt' }).nextElementSibling as HTMLElement | null);

    it('shows "Missing" beside each required field without a value', async () => {
      show(server({ region: '  ' }));
      await screen.findByRole('heading', { level: 1, name: 'Anna Berg' });
      await waitFor(() => {
        expect(detail('Industry')).toHaveTextContent('Missing');
      });
      expect(detail('Sales region')).toHaveTextContent('Missing');
      expect(detail('Tier')).toHaveTextContent('Not set');
      expect(within(detail('Tier')).queryByText('Missing')).not.toBeInTheDocument();
    });

    it('shows no "Missing" once the required fields hold values', async () => {
      show(server({ industry: 'Retail', region: 'EMEA' }));
      await waitFor(() => {
        expect(detail('Industry')).toHaveTextContent('Retail');
      });
      expect(detail('Sales region')).toHaveTextContent('EMEA');
      expect(screen.queryByText('Missing')).not.toBeInTheDocument();
    });

    it('names the missing fields in the editor, asks for them, and sends them', async () => {
      const s = server({});
      const { user } = show(s);
      await waitFor(() => {
        expect(detail('Industry')).toHaveTextContent('Missing');
      });
      await user.click(screen.getByRole('button', { name: 'Edit' }));
      const dialog = await screen.findByRole('dialog', { name: 'Edit Anna Berg' });
      expect(
        within(dialog).getByText(
          'This record is missing required fields: Industry and Sales region. Please fill them in.',
        ),
      ).toBeInTheDocument();
      const industry = within(dialog).getByRole('textbox', { name: 'Industry' });
      expect(industry).toBeRequired();
      expect(within(dialog).getByRole('textbox', { name: 'Sales region' })).toBeRequired();
      expect(within(dialog).getByRole('textbox', { name: 'Tier' })).not.toBeRequired();
      await user.type(industry, 'Retail');
      await user.type(within(dialog).getByRole('textbox', { name: 'Sales region' }), 'EMEA');
      await user.click(within(dialog).getByRole('button', { name: 'Save' }));
      await waitFor(() => {
        expect(s.to('POST /v1/commands/person.update')).toHaveLength(1);
      });
      expect(s.to('POST /v1/commands/person.update')[0]?.body).toEqual({
        personId: ANNA_ID,
        custom: { industry: 'Retail', region: 'EMEA' },
      });
    });

    it('names a single missing field in the singular', async () => {
      const { user } = show(server({ region: 'EMEA' }));
      await waitFor(() => {
        expect(detail('Industry')).toHaveTextContent('Missing');
      });
      await user.click(screen.getByRole('button', { name: 'Edit' }));
      const dialog = await screen.findByRole('dialog', { name: 'Edit Anna Berg' });
      expect(
        within(dialog).getByText('This record is missing a required field: Industry. Please fill it in.'),
      ).toBeInTheDocument();
    });

    it('does not save other edits while a missing text field is still empty', async () => {
      const s = server({ region: 'EMEA' });
      const { user } = show(s);
      await waitFor(() => {
        expect(detail('Industry')).toHaveTextContent('Missing');
      });
      await user.click(screen.getByRole('button', { name: 'Edit' }));
      const dialog = await screen.findByRole('dialog', { name: 'Edit Anna Berg' });
      await user.type(within(dialog).getByRole('textbox', { name: 'Tier' }), 'Gold');
      await user.click(within(dialog).getByRole('button', { name: 'Save' }));
      expect(within(dialog).getByRole('textbox', { name: 'Industry' })).toBeInvalid();
      expect(s.to('POST /v1/commands/person.update')).toHaveLength(0);
      expect(screen.getByRole('dialog', { name: 'Edit Anna Berg' })).toBeInTheDocument();
    });

    // A select, a multi-select or a yes/no field carries no native `required`: the editor itself
    // keeps the record from being saved without them (inbound#a152), and a yes/no box left as shown
    // is saved as no.
    describe('of other types', () => {
      const typed = (key: string, label: string, type: 'single_select' | 'multi_select' | 'boolean') => ({
        ...field(key, label, true),
        type,
        options:
          type === 'boolean'
            ? []
            : [
                { key: 'smb', label: 'SMB' },
                { key: 'ent', label: 'Enterprise' },
              ],
      });
      const typedServer = (f: ReturnType<typeof typed>) =>
        contactServer({
          [ANNA_PATH]: json(200, person({ custom: {} })),
          'GET /v1/custom-fields': (sent) =>
            json(200, {
              customFields:
                sent.query.get('entityType') === 'person' ? [f, field('tier', 'Tier', false)] : [],
            }),
          'POST /v1/commands/person.update': json(200, { ...person(), changes: [] }),
        });
      const openEditor = async (s: ReturnType<typeof typedServer>, label: string) => {
        const { user } = show(s);
        await waitFor(() => {
          expect(detail(label)).toHaveTextContent('Missing');
        });
        await user.click(screen.getByRole('button', { name: 'Edit' }));
        const dialog = await screen.findByRole('dialog', { name: 'Edit Anna Berg' });
        await user.type(within(dialog).getByRole('textbox', { name: 'Tier' }), 'Gold');
        await user.click(within(dialog).getByRole('button', { name: 'Save' }));
        return { user, dialog };
      };

      it('does not save while a missing single select is unchosen', async () => {
        const s = typedServer(typed('segment', 'Segment', 'single_select'));
        const { dialog } = await openEditor(s, 'Segment');
        expect(within(dialog).getByText('Fill this in before saving.')).toBeInTheDocument();
        expect(within(dialog).getByRole('combobox', { name: 'Segment' })).toBeInvalid();
        expect(s.to('POST /v1/commands/person.update')).toHaveLength(0);
      });

      it('does not save while a missing multi-select has nothing ticked, then saves once it has', async () => {
        const s = typedServer(typed('segments', 'Segments', 'multi_select'));
        const { user, dialog } = await openEditor(s, 'Segments');
        const group = within(dialog).getByRole('group', { name: 'Segments' });
        expect(group).toHaveAccessibleDescription('Fill this in before saving.');
        expect(s.to('POST /v1/commands/person.update')).toHaveLength(0);
        await user.click(within(group).getByRole('checkbox', { name: 'SMB' }));
        expect(within(dialog).queryByText('Fill this in before saving.')).not.toBeInTheDocument();
        await user.click(within(dialog).getByRole('button', { name: 'Save' }));
        await waitFor(() => {
          expect(s.to('POST /v1/commands/person.update')).toHaveLength(1);
        });
        expect(s.to('POST /v1/commands/person.update')[0]?.body).toEqual({
          personId: ANNA_ID,
          custom: { segments: ['smb'], tier: 'Gold' },
        });
      });

      it('saves a missing yes/no field left unticked as no', async () => {
        const s = typedServer(typed('consent', 'Consent', 'boolean'));
        await openEditor(s, 'Consent');
        await waitFor(() => {
          expect(s.to('POST /v1/commands/person.update')).toHaveLength(1);
        });
        expect(s.to('POST /v1/commands/person.update')[0]?.body).toEqual({
          personId: ANNA_ID,
          custom: { consent: false, tier: 'Gold' },
        });
      });
    });

    it('says nothing in the editor when no required field is missing', async () => {
      const { user } = show(server({ industry: 'Retail', region: 'EMEA' }));
      await user.click(await screen.findByRole('button', { name: 'Edit' }));
      const dialog = await screen.findByRole('dialog', { name: 'Edit Anna Berg' });
      expect(within(dialog).queryByText(/missing required fields/)).not.toBeInTheDocument();
    });
  });

  it('edits only what changed, with the version read', async () => {
    const s = contactServer({
      [ANNA_PATH]: json(200, person()),
      'POST /v1/commands/person.update': json(200, { ...person(), changes: [] }),
    });
    const { user } = show(s);
    await user.click(await screen.findByRole('button', { name: 'Edit' }));
    const dialog = await screen.findByRole('dialog', { name: 'Edit Anna Berg' });
    const title = within(dialog).getByRole('textbox', { name: 'Job title' });
    await user.clear(title);
    await user.type(title, 'CEO');
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
    const [sent] = s.to('POST /v1/commands/person.update');
    expect(sent?.body).toEqual({ personId: ANNA_ID, title: 'CEO' });
    expect(sent?.headers.get('If-Match')).toBe('"7"');
    expect(await screen.findByText('Changes saved')).toBeInTheDocument();
  });

  it('sends nothing when nothing changed, and says a version conflict', async () => {
    const s = contactServer({
      [ANNA_PATH]: json(200, person()),
      'POST /v1/commands/person.update': problem(409, 'version_conflict'),
    });
    const { user } = show(s);
    await user.click(await screen.findByRole('button', { name: 'Edit' }));
    let dialog = await screen.findByRole('dialog', { name: 'Edit Anna Berg' });
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
    expect(s.to('POST /v1/commands/person.update')).toHaveLength(0);
    await user.click(screen.getByRole('button', { name: 'Edit' }));
    dialog = await screen.findByRole('dialog', { name: 'Edit Anna Berg' });
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), 'a');
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent('Someone else changed this');
  });

  it('deletes after asking, with the version', async () => {
    const s = contactServer({
      [ANNA_PATH]: json(200, person()),
      'POST /v1/commands/person.delete': json(200, { ...person(), changes: [] }),
    });
    const { user } = show(s);
    await user.click(await screen.findByRole('button', { name: 'More actions' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Delete' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Delete Anna Berg?' });
    await user.click(within(confirm).getByRole('button', { name: 'Delete' }));
    expect(await screen.findByText('Anna Berg deleted')).toBeInTheDocument();
    const [sent] = s.to('POST /v1/commands/person.delete');
    expect(sent?.body).toEqual({ personId: ANNA_ID });
    expect(sent?.headers.get('If-Match')).toBe('"7"');
  });

  it('shows a deleted person as such, read-only, with Restore', async () => {
    const s = contactServer({
      [ANNA_PATH]: json(200, person({ deletedAt: '2026-12-10T10:00:00Z' })),
      'POST /v1/commands/person.restore': json(200, { ...person(), changes: [] }),
    });
    const { user } = show(s);
    expect(await screen.findByText('Deleted on Dec 10, 2026.')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Edit' })).not.toBeInTheDocument();
    expect(screen.queryByRole('tab', { name: 'Note' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Add to line' })).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Restore' }));
    expect(await screen.findByText('Anna Berg restored')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/person.restore')[0]?.body).toEqual({ personId: ANNA_ID });
  });

  it('links a merged person to the one they became, without Restore', async () => {
    show(
      contactServer({
        [ANNA_PATH]: json(200, person({ deletedAt: '2026-12-10T10:00:00Z', mergedInto: 'p-2' })),
      }),
    );
    expect(await screen.findByRole('link', { name: 'Open the record it was merged into' })).toHaveAttribute(
      'href',
      '/people/p-2',
    );
    expect(screen.queryByRole('button', { name: 'Restore' })).not.toBeInTheDocument();
  });

  it('adds the person to a line: a prospect with a cold basis unless chosen', async () => {
    const s = contactServer({
      [ANNA_PATH]: json(200, person()),
      'POST /v1/commands/relationship.create': json(200, relationship({ businessLineId: LINE_B.id })),
    });
    const { user } = show(s);
    await user.click(await screen.findByRole('button', { name: 'Add to line' }));
    const dialog = await screen.findByRole('dialog', { name: 'Add to a business line' });
    // Consulting holds her already: Product X is the only line offered, chosen.
    expect(within(dialog).getByRole('combobox', { name: 'Business line' })).toHaveTextContent('Product X');
    expect(within(dialog).getByRole('combobox', { name: 'Status' })).toHaveTextContent('Prospect');
    expect(within(dialog).getByRole('combobox', { name: 'Contact basis' })).toHaveTextContent('Cold');
    await user.type(within(dialog).getByRole('textbox', { name: 'Tags' }), 'fair, , Fair ,web');
    await user.click(within(dialog).getByRole('button', { name: 'Add' }));
    expect(await screen.findByText('Added to Product X')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/relationship.create')[0]?.body).toEqual({
      businessLineId: LINE_B.id,
      personId: ANNA_ID,
      status: 'prospect',
      contactBasis: 'cold',
      ownerId: 'user-olive',
      tags: ['fair', 'Fair', 'web'],
    });
  });

  it('forgets an invalid value of the line it leaves, so the new line can be added', async () => {
    const SEATS = {
      id: 'cf-seats',
      entityType: 'relationship' as const,
      businessLineId: LINE_A.id,
      key: 'seats',
      label: 'Seats',
      type: 'number' as const,
      options: [],
      position: 1,
      required: false,
      version: 1,
      createdAt: '2026-12-01T10:00:00Z',
    };
    const s = contactServer({
      [ANNA_PATH]: json(200, person({ relationships: [] })),
      'GET /v1/custom-fields': (sent) =>
        json(200, { customFields: sent.query.get('businessLine') === LINE_A.id ? [SEATS] : [] }),
      'POST /v1/commands/relationship.create': json(200, relationship({ businessLineId: LINE_B.id })),
    });
    const { user } = show(s);
    await user.click(await screen.findByRole('button', { name: 'Add to line' }));
    const dialog = await screen.findByRole('dialog', { name: 'Add to a business line' });
    await user.click(within(dialog).getByRole('combobox', { name: 'Business line' }));
    await user.click(await screen.findByRole('option', { name: 'Consulting' }));
    await user.type(await within(dialog).findByRole('textbox', { name: 'Seats' }), '12x');
    await user.click(within(dialog).getByRole('combobox', { name: 'Business line' }));
    await user.click(await screen.findByRole('option', { name: 'Product X' }));
    await waitFor(() => {
      expect(within(dialog).queryByRole('textbox', { name: 'Seats' })).not.toBeInTheDocument();
    });
    await user.click(within(dialog).getByRole('button', { name: 'Add' }));
    expect(await screen.findByText('Added to Product X')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/relationship.create')[0]?.body).toMatchObject({
      businessLineId: LINE_B.id,
      personId: ANNA_ID,
    });
  });

  it('edits a relationship with its version, and takes the person out of a line after asking', async () => {
    const s = contactServer({
      [ANNA_PATH]: json(200, person()),
      'POST /v1/commands/relationship.update': json(200, { ...relationship(), changes: [] }),
      'POST /v1/commands/relationship.delete': json(200, { ...relationship(), changes: [] }),
    });
    const { user } = show(s);
    await user.click(await screen.findByRole('button', { name: 'Actions for Consulting' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Edit' }));
    const dialog = await screen.findByRole('dialog', { name: 'Edit the relationship with Consulting' });
    await user.click(within(dialog).getByRole('combobox', { name: 'Status' }));
    await user.click(await screen.findByRole('option', { name: 'Do not contact' }));
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(await screen.findByText('Relationship with Consulting saved')).toBeInTheDocument();
    const [update] = s.to('POST /v1/commands/relationship.update');
    expect(update?.body).toEqual({ relationshipId: REL_ID, status: 'do_not_contact' });
    expect(update?.headers.get('If-Match')).toBe('"4"');

    await user.click(screen.getByRole('button', { name: 'Actions for Consulting' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Remove from line' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Remove from Consulting?' });
    await user.click(within(confirm).getByRole('button', { name: 'Remove from line' }));
    expect(await screen.findByText('Removed from Consulting')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/relationship.delete')[0]?.body).toEqual({ relationshipId: REL_ID });
  });

  it('offers no changes to a relationship of a line the member may not work in', async () => {
    const restricted = { ...me('member'), access: { allLines: false, businessLines: [LINE_B.id] } };
    show(undefined, restricted);
    expect(await screen.findByRole('heading', { name: 'Consulting' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Actions for Consulting' })).not.toBeInTheDocument();
  });

  it('links an organisation, makes one the main one and removes a link', async () => {
    const s = contactServer({
      [ANNA_PATH]: json(
        200,
        person({ organisations: [{ organisationId: ACME_ID, name: 'Acme AG', primary: false }] }),
      ),
      'GET /v1/organisations': json(200, { organisations: [organisation({ id: 'org-2', name: 'Globex' })] }),
      'GET /v1/organisations/org-2': json(200, organisation({ id: 'org-2', name: 'Globex' })),
      'POST /v1/commands/person.link_organisation': json(200, { ...person(), changes: [] }),
      'POST /v1/commands/person.unlink_organisation': json(200, { ...person(), changes: [] }),
    });
    const { user } = show(s);
    await user.click(await screen.findByRole('button', { name: 'Link organization' }));
    const dialog = await screen.findByRole('dialog', { name: 'Link to an organization' });
    await user.click(within(dialog).getByRole('button', { name: /^Organization/ }));
    await user.type(await screen.findByRole('searchbox', { name: 'Find an organization' }), 'glo');
    await user.click(await screen.findByRole('button', { name: 'Globex' }));
    await user.type(within(dialog).getByRole('textbox', { name: 'Job title there' }), 'Advisor');
    await user.click(within(dialog).getByRole('button', { name: 'Link' }));
    expect(await screen.findByText('Link added')).toBeInTheDocument();
    const [linked] = s.to('POST /v1/commands/person.link_organisation');
    expect(linked?.body).toEqual({ personId: ANNA_ID, organisationId: 'org-2', jobTitle: 'Advisor' });
    expect(linked?.headers.get('If-Match')).toBe('"7"');

    await user.click(screen.getByRole('button', { name: 'Actions for Acme AG' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Make main organization' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/person.link_organisation')[1]?.body).toEqual({
        personId: ANNA_ID,
        organisationId: ACME_ID,
        primary: true,
      });
    });
    await user.click(screen.getByRole('button', { name: 'Actions for Acme AG' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Remove link' }));
    expect(await screen.findByText('Link to Acme AG removed')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/person.unlink_organisation')[0]?.body).toEqual({
      personId: ANNA_ID,
      organisationId: ACME_ID,
    });
  });
});

describe('OrganisationDetail', () => {
  it('shows the organisation with its address, size, people and deals', async () => {
    const s = contactServer({
      [`GET /v1/organisations/${ACME_ID}`]: json(200, organisation({ peopleCount: 140 })),
    });
    renderWith(
      <ToastProvider>
        <OrganisationDetail me={me()} id={ACME_ID} />
      </ToastProvider>,
      s.api,
    );
    expect(await screen.findByRole('heading', { level: 1, name: 'Acme AG' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'acme.example' })).toHaveAttribute(
      'href',
      'https://acme.example',
    );
    expect(screen.getByText('Bahnhofstrasse 1, 8001 Zürich')).toBeInTheDocument();
    expect(screen.getByText('51-200 employees')).toBeInTheDocument();
    const people = panel('People (140)');
    expect(within(people).getByRole('link', { name: 'Anna Berg' })).toHaveAttribute(
      'href',
      `/people/${ANNA_ID}`,
    );
    await waitFor(() => {
      expect(s.to('GET /v1/deals')[0]?.query.get('organisation')).toBe(ACME_ID);
    });
  });

  it("edits only what changed, with the version, and takes the API's lengths", async () => {
    const s = showOrganisation({
      'POST /v1/commands/organisation.update': json(200, { ...organisation(), changes: [] }),
    });
    const { user } = s;
    await user.click(await screen.findByRole('button', { name: 'Edit' }));
    const dialog = await screen.findByRole('dialog', { name: 'Edit Acme AG' });
    expect(within(dialog).getByRole('textbox', { name: 'City' })).toHaveAttribute('maxlength', '200');
    expect(within(dialog).getByRole('textbox', { name: 'State or region' })).toHaveAttribute(
      'maxlength',
      '200',
    );
    const industry = within(dialog).getByRole('textbox', { name: 'Industry' });
    await user.clear(industry);
    await user.type(industry, 'Robotics');
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(await screen.findByText('Changes saved')).toBeInTheDocument();
    const [sent] = s.server.to('POST /v1/commands/organisation.update');
    expect(sent?.body).toEqual({ organisationId: ACME_ID, industry: 'Robotics' });
    expect(sent?.headers.get('If-Match')).toBe('"3"');
  });

  it('deletes the organisation after asking, with the version', async () => {
    const s = showOrganisation({
      'POST /v1/commands/organisation.delete': json(200, { ...organisation(), changes: [] }),
    });
    const { user } = s;
    await user.click(await screen.findByRole('button', { name: 'More actions' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Delete' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Delete Acme AG?' });
    await user.click(within(confirm).getByRole('button', { name: 'Delete' }));
    expect(await screen.findByText('Acme AG deleted')).toBeInTheDocument();
    const [sent] = s.server.to('POST /v1/commands/organisation.delete');
    expect(sent?.body).toEqual({ organisationId: ACME_ID });
    expect(sent?.headers.get('If-Match')).toBe('"3"');
  });

  it('restores a deleted organisation, read-only until then', async () => {
    const s = showOrganisation({
      [`GET /v1/organisations/${ACME_ID}`]: json(200, organisation({ deletedAt: '2026-12-10T10:00:00Z' })),
      'POST /v1/commands/organisation.restore': json(200, { ...organisation(), changes: [] }),
    });
    const { user } = s;
    expect(await screen.findByText('Deleted on Dec 10, 2026.')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Edit' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Add person' })).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Restore' }));
    expect(await screen.findByText('Acme AG restored')).toBeInTheDocument();
    expect(s.server.to('POST /v1/commands/organisation.restore')[0]?.body).toEqual({
      organisationId: ACME_ID,
    });
  });

  it('adds a person who works there and removes one, with the person as the person', async () => {
    const BEN = person({ id: 'p-ben', name: 'Ben Ott', organisations: [], relationships: [] });
    const s = showOrganisation({
      'GET /v1/people': json(200, { people: [BEN] }),
      'GET /v1/people/p-ben': json(200, BEN),
      'POST /v1/commands/person.link_organisation': json(200, { ...BEN, changes: [] }),
      'POST /v1/commands/person.unlink_organisation': json(200, { ...person(), changes: [] }),
    });
    const { user } = s;
    await user.click(await screen.findByRole('button', { name: 'Add person' }));
    const dialog = await screen.findByRole('dialog', { name: 'Add a person who works here' });
    await user.click(within(dialog).getByRole('button', { name: /^Person/ }));
    await user.type(await screen.findByRole('searchbox', { name: 'Find a person' }), 'ben');
    await user.click(await screen.findByRole('button', { name: 'Ben Ott' }));
    await user.type(within(dialog).getByRole('textbox', { name: 'Job title there' }), 'CTO');
    await user.click(within(dialog).getByRole('button', { name: 'Link' }));
    expect(await screen.findByText('Link added')).toBeInTheDocument();
    const [linked] = s.server.to('POST /v1/commands/person.link_organisation');
    expect(linked?.body).toEqual({ personId: 'p-ben', organisationId: ACME_ID, jobTitle: 'CTO' });
    // Ben was picked, not read on this page: there is no version of his to send.
    expect(linked?.headers.has('If-Match')).toBe(false);

    await user.click(screen.getByRole('button', { name: 'Actions for Anna Berg' }));
    expect(screen.queryByRole('menuitem', { name: 'Make main organization' })).not.toBeInTheDocument();
    await user.click(await screen.findByRole('menuitem', { name: 'Remove link' }));
    expect(await screen.findByText('Link to Anna Berg removed')).toBeInTheDocument();
    const [unlinked] = s.server.to('POST /v1/commands/person.unlink_organisation');
    expect(unlinked?.body).toEqual({ personId: ANNA_ID, organisationId: ACME_ID });
    // R-5.1.10 "each change sends the version read" and R-3.3.7 (link and unlink take the person's
    // version): the organisation's page reads each person's version with them and sends it.
    expect(unlinked?.headers.get('If-Match')).toBe('"4"');
  });

  it('says an organisation that does not exist', async () => {
    renderWith(
      <ToastProvider>
        <OrganisationDetail me={me()} id={ACME_ID} />
      </ToastProvider>,
      contactServer({ [`GET /v1/organisations/${ACME_ID}`]: problem(404, 'organisation_not_found') }).api,
    );
    expect(await screen.findByText('Organization not found')).toBeInTheDocument();
  });

  it('says a failed read', async () => {
    renderWith(
      <ToastProvider>
        <OrganisationDetail me={me()} id={ACME_ID} />
      </ToastProvider>,
      contactServer({ [`GET /v1/organisations/${ACME_ID}`]: problem(500, 'internal') }).api,
    );
    expect(await screen.findByRole('alert')).toHaveTextContent('Something went wrong');
  });
});

// Each dialog and menu action says the server's refusal as the screen's own words, and a dialog stays
// open with it (R-5.1.9).
describe('refusals', () => {
  const RELATIONSHIP_EXISTS = "They're already in this business line.";
  const OWNER = 'The owner must be a member who can work in this business line.';
  const LINE_ARCHIVED = 'This business line is archived. Restore it in the settings first.';
  const GONE = "This record no longer exists, or you can't see it. Reload the page.";
  const CONFLICT = 'Someone else changed this in the meantime. Reload the page and try again.';
  const LINK_DELETED = 'The person or organization was deleted in the meantime. Reload the page.';

  it.each([
    [409, 'relationship_exists', RELATIONSHIP_EXISTS],
    [422, 'owner_no_line_access', OWNER],
    [409, 'business_line_archived', LINE_ARCHIVED],
  ])('keeps "Add to line" open on %i %s', async (status, code, text) => {
    const { user } = show(
      contactServer({
        [ANNA_PATH]: json(200, person()),
        'POST /v1/commands/relationship.create': problem(status, code),
      }),
    );
    await user.click(await screen.findByRole('button', { name: 'Add to line' }));
    const dialog = await screen.findByRole('dialog', { name: 'Add to a business line' });
    await user.click(within(dialog).getByRole('button', { name: 'Add' }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent(text);
    expect(screen.getByRole('dialog', { name: 'Add to a business line' })).toBeInTheDocument();
  });

  it.each([
    [422, 'owner_no_line_access', OWNER],
    [409, 'version_conflict', CONFLICT],
  ])('keeps the relationship editor open on %i %s', async (status, code, text) => {
    const { user } = show(
      contactServer({
        [ANNA_PATH]: json(200, person()),
        'POST /v1/commands/relationship.update': problem(status, code),
      }),
    );
    await user.click(await screen.findByRole('button', { name: 'Actions for Consulting' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Edit' }));
    const name = 'Edit the relationship with Consulting';
    const dialog = await screen.findByRole('dialog', { name });
    await user.click(within(dialog).getByRole('combobox', { name: 'Status' }));
    await user.click(await screen.findByRole('option', { name: 'Do not contact' }));
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent(text);
    expect(screen.getByRole('dialog', { name })).toBeInTheDocument();
  });

  it('keeps asking about removing from a line when it is refused', async () => {
    const { user } = show(
      contactServer({
        [ANNA_PATH]: json(200, person()),
        'POST /v1/commands/relationship.delete': problem(404, 'relationship_not_found'),
      }),
    );
    await user.click(await screen.findByRole('button', { name: 'Actions for Consulting' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Remove from line' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Remove from Consulting?' });
    await user.click(within(confirm).getByRole('button', { name: 'Remove from line' }));
    expect(await within(confirm).findByRole('alert')).toHaveTextContent(GONE);
    expect(screen.getByRole('alertdialog', { name: 'Remove from Consulting?' })).toBeInTheDocument();
  });

  it('keeps "Link organization" open when the organisation was deleted meanwhile', async () => {
    const { user } = show(
      contactServer({
        [ANNA_PATH]: json(200, person()),
        'GET /v1/organisations': json(200, {
          organisations: [organisation({ id: 'org-2', name: 'Globex' })],
        }),
        'GET /v1/organisations/org-2': json(200, organisation({ id: 'org-2', name: 'Globex' })),
        'POST /v1/commands/person.link_organisation': problem(409, 'organisation_deleted'),
      }),
    );
    await user.click(await screen.findByRole('button', { name: 'Link organization' }));
    const dialog = await screen.findByRole('dialog', { name: 'Link to an organization' });
    await user.click(within(dialog).getByRole('button', { name: /^Organization/ }));
    await user.type(await screen.findByRole('searchbox', { name: 'Find an organization' }), 'glo');
    await user.click(await screen.findByRole('button', { name: 'Globex' }));
    await user.click(within(dialog).getByRole('button', { name: 'Link' }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent(LINK_DELETED);
    expect(screen.getByRole('dialog', { name: 'Link to an organization' })).toBeInTheDocument();
  });

  it('says a refused unlinking in the panel', async () => {
    const { user } = show(
      contactServer({
        [ANNA_PATH]: json(200, person()),
        'POST /v1/commands/person.unlink_organisation': problem(409, 'organisation_deleted'),
      }),
    );
    await user.click(await screen.findByRole('button', { name: 'Actions for Acme AG' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Remove link' }));
    expect(await within(panel('Organizations')).findByRole('alert')).toHaveTextContent(LINK_DELETED);
  });

  it('keeps asking about deleting a person when it is refused', async () => {
    const { user } = show(
      contactServer({
        [ANNA_PATH]: json(200, person()),
        'POST /v1/commands/person.delete': problem(409, 'version_conflict'),
      }),
    );
    await user.click(await screen.findByRole('button', { name: 'More actions' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Delete' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Delete Anna Berg?' });
    await user.click(within(confirm).getByRole('button', { name: 'Delete' }));
    expect(await within(confirm).findByRole('alert')).toHaveTextContent(CONFLICT);
    expect(screen.getByRole('alertdialog', { name: 'Delete Anna Berg?' })).toBeInTheDocument();
  });

  it('keeps asking about deleting an organisation when it is refused', async () => {
    const { user } = showOrganisation({
      'POST /v1/commands/organisation.delete': problem(404, 'organisation_not_found'),
    });
    await user.click(await screen.findByRole('button', { name: 'More actions' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Delete' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Delete Acme AG?' });
    await user.click(within(confirm).getByRole('button', { name: 'Delete' }));
    expect(await within(confirm).findByRole('alert')).toHaveTextContent(GONE);
  });

  it('says a person merged meanwhile cannot be restored', async () => {
    const { user } = show(
      contactServer({
        [ANNA_PATH]: json(200, person({ deletedAt: '2026-12-10T10:00:00Z' })),
        'POST /v1/commands/person.restore': problem(409, 'person_merged'),
      }),
    );
    await user.click(await screen.findByRole('button', { name: 'Restore' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      "This record was merged into another one and can't be restored.",
    );
  });
});

describe('relationships', () => {
  it('read tags from a comma-separated list', () => {
    expect(parseTags(' a, ,b ,, c ')).toEqual(['a', 'b', 'c']);
    expect(parseTags('')).toEqual([]);
  });

  it('send only what changed of a relationship', () => {
    const r = relationship();
    const same = {
      line: r.businessLineId,
      status: r.status,
      basis: r.contactBasis,
      ownerId: r.ownerId ?? null,
      tags: 'vip',
      custom: {},
    };
    expect(relationshipUpdateBody(r, same)).toBeNull();
    expect(relationshipUpdateBody(r, { ...same, ownerId: null, basis: 'consent', tags: '' })).toEqual({
      relationshipId: REL_ID,
      contactBasis: 'consent',
      ownerId: '00000000-0000-0000-0000-000000000000',
      tags: [],
    });
  });

  it('use the line of the relationship for its fields', async () => {
    const s = contactServer({ [ANNA_PATH]: json(200, person()) });
    show(s);
    await screen.findByRole('heading', { name: 'Consulting' });
    await waitFor(() => {
      expect(s.to('GET /v1/custom-fields').some((r) => r.query.get('businessLine') === LINE_A.id)).toBe(true);
    });
  });
});
