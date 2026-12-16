// The product ingest journey on the real stack (docs/proposals/inbound.md §5 "create an ingest key, send
// a signed event, see the PQL lead"; docs/SPEC.md R-3.10.1 to R-3.10.10, R-5.1.18, R-5.1.19): the owner
// picks the product in Settings › Integrations, creates an ingest key there, which shows its key ID and
// secret once with signing examples, and a PQL rule ("Activated", score 80) whose preview answers as the
// conditions change; the test then sends an event signed with that key, as the product's backend would
// (no cookie, no CSRF token), and the lead it opened is in the line's inbox with its PQL badge, its
// matched rule and its signal in the drawer. The pages and the dialogs pass axe (WCAG 2.2 AA).
//
// The stack has to run crmd with CRM_INGEST_KEY set (scripts/stack.sh, stack_secrets_env): without it,
// ingest is off and creating the key fails (409 ingest_not_configured).
import { createHmac, randomUUID } from 'node:crypto';

import type { APIRequestContext } from '@playwright/test';

import { newLine, newName, toast } from './app';
import { env } from './env';
import { expect, test } from './fixtures';

/** POST /ingest/v1/events signed with the key as R-3.10.4 says: v1=hex(HMAC-SHA256(secret, ts.body)). */
async function sendEvents(request: APIRequestContext, keyId: string, secret: string, events: object[]) {
  const body = JSON.stringify({ events });
  const timestamp = String(Math.floor(Date.now() / 1000));
  const signature = createHmac('sha256', secret).update(`${timestamp}.${body}`).digest('hex');
  return request.post('/ingest/v1/events', {
    data: body,
    headers: {
      'Content-Type': 'application/json',
      'X-CRM-Key-Id': keyId,
      'X-CRM-Timestamp': timestamp,
      'X-CRM-Signature': `v1=${signature}`,
    },
  });
}

