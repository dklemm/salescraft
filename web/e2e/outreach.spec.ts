// Outreach rules and insights in the web app on the real stack (docs/proposals/agents.md §5 "Web";
// docs/SPEC.md R-3.14, R-5.1.25, R-5.1.26). A person logs a cold email to a contact in Germany: the person's
// page shows the email denied by DACH-cold-email, the server refuses the touch, and the dialog asks for a
// reason to log it anyway, which it then does. An agent's same call is refused even with an override. An
// agent posts an insight suggesting a deal move: the owner accepts it in the Insights feed and approves
// the proposal it became. An agent's draft for an inbound contact is marked sent from the person's page.
// Settings › Outreach shows the safety net and the rules. Each page passes axe (WCAG 2.2 AA); no console
// errors (the fixtures' guard).
import type { APIRequest, APIRequestContext } from '@playwright/test';

import { newLine, newName, toast } from './app';
import { dealOf, lineWithPipeline, newDeal, newPerson } from './crm-core/crm';
import { env } from './env';
import { type Api, expect, test } from './fixtures';

/** An agent of the workspace's, with a read and write token; its request context sends the token. */
async function newAgent(
  api: Api,
  requests: APIRequest,
  label: string,
): Promise<{ id: string; name: string; request: APIRequestContext }> {
  const name = newName(label);
  const agent = await api.command<{ id: string }>('agent.create', { name, allLines: true });
  const { token } = await api.command<{ token?: string }>('agent_token.create', {
    agentId: agent.id,
    name: 'e2e',
    scopes: ['crm:read', 'crm:write'],
  });
  if (token === undefined) throw new Error('agent_token.create answered no token');
  const request = await requests.newContext({
    baseURL: env.baseURL,
    extraHTTPHeaders: { Authorization: `Bearer ${token}` },
  });
  return { id: agent.id, name, request };
}

/** A person in Germany, cold in the line (no relationship of their own with it). */
async function coldGermanPerson(api: Api, lineId: string): Promise<{ id: string; name: string }> {
  const person = await newPerson(api, newName('Greta'), { country: 'DE' });
  await api.command('relationship.create', {
    businessLineId: lineId,
    personId: person.id,
    contactBasis: 'cold',
    status: 'prospect',
  });
  return person;
}

/** A done activity linked to a person, as the server kept it (R-3.11.4). */
interface StoredActivity {
  type: string;
  subject: string;
  done: boolean;
  personId?: string;
}

/** The done activities linked to the person, as the server kept them: type, subject, done. */
async function doneOf(api: Api, personId: string): Promise<[string, string, boolean][]> {
  const { activities } = await api.get<{ activities: StoredActivity[] }>(
    `/v1/activities?person=${personId}&due=done`,
  );
  return activities.map((a) => [a.type, a.subject, a.done]);
}

test('Settings › Outreach shows the safety net, the rules in force and the verified countries', async ({
  owner,
  axe,
}) => {
  await owner.goto('/settings/outreach');
  await expect(owner.getByRole('heading', { name: 'Outreach rules', level: 2 })).toBeVisible();
  await expect(owner.getByRole('note')).toContainText('These rules are a safety net, not legal advice.');
  const rules = owner.getByRole('table', { name: 'Rules in force' });
  await expect(rules).toContainText('DACH-cold-email');
  await expect(rules).toContainText('do-not-contact');
  await expect(rules).toContainText('unverified-cold-email');
  // The verified countries: a table of them, or that there are none yet (another test may verify one).
  await expect(owner.getByRole('heading', { name: 'Verified countries', exact: true })).toBeVisible();
  await expect(
    owner
      .getByRole('table', { name: 'Verified countries' })
      .or(owner.getByRole('heading', { name: 'No countries verified yet' }))
      .first(),
  ).toBeVisible();
  await axe(owner);
  await owner.getByRole('button', { name: 'Add rule' }).first().click();
  await expect(owner.getByRole('dialog', { name: 'Add a rule' })).toBeVisible();
  await axe(owner);
});

