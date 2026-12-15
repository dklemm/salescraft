// The capture token journey on the real stack (docs/proposals/inbound.md §5 "create a capture token and
// capture a lead with it"; docs/SPEC.md R-3.9.1 to R-3.9.3, R-5.1.19): the owner creates a token in
// Settings › Integrations, which shows it once in a copy field with a ready curl example; the test calls
// capture.submit with the token from that field, as another app's backend would (no cookie, no CSRF
// token), and the lead it captured is in the line's inbox; the list shows the token as used; once revoked
// in the settings, the token is refused. The page and the shown-once dialog pass axe (WCAG 2.2 AA).
import type { APIRequestContext } from '@playwright/test';

import { newLine, newName, toast } from './app';
import { env } from './env';
import { expect, test } from './fixtures';

/** capture.submit with a bearer token, as a form's backend sends it: no session, its own request context. */
async function capture(request: APIRequestContext, token: string, body: object) {
  return request.post('/v1/commands/capture.submit', {
    data: body,
    headers: { Authorization: `Bearer ${token}`, 'Idempotency-Key': newName('form') },
  });
}

test('a capture token is created, captures a lead into its line, and stops working once revoked', async ({
  owner,
  api,
  playwright,
  axe,
}) => {
  const line = await newLine(api, 'Capture');
  const tokenName = newName('Signup form');

  // Settings › Integrations: a new token for the line.
  await owner.goto('/settings/integrations');
  await expect(owner.getByRole('link', { name: 'Integrations' })).toHaveAttribute('aria-current', 'page');
  await owner.getByRole('button', { name: 'New capture token' }).first().click();
  const dialog = owner.getByRole('dialog', { name: 'New capture token' });
  await dialog.getByRole('textbox', { name: 'Name' }).fill(tokenName);
  await dialog.getByRole('combobox', { name: 'Business line' }).click();
  await owner.getByRole('option', { name: line.name, exact: true }).click();
  await dialog.getByRole('button', { name: 'Create token' }).click();

  // Shown once: the token in its copy field, and the curl example with it.
  const shown = owner.getByRole('dialog', { name: `${tokenName} is ready` });
  await expect(shown.getByText('This is the only time the token is shown.', { exact: false })).toBeVisible();
  const token = await shown.getByRole('textbox', { name: 'Token' }).inputValue();
  expect(token).toMatch(/^crmc_[A-Za-z0-9_-]{43}$/);
  const example = await shown.getByRole('textbox', { name: 'Example' }).inputValue();
  expect(example).toContain(`-H 'Authorization: Bearer ${token}'`);
  expect(example).toContain(`"businessLineId":"${line.id}"`);
  await axe(owner);
  await shown.getByRole('button', { name: 'Done' }).click();
  await expect(shown).toHaveCount(0);
  const row = owner.getByRole('row').filter({ hasText: tokenName });
  await expect(row).toContainText(`…${token.slice(-4)}`);
  await expect(row).toContainText('Active');
  await expect(row).toContainText('Last usedNever');
  await expect(owner.getByText(token)).toHaveCount(0);
  await axe(owner);

  // Another app's backend captures a lead with it: no cookie, no CSRF token, only the bearer.
  const backend = await playwright.request.newContext({ baseURL: env.baseURL });
  try {
    const person = newName('Ada');
    const email = `${person.toLowerCase().replace(/[^a-z0-9]+/g, '.')}@e2e.example.com`;
    const captured = await capture(backend, token, {
      businessLineId: line.id,
      person: { email, name: person },
    });
    expect(captured.status(), await captured.text()).toBe(200);
    expect(await captured.json()).toMatchObject({ created: true, leadId: expect.any(String) });

    // The lead is in the line's inbox; the token shows it was used.
    await owner.goto(`/leads?line=${line.id}`);
    await expect(owner.getByRole('button', { name: person, exact: true })).toBeVisible();
    await owner.goto('/settings/integrations');
    await expect(row).not.toContainText('Last usedNever');

    // Revoked after asking, it is refused (R-3.9.2: 401 unauthenticated).
    await owner.getByRole('button', { name: `Actions for ${tokenName}` }).click();
    await owner.getByRole('menuitem', { name: 'Revoke' }).click();
    const confirm = owner.getByRole('alertdialog', { name: `Revoke ${tokenName}?` });
    await confirm.getByRole('button', { name: 'Revoke token' }).click();
    await expect(toast(owner, `${tokenName} revoked.`)).toBeVisible();
    await expect(row).toContainText('Revoked');
    const refused = await capture(backend, token, {
      businessLineId: line.id,
      person: { email: `late.${email}`, name: `${person} late` },
    });
    expect(refused.status()).toBe(401);
    expect(((await refused.json()) as { code?: string }).code).toBe('unauthenticated');
  } finally {
    await backend.dispose();
  }
});