test('an ingest key signs a product event whose lead a PQL rule flags', async ({
  owner,
  api,
  playwright,
  axe,
}) => {
  const line = await newLine(api, 'Product');
  const productName = newName('App');
  const product = await api.command<{ id: string }>('product.create', {
    businessLineId: line.id,
    name: productName,
  });

  // Settings › Integrations: the product picked in the Products section.
  await owner.goto('/settings/integrations');
  const picker = owner.getByRole('combobox', { name: 'Product', exact: true });
  await picker.click();
  await owner.getByRole('option', { name: `${productName} · ${line.name}`, exact: true }).click();
  await expect(picker).toHaveText(`${productName} · ${line.name}`);
  const keys = owner.getByRole('region', { name: `Ingest keys of ${productName}` });
  await expect(keys.getByRole('heading', { name: 'No ingest keys yet' })).toBeVisible();

  // A new ingest key, shown once: its key ID and secret in copy fields, and the signing examples.
  const keyName = newName('Production backend');
  await keys.getByRole('button', { name: 'New ingest key' }).first().click();
  const dialog = owner.getByRole('dialog', { name: 'New ingest key' });
  await dialog.getByRole('textbox', { name: 'Name' }).fill(keyName);
  await dialog.getByRole('button', { name: 'Create key' }).click();
  const shown = owner.getByRole('dialog', { name: `${keyName} is ready` });
  await expect(shown.getByText('This is the only time the secret is shown.', { exact: false })).toBeVisible();
  const keyId = await shown.getByRole('textbox', { name: 'Key ID', exact: true }).inputValue();
  const secret = await shown.getByRole('textbox', { name: 'Secret', exact: true }).inputValue();
  expect(keyId).toMatch(/^[0-9a-f-]{36}$/);
  expect(secret).toMatch(/^crmi_/);
  const shell = await shown.getByRole('textbox', { name: 'Shell example' }).inputValue();
  expect(shell).toContain(`X-CRM-Key-Id: ${keyId}`);
  expect(shell).toContain(`${env.baseURL}/ingest/v1/events`);
  const node = await shown.getByRole('textbox', { name: 'Node example' }).inputValue();
  expect(node).toContain(keyId);
  await axe(owner);
  await shown.getByRole('button', { name: 'Done' }).click();
  await expect(shown).toHaveCount(0);
  const keyRow = keys.getByRole('row').filter({ hasText: keyName });
  await expect(keyRow).toContainText('Active');
  await expect(keyRow).toContainText(`…${secret.slice(-4)}`);
  await expect(owner.getByText(secret)).toHaveCount(0);

  // A PQL rule: the user activated the product, score 80. The preview counts the line's leads.
  const rules = owner.getByRole('region', { name: `PQL rules of ${productName}` });
  const ruleName = newName('Activated');
  await rules.getByRole('button', { name: 'New PQL rule' }).first().click();
  const ruleDialog = owner.getByRole('dialog', { name: `New PQL rule for ${productName}` });
  await ruleDialog.getByRole('textbox', { name: 'Name' }).fill(ruleName);
  await ruleDialog.getByRole('textbox', { name: 'Score' }).fill('80');
  const condition = ruleDialog.getByRole('group', { name: 'Condition 1' });
  await condition.getByRole('combobox', { name: 'Event' }).click();
  await owner.getByRole('option', { name: 'Activated', exact: true }).click();
  await expect(ruleDialog.getByRole('status')).toHaveText('Would match 0 of 0 new and qualified leads now.');
  await axe(owner);
  await ruleDialog.getByRole('button', { name: 'Save rule' }).click();
  await expect(toast(owner, `${ruleName} saved. No lead changed.`)).toBeVisible();
  const ruleRow = rules.getByRole('row').filter({ hasText: ruleName });
  await expect(ruleRow).toContainText('Activated');
  await expect(ruleRow).toContainText('80');
  await expect(ruleRow).toContainText('Active');

  // The product's backend sends a signed event: no session, its own request context.
  const backend = await playwright.request.newContext({ baseURL: env.baseURL });
  const person = newName('Ada');
  const email = `${person.toLowerCase().replace(/[^a-z0-9]+/g, '.')}@e2e.example.com`;
  try {
    const event = {
      id: `evt-${randomUUID()}`,
      type: 'activated',
      occurredAt: new Date().toISOString(),
      user: { externalId: `user-${randomUUID()}`, email, name: person },
      properties: { seats: 3 },
    };
    const sent = await sendEvents(backend, keyId, secret, [event]);
    expect(sent.status(), await sent.text()).toBe(200);
    expect(await sent.json(), await sent.text()).toMatchObject({
      results: [{ id: event.id, status: 'created' }],
    });

    // Sent again with the same id, it is a duplicate.
    const again = await sendEvents(backend, keyId, secret, [event]);
    expect(await again.json()).toMatchObject({ results: [{ id: event.id, status: 'duplicate' }] });

    // Signed with a wrong secret, it is refused (R-3.10.4: 401 ingest_signature_invalid).
    const forged = await sendEvents(backend, keyId, `${secret}x`, [{ ...event, id: `evt-${randomUUID()}` }]);
    expect(forged.status()).toBe(401);
  } finally {
    await backend.dispose();
  }

  // The lead it opened is in the line's inbox, flagged as a PQL with the rule's score.
  const title = `${person} · ${productName}`;
  await owner.goto(`/leads?line=${line.id}`);
  const lead = owner.getByRole('button', { name: title, exact: true });
  await expect(lead).toBeVisible();
  await expect(owner.getByRole('row').filter({ has: lead })).toContainText('PQL 80');

  // Its drawer names the matched rule and shows the signal, its properties as text.
  await lead.click();
  const drawer = owner.getByRole('dialog', { name: title });
  await expect(drawer.getByText('Matched 1 rule, score 80')).toBeVisible();
  await expect(drawer.getByText(ruleName, { exact: true })).toBeVisible();
  const activity = drawer.getByRole('region', { name: 'Product activity' });
  await expect(activity.getByRole('listitem')).toHaveCount(1);
  await expect(activity.getByRole('listitem')).toContainText('Activated');
  await expect(activity.getByRole('listitem')).toContainText('seats: 3');
  await axe(owner);

  // The key shows it was used.
  await owner.goto(`/settings/integrations?product=${product.id}`);
  await expect(keys.getByRole('row').filter({ hasText: keyName })).not.toContainText('Last usedNever');
});
