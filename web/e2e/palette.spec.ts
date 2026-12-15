// The command palette and the shortcuts (R-5.1.5; docs/proposals/design-system.md §3.2, §3.9), by
// keyboard only: ⌘K / Ctrl+K opens the palette with its search field focused, typing narrows it, Enter
// runs the first match and the focus goes back where it was; Esc closes it; `g` then a letter goes to
// a page; `?` lists the shortcuts; the palette switches the theme as the user menu does.
import { env } from './env';
import { expect, test } from './fixtures';
import { openPalette } from './app';

test('@cross the palette opens with its chord, and typing then Enter goes to the page', async ({ owner }) => {
  await expect(owner.getByRole('heading', { level: 1, name: /^Welcome/ })).toBeVisible();
  const field = await openPalette(owner);
  await field.pressSequentially('members');
  await expect(owner.getByRole('option', { name: /^Go to Members/ })).toHaveAttribute(
    'aria-selected',
    'true',
  );
  await owner.keyboard.press('Enter');
  await expect(owner.getByRole('dialog')).toBeHidden();
  await expect(owner).toHaveURL(`${env.baseURL}/members`);
  await expect(owner.getByRole('heading', { level: 1, name: 'Members' })).toBeVisible();

  // Esc closes it without running anything.
  await openPalette(owner);
  await owner.keyboard.press('Escape');
  await expect(owner.getByRole('dialog')).toBeHidden();
  await expect(owner).toHaveURL(`${env.baseURL}/members`);
});

test('@cross the palette switches the theme', async ({ owner }) => {
  await expect(owner.getByRole('heading', { level: 1, name: /^Welcome/ })).toBeVisible();
  const field = await openPalette(owner);
  await field.pressSequentially('dark theme');
  await owner.keyboard.press('Enter');
  await expect(owner.locator('html')).toHaveAttribute('data-theme', 'dark');
});

test('g then a letter goes to a page, and ? lists the shortcuts', async ({ owner }) => {
  await expect(owner.getByRole('heading', { level: 1, name: /^Welcome/ })).toBeVisible();
  await owner.keyboard.press('g');
  await owner.keyboard.press('m');
  await expect(owner).toHaveURL(`${env.baseURL}/members`);
  await expect(owner.getByRole('heading', { level: 1, name: 'Members' })).toBeVisible();
  await owner.keyboard.press('g');
  await owner.keyboard.press('h');
  await expect(owner).toHaveURL(`${env.baseURL}/`);

  await owner.keyboard.press('?');
  const list = owner.getByRole('dialog', { name: 'Keyboard shortcuts' });
  await expect(list).toBeVisible();
  await expect(list).toContainText('Go to Members');
  await expect(list).toContainText('Go to Today');
  await owner.keyboard.press('Escape');
  await expect(list).toBeHidden();
});

test('shortcuts do not fire while typing in a field', async ({ owner }) => {
  await owner.goto('/members');
  await owner.getByRole('button', { name: 'Invite member' }).first().click();
  const email = owner.getByRole('dialog', { name: 'Invite someone' }).getByLabel('Email', { exact: true });
  await email.pressSequentially('gm?');
  await expect(email).toHaveValue('gm?');
  await expect(owner).toHaveURL(`${env.baseURL}/members`);
  await expect(owner.getByRole('dialog', { name: 'Keyboard shortcuts' })).toHaveCount(0);
});
