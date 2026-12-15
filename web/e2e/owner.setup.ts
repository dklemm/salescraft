// The setup project (playwright.config.ts): the workspace's owner sets the first password through the
// link `crmd admin create-workspace` printed (R-4.5.17) and lands on Today, signed in. Every other
// project depends on it: the owner fixture and the API fixture sign in with that password.
import { env } from './env';
import { expect, test } from './fixtures';

test('the owner sets the first password from the link and lands on Today', async ({ page }) => {
  await page.goto(env.ownerLink);
  await expect(page.getByRole('heading', { name: 'Set your password' })).toBeVisible();
  await page.getByLabel('New password', { exact: true }).fill(env.ownerPassword);
  await page.getByRole('button', { name: 'Save password' }).click();
  await expect(page).toHaveURL(`${env.baseURL}/`);
  await expect(page.getByRole('heading', { level: 1, name: /^Welcome/ })).toBeVisible();
});
