// The auth journeys beyond the first sign-in (R-4.5.6, R-4.5.15, R-4.5.17; docs/proposals/design-system.md
// §3.9): a forgotten password reset through the emailed link, and the pages before sign-in refusing a
// link that is incomplete. Setting the first password is the setup project (owner.setup.ts); signing
// in, a wrong password and signing out are signin.spec.ts. The person who forgets is a member of the
// test's own: resetting a password ends that person's other sessions, so never the owner's.
import { env } from './env';
import { expect, test } from './fixtures';
import { newName, openUserMenu } from './app';

test('@cross a forgotten password is reset through the emailed link, and the new one signs in', async ({
  page,
  signedIn,
  mailpit,
}) => {
  const member = await signedIn({ role: 'member', name: newName('Forgetful') });
  const password = `${member.password}-new`;

  await page.goto('/login');
  await page.getByRole('link', { name: 'Forgot your password?' }).click();
  await expect(page.getByRole('heading', { name: 'Reset your password' })).toBeVisible();
  await page.getByLabel('Email', { exact: true }).fill(member.email);
  await page.getByRole('button', { name: 'Send link' }).click();
  await expect(page.getByRole('status')).toContainText(`If ${member.email} has an account here`);

  await page.goto(await mailpit.nextLink(member.email, '/reset-password'));
  await expect(page.getByRole('heading', { name: 'Choose a new password' })).toBeVisible();
  await page.getByLabel('New password', { exact: true }).fill(password);
  await page.getByRole('button', { name: 'Save password' }).click();
  // The reset signs the person in.
  await expect(page).toHaveURL(`${env.baseURL}/`);
  await expect(page.getByRole('heading', { level: 1, name: /^Welcome/ })).toBeVisible();

  await openUserMenu(page);
  await page.getByRole('menuitem', { name: 'Sign out' }).click();
  await expect(page).toHaveURL(`${env.baseURL}/login`);
  await page.getByLabel('Email', { exact: true }).fill(member.email);
  await page.getByLabel('Password', { exact: true }).fill(password);
  await page.getByRole('button', { name: 'Sign in', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1, name: /^Welcome/ })).toBeVisible();

  // The old password no longer signs in.
  const old = await page.request.post('/v1/auth/login', {
    data: { email: member.email, password: member.password },
  });
  expect(old.status()).toBe(401);
});

test('a used reset link is refused, with a way to ask for a new one', async ({ page, signedIn, mailpit }) => {
  const member = await signedIn({ role: 'member', name: newName('Twice') });
  await page.goto('/forgot-password');
  await page.getByLabel('Email', { exact: true }).fill(member.email);
  await page.getByRole('button', { name: 'Send link' }).click();
  const link = await mailpit.nextLink(member.email, '/reset-password');

  await page.goto(link);
  await page.getByLabel('New password', { exact: true }).fill(`${member.password}-1`);
  await page.getByRole('button', { name: 'Save password' }).click();
  await expect(page).toHaveURL(`${env.baseURL}/`);

  await page.goto(link);
  await page.getByLabel('New password', { exact: true }).fill(`${member.password}-2`);
  await page.getByRole('button', { name: 'Save password' }).click();
  await expect(page.getByRole('alert')).toContainText('This link no longer works.');
  await page.getByRole('link', { name: 'Request a new link' }).click();
  await expect(page).toHaveURL(`${env.baseURL}/forgot-password`);
});

for (const path of ['/reset-password', '/set-password', '/accept-invite']) {
  test(`${path} without its token says the link is incomplete`, async ({ page }) => {
    await page.goto(path);
    await expect(page.getByText('This link is incomplete. Open it again from the email.')).toBeVisible();
  });
}
