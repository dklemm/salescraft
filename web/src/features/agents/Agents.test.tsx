// docs/SPEC.md R-5.1.23 (docs/proposals/agents.md §3.8, §5 "Web"): Settings › Agents lists the
// workspace's agents with their status, lines and waiting proposals, or says how to bring one; an agent is
// created in a drawer and opens on its credentials; its policy grid sets each command to Auto, Propose or
// Deny (a query to Auto or Deny) with If-Match and resets it to its default; a new API token is shown
// once with the Claude Code command and a REST example that use it; tokens are revoked and connected
// clients disconnected after asking; the Connect guide gives this workspace's MCP URL; Activity lists
// what the agent did, with who approved it.
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import fc from 'fast-check';

import { fakeServer, json, LINE_A, LINE_B, me, member, problem, type FakeServer } from '../../test/fakeApi';
import { hasRoute } from '../../app/routes';
import { renderWith } from '../../test/render';
import { ToastProvider } from '../../ui/overlay';
import { PENDING_READ } from '../approvals/api';
import { SettingsPage } from '../settings/Settings';
import { listed } from '../approvals/fixtures';
import {
  AGENTS_PATH,
  agentPath,
  CATEGORIES,
  choicesOf,
  connectSnippets,
  policyGroups,
  tabOf,
  tokenState,
  type AgentDetail,
  type AgentToken,
  type ClientGrant,
  type CreatedAgentToken,
  type PolicyEntry,
} from './api';
import { AgentPage } from './AgentPage';
import { AgentsPage } from './AgentsPage';
import { ConnectGuide } from './ConnectGuide';
import { matching } from './PolicyGrid';

const ID = '01900000-0000-7000-8000-0000000000a1';
const TOKEN = `crma_${'x'.repeat(40)}Wxyz`;

const POLICY: PolicyEntry[] = [
  { name: 'deal.move', category: 'move', kind: 'command', default: 'propose', policy: 'propose' },
  { name: 'note.create', category: 'note', kind: 'command', default: 'auto', policy: 'auto' },
  {
    name: 'deal.win',
    category: 'close',
    kind: 'command',
    default: 'propose',
    policy: 'deny',
    override: 'deny',
  },
  { name: 'deals.list', category: 'read', kind: 'query', default: 'auto', policy: 'auto' },
];

const TRIAGE: AgentDetail = {
  id: ID,
  name: 'Triage',
  description: 'Sorts the new leads.',
  status: 'active',
  allLines: false,
  businessLines: [LINE_A.id],
  createdAt: '2026-12-01T10:00:00Z',
  createdBy: { kind: 'user', id: 'user-olive' },
  version: 4,
  policy: POLICY,
};

const NIGHTLY: AgentToken = {
  id: '01900000-0000-7000-8000-0000000000b1',
  agentId: ID,
  name: 'Nightly run',
  scopes: ['crm:read', 'crm:write'],
  tokenHint: 'Abcd',
  createdAt: '2026-12-01T10:00:00Z',
  createdBy: { kind: 'user', id: 'user-olive' },
  expiresAt: '2099-03-01T10:00:00Z',
  lastUsedAt: '2026-12-10T09:30:00Z',
};

const CLAUDE: ClientGrant = {
  id: '01900000-0000-7000-8000-0000000000c1',
  agentId: ID,
  clientId: 'https://claude.example/client.json',
  clientKind: 'metadata_document',
  clientName: 'Claude Code',
  redirectHost: 'localhost',
  scopes: ['crm:read', 'crm:write'],
  createdAt: '2026-12-02T10:00:00Z',
  createdBy: { kind: 'user', id: 'user-olive' },
};

const UNUSED: Partial<AgentToken> = { ...NIGHTLY };
delete UNUSED.lastUsedAt;
const CREATED: CreatedAgentToken = {
  ...(UNUSED as AgentToken),
  id: '01900000-0000-7000-8000-0000000000b2',
  name: 'Build server',
  tokenHint: 'Wxyz',
  token: TOKEN,
};

