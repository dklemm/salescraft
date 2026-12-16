// The prospect lists journey on the real stack (docs/proposals/inbound.md §5 "build a list and log a
// touch"; docs/SPEC.md R-3.11.1 to R-3.11.5, R-5.1.21): an empty line has no lists; a new list opens its
// page; a person and an organisation are added to it; a touch logged from the person's row moves them
// from To contact to Contacted and lands on their timeline as a done activity; the organisation is
// excluded with a reason through the bulk status change; a touch logged from the organisation's own page
// names no list. What the server kept is checked after each step; the pages and dialogs pass axe.
import { newLine, newName, toast } from './app';
import { newPerson } from './crm-core/crm';
import { expect, test } from './fixtures';

interface StoredActivity {
  type: string;
  subject: string;
  done: boolean;
  personId?: string;
  organisationId?: string;
}

interface StoredMember {
  name?: string;
  status: string;
  excludedReason?: string;
}

test('a list is built, a touch logged from it, and a member excluded @cross', async ({ owner, api, axe }) => {
  const line = await newLine(api, 'Outbound');
  const person = await newPerson(api, newName('Hedy'));
  const personName = person.name;
  const orgName = newName('Globex');
  const organisation = await api.command<{ id: string }>('organisation.create', { name: orgName });
  // Both came in on their own (contact basis inbound) in the line: an email touch to a cold contact of
  // an unverified country is refused by the outreach rules (docs/SPEC.md R-3.14), which this journey
  // is not about.
  for (const contact of [{ personId: person.id }, { organisationId: organisation.id }]) {
    await api.command('relationship.create', {
      businessLineId: line.id,
      contactBasis: 'inbound',
      status: 'prospect',
      ...contact,
    });
  }

  // No lists yet in the line; "New list" opens the list's page.
  await owner.goto(`/lists?line=${line.id}`);
  await expect(owner.getByRole('heading', { level: 1, name: 'Lists' })).toBeVisible();
  await expect(owner.getByRole('heading', { name: `No lists yet in ${line.name}` })).toBeVisible();
  await axe(owner);
  const listName = newName('Swiss banks');
  await owner.getByRole('button', { name: 'New list' }).first().click();
  const create = owner.getByRole('dialog', { name: 'New list' });
  await create.getByRole('textbox', { name: 'Name' }).fill(listName);
  await expect(create.getByRole('combobox', { name: 'Business line' })).toHaveText(line.name);
  await axe(owner);
  await create.getByRole('button', { name: 'Create list' }).click();
  await expect(toast(owner, `${listName} created`)).toBeVisible();
  await expect(owner.getByRole('heading', { level: 1, name: listName })).toBeVisible();
  const listId = owner.url().split('/lists/')[1] ?? '';
  expect(listId).toMatch(/^[0-9a-f-]{36}$/);
  const membersOf = async () =>
    (await api.get<{ members: StoredMember[] }>(`/v1/prospect-lists/${listId}/members`)).members.map((m) => [
      m.name,
      m.status,
      m.excludedReason,
    ]);
  // The done activities linked to a person or an organisation, as the server kept them (R-3.11.4).
  const doneOf = async (link: 'person' | 'organisation', id: string) =>
    (await api.get<{ activities: StoredActivity[] }>(`/v1/activities?${link}=${id}&due=done`)).activities.map(
      (a) => [a.type, a.subject, a.done, a.personId ?? a.organisationId],
    );

  // Add the person and the organisation, found by name.
  await owner.getByRole('button', { name: 'Add members' }).click();
  const add = owner.getByRole('dialog', { name: `Add to ${listName}` });
  await add.getByRole('button', { name: /^Person/ }).click();
  await owner.getByRole('searchbox', { name: 'Find a person' }).fill(personName);
  await owner.getByRole('button', { name: personName, exact: true }).click();
  await add.getByRole('button', { name: /^Organization/ }).click();
  await owner.getByRole('searchbox', { name: 'Find an organization' }).fill(orgName);
  await owner.getByRole('button', { name: orgName, exact: true }).click();
  await expect(add.getByRole('list', { name: 'Chosen to add' }).getByRole('listitem')).toHaveCount(2);
  await axe(owner);
  await add.getByRole('button', { name: 'Add 2 members' }).click();
  await expect(toast(owner, '2 members added')).toBeVisible();
  await expect.poll(membersOf).toEqual([
    [personName, 'to_contact', undefined],
    [orgName, 'to_contact', undefined],
  ]);
  await expect(owner.getByRole('tab', { name: 'To contact 2' })).toBeVisible();

  // Log a touch from the person's row: they become Contacted.
  const subject = `Sent the proposal ${newName('ref')}`;
  await owner.getByRole('button', { name: `Actions for ${personName}` }).click();
  await owner.getByRole('menuitem', { name: 'Log touch' }).click();
  const touch = owner.getByRole('dialog', { name: `Log a touch with ${personName}` });
  await expect(touch.getByRole('combobox', { name: 'Channel' })).toHaveText('Email');
  await touch.getByRole('textbox', { name: 'What was said or sent' }).fill(`${subject}\nPricing attached.`);
  await axe(owner);
  await touch.getByRole('button', { name: 'Log touch' }).click();
  await expect(
    toast(owner, `Touch with ${personName} logged. They're now Contacted on the list.`),
  ).toBeVisible();
  await expect.poll(membersOf).toEqual([
    [personName, 'contacted', undefined],
    [orgName, 'to_contact', undefined],
  ]);
  await expect(owner.getByRole('tab', { name: 'Contacted 1' })).toBeVisible();
  await expect(owner.getByRole('row').filter({ hasText: personName })).toContainText('Contacted');
  // Kept as one done email activity of the person's, its subject the summary's first line.
  await expect.poll(() => doneOf('person', person.id)).toEqual([['email', subject, true, person.id]]);

  // Exclude the organisation through the bulk status change, with a reason.
  await owner.getByRole('checkbox', { name: `Select ${orgName}` }).check();
  await owner
    .getByRole('group', { name: 'Selected members' })
    .getByRole('button', { name: 'Change status' })
    .click();
  const bulk = owner.getByRole('dialog', { name: 'Change the status of 1 member' });
  await bulk.getByRole('combobox', { name: 'New status' }).click();
  await owner.getByRole('option', { name: 'Excluded' }).click();
  await bulk.getByRole('textbox', { name: 'Why are they excluded?' }).fill('Existing customer of a partner');
  await bulk.getByRole('button', { name: 'Change status' }).click();
  await expect(toast(owner, '1 member now has the status Excluded.')).toBeVisible();
  await expect.poll(membersOf).toEqual([
    [personName, 'contacted', undefined],
    [orgName, 'excluded', 'Existing customer of a partner'],
  ]);

  // The lists page counts them by status.
  await owner.goto(`/lists?line=${line.id}`);
  const row = owner.getByRole('row').filter({ hasText: listName });
  await expect(row).toContainText('Contacted1');
  await expect(row).toContainText('Excluded1');
  await expect(row).toContainText('Total2');
  await axe(owner);

  // The touch is on the person's timeline as a done activity.
  await owner.goto(`/people/${person.id}`);
  await expect(owner.getByRole('heading', { level: 1, name: personName })).toBeVisible();
  await expect(owner.getByText(subject).first()).toBeVisible();

  // From the organisation's page, a touch in the line with no list.
  await owner.goto(`/organisations/${organisation.id}`);
  await expect(owner.getByRole('heading', { level: 1, name: orgName })).toBeVisible();
  await owner.getByRole('button', { name: 'Log touch' }).click();
  const fromPage = owner.getByRole('dialog', { name: `Log a touch with ${orgName}` });
  await fromPage.getByRole('combobox', { name: 'Business line' }).click();
  await owner.getByRole('option', { name: line.name, exact: true }).click();
  await fromPage.getByRole('combobox', { name: 'Channel' }).click();
  await owner.getByRole('option', { name: 'Phone' }).click();
  await fromPage.getByRole('textbox', { name: 'What was said or sent' }).fill('Called the front desk');
  await fromPage.getByRole('button', { name: 'Log touch' }).click();
  await expect(toast(owner, `Touch with ${orgName} logged`)).toBeVisible();
  await expect(owner.getByText('Called the front desk').first()).toBeVisible();
  // Kept as one done call of the organisation's; the list it is on is left as it was.
  await expect
    .poll(() => doneOf('organisation', organisation.id))
    .toEqual([['call', 'Called the front desk', true, organisation.id]]);
  await expect.poll(membersOf).toEqual([
    [personName, 'contacted', undefined],
    [orgName, 'excluded', 'Existing customer of a partner'],
  ]);
});
