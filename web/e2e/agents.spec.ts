// Agents in the web app on the real stack (docs/proposals/agents.md §5 "Web"; docs/SPEC.md R-5.1.23,
// R-5.1.24): the owner creates an agent in Settings › Agents and its first API token, read once from the
// dialog; the agent moves a deal over REST with that token, which its default policy turns into a
// Proposal (202); the owner approves it from the Approvals queue with the keyboard, and the deal is in the
// new stage, with the agent's Activity, the deal's timeline and its audit trail saying who approved it
// (R-5.1.11). The token also opens /mcp, at the URL the Connect guide gives. A policy change in the grid
// is what the server keeps. Each page passes axe (WCAG 2.2 AA); no console errors (the fixtures' guard).
import { newName, toast } from './app';
import { dealOf, lineWithPipeline, newDeal } from './crm-core/crm';
import { env } from './env';
import { expect, test } from './fixtures';

interface PolicyEntry {
  name: string;
  policy: string;
  override?: string;
}

test('an agent made in the UI proposes over REST, and its proposal is approved from the queue', async ({
  owner,
  api,
  playwright,
  axe,
}) => {
  const { pipeline } = await lineWithPipeline(api, 'Agents line');
  const deal = await newDeal(api, pipeline, 'Agent deal');
  const [, second] = pipeline.stages;
  if (second === undefined) throw new Error('the pipeline has one stage');

  // Settings › Agents: create the agent; it opens on its credentials.
  await owner.goto('/settings/agents');
  await expect(owner.getByRole('heading', { name: 'Agents', level: 2 })).toBeVisible();
  await axe(owner);
  const agentName = newName('Triage');
  await owner.getByRole('button', { name: 'Create agent' }).first().click();
  const drawer = owner.getByRole('dialog', { name: 'Create agent' });
  await drawer.getByRole('textbox', { name: /^Name/ }).fill(agentName);
  await drawer.getByRole('textbox', { name: /^What it does/ }).fill('Moves deals that are ready.');
  await drawer.getByRole('button', { name: 'Create agent' }).click();
  await expect(
    toast(owner, `${agentName} was created. Create a token or connect a client to put it to work.`),
  ).toBeVisible();
  await expect(owner).toHaveURL(/\/settings\/agents\/[0-9a-f-]{36}\?tab=credentials$/);
  const agentId = /\/settings\/agents\/([0-9a-f-]{36})/.exec(owner.url())?.[1] ?? '';

  // Its first token, shown once.
  await owner.getByRole('button', { name: 'Create token' }).first().click();
  const form = owner.getByRole('dialog', { name: 'Create API token' });
  await form.getByRole('textbox', { name: /^Name/ }).fill('e2e');
  await form.getByRole('button', { name: 'Create token' }).click();
  const shown = owner.getByRole('dialog', { name: 'e2e is ready' });
  await expect(shown).toBeVisible();
  await axe(owner);
  const token = await shown.getByRole('textbox', { name: 'Token', exact: true }).inputValue();
  expect(token).not.toBe('');
  await expect(shown.getByRole('textbox', { name: 'Command for Claude Code, with this token' })).toHaveValue(
    `claude mcp add --transport http crm ${new URL(env.baseURL).origin}/mcp --header "Authorization: Bearer ${token}"`,
  );
  await shown.getByRole('button', { name: 'Done' }).click();
  await expect(
    owner.getByRole('table', { name: 'API tokens' }).getByRole('row', { name: /e2e/ }),
  ).toBeVisible();

  // The Connect guide's MCP URL takes the token.
  await owner.getByRole('button', { name: 'Connect an agent' }).click();
  const guide = owner.getByRole('dialog', { name: 'Connect an agent' });
  const mcpUrl = await guide.getByRole('textbox', { name: 'MCP URL' }).inputValue();
  expect(mcpUrl).toBe(`${new URL(env.baseURL).origin}/mcp`);
  await axe(owner);
  await guide.getByRole('button', { name: 'Done' }).click();

  const agent = await playwright.request.newContext({
    baseURL: env.baseURL,
    extraHTTPHeaders: { Authorization: `Bearer ${token}` },
  });
  try {
    const mcp = await agent.post(mcpUrl, {
      headers: { Accept: 'application/json, text/event-stream', 'Content-Type': 'application/json' },
      data: {
        jsonrpc: '2.0',
        id: 1,
        method: 'initialize',
        params: {
          protocolVersion: '2025-06-18',
          capabilities: {},
          clientInfo: { name: 'e2e', version: '1' },
        },
      },
    });
    expect(mcp.status()).toBe(200);

    // The agent moves the deal; deal.move is `propose` by default (R-3.13.1), so it waits for a person.
    const { version } = await api.get<{ version: number }>(`/v1/deals/${deal.id}`);
    const move = await agent.post('/v1/commands/deal.move', {
      headers: { 'If-Match': `"${String(version)}"`, 'CRM-Rationale': 'The customer signed.' },
      data: { dealId: deal.id, stageId: second.id },
    });
    expect(move.status()).toBe(202);
    expect((await dealOf(api, deal.id)).stageId).not.toBe(second.id);
  } finally {
    await agent.dispose();
  }

  // The Approvals queue, filtered to this agent: j to the proposal, a to approve it.
  await owner.goto(`/approvals?agent=${agentId}`);
  await expect(owner.getByRole('heading', { name: 'Approvals', level: 1 })).toBeVisible();
  const list = owner.getByRole('list', { name: 'Proposals' });
  await expect(list.getByRole('listitem')).toHaveCount(1);
  await expect(list).toContainText(`By ${agentName}`);
  await expect(list).toContainText('The customer signed.');
  await axe(owner);
  await owner.keyboard.press('j');
  const panel = owner.getByRole('complementary', { name: 'Proposal' });
  await expect(panel.getByRole('heading', { name: 'Move a deal to another stage' })).toBeVisible();
  await owner.keyboard.press('a');
  await expect(toast(owner, 'Approved: Move a deal to another stage')).toBeVisible();
  await expect(owner.getByRole('heading', { name: 'No proposals match' })).toBeVisible();
  await expect.poll(async () => (await dealOf(api, deal.id)).stageId).toBe(second.id);

  // The agent's Activity names who approved the move.
  await owner.goto(`/settings/agents/${agentId}?tab=activity`);
  const activity = owner.getByRole('list', { name: `What ${agentName} did` });
  await expect(activity.getByRole('listitem').first()).toContainText('Move a deal to another stage');
  // By name: the server's approvedBy is the user the members query lists (else "a former member").
  const { user } = await api.get<{ user: { name: string; email: string } }>('/v1/auth/me');
  const approver = user.name === '' ? user.email : user.name;
  await expect(activity.getByRole('listitem').first()).toContainText(`approved by ${approver}`);
  await axe(owner);

  // The deal's timeline names the agent and who approved its move (R-5.1.11), and its audit trail,
  // read from the same history query, says so too.
  await owner.goto(`/deals/${deal.id}`);
  const history = owner.getByRole('region', { name: 'History' });
  const moved = history
    .getByRole('article')
    .filter({ hasText: `${agentName} moved this deal to another stage` });
  await expect(moved).toHaveCount(1);
  await expect(moved).toContainText(`Approved by ${approver}`);
  await history.getByRole('tab', { name: 'Audit trail' }).click();
  const trail = history.getByRole('list', { name: 'Audit trail' });
  await expect(trail.getByRole('article').filter({ hasText: 'Move a deal to another stage' })).toContainText(
    `By ${agentName}, approved by ${approver}`,
  );
  await axe(owner);

  // The policy grid: deal.move set to Auto is what the server keeps.
  await owner.goto(`/settings/agents/${agentId}`);
  await owner.getByRole('tab', { name: 'Policy' }).click();
  const grid = owner.getByRole('radiogroup', { name: 'Policy: Move a deal to another stage' });
  await expect(grid.getByRole('radio', { name: 'Propose (default)' })).toBeChecked();
  await axe(owner);
  await grid.getByRole('radio', { name: 'Auto' }).click();
  await expect(
    owner.getByRole('button', { name: 'Reset to default: Move a deal to another stage' }),
  ).toBeVisible();
  const { policy } = await api.get<{ policy: PolicyEntry[] }>(`/v1/agents/${agentId}`);
  expect(policy.find((p) => p.name === 'deal.move')).toMatchObject({ policy: 'auto', override: 'auto' });
});