function server(): FakeServer {
  return fakeServer({
    'GET /v1/agents': json(200, { agents: [TRIAGE] }),
    [`GET /v1/agents/${ID}`]: json(200, TRIAGE),
    [`GET /v1/agents/${ID}/tokens`]: json(200, { tokens: [NIGHTLY] }),
    [`GET /v1/agents/${ID}/oauth-grants`]: json(200, { grants: [CLAUDE] }),
    'GET /v1/analysis/history': json(200, { events: [] }),
    'GET /v1/proposals': json(200, { proposals: [listed({ id: 'p1' }), listed({ id: 'p2' })] }),
    'GET /v1/business-lines': json(200, { businessLines: [LINE_A, LINE_B] }),
    'GET /v1/members': json(200, { members: [member('Olive', 'owner', undefined, 'user-olive')] }),
    'POST /v1/commands/agent.create': json(201, { ...TRIAGE, id: 'new-agent', name: 'Pipeline review' }),
    'POST /v1/commands/agent.set_policy': json(200, { ...TRIAGE, version: 5 }),
    'POST /v1/commands/agent.deactivate': json(200, { ...TRIAGE, status: 'deactivated', version: 5 }),
    'POST /v1/commands/agent_token.create': json(201, CREATED),
    'POST /v1/commands/agent_token.revoke': json(200, { ...NIGHTLY, revokedAt: '2026-12-16T10:00:00Z' }),
    'POST /v1/commands/oauth_grant.revoke': json(200, { ...CLAUDE, revokedAt: '2026-12-16T10:00:00Z' }),
  });
}

function showList(s: FakeServer = server()) {
  const user = userEvent.setup({ delay: null });
  renderWith(
    <ToastProvider>
      <AgentsPage />
    </ToastProvider>,
    s.api,
    { path: '/settings/agents' },
  );
  return { s, user };
}

function showAgent(s: FakeServer = server(), tab = '') {
  const user = userEvent.setup({ delay: null });
  renderWith(
    <ToastProvider>
      <AgentPage id={ID} />
    </ToastProvider>,
    s.api,
    { path: `/settings/agents/${ID}${tab === '' ? '' : `?tab=${tab}`}` },
  );
  return { s, user };
}

