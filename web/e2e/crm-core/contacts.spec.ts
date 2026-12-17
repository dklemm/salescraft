// The people and organisations journeys on the real stack (docs/proposals/crm-core.md §5; docs/SPEC.md
// R-5.1.10, R-5.1.11): add a person and an organisation, each hitting the duplicate hint when its email
// or domain is already in the CRM; plan an activity on a person, complete it and schedule the next in
// one go.
import { randomUUID } from 'node:crypto';

import { newName, toast } from '../app';
import { expect, test } from '../fixtures';
import { box, centre, day } from './crm';

test('a person is added, and a second one with the same email is pointed at them', async ({ owner }) => {
  const name = newName('Ada');
  const email = `ada-${randomUUID().slice(0, 8)}@e2e.example.com`;
  await owner.goto('/people');
  await owner.getByRole('button', { name: 'New person' }).first().click();
  let dialog = owner.getByRole('dialog', { name: 'New person' });
  await dialog.getByLabel('Name', { exact: true }).fill(name);
  await dialog.getByLabel('Email 1', { exact: true }).fill(email);
  await dialog.getByRole('button', { name: 'Create person' }).click();
  await expect(toast(owner, `${name} added`)).toBeVisible();
  await expect(owner.getByRole('heading', { level: 1, name })).toBeVisible();
  const page = owner.url();

  await owner.goto('/people');
  await owner.getByRole('button', { name: 'New person' }).first().click();
  dialog = owner.getByRole('dialog', { name: 'New person' });
  await dialog.getByLabel('Name', { exact: true }).fill(newName('Ada again'));
  await dialog.getByLabel('Email 1', { exact: true }).fill(email.toUpperCase());
  const hint = dialog.getByRole('status').filter({ hasText: 'Already in the CRM:' });
  await expect(hint).toBeVisible();
  await hint.getByRole('link', { name }).click();
  await expect(owner).toHaveURL(page);
});

test('an organisation is added, and a second one with the same domain is pointed at it', async ({
  owner,
}) => {
  const name = newName('Initech');
  const domain = `initech-${randomUUID().slice(0, 8)}.example`;
  await owner.goto('/organisations');
  await owner.getByRole('button', { name: 'New organization' }).first().click();
  let dialog = owner.getByRole('dialog', { name: 'New organization' });
  await dialog.getByLabel('Name', { exact: true }).fill(name);
  await dialog.getByLabel('Domain 1', { exact: true }).fill(domain);
  await dialog.getByRole('button', { name: 'Create organization' }).click();
  await expect(toast(owner, `${name} added`)).toBeVisible();
  await expect(owner.getByRole('heading', { level: 1, name })).toBeVisible();

  await owner.goto('/organisations');
  await owner.getByRole('button', { name: 'New organization' }).first().click();
  dialog = owner.getByRole('dialog', { name: 'New organization' });
  await dialog.getByLabel('Name', { exact: true }).fill(newName('Initech again'));
  await dialog.getByLabel('Domain 1', { exact: true }).fill(domain.toUpperCase());
  const hint = dialog.getByRole('status').filter({ hasText: 'Already in the CRM:' });
  await expect(hint.getByRole('link', { name })).toBeVisible();
});

test('an activity is completed and the next one scheduled in one go', async ({ owner, api }) => {
  const name = newName('Grace');
  const created = await api.command<{ id: string }>('person.create', { name });
  await owner.goto(`/people/${created.id}`);
  await expect(owner.getByRole('heading', { level: 1, name })).toBeVisible();

  // Planned from the composer.
  const composer = owner.getByRole('region', { name: 'Add to the timeline' });
  await composer.getByRole('tab', { name: 'Activity' }).click();
  await composer.getByLabel('Subject', { exact: true }).fill('Call about the offer');
  await composer.getByLabel('Due date', { exact: true }).fill(day(1));
  await composer.getByRole('button', { name: 'Add activity' }).click();
  await expect(toast(owner, 'Activity added')).toBeVisible();

  // Ticked: "Schedule the next one?", with its type kept.
  await owner.getByRole('checkbox', { name: 'Mark “Call about the offer” as done' }).click();
  const next = owner.getByRole('dialog', { name: 'Schedule the next one?' });
  await next.getByLabel('Subject', { exact: true }).fill('Send the contract');
  await next.getByLabel('Due date', { exact: true }).fill(day(3));
  await next.getByRole('button', { name: 'Complete and schedule' }).click();
  await expect(toast(owner, 'Activity completed and next one scheduled')).toBeVisible();
  await expect(owner.getByRole('checkbox', { name: 'Mark “Send the contract” as done' })).toBeVisible();
  await expect(
    owner.getByRole('checkbox', { name: 'Mark “Call about the offer” as not done' }),
  ).toBeChecked();
});

// The design system's filter bar (docs/SPEC.md, the design system's form field: "a button or checkbox
// without a label sits on the controls' row"). The people list's bar is the one with a checkbox beside
// labelled fields; its label follows its box, which the bar's rule relies on.
test('the people list’s filters line up: labels with labels, the checkbox on the controls’ row', async ({
  owner,
}) => {
  // Wide enough that the whole bar is one row.
  await owner.setViewportSize({ width: 1800, height: 900 });
  await owner.goto('/people');
  const bar = owner.getByRole('search', { name: 'Filters' });
  const labels = await Promise.all(
    ['Search by name or email', 'Business line', 'Status', 'Owner', 'Country'].map((name) =>
      box(bar.getByText(name, { exact: true })),
    ),
  );
  const top = labels.map((one) => one.y);
  expect(Math.max(...top) - Math.min(...top)).toBeLessThanOrEqual(1);
  const [checkbox, line] = await Promise.all([
    centre(bar.getByRole('checkbox', { name: 'Show deleted' })),
    centre(bar.getByRole('combobox', { name: 'Business line' })),
  ]);
  expect(Math.abs(checkbox.y - line.y)).toBeLessThanOrEqual(2);
});
