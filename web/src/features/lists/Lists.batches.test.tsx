// docs/SPEC.md R-5.1.21 (decision 2026-12-16): over many members the page sends one command per batch
// of 500, one after another, and a refusal stops the rest and is said in the dialog. "Add members" takes
// at most one batch. The batch is 2 here, so a few rows stand for 501.
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { json, problem, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { ToastProvider } from '../../ui/overlay';
import { person } from '../contacts/fixtures';
import { ACME_MEMBER, ANNA_MEMBER, BEN_MEMBER, LIST_ID, listServer } from './fixtures';
import { ListPage } from './ListPage';

vi.mock('./api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('./api')>();
  return {
    ...actual,
    BATCH: 2,
    batches: (ids: readonly string[], size = 2) => actual.batches(ids, size),
  };
});

function page(s: FakeServer) {
  const user = userEvent.setup({ delay: null });
  renderWith(
    <ToastProvider>
      <ListPage id={LIST_ID} />
    </ToastProvider>,
    s.api,
    { path: `/lists/${LIST_ID}` },
  );
  return user;
}

const removals = (s: FakeServer) =>
  s
    .to('POST /v1/commands/prospect_list.remove_members')
    .map((r) => (r.body as { memberIds: string[] }).memberIds);

describe('a removal over more members than one command takes', () => {
  it('retries only the members still on the list after a later batch was refused', async () => {
    // Regression (review web-inbound#1): the retry sent the members the first batch had removed.
    let calls = 0;
    const s = listServer({
      'POST /v1/commands/prospect_list.remove_members': () => {
        calls += 1;
        return calls === 2 ? problem(409, 'version_conflict') : json(200, { removed: [] });
      },
    });
    const user = page(s);
    await screen.findByRole('link', { name: 'Anna Berg' });
    await user.click(screen.getByRole('checkbox', { name: 'Select all rows' }));
    await user.click(
      within(screen.getByRole('group', { name: 'Selected members' })).getByRole('button', {
        name: 'Remove from list',
      }),
    );
    const confirm = await screen.findByRole('alertdialog', { name: /^Remove 3 members/ });
    await user.click(within(confirm).getByRole('button', { name: 'Remove from list' }));
    expect(
      await within(confirm).findByText(
        'Someone else changed this list just now. Reload the page and try again.',
      ),
    ).toBeInTheDocument();
    expect(removals(s)).toEqual([[ANNA_MEMBER, BEN_MEMBER], [ACME_MEMBER]]);

    // What is left is the one member the refused batch named.
    const retry = await screen.findByRole('alertdialog', { name: /^Remove 1 member/ });
    await user.click(within(retry).getByRole('button', { name: 'Remove from list' }));
    expect(await screen.findByText('3 members removed')).toBeInTheDocument();
    expect(removals(s)).toEqual([[ANNA_MEMBER, BEN_MEMBER], [ACME_MEMBER], [ACME_MEMBER]]);
  });
});

describe('adding more members than one command takes', () => {
  it('says the limit and sends nothing', async () => {
    const people = ['Cara Diaz', 'Dan Eng', 'Eva Fox'].map((name, i) =>
      person({ id: `p-${String(i)}`, name }),
    );
    const s = listServer({
      'GET /v1/people': json(200, { people }),
      ...Object.fromEntries(people.map((p) => [`GET /v1/people/${p.id}`, json(200, p)])),
    });
    const user = page(s);
    await screen.findByRole('link', { name: 'Anna Berg' });
    await user.click(screen.getByRole('button', { name: 'Add members' }));
    const dialog = await screen.findByRole('dialog', { name: 'Add to DACH manufacturers' });
    for (const p of people) {
      await user.click(within(dialog).getByRole('button', { name: /^Person/ }));
      await user.type(await screen.findByRole('searchbox', { name: 'Find a person' }), 'a');
      await user.click(await screen.findByRole('button', { name: p.name }));
      await within(within(dialog).getByRole('list', { name: 'Chosen to add' })).findByText(p.name);
    }
    expect(within(dialog).getByRole('alert')).toHaveTextContent('You can add up to 2 at a time.');
    await user.click(within(dialog).getByRole('button', { name: 'Add 3 members' }));
    expect(s.to('POST /v1/commands/prospect_list.add_members')).toHaveLength(0);
  });
});
