// Today, search and quick add on the real stack (docs/proposals/crm-core.md §5; docs/SPEC.md R-5.1.15,
// R-5.1.16): Today lists the reader's overdue activities and checks one off in place; the palette finds
// a person by a misspelt name and opens them; `c` then `p` opens "New person" from anywhere; a member
// restricted to one line finds and is offered nothing of another.
import { randomUUID } from 'node:crypto';

import { newName, openPalette, switcherChoices, toast } from '../app';
import { env } from '../env';
import { expect, test } from '../fixtures';
import { day, lineWithPipeline, newDeal, newPerson } from './crm';

test('Today shows the overdue activities, and checks one off in place', async ({ owner, api }) => {
  const anna = await newPerson(api);
  const subject = newName('Chase the signature');
  await api.command('activity.create', { type: 'call', subject, dueDate: day(-2), personId: anna.id });
  await owner.goto('/');
  await expect(owner.getByRole('heading', { level: 1, name: /^Welcome/ })).toBeVisible();
  const overdue = owner.getByRole('region', { name: /^Overdue/ });
  await expect(overdue.getByRole('link', { name: subject })).toHaveAttribute('href', `/people/${anna.id}`);

  await overdue.getByRole('checkbox', { name: `Mark “${subject}” as done` }).click();
  await owner
    .getByRole('dialog', { name: 'Schedule the next one?' })
    .getByRole('button', { name: 'Just complete' })
    .click();
  await expect(toast(owner, 'Activity completed')).toBeVisible();
  await expect(overdue.getByRole('link', { name: subject })).toHaveCount(0);
});

test('@cross the palette finds a person by a misspelt name, and opens them', async ({ owner, api }) => {
  // A surname no other test uses, found though typed with a letter missing.
  const tag = randomUUID().slice(0, 4);
  const person = await newPerson(api, `Bartholomew Featherstonehaugh ${tag}`);
  await expect(owner.getByRole('heading', { level: 1, name: /^Welcome/ })).toBeVisible();
  const field = await openPalette(owner);
  await field.pressSequentially('Featherstonhaugh');
  const found = owner
    .getByRole('dialog', { name: 'Search or jump to' })
    .getByRole('group', { name: 'People' })
    .getByRole('option', { name: person.name });
  await expect(found).toBeVisible();
  await found.click();
  await expect(owner).toHaveURL(`${env.baseURL}/people/${person.id}`);
  await expect(owner.getByRole('heading', { level: 1, name: person.name })).toBeVisible();
});

test('c then p opens "New person" from anywhere', async ({ owner }) => {
  await owner.goto('/members');
  await expect(owner.getByRole('heading', { level: 1, name: 'Members' })).toBeVisible();
  await owner.keyboard.press('c');
  await owner.keyboard.press('p');
  await expect(owner.getByRole('dialog', { name: 'New person' })).toBeVisible();
  await owner.keyboard.press('Escape');
  await expect(owner.getByRole('dialog')).toBeHidden();
});

test('a member restricted to one line sees only that line', async ({ api, signedIn }) => {
  const mine = await lineWithPipeline(api, 'Mine');
  const theirs = await lineWithPipeline(api, 'Theirs');
  const tag = randomUUID().slice(0, 8);
  const shown = await newDeal(api, mine.pipeline, `Visible ${tag}`);
  const hidden = await newDeal(api, theirs.pipeline, `Hidden ${tag}`);
  const member = await signedIn({ role: 'member', lines: [mine.line.id] });
  const { page } = member;

  expect(await switcherChoices(page)).toEqual(['All lines', mine.line.name]);

  const field = await openPalette(page);
  await field.pressSequentially(tag);
  const deals = page.getByRole('dialog', { name: 'Search or jump to' }).getByRole('group', { name: 'Deals' });
  await expect(deals.getByRole('option', { name: shown.title })).toBeVisible();
  await expect(deals.getByRole('option', { name: hidden.title })).toHaveCount(0);
  await page.keyboard.press('Escape');

  // Their board offers only their line's pipeline.
  await page.goto('/deals');
  await expect(page.getByRole('region', { name: `Board of ${mine.pipeline.name}` })).toBeVisible();
  await page.getByRole('combobox', { name: 'Pipeline' }).click();
  await expect(page.getByRole('option', { name: new RegExp(theirs.pipeline.name) })).toHaveCount(0);
  await expect(page.getByRole('option', { name: new RegExp(mine.pipeline.name) })).toBeVisible();
});
