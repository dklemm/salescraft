// The shell's journeys (R-5.1.2, R-5.1.4, R-5.2.1; docs/proposals/design-system.md §3.3, §3.9): the
// theme chosen in the user menu holds across a reload and applies before the app runs (theme.js, from
// <head>); the language chosen there is the person's own setting and holds too; at phone width the
// sidebar is a drawer from the top bar, and inviting works there; Today's first-run checklist leads to
// Members; an unknown path says so and leads home.
import type { Page } from '@playwright/test';

import { env } from './env';
import { expect, newEmail, test } from './fixtures';
import { chooseLanguage, chooseTheme, emptyWorkspace, newName, toast } from './app';

/** The page's <html>: its data-theme (absent when the theme follows the system) and its lang. */
function root(page: Page) {
  return page.locator('html');
}

test('@cross the theme chosen in the user menu holds across a reload, set before the app runs', async ({
  owner,
}) => {
  await owner.emulateMedia({ colorScheme: 'light' });
  await chooseTheme(owner, 'Dark');
  await expect(root(owner)).toHaveAttribute('data-theme', 'dark');

  // Without the app's own code, /theme.js alone sets the stored theme from <head>: before first paint.
  // The route must have blocked the entry, and the page must have finished loading with #root empty, so
  // neither a renamed entry chunk nor a slow app lets the theme come from the app's own code.
  let blocked = 0;
  await owner.route('**/assets/index-*.js', (route) => {
    blocked += 1;
    return route.fulfill({ status: 200, contentType: 'text/javascript', body: '' });
  });
  await owner.reload();
  await owner.waitForLoadState('load');
  expect(blocked).toBeGreaterThan(0);
  await expect(owner.locator('#root')).toBeEmpty();
  await expect(root(owner)).toHaveAttribute('data-theme', 'dark');
  await owner.unrouteAll();

  await owner.reload();
  await expect(owner.getByRole('heading', { level: 1, name: /^Welcome/ })).toBeVisible();
  await expect(root(owner)).toHaveAttribute('data-theme', 'dark');

  // System follows the operating system: no theme pinned.
  await chooseTheme(owner, 'System');
  await expect(root(owner)).not.toHaveAttribute('data-theme', /./);
  await owner.reload();
  await expect(owner.getByRole('heading', { level: 1, name: /^Welcome/ })).toBeVisible();
  await expect(root(owner)).not.toHaveAttribute('data-theme', /./);
});

test('the language chosen in the user menu is the person’s own and holds across a reload', async ({
  signedIn,
}) => {
  // A member of the test's own: the language is their account's setting, and the owner's stays en-US.
  const { page, context } = await signedIn({ role: 'member', name: newName('Polyglot') });
  const nav = page.getByRole('navigation');

  await chooseLanguage(page, 'de-CH');
  await expect(root(page)).toHaveAttribute('lang', 'de-CH');
  await expect(nav.getByRole('link', { name: 'Mitglieder' })).toBeVisible();
  await page.reload();
  await expect(root(page)).toHaveAttribute('lang', 'de-CH');
  await expect(page.getByRole('heading', { level: 1, name: /^Willkommen/ })).toBeVisible();
  const me = (await (await context.request.get('/v1/auth/me')).json()) as { user: { locale: string } };
  expect(me.user.locale).toBe('de-CH');

  await chooseLanguage(page, 'en-US', { menu: 'Kontomenü', language: 'Sprache' });
  await expect(root(page)).toHaveAttribute('lang', 'en-US');
  await expect(nav.getByRole('link', { name: 'Members' })).toBeVisible();
  await page.reload();
  await expect(page.getByRole('heading', { level: 1, name: /^Welcome/ })).toBeVisible();
});

test('Today’s first-run checklist leads to the members page', async ({ owner }) => {
  // The checklist shows while the reader sees no pipeline, person or deal (R-5.1.15), which the other
  // tests add to the shared workspace: the reads that decide it are answered as a new workspace's.
  await emptyWorkspace(owner);
  await owner.goto('/');
  await expect(owner.getByRole('heading', { name: 'Getting started' })).toBeVisible();
  await owner.getByRole('link', { name: /^(Invite people|See members)$/ }).click();
  await expect(owner).toHaveURL(`${env.baseURL}/members`);
  await expect(owner.getByRole('heading', { level: 1, name: 'Members' })).toBeVisible();
});

test('an unknown path says the page is not found and leads home', async ({ owner }) => {
  await owner.goto('/no-such-page');
  await expect(owner.getByRole('heading', { name: 'Page not found' })).toBeVisible();
  await owner.getByRole('link', { name: 'Go to the home page' }).click();
  await expect(owner).toHaveURL(`${env.baseURL}/`);
  await expect(owner.getByRole('heading', { level: 1, name: /^Welcome/ })).toBeVisible();
});

test.describe('at phone width', () => {
  test.use({ viewport: { width: 390, height: 844 } });

  test('the sidebar is a drawer from the top bar; Members is reached and an invitation sent', async ({
    owner,
  }) => {
    const email = newEmail('phone');
    await expect(owner.getByRole('complementary', { name: 'Workspace' })).toBeHidden();
    await owner.getByRole('button', { name: 'Open the menu' }).click();
    // The drawer, a dialog named after the workspace, is the one dialog open.
    const drawer = owner.getByRole('dialog');
    await drawer.getByRole('link', { name: 'Members' }).click();
    await expect(drawer).toBeHidden();
    await expect(owner).toHaveURL(`${env.baseURL}/members`);

    await owner.getByRole('button', { name: 'Invite member' }).first().click();
    const dialog = owner.getByRole('dialog', { name: 'Invite someone' });
    await dialog.getByLabel('Email', { exact: true }).fill(email);
    await dialog.getByRole('button', { name: 'Send invitation' }).click();
    await expect(dialog).toBeHidden();
    await expect(toast(owner, `Invitation sent to ${email}.`)).toBeVisible();
  });
});