test('a cold email to a contact in Germany is refused, then logged with a reason; an agent cannot', async ({
  owner,
  api,
  playwright,
  axe,
}) => {
  const line = await newLine(api, 'Outbound DACH');
  const person = await coldGermanPerson(api, line.id);

  // The person's page says the email is denied, by which rule and why.
  await owner.goto(`/people/${person.id}`);
  await expect(owner.getByRole('heading', { level: 1, name: person.name })).toBeVisible();
  const panel = owner.getByRole('region', { name: 'Outreach', exact: true });
  await expect(panel).toContainText('Email denied by DACH-cold-email');
  await expect(panel).toContainText('Phone allowed');
  await axe(owner);

  // Logging the email is refused; the dialog asks why, then logs it anyway.
  await owner.getByRole('button', { name: 'Log touch' }).click();
  const dialog = owner.getByRole('dialog', { name: `Log a touch with ${person.name}` });
  await dialog.getByRole('combobox', { name: 'Business line' }).click();
  await owner.getByRole('option', { name: line.name, exact: true }).click();
  await expect(dialog.getByRole('combobox', { name: 'Channel' })).toHaveText('Email');
  await dialog.getByRole('textbox', { name: 'What was said or sent' }).fill('Intro email\nMet at the fair.');
  await dialog.getByRole('button', { name: 'Log touch' }).click();
  const refusal = dialog.getByRole('alert');
  await expect(refusal).toContainText('Refused by the rule DACH-cold-email');
  await axe(owner);
  await dialog.getByRole('button', { name: 'Log anyway' }).click();
  await expect(dialog.getByText("Say why you're reaching out anyway.")).toBeVisible();
  await dialog
    .getByRole('textbox', { name: 'Why reach out anyway?' })
    .fill('They asked us to write at the fair.');
  await dialog.getByRole('button', { name: 'Log anyway' }).click();
  await expect(toast(owner, `Touch with ${person.name} logged`)).toBeVisible();
  await expect(owner.getByText('Intro email').first()).toBeVisible();
  // The server kept the overridden email, done, and only it.
  await expect.poll(() => doneOf(api, person.id)).toEqual([['email', 'Intro email', true]]);

  // The agent's same call, override and all, is refused: agents never override.
  const agent = await newAgent(api, playwright.request, 'Outreach');
  try {
    const refused = await agent.request.post('/v1/commands/touch.log', {
      data: {
        businessLineId: line.id,
        personId: person.id,
        channel: 'email',
        summary: 'Follow-up',
        outreachOverride: { reason: 'They asked us to write.' },
      },
    });
    expect(refused.status()).toBe(403);
    expect(await refused.json()).toMatchObject({ code: 'outreach_denied', rule: 'DACH-cold-email' });
  } finally {
    await agent.request.dispose();
  }
  // A refused call writes nothing: no "Follow-up" was kept.
  expect(await doneOf(api, person.id)).toEqual([['email', 'Intro email', true]]);
});

