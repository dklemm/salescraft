// docs/SPEC.md R-3.3.8 and R-5.1.10: "Merge with…": the other record found by name, both side by side,
// the survivor chosen, a value chosen per field both have with different values, then one merge with
// both versions; the page of the record that stays opens.
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import fc from 'fast-check';

import { json, me, problem } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { ToastProvider } from '../../ui/overlay';
import { ACME_ID, ANNA_ID, BEN_ID, contactServer, organisation, person } from './fixtures';
import { conflicts, takenFromMerged, type MergeField } from './Merge';
import { PersonDetail } from './PersonDetail';
import { OrganisationDetail } from './OrganisationDetail';

const ANNA = person();
const DUPLICATE = person({
  id: BEN_ID,
  name: 'Anna Berg-Ott',
  title: undefined,
  emails: ['a.berg@acme.example'],
  country: 'DE',
  version: 2,
  relationships: [],
  custom: { tier: 'gold' },
});
const TIER = {
  id: 'cf-1',
  entityType: 'person' as const,
  key: 'tier',
  label: 'Tier',
  type: 'text' as const,
  options: [],
  position: 1,
  required: false,
  version: 1,
  createdAt: '2026-12-01T10:00:00Z',
};

function server() {
  return contactServer({
    [`GET /v1/people/${ANNA_ID}`]: json(200, ANNA),
    [`GET /v1/people/${BEN_ID}`]: json(200, DUPLICATE),
    'GET /v1/people': json(200, { people: [ANNA, DUPLICATE] }),
    'GET /v1/custom-fields': json(200, { customFields: [TIER] }),
    'POST /v1/commands/person.merge': json(200, { ...ANNA, changes: [], mergedId: BEN_ID }),
  });
}

async function openMerge(s = server()) {
  const user = userEvent.setup();
  renderWith(
    <ToastProvider>
      <PersonDetail me={me()} id={ANNA_ID} />
    </ToastProvider>,
    s.api,
    { path: `/people/${ANNA_ID}` },
  );
  await user.click(await screen.findByRole('button', { name: 'More actions' }));
  await user.click(await screen.findByRole('menuitem', { name: 'Merge with…' }));
  const dialog = await screen.findByRole('dialog', { name: 'Merge Anna Berg with…' });
  return { user, s, dialog };
}

async function pick(user: ReturnType<typeof userEvent.setup>, dialog: HTMLElement, name: string) {
  await user.click(within(dialog).getByRole('button', { name: /^The other person/ }));
  await user.type(await screen.findByRole('searchbox', { name: 'Find a person' }), 'anna');
  await user.click(await screen.findByRole('button', { name }));
}