describe('Settings › Agents', () => {
  it('is a section of the settings page, its link current on the page', async () => {
    renderWith(
      <ToastProvider>
        <SettingsPage me={me('admin')}>
          <AgentsPage />
        </SettingsPage>
      </ToastProvider>,
      server().api,
      { path: '/settings/agents' },
    );
    const sections = await screen.findByRole('navigation', { name: 'Settings' });
    const link = within(sections).getByRole('link', { name: 'Agents' });
    expect(link).toHaveAttribute('href', '/settings/agents');
    expect(link).toHaveAttribute('aria-current', 'page');
    expect(await screen.findByRole('link', { name: 'Triage' })).toBeVisible();
  });

  // docs/SPEC.md R-5.1.8 puts Sign-in (R-5.1.28) last, after Outreach rules (docs/assumptions/auth.md#a44).
  it('lists every settings section, Agents and Outreach rules before Sign-in', async () => {
    renderWith(
      <ToastProvider>
        <SettingsPage me={me('admin')}>
          <AgentsPage />
        </SettingsPage>
      </ToastProvider>,
      server().api,
      { path: '/settings/agents' },
    );
    const sections = await screen.findByRole('navigation', { name: 'Settings' });
    expect(
      within(sections)
        .getAllByRole('link')
        .map((l) => l.getAttribute('href')),
    ).toEqual([
      '/settings/lines',
      '/settings/pipelines',
      '/settings/products',
      '/settings/fields',
      '/settings/activity-types',
      '/settings/lost-reasons',
      '/settings/integrations',
      '/settings/agents',
      '/settings/outreach',
      '/settings/sign-in',
    ]);
    expect(within(sections).getByRole('link', { name: 'Outreach rules' })).toBeVisible();
  });

  // Review finding web-crm#1: an agent's page belongs to Settings › Agents, so its link stays current.
  it('keeps the Agents section current on an agent’s page', async () => {
    renderWith(
      <ToastProvider>
        <SettingsPage me={me('admin')}>
          <AgentPage id={ID} />
        </SettingsPage>
      </ToastProvider>,
      server().api,
      { path: `/settings/agents/${ID}` },
    );
    const sections = await screen.findByRole('navigation', { name: 'Settings' });
    expect(within(sections).getByRole('link', { name: 'Agents' })).toHaveAttribute('aria-current', 'page');
    expect(within(sections).getByRole('link', { name: 'Integrations' })).not.toHaveAttribute('aria-current');
    expect(await screen.findByRole('heading', { level: 2, name: 'Triage' })).toBeInTheDocument();
  });

  // Review finding web-crm#3: the routes write the address out (they import no feature module
  // eagerly), so the links built from AGENTS_PATH must lead to a route.
  it('has a route for the address its links use', () => {
    expect(hasRoute(AGENTS_PATH)).toBe(true);
    expect(hasRoute(agentPath(ID))).toBe(true);
    expect(hasRoute(agentPath(ID, 'credentials'))).toBe(true);
  });

  it('lists the agents with their status, lines and the proposals waiting for approval', async () => {
    const { s } = showList();
    const table = await screen.findByRole('table', { name: 'Agents' });
    const row = await within(table).findByRole('row', { name: /Triage/ });
    expect(within(row).getByRole('link', { name: 'Triage' })).toHaveAttribute(
      'href',
      `/settings/agents/${ID}`,
    );
    expect(row).toHaveTextContent('Sorts the new leads.');
    expect(row).toHaveTextContent('Active');
    expect(await within(row).findByText('Consulting')).toBeInTheDocument();
    expect(await within(row).findByRole('link', { name: '2 proposals' })).toHaveAttribute(
      'href',
      `/approvals?agent=${ID}`,
    );
    expect(s.to('GET /v1/proposals')[0]?.query.get('status')).toBe('pending');
  });

  it('counts each agent’s waiting proposals on their own, and says when there are more than it read', async () => {
    const s = server();
    const many = Array.from({ length: PENDING_READ }, (_, i) => listed({ id: `p${String(i)}` }));
    s.on('GET /v1/proposals', json(200, { proposals: many, nextCursor: 'more' }));
    showList(s);
    const row = await within(await screen.findByRole('table', { name: 'Agents' })).findByRole('row', {
      name: /Triage/,
    });
    expect(await within(row).findByRole('link', { name: '100+ proposals' })).toBeInTheDocument();
    const query = s.to('GET /v1/proposals')[0]?.query;
    expect(query?.get('status')).toBe('pending');
    expect(query?.get('agent')).toBe(ID);
  });

  it('says how to bring an agent when there is none', async () => {
    const s = server();
    s.on('GET /v1/agents', json(200, { agents: [] }));
    showList(s);
    expect(await screen.findByRole('heading', { name: 'Bring your own agent' })).toBeInTheDocument();
    expect(screen.getByText(/The CRM runs no AI of its own/)).toBeInTheDocument();
    expect(screen.getByText(/An MCP client such as Claude Code/)).toBeInTheDocument();
    expect(screen.getByText(/A self-hosted agent or script calls the REST API/)).toBeInTheDocument();
  });

  it('creates an agent in a drawer and opens it on its credentials', async () => {
    const { s, user } = showList();
    await screen.findByRole('table', { name: 'Agents' });
    await user.click(screen.getByRole('button', { name: 'Create agent' }));
    const drawer = await screen.findByRole('dialog', { name: 'Create agent' });
    await user.type(within(drawer).getByRole('textbox', { name: /^Name/ }), '  Pipeline review ');
    await user.type(within(drawer).getByRole('textbox', { name: /^What it does/ }), 'Looks for stuck deals.');
    await user.click(within(drawer).getByRole('radio', { name: 'Only selected business lines' }));
    await user.click(await within(drawer).findByRole('checkbox', { name: 'Product X' }));
    await user.click(within(drawer).getByRole('button', { name: 'Create agent' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/agent.create').map((r) => r.body)).toEqual([
        { name: 'Pipeline review', description: 'Looks for stuck deals.', businessLines: [LINE_B.id] },
      ]);
    });
    await waitFor(() => {
      expect(window.location.pathname + window.location.search).toBe(
        '/settings/agents/new-agent?tab=credentials',
      );
    });
    expect(
      await screen.findByText(
        'Pipeline review was created. Create a token or connect a client to put it to work.',
      ),
    ).toBeInTheDocument();
  });

  it('says a refusal to create inline and stays open', async () => {
    const s = server();
    s.on('POST /v1/commands/agent.create', problem(409, 'agent_name_taken'));
    const { user } = showList(s);
    await screen.findByRole('table', { name: 'Agents' });
    await user.click(screen.getByRole('button', { name: 'Create agent' }));
    const drawer = await screen.findByRole('dialog', { name: 'Create agent' });
    await user.type(within(drawer).getByRole('textbox', { name: /^Name/ }), 'Triage');
    await user.click(within(drawer).getByRole('button', { name: 'Create agent' }));
    expect(await within(drawer).findByRole('alert')).toHaveTextContent(
      'Another agent already has this name.',
    );
  });

  it('gives this workspace’s MCP URL and the commands that use it in the Connect guide', async () => {
    const user = userEvent.setup({ delay: null });
    renderWith(
      <ConnectGuide open onOpenChange={() => undefined} origin="https://acme.crm.example" />,
      server().api,
    );
    const guide = await screen.findByRole('dialog', { name: 'Connect an agent' });
    expect(within(guide).getByRole('textbox', { name: 'MCP URL' })).toHaveValue(
      'https://acme.crm.example/mcp',
    );
    expect(within(guide).getByRole('textbox', { name: 'Command for Claude Code' })).toHaveValue(
      'claude mcp add --transport http crm https://acme.crm.example/mcp',
    );
    expect(within(guide).getByRole('textbox', { name: 'Example request' })).toHaveValue(
      'curl -H "Authorization: Bearer <token>" https://acme.crm.example/v1/deals',
    );
    await user.click(within(guide).getByRole('button', { name: 'Copy URL' }));
    expect(await navigator.clipboard.readText()).toBe('https://acme.crm.example/mcp');
  });
});