test('an agent’s insight is accepted in the feed and its suggestion approved', async ({
  owner,
  api,
  playwright,
  axe,
}) => {
  const { pipeline } = await lineWithPipeline(api, 'Insights line');
  const deal = await newDeal(api, pipeline, 'Stale deal');
  const [, second] = pipeline.stages;
  if (second === undefined) throw new Error('the pipeline has one stage');
  const { version } = await api.get<{ version: number }>(`/v1/deals/${deal.id}`);

  const agent = await newAgent(api, playwright.request, 'Analyst');
  const title = newName('Ready to move');
  try {
    const posted = await agent.request.post('/v1/commands/insight.create', {
      data: {
        title,
        severity: 'warning',
        scopeType: 'deal',
        scopeId: deal.id,
        body: 'The customer **signed** the offer. See [the note](https://example.com/notes/1).',
        suggestions: [
          {
            command: 'deal.move',
            input: { dealId: deal.id, stageId: second.id },
            expectedVersion: version,
            rationale: 'The offer is signed.',
          },
        ],
      },
    });
    expect(posted.status()).toBe(200);
  } finally {
    await agent.request.dispose();
  }

  await owner.goto('/insights');
  await expect(owner.getByRole('heading', { name: 'Insights', level: 1 })).toBeVisible();
  const card = owner.getByRole('article', { name: title });
  await expect(card).toContainText('signed');
  await expect(card).toContainText('Suggests 1 change');
  await expect(card.getByRole('link', { name: /the note/ })).toHaveAttribute(
    'rel',
    'noopener noreferrer nofollow',
  );
  await axe(owner);
  await card.getByRole('button', { name: `Accept: ${title}` }).click();
  await expect(toast(owner, 'Insight accepted. Its suggestion waits in Approvals.')).toBeVisible();

  // Accepting opens the Approvals queue on the agent's proposals: approving moves the deal.
  await expect(owner).toHaveURL(new RegExp(`/approvals\\?agent=${agent.id}`));
  const list = owner.getByRole('list', { name: 'Proposals' });
  await expect(list.getByRole('listitem')).toHaveCount(1);
  await owner.keyboard.press('j');
  await owner.keyboard.press('a');
  await expect(toast(owner, 'Approved: Move a deal to another stage')).toBeVisible();
  await expect.poll(async () => (await dealOf(api, deal.id)).stageId).toBe(second.id);
});

test('an agent’s draft is marked sent from the person’s page', async ({ owner, api, playwright, axe }) => {
  const line = await newLine(api, 'Drafts line');
  const person = await newPerson(api, newName('Ines'));
  await api.command('relationship.create', {
    businessLineId: line.id,
    personId: person.id,
    contactBasis: 'inbound',
    status: 'prospect',
  });
  const agent = await newAgent(api, playwright.request, 'Writer');
  try {
    const drafted = await agent.request.post('/v1/commands/outreach_draft.create', {
      data: {
        businessLineId: line.id,
        personId: person.id,
        channel: 'email',
        subject: 'Your enquiry',
        body: 'Hello,\nthanks for getting in touch.',
      },
    });
    expect(drafted.status()).toBe(200);
  } finally {
    await agent.request.dispose();
  }

  await owner.goto(`/people/${person.id}`);
  const drafts = owner.getByRole('region', { name: 'Drafts to send' });
  await expect(drafts).toContainText('Your enquiry');
  await expect(drafts).toContainText('Written by an agent');
  await expect(drafts.getByRole('link', { name: 'Open in mail app' })).toHaveAttribute('href', /^mailto:/);
  await axe(owner);
  await drafts.getByRole('button', { name: 'Mark sent' }).click();
  const confirm = owner.getByRole('dialog', { name: 'Mark the draft sent?' });
  await confirm.getByRole('button', { name: 'Mark sent' }).click();
  await expect(toast(owner, 'Draft marked sent and logged as a touch')).toBeVisible();
  await expect(owner.getByRole('region', { name: 'Drafts to send' })).toHaveCount(0);
  await expect(owner.getByText('Your enquiry').first()).toBeVisible();
  // The server marked the draft sent and logged it as a done email touch.
  await expect
    .poll(async () =>
      (
        await api.get<{ drafts: { subject?: string; status: string }[] }>(
          `/v1/outreach/drafts?person=${person.id}&status=sent`,
        )
      ).drafts.map((d) => [d.subject, d.status]),
    )
    .toEqual([['Your enquiry', 'sent']]);
  expect(
    await api.get<{ drafts: unknown[] }>(`/v1/outreach/drafts?person=${person.id}&status=draft`),
  ).toMatchObject({
    drafts: [],
  });
  await expect.poll(() => doneOf(api, person.id)).toEqual([['email', 'Your enquiry', true]]);
});
