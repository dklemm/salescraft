// The first sign-in journey (R-4.5.6; docs/proposals/design-system.md §3.9): the owner, whose password
// the setup project set, signs in from a signed-out start, reaches Today, signs out and is signed out;
// a wrong password is refused with its reason. design-system/12 adds the rest of the auth journeys.
import { env } from './env';
import { expect, test } from './fixtures';

test('@cross the owner signs in, reaches Today and signs out', async ({ page }) => {
  await page.goto('/');
  await expect(page).toHaveURL(`${env.baseURL}/login`);
  await page.getByLabel('Email', { exact: true }).fill(env.ownerEmail);
  await page.getByLabel('Password', { exact: true }).fill(env.ownerPassword);
  await page.getByRole('button', { name: 'Sign in', exact: true }).click();

  await expect(page).toHaveURL(`${env.baseURL}/`);
  await expect(page.getByRole('heading', { level: 1, name: /^Welcome/ })).toBeVisible();

  await page.getByRole('button', { name: 'Account menu' }).click();
  await page.getByRole('menuitem', { name: 'Sign out' }).click();
  await expect(page).toHaveURL(`${env.baseURL}/login`);

  // The session is gone, not only the page: Today sends the browser back to sign-in.
  await page.goto('/');
  await expect(page).toHaveURL(`${env.baseURL}/login`);
  await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible();
});

test('a wrong password is refused with its reason, and nobody is signed in', async ({ page }) => {
  await page.goto('/login');
  await page.getByLabel('Email', { exact: true }).fill(env.ownerEmail);
  await page.getByLabel('Password', { exact: true }).fill(`${env.ownerPassword}-wrong`);
  await page.getByRole('button', { name: 'Sign in', exact: true }).click();

  await expect(page.getByRole('alert')).toHaveText('The email or password is incorrect.');
  await expect(page).toHaveURL(`${env.baseURL}/login`);
  const me = await page.request.get('/v1/auth/me');
  expect(me.status()).toBe(401);
});