describe('an agent’s page', () => {
  it('shows what the agent is, and deactivates it after asking, with its version', async () => {
    const { s, user } = showAgent();
    expect(await screen.findByRole('heading', { level: 2, name: 'Triage' })).toBeInTheDocument();
    expect(
      screen.getByText('This agent is active: its tokens and connected clients work.'),
    ).toBeInTheDocument();
    expect(await screen.findByText('Sorts the new leads.')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Deactivate' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Deactivate Triage?' });
    await user.click(within(confirm).getByRole('button', { name: 'Deactivate' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/agent.deactivate').map((r) => r.body)).toEqual([{ agentId: ID }]);
    });
    expect(s.to('POST /v1/commands/agent.deactivate')[0]?.headers.get('If-Match')).toBe('"4"');
  });

  // Review finding web-agents#2: a refused deactivation is said in the confirmation, which stays open.
  it('says a refused deactivation in the confirmation, with no toast', async () => {
    const s = server();
    s.on('POST /v1/commands/agent.deactivate', problem(409, 'version_conflict'));
    const { user } = showAgent(s);
    await screen.findByRole('heading', { level: 2, name: 'Triage' });
    await user.click(screen.getByRole('button', { name: 'Deactivate' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Deactivate Triage?' });
    await user.click(within(confirm).getByRole('button', { name: 'Deactivate' }));
    expect(await within(confirm).findByRole('alert')).toHaveTextContent(
      'Someone else changed this in the meantime.',
    );
    expect(screen.getByRole('alertdialog', { name: 'Deactivate Triage?' })).toBeVisible();
    expect(screen.queryByText('Triage was deactivated.')).toBeNull();
  });

  it('says a refused reactivation in the confirmation, with no toast', async () => {
    const s = server();
    s.on(`GET /v1/agents/${ID}`, json(200, { ...TRIAGE, status: 'deactivated', version: 7 }));
    s.on('POST /v1/commands/agent.reactivate', problem(409, 'version_conflict'));
    const { user } = showAgent(s);
    await screen.findByRole('heading', { level: 2, name: 'Triage' });
    await user.click(screen.getByRole('button', { name: 'Reactivate' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Reactivate Triage?' });
    await user.click(within(confirm).getByRole('button', { name: 'Reactivate' }));
    expect(await within(confirm).findByRole('alert')).toHaveTextContent(
      'Someone else changed this in the meantime.',
    );
    expect(screen.getByRole('alertdialog', { name: 'Reactivate Triage?' })).toBeVisible();
    expect(screen.queryByText('Triage was reactivated.')).toBeNull();
  });

  it('says an agent that is gone is not found', async () => {
    const s = server();
    s.on(`GET /v1/agents/${ID}`, problem(404, 'agent_not_found'));
    showAgent(s);
    expect(await screen.findByRole('heading', { name: 'Agent not found' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'All agents' })).toHaveAttribute('href', '/settings/agents');
  });

  // The grid's controls are named by the command's words, as their rows show them (decision
  // 2026-12-16 "Agent and approval texts…": commands in words, the name only when there are none; review
  // finding web-agents#10), after a colon so a whole phrase never sits inside a sentence.
  it('groups the policy by category and sets a command’s policy with If-Match', async () => {
    const { s, user } = showAgent(server(), 'policy');
    const move = await screen.findByRole('radiogroup', { name: 'Policy: Move a deal to another stage' });
    const headings = screen.getAllByRole('heading', { level: 3 }).map((h) => h.textContent);
    expect(headings).toEqual(['Reading', 'Notes', 'Moving deals and leads', 'Winning and losing deals']);
    expect(within(move).getByRole('radio', { name: 'Propose (default)' })).toBeChecked();
    // A query offers no Propose.
    const read = screen.getByRole('radiogroup', { name: 'Policy: deals.list' });
    expect(
      within(read)
        .getAllByRole('radio')
        .map((r) => r.getAttribute('value')),
    ).toEqual(['auto', 'deny']);
    await user.click(within(move).getByRole('radio', { name: 'Auto' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/agent.set_policy').map((r) => r.body)).toEqual([
        { agentId: ID, command: 'deal.move', policy: 'auto' },
      ]);
    });
    expect(s.to('POST /v1/commands/agent.set_policy')[0]?.headers.get('If-Match')).toBe('"4"');
  });

  it('marks a command’s own policy and resets it to its default', async () => {
    const { s, user } = showAgent(server(), 'policy');
    const win = await screen.findByRole('radiogroup', { name: 'Policy: Mark a deal as won' });
    expect(within(win).getByRole('radio', { name: 'Deny' })).toBeChecked();
    expect(screen.getAllByText('Changed')).toHaveLength(1);
    await user.click(screen.getByRole('button', { name: 'Reset to default: Mark a deal as won' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/agent.set_policy').map((r) => r.body)).toEqual([
        { agentId: ID, command: 'deal.win', policy: 'default' },
      ]);
    });
    expect(
      screen.queryByRole('button', { name: 'Reset to default: Move a deal to another stage' }),
    ).toBeNull();
  });

  it('says a refused policy change above the grid, frees the controls and reads the agent again', async () => {
    const s = server();
    s.on('POST /v1/commands/agent.set_policy', problem(409, 'version_conflict'));
    const { user } = showAgent(s, 'policy');
    const move = await screen.findByRole('radiogroup', { name: 'Policy: Move a deal to another stage' });
    const reads = s.to(`GET /v1/agents/${ID}`).length;
    await user.click(within(move).getByRole('radio', { name: 'Auto' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Someone else changed this in the meantime.');
    await waitFor(() => {
      expect(s.to(`GET /v1/agents/${ID}`).length).toBeGreaterThan(reads);
    });
    await waitFor(() => {
      expect(within(move).getByRole('radio', { name: 'Auto' })).toBeEnabled();
    });
  });

  it('finds a command by its name or its words', async () => {
    const { user } = showAgent(server(), 'policy');
    await screen.findByRole('radiogroup', { name: 'Policy: Move a deal to another stage' });
    await user.type(screen.getByRole('searchbox', { name: 'Find a command' }), 'won');
    expect(screen.getByRole('radiogroup', { name: 'Policy: Mark a deal as won' })).toBeInTheDocument();
    expect(screen.queryByRole('radiogroup', { name: 'Policy: Move a deal to another stage' })).toBeNull();
    await user.clear(screen.getByRole('searchbox', { name: 'Find a command' }));
    await user.type(screen.getByRole('searchbox', { name: 'Find a command' }), 'nothing like it');
    expect(screen.getByText('No command matches.')).toBeInTheDocument();
  });

  it('shows a new token once, with the Claude Code command and a REST example that use it', async () => {
    const { s, user } = showAgent(server(), 'credentials');
    const tokens = await screen.findByRole('table', { name: 'API tokens' });
    const nightly = await within(tokens).findByRole('row', { name: /Nightly run/ });
    expect(nightly).toHaveTextContent('Read and write');
    expect(nightly).toHaveTextContent('…Abcd');
    expect(nightly).toHaveTextContent('Active');
    await user.click(screen.getByRole('button', { name: 'Create token' }));
    const form = await screen.findByRole('dialog', { name: 'Create API token' });
    expect(form).toHaveTextContent('The token acts as Triage, within its business lines and its policy.');
    await user.type(within(form).getByRole('textbox', { name: /^Name/ }), 'Build server');
    await user.click(within(form).getByRole('radio', { name: 'Read only' }));
    await user.click(within(form).getByRole('button', { name: 'Create token' }));
    const shown = await screen.findByRole('dialog', { name: 'Build server is ready' });
    expect(s.to('POST /v1/commands/agent_token.create').map((r) => r.body)).toEqual([
      { agentId: ID, name: 'Build server', scopes: ['crm:read'], expiresInDays: 90 },
    ]);
    expect(shown).toHaveTextContent('This is the only time the token is shown.');
    const snippets = connectSnippets(window.location.origin, TOKEN);
    expect(within(shown).getByRole('textbox', { name: 'Token' })).toHaveValue(TOKEN);
    expect(
      within(shown).getByRole('textbox', { name: 'Command for Claude Code, with this token' }),
    ).toHaveValue(snippets.mcpWithToken);
    expect(within(shown).getByRole('textbox', { name: 'Example REST request' })).toHaveValue(snippets.curl);
    await user.click(within(shown).getByRole('button', { name: 'Done' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(document.body.textContent).not.toContain(TOKEN);
  });

  // Review finding web-agents#2: a refused token creation is said in the dialog, which stays open.
  it('says a refused token creation in the dialog and shows no token', async () => {
    const s = server();
    s.on('POST /v1/commands/agent_token.create', problem(409, 'agent_deactivated'));
    const { user } = showAgent(s, 'credentials');
    await screen.findByRole('table', { name: 'API tokens' });
    await user.click(screen.getByRole('button', { name: 'Create token' }));
    const form = await screen.findByRole('dialog', { name: 'Create API token' });
    await user.type(within(form).getByRole('textbox', { name: /^Name/ }), 'Build server');
    await user.click(within(form).getByRole('button', { name: 'Create token' }));
    expect(await within(form).findByRole('alert')).toHaveTextContent(
      'This agent is deactivated. Reactivate it first.',
    );
    expect(screen.getByRole('dialog', { name: 'Create API token' })).toBeVisible();
    expect(screen.queryByRole('dialog', { name: 'Build server is ready' })).toBeNull();
  });

  it('offers no new token for a deactivated agent', async () => {
    const s = server();
    s.on(`GET /v1/agents/${ID}`, json(200, { ...TRIAGE, status: 'deactivated' }));
    showAgent(s, 'credentials');
    expect(
      await screen.findByText('This agent is deactivated, so it gets no new tokens.'),
    ).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Create token' })).toBeDisabled();
  });

  it('edits only what changed, with the version read (If-Match)', async () => {
    const { s, user } = showAgent();
    await screen.findByRole('heading', { level: 2, name: 'Triage' });
    await user.click(screen.getByRole('button', { name: 'Edit agent' }));
    const dialog = await screen.findByRole('dialog', { name: 'Edit Triage' });
    const name = within(dialog).getByRole('textbox', { name: /^Name/ });
    await user.clear(name);
    await user.type(name, ' Lead triage ');
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/agent.update').map((r) => r.body)).toEqual([
        { agentId: ID, name: 'Lead triage' },
      ]);
    });
    expect(s.to('POST /v1/commands/agent.update')[0]?.headers.get('If-Match')).toBe('"4"');
  });

  it('sends nothing when nothing changed', async () => {
    const { s, user } = showAgent();
    await screen.findByRole('heading', { level: 2, name: 'Triage' });
    await user.click(screen.getByRole('button', { name: 'Edit agent' }));
    const dialog = await screen.findByRole('dialog', { name: 'Edit Triage' });
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(s.to('POST /v1/commands/agent.update')).toHaveLength(0);
  });

  it('sends the lines chosen instead of all lines, and refuses to send none', async () => {
    const s = server();
    s.on(`GET /v1/agents/${ID}`, json(200, { ...TRIAGE, allLines: true, businessLines: [] }));
    const { user } = showAgent(s);
    await screen.findByRole('heading', { level: 2, name: 'Triage' });
    await user.click(screen.getByRole('button', { name: 'Edit agent' }));
    const dialog = await screen.findByRole('dialog', { name: 'Edit Triage' });
    await user.click(within(dialog).getByRole('radio', { name: 'Only selected business lines' }));
    expect(within(dialog).getByText('Choose at least one business line.')).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(s.to('POST /v1/commands/agent.update')).toHaveLength(0);
    await user.click(await within(dialog).findByRole('checkbox', { name: 'Consulting' }));
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/agent.update').map((r) => r.body)).toEqual([
        { agentId: ID, businessLines: [LINE_A.id] },
      ]);
    });
  });

  it('says a refused edit in the dialog', async () => {
    const s = server();
    s.on('POST /v1/commands/agent.update', problem(409, 'agent_name_taken'));
    const { user } = showAgent(s);
    await screen.findByRole('heading', { level: 2, name: 'Triage' });
    await user.click(screen.getByRole('button', { name: 'Edit agent' }));
    const dialog = await screen.findByRole('dialog', { name: 'Edit Triage' });
    await user.type(within(dialog).getByRole('textbox', { name: /^Name/ }), ' 2');
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent(
      'Another agent already has this name.',
    );
  });

  it('reactivates a deactivated agent after asking, with its version', async () => {
    const s = server();
    s.on(`GET /v1/agents/${ID}`, json(200, { ...TRIAGE, status: 'deactivated', version: 7 }));
    s.on('POST /v1/commands/agent.reactivate', json(200, { ...TRIAGE, version: 8 }));
    const { user } = showAgent(s);
    await screen.findByRole('heading', { level: 2, name: 'Triage' });
    await user.click(screen.getByRole('button', { name: 'Reactivate' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Reactivate Triage?' });
    await user.click(within(confirm).getByRole('button', { name: 'Reactivate' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/agent.reactivate').map((r) => r.body)).toEqual([{ agentId: ID }]);
    });
    expect(s.to('POST /v1/commands/agent.reactivate')[0]?.headers.get('If-Match')).toBe('"7"');
    expect(await screen.findByText('Triage was reactivated.')).toBeInTheDocument();
  });

  it('says a token that was already removed is gone', async () => {
    const s = server();
    s.on('POST /v1/commands/agent_token.revoke', problem(404, 'agent_token_not_found'));
    const { user } = showAgent(s, 'credentials');
    await within(await screen.findByRole('table', { name: 'API tokens' })).findByRole('row', {
      name: /Nightly run/,
    });
    await user.click(screen.getByRole('button', { name: 'Actions for Nightly run' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Revoke' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Revoke Nightly run?' });
    await user.click(within(confirm).getByRole('button', { name: 'Revoke' }));
    expect(await within(confirm).findByRole('alert')).toHaveTextContent('This was already removed.');
  });

  it('revokes a token after asking', async () => {
    const { s, user } = showAgent(server(), 'credentials');
    await within(await screen.findByRole('table', { name: 'API tokens' })).findByRole('row', {
      name: /Nightly run/,
    });
    await user.click(screen.getByRole('button', { name: 'Actions for Nightly run' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Revoke' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Revoke Nightly run?' });
    expect(confirm).toHaveTextContent('Whatever uses it can no longer act as Triage.');
    await user.click(within(confirm).getByRole('button', { name: 'Revoke' }));
    expect(await screen.findByText('Nightly run was revoked.')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/agent_token.revoke').map((r) => r.body)).toEqual([
      { tokenId: NIGHTLY.id },
    ]);
  });

  it('lists the connected clients with the name the app gave, and disconnects one after asking', async () => {
    const { s, user } = showAgent(server(), 'credentials');
    const clients = await screen.findByRole('table', { name: 'Connected clients' });
    const row = await within(clients).findByRole('row', { name: /Claude Code/ });
    expect(row).toHaveTextContent('Name given by the app');
    expect(row).toHaveTextContent('localhost');
    expect(row).toHaveTextContent('Connected');
    await user.click(screen.getByRole('button', { name: 'Actions for Claude Code' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Disconnect' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Disconnect Claude Code?' });
    await user.click(within(confirm).getByRole('button', { name: 'Disconnect' }));
    expect(await screen.findByText('Claude Code was disconnected.')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/oauth_grant.revoke').map((r) => r.body)).toEqual([{ grantId: CLAUDE.id }]);
  });

  it('lists what the agent did, newest first, with who approved it', async () => {
    const s = server();
    s.on(
      'GET /v1/analysis/history',
      json(200, {
        events: [
          {
            id: 'e1',
            actor: { kind: 'agent', id: ID, name: 'Triage' },
            approvedBy: 'user-olive',
            command: 'deal.move',
            entities: [{ type: 'deal', id: 'deal-1', name: 'Acme renewal' }],
            changes: [{ field: 'title', from: 'Renewal', to: 'Acme renewal' }],
            occurredAt: '2026-12-15T10:00:00Z',
          },
        ],
      }),
    );
    showAgent(s, 'activity');
    const list = await screen.findByRole('list', { name: 'What Triage did' });
    const event = within(list).getAllByRole('listitem')[0];
    expect(event).toHaveTextContent('Move a deal to another stage');
    expect(await within(list).findByText(/approved by Olive/)).toBeInTheDocument();
    expect(within(list).getByRole('link', { name: 'Deal: Acme renewal' })).toHaveAttribute(
      'href',
      '/deals/deal-1',
    );
    const query = s.to('GET /v1/analysis/history')[0]?.query;
    expect(query?.get('actorKind')).toBe('agent');
    expect(query?.get('actor')).toBe(ID);
  });

  it('reads older activity a page at a time, and keeps what it read when the next page fails', async () => {
    const event = (id: string, occurredAt: string) => ({
      id,
      actor: { kind: 'agent', id: ID, name: 'Triage' },
      command: 'note.create',
      entities: [],
      changes: [],
      occurredAt,
    });
    const s = server();
    s.on('GET /v1/analysis/history', (sent) =>
      sent.query.get('cursor') === null
        ? json(200, { events: [event('e1', '2026-12-15T10:00:00Z')], nextCursor: 'c2' })
        : sent.query.get('cursor') === 'c2'
          ? json(200, { events: [event('e2', '2026-12-14T10:00:00Z')], nextCursor: 'c3' })
          : problem(500, 'internal'),
    );
    const { user } = showAgent(s, 'activity');
    const list = await screen.findByRole('list', { name: 'What Triage did' });
    expect(within(list).getAllByRole('listitem')).toHaveLength(1);
    await user.click(screen.getByRole('button', { name: 'Show older' }));
    await waitFor(() => {
      expect(within(list).getAllByRole('listitem')).toHaveLength(2);
    });
    expect(s.to('GET /v1/analysis/history')[1]?.query.get('cursor')).toBe('c2');
    await user.click(screen.getByRole('button', { name: 'Show older' }));
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(
      within(screen.getByRole('list', { name: 'What Triage did' })).getAllByRole('listitem'),
    ).toHaveLength(2);
  });
});

describe('the agents’ pure pieces', () => {
  const entry = fc.record({
    name: fc.string(),
    category: fc.constantFrom(...CATEGORIES),
    kind: fc.constantFrom('command' as const, 'query' as const),
    default: fc.constantFrom('auto' as const, 'propose' as const, 'deny' as const),
    policy: fc.constantFrom('auto' as const, 'propose' as const, 'deny' as const),
  });

  it('groups every entry once, under its category, in the order of R-3.13.1', () => {
    fc.assert(
      fc.property(fc.array(entry), (policy) => {
        const groups = policyGroups(policy);
        expect(groups.flatMap((g) => g.entries)).toHaveLength(policy.length);
        for (const g of groups) {
          expect(g.entries.length).toBeGreaterThan(0);
          for (const e of g.entries) expect(e.category).toBe(g.category);
        }
        const order = groups.map((g) => CATEGORIES.indexOf(g.category));
        expect(order).toEqual([...order].sort((a, b) => a - b));
      }),
    );
  });

  it('offers a query no Propose', () => {
    expect(choicesOf({ kind: 'query' })).toEqual(['auto', 'deny']);
    expect(choicesOf({ kind: 'command' })).toEqual(['auto', 'propose', 'deny']);
  });

  it('finds every entry for no text, and only entries holding the text otherwise', () => {
    fc.assert(
      fc.property(fc.array(entry), fc.string(), (policy, typed) => {
        const found = matching(policy, typed, (c) => c);
        if (typed.trim() === '') expect(found).toHaveLength(policy.length);
        for (const e of found) expect(e.name.toLowerCase()).toContain(typed.trim().toLowerCase());
      }),
    );
  });

  it('tells a revoked token from an expired one from one in use', () => {
    const now = new Date('2026-12-16T12:00:00Z');
    expect(tokenState({ expiresAt: '2026-12-17T00:00:00Z' }, now)).toBe('active');
    expect(tokenState({ expiresAt: '2026-12-16T12:00:00Z' }, now)).toBe('expired');
    expect(tokenState({ expiresAt: '2026-12-01T00:00:00Z', revokedAt: '2026-11-01T00:00:00Z' }, now)).toBe(
      'revoked',
    );
  });

  it('opens on the overview for any tab it does not know', () => {
    expect(tabOf('policy')).toBe('policy');
    fc.assert(
      fc.property(fc.string(), (value) => {
        expect(['overview', 'policy', 'credentials', 'activity']).toContain(tabOf(value));
      }),
    );
  });

  it('builds the snippets from the origin it is given, with the token only where asked', () => {
    fc.assert(
      fc.property(fc.webUrl({ withFragments: false, withQueryParameters: false }), (url) => {
        const origin = new URL(url).origin;
        const plain = connectSnippets(origin);
        expect(plain.mcpUrl).toBe(`${origin}/mcp`);
        expect(plain.mcpCommand.endsWith(` ${origin}/mcp`)).toBe(true);
        expect(plain.curl).toContain('<token>');
        const withToken = connectSnippets(origin, TOKEN);
        expect(withToken.mcpWithToken).toContain(`Authorization: Bearer ${TOKEN}`);
        expect(withToken.curl).toBe(`curl -H "Authorization: Bearer ${TOKEN}" ${origin}/v1/deals`);
      }),
    );
  });
});