describe('MergeDialog', () => {
  it('keeps this record by default, choosing per field, and sends both versions', async () => {
    const { user, s, dialog } = await openMerge();
    await pick(user, dialog, 'Anna Berg-Ott');
    // Side by side: each record with its addresses.
    expect(await within(dialog).findByRole('region', { name: 'Anna Berg-Ott' })).toHaveTextContent(
      'a.berg@acme.example',
    );
    expect(within(dialog).getByRole('region', { name: 'Anna Berg' })).toHaveTextContent('anna@acme.example');
    // Name and country differ; the title only one has, the tier only the other: no choice for those.
    const name = within(dialog).getByRole('radiogroup', { name: 'Name' });
    expect(within(name).getByRole('radio', { name: 'Anna Berg' })).toBeChecked();
    expect(within(dialog).getByRole('radiogroup', { name: 'Country' })).toBeInTheDocument();
    expect(within(dialog).queryByRole('radiogroup', { name: 'Job title' })).not.toBeInTheDocument();
    expect(within(dialog).queryByRole('radiogroup', { name: 'Tier' })).not.toBeInTheDocument();
    await user.click(
      within(within(dialog).getByRole('radiogroup', { name: 'Country' })).getByRole('radio', {
        name: 'Germany',
      }),
    );
    expect(
      within(dialog).getByText(/all move to Anna Berg\. Anna Berg-Ott is then deleted\./),
    ).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: 'Merge' }));
    expect(await screen.findByText('Merged into Anna Berg')).toBeInTheDocument();
    const [sent] = s.to('POST /v1/commands/person.merge');
    expect(sent?.body).toEqual({
      survivorId: ANNA_ID,
      mergedId: BEN_ID,
      mergedVersion: 2,
      fields: ['country'],
    });
    expect(sent?.headers.get('If-Match')).toBe('"7"');
    expect(window.location.pathname).toBe(`/people/${ANNA_ID}`);
  });

  it('keeps the other record when chosen, and opens its page', async () => {
    const { user, s, dialog } = await openMerge();
    await pick(user, dialog, 'Anna Berg-Ott');
    await user.click(await within(dialog).findByRole('radio', { name: 'Keep Anna Berg-Ott' }));
    // The values follow the survivor until chosen otherwise.
    const name = within(dialog).getByRole('radiogroup', { name: 'Name' });
    expect(within(name).getByRole('radio', { name: 'Anna Berg-Ott' })).toBeChecked();
    await user.click(within(name).getByRole('radio', { name: 'Anna Berg' }));
    await user.click(within(dialog).getByRole('button', { name: 'Merge' }));
    await waitFor(() => {
      expect(window.location.pathname).toBe(`/people/${BEN_ID}`);
    });
    const [sent] = s.to('POST /v1/commands/person.merge');
    expect(sent?.body).toEqual({ survivorId: BEN_ID, mergedId: ANNA_ID, mergedVersion: 7, fields: ['name'] });
    expect(sent?.headers.get('If-Match')).toBe('"2"');
  });

  it('refuses the record itself as the other one', async () => {
    const { user, dialog } = await openMerge();
    await pick(user, dialog, 'Anna Berg');
    expect(await within(dialog).findByRole('alert')).toHaveTextContent("this is the one you're on");
    expect(within(dialog).queryByRole('radiogroup', { name: 'Which one stays?' })).not.toBeInTheDocument();
  });

  it('says a refusal and stays open', async () => {
    const s = server();
    s.on('POST /v1/commands/person.merge', problem(403, 'business_line_forbidden'));
    const { user, dialog } = await openMerge(s);
    await pick(user, dialog, 'Anna Berg-Ott');
    await user.click(await within(dialog).findByRole('button', { name: 'Merge' }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent(
      "This touches a business line you can't work in.",
    );
  });

  it('merges organisations, their address as one field', async () => {
    const other = organisation({
      id: 'org-2',
      name: 'ACME',
      street: 'Hauptstrasse 9',
      version: 5,
      size: undefined,
    });
    const s = contactServer({
      [`GET /v1/organisations/${ACME_ID}`]: json(200, organisation()),
      'GET /v1/organisations/org-2': json(200, other),
      'GET /v1/organisations': json(200, { organisations: [other] }),
      'POST /v1/commands/organisation.merge': json(200, {
        ...organisation(),
        changes: [],
        mergedId: 'org-2',
      }),
    });
    const user = userEvent.setup();
    renderWith(
      <ToastProvider>
        <OrganisationDetail me={me()} id={ACME_ID} />
      </ToastProvider>,
      s.api,
    );
    await user.click(await screen.findByRole('button', { name: 'More actions' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Merge with…' }));
    const dialog = await screen.findByRole('dialog', { name: 'Merge Acme AG with…' });
    await user.click(within(dialog).getByRole('button', { name: /^The other organization/ }));
    await user.type(await screen.findByRole('searchbox', { name: 'Find an organization' }), 'acme');
    await user.click(await screen.findByRole('button', { name: 'ACME' }));
    const address = await within(dialog).findByRole('radiogroup', { name: 'Address' });
    await user.click(within(address).getByRole('radio', { name: 'Hauptstrasse 9, 8001, Zürich' }));
    expect(within(dialog).queryByRole('radiogroup', { name: 'Size' })).not.toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: 'Merge' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/organisation.merge')[0]?.body).toEqual({
        survivorId: ACME_ID,
        mergedId: 'org-2',
        mergedVersion: 5,
        fields: ['address'],
      });
    });
  });
});

describe('merge fields (property)', () => {
  const field = (key: string): MergeField => ({
    key,
    label: key,
    value: (c) => (c.custom as Record<string, unknown>)[key] ?? null,
    show: () => null,
  });
  const values = fc.dictionary(
    fc.constantFrom('a', 'b', 'c', 'd'),
    fc.option(fc.constantFrom('', 'x', 'y'), { nil: null }),
  );

  it('asks only about fields both have with different values', () => {
    fc.assert(
      fc.property(values, values, (x, y) => {
        const fields = ['a', 'b', 'c', 'd'].map(field);
        const asked = conflicts(fields, person({ custom: x }), person({ custom: y })).map((f) => f.key);
        for (const k of ['a', 'b', 'c', 'd']) {
          const both = (x[k] ?? '') !== '' && (y[k] ?? '') !== '';
          expect(asked.includes(k)).toBe(both && x[k] !== y[k]);
        }
      }),
    );
  });

  it('takes from the merged record exactly the fields chosen from the other side', () => {
    fc.assert(
      fc.property(
        fc.dictionary(fc.constantFrom('a', 'b', 'c'), fc.constantFrom('this' as const, 'other' as const)),
        fc.constantFrom('this' as const, 'other' as const),
        (choices, survivor) => {
          const fields = ['a', 'b', 'c'].map(field);
          const taken = takenFromMerged(fields, choices, survivor);
          for (const k of ['a', 'b', 'c']) {
            expect(taken.includes(k)).toBe((choices[k] ?? survivor) !== survivor);
          }
        },
      ),
    );
  });
});
