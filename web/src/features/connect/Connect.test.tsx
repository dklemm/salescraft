// docs/SPEC.md R-5.1.22 and R-3.13.14: the consent page shows the client by the name it gave (marked as
// told by the client, never verified), where the browser goes back to and what it asks for; an owner or
// admin binds it to one of the workspace's active agents or a new one and approves, or denies; either
// answer sends the browser back to the client. Members, expired requests and the errors /oauth/authorize
// sends here are said in words.
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import fc from 'fast-check';

import type { Me, Schemas } from '../../api/client';
import { fakeServer, json, me, problem, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { AGENT_NAME_MAX, AUTHORIZE_ERRORS, defaultAgentName, readFragment } from './consent';
import { Connect } from './Connect';

const REQUEST_ID = '01900000-0000-7000-8000-0000000000aa';

const REQUEST: Schemas['ConnectRequest'] = {
  id: REQUEST_ID,
  clientId: 'https://claude.ai/oauth/mcp-oauth-client-metadata',
  clientKind: 'metadata_document',
  clientName: 'Claude',
  redirectUri: 'https://claude.ai/api/mcp/auth_callback',
  redirectHost: 'claude.ai',
  scopes: ['crm:read', 'crm:write'],
  expiresAt: '2026-12-16T10:10:00Z',
};

function agent(id: string, name: string, status: Schemas['Agent']['status'] = 'active'): Schemas['Agent'] {
  return {
    id,
    name,
    status,
    allLines: true,
    businessLines: [],
    description: '',
    createdAt: '2026-12-01T10:00:00Z',
    createdBy: { kind: 'user', id: 'user-olive' },
    version: 1,
  };
}

const TRIAGE = agent('01900000-0000-7000-8000-0000000000b1', 'Triage');
const OLD = agent('01900000-0000-7000-8000-0000000000b2', 'Old helper', 'deactivated');
const GRANT: Schemas['ClientGrant'] = {
  id: '01900000-0000-7000-8000-0000000000c1',
  agentId: TRIAGE.id,
  clientId: REQUEST.clientId,
  clientKind: 'metadata_document',
  clientName: 'Claude',
  redirectHost: 'claude.ai',
  scopes: ['crm:read', 'crm:write'],
  createdAt: '2026-12-16T10:01:00Z',
  createdBy: { kind: 'user', id: 'user-olive' },
};
const BACK =
  'https://claude.ai/api/mcp/auth_callback?code=crm_oc_x&state=s&iss=https%3A%2F%2Facme.crm.example';
const DENIED =
  'https://claude.ai/api/mcp/auth_callback?error=access_denied&state=s&iss=https%3A%2F%2Facme.crm.example';

function server(request: Schemas['ConnectRequest'] = REQUEST): FakeServer {
  return fakeServer({
    [`GET /v1/oauth/requests/${REQUEST_ID}`]: json(200, request),
    'GET /v1/agents': json(200, { agents: [OLD, TRIAGE] }),
    'POST /v1/commands/agent.create': json(200, {
      ...agent('01900000-0000-7000-8000-0000000000b3', 'Claude – Olive Owner'),
      policy: [],
    }),
    'POST /v1/commands/oauth.authorize': json(200, { grant: GRANT, redirectUrl: BACK }),
    'POST /v1/commands/oauth.deny': json(200, { redirectUrl: DENIED }),
  });
}

function show(s = server(), hash = `#request=${REQUEST_ID}`, who: Me = me()) {
  const go = vi.fn<(url: string) => void>();
  renderWith(<Connect me={who} go={go} />, s.api, { path: `/connect${hash}` });
  return { s, go, user: userEvent.setup() };
}

describe('Connect', () => {
  it('shows the client as it told itself, where it sends you back and what it asks for', async () => {
    show();
    expect(await screen.findByText('Claude')).toBeInTheDocument();
    expect(screen.getByText('Name given by the app')).toBeInTheDocument();
    expect(screen.getByText(/nothing has checked it/)).toBeInTheDocument();
    expect(screen.getByText('claude.ai')).toBeInTheDocument();
    expect(screen.getByText('Read your CRM data')).toBeInTheDocument();
    expect(screen.getByText("Make changes, as far as the agent's policy allows")).toBeInTheDocument();
    expect(
      screen.getByText('An app wants to connect to Acme and act as one of its agents.'),
    ).toBeInTheDocument();
  });

  it('asks only to read when the client asks for crm:read alone', async () => {
    show(server({ ...REQUEST, scopes: ['crm:read'] }));
    expect(await screen.findByText('Read your CRM data')).toBeInTheDocument();
    expect(screen.queryByText(/Make changes/)).not.toBeInTheDocument();
  });

  it('offers the active agents and a new one, named after the client and the person', async () => {
    show();
    const group = await screen.findByRole('radiogroup', { name: 'Act as' });
    expect(group).toBeInTheDocument();
    expect(await screen.findByRole('radio', { name: 'Triage' })).toBeInTheDocument();
    expect(screen.queryByRole('radio', { name: 'Old helper' })).not.toBeInTheDocument();
    expect(screen.getByRole('radio', { name: 'A new agent' })).toBeChecked();
    expect(screen.getByRole('textbox', { name: 'Name of the new agent' })).toHaveValue(
      'Claude – Olive Owner',
    );
  });

  it('approves as an existing agent and sends the browser back with the code', async () => {
    const { s, go, user } = show();
    await user.click(await screen.findByRole('radio', { name: 'Triage' }));
    expect(screen.queryByRole('textbox', { name: 'Name of the new agent' })).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Approve' }));
    await waitFor(() => {
      expect(go).toHaveBeenCalledWith(BACK);
    });
    expect(s.to('POST /v1/commands/agent.create')).toHaveLength(0);
    expect(s.to('POST /v1/commands/oauth.authorize').map((r) => r.body)).toEqual([
      { requestId: REQUEST_ID, agentId: TRIAGE.id },
    ]);
    expect(screen.getByRole('status')).toHaveTextContent('Taking you back to the app…');
  });

  it('creates the new agent with every line, then approves as it', async () => {
    const { s, go, user } = show();
    const name = await screen.findByRole('textbox', { name: 'Name of the new agent' });
    await user.clear(name);
    await user.type(name, '  Claude Desktop  ');
    await user.click(screen.getByRole('button', { name: 'Approve' }));
    await waitFor(() => {
      expect(go).toHaveBeenCalledWith(BACK);
    });
    expect(s.to('POST /v1/commands/agent.create').map((r) => r.body)).toEqual([
      { name: 'Claude Desktop', allLines: true },
    ]);
    expect(s.to('POST /v1/commands/oauth.authorize').map((r) => r.body)).toEqual([
      { requestId: REQUEST_ID, agentId: '01900000-0000-7000-8000-0000000000b3' },
    ]);
  });

  it('asks for a name before creating an agent without one', async () => {
    const { s, user } = show();
    await user.clear(await screen.findByRole('textbox', { name: 'Name of the new agent' }));
    expect(screen.getByText('Give the agent a name.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Approve' })).toBeDisabled();
    expect(s.to('POST /v1/commands/agent.create')).toHaveLength(0);
  });

  it('says when the name is taken, and binds the agent it made on a second try', async () => {
    const s = server();
    s.on('POST /v1/commands/agent.create', problem(409, 'agent_name_taken'));
    const { go, user } = show(s);
    await user.click(await screen.findByRole('button', { name: 'Approve' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Another agent already has this name. Choose a different one.',
    );
    expect(go).not.toHaveBeenCalled();

    // The agent is made, but the request expires before it is bound: the retry binds the same agent.
    s.on(
      'POST /v1/commands/agent.create',
      json(200, { ...agent('01900000-0000-7000-8000-0000000000b4', 'Claude 2'), policy: [] }),
    );
    s.on('POST /v1/commands/oauth.authorize', problem(404, 'oauth_request_not_found'));
    await user.type(screen.getByRole('textbox', { name: 'Name of the new agent' }), ' 2');
    await user.click(screen.getByRole('button', { name: 'Approve' }));
    expect(
      await screen.findByText('This connection request has expired or was already answered.'),
    ).toBeInTheDocument();
    // The picker shows the agent it made, chosen: that is what Approve binds now.
    expect(screen.getByRole('radio', { name: 'Claude 2' })).toBeChecked();
    expect(screen.getByRole('radio', { name: 'A new agent' })).not.toBeChecked();
    expect(screen.queryByRole('textbox', { name: 'Name of the new agent' })).not.toBeInTheDocument();
    s.on('POST /v1/commands/oauth.authorize', json(200, { grant: GRANT, redirectUrl: BACK }));
    await user.click(screen.getByRole('button', { name: 'Approve' }));
    await waitFor(() => {
      expect(go).toHaveBeenCalledWith(BACK);
    });
    expect(s.to('POST /v1/commands/agent.create')).toHaveLength(2);
    expect(
      s.to('POST /v1/commands/oauth.authorize').map((r) => (r.body as { agentId: string }).agentId),
    ).toEqual(['01900000-0000-7000-8000-0000000000b4', '01900000-0000-7000-8000-0000000000b4']);
  });

  it('denies and sends the browser back with access_denied', async () => {
    const { s, go, user } = show();
    await user.click(await screen.findByRole('button', { name: 'Deny' }));
    await waitFor(() => {
      expect(go).toHaveBeenCalledWith(DENIED);
    });
    expect(s.to('POST /v1/commands/oauth.deny').map((r) => r.body)).toEqual([{ requestId: REQUEST_ID }]);
    expect(s.to('POST /v1/commands/oauth.authorize')).toHaveLength(0);
  });

  it('stays when a replayed denial answers no redirect', async () => {
    const s = server();
    s.on('POST /v1/commands/oauth.deny', json(200, {}));
    const { go, user } = show(s);
    await user.click(await screen.findByRole('button', { name: 'Deny' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/oauth.deny')).toHaveLength(1);
    });
    expect(go).not.toHaveBeenCalled();
  });

  it('says when the request expired before it was denied, and stays', async () => {
    const s = server();
    s.on('POST /v1/commands/oauth.deny', problem(404, 'oauth_request_not_found'));
    const { go, user } = show(s);
    await user.click(await screen.findByRole('button', { name: 'Deny' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'This connection request has expired or was already answered.',
    );
    expect(go).not.toHaveBeenCalled();
  });

  it('still offers a new agent when the agents cannot be read', async () => {
    const s = server();
    s.on('GET /v1/agents', problem(500, 'internal'));
    show(s);
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(screen.getByRole('radio', { name: 'A new agent' })).toBeChecked();
    expect(screen.queryByRole('radio', { name: 'Triage' })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Approve' })).toBeEnabled();
  });

  it('says when the chosen agent was deactivated in the meantime', async () => {
    const s = server();
    s.on('POST /v1/commands/oauth.authorize', problem(409, 'agent_deactivated'));
    const { go, user } = show(s);
    await user.click(await screen.findByRole('radio', { name: 'Triage' }));
    await user.click(screen.getByRole('button', { name: 'Approve' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'This agent is deactivated. Choose another or reactivate it first.',
    );
    expect(go).not.toHaveBeenCalled();
  });

  it('tells a member that an owner or admin must connect the app', async () => {
    const s = server();
    s.on(`GET /v1/oauth/requests/${REQUEST_ID}`, problem(403, 'forbidden'));
    show(s, `#request=${REQUEST_ID}`, me('member'));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Only an owner or admin of this workspace can connect an app.',
    );
    expect(screen.queryByRole('button', { name: 'Approve' })).not.toBeInTheDocument();
    expect(s.to('GET /v1/agents')).toHaveLength(0);
  });

  it('says when the request has expired or was answered', async () => {
    const s = server();
    s.on(`GET /v1/oauth/requests/${REQUEST_ID}`, problem(404, 'oauth_request_not_found'));
    show(s);
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'This connection request has expired or was already answered.',
    );
    expect(screen.getByText('Start connecting again from the app.')).toBeInTheDocument();
  });

  it.each([
    ['invalid_client', "The app didn't identify itself in a way this workspace accepts."],
    ['invalid_redirect_uri', "The app asked to send you back to an address it hasn't registered."],
    ['client_metadata_unavailable', "The app's details couldn't be fetched from its website."],
    ['invalid_request', 'The app sent an incomplete or invalid request.'],
    ['something_else', "The app's request couldn't be accepted."],
  ])('says what /oauth/authorize refused: %s', (code, text) => {
    const { s } = show(server(), `#error=${code}`);
    expect(screen.getByRole('alert')).toHaveTextContent(text);
    expect(s.sent).toHaveLength(0);
  });

  it('says there is nothing to connect without a request', () => {
    show(server(), '');
    expect(screen.getByRole('alert')).toHaveTextContent("There's no connection request to show.");
  });

  it('reads it in the person’s language', async () => {
    renderWith(<Connect me={me()} go={vi.fn()} />, server().api, {
      path: `/connect#request=${REQUEST_ID}`,
      locale: 'de-CH',
    });
    expect(await screen.findByText('Name laut App')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Zustimmen' })).toBeInTheDocument();
  });
});

describe('readFragment', () => {
  it('reads a request id or an error code, and nothing else', () => {
    expect(readFragment(`#request=${REQUEST_ID.toUpperCase()}`)).toEqual({ kind: 'request', id: REQUEST_ID });
    expect(readFragment('#request=not-an-id')).toEqual({ kind: 'none' });
    expect(readFragment('#error=invalid_client')).toEqual({ kind: 'error', code: 'invalid_client' });
    expect(readFragment('#error=<script>')).toEqual({ kind: 'error', code: 'other' });
    expect(readFragment('')).toEqual({ kind: 'none' });
  });

  it('never shows a code it does not know', () => {
    fc.assert(
      fc.property(fc.string(), (hash) => {
        const f = readFragment(hash);
        if (f.kind === 'error') expect([...AUTHORIZE_ERRORS, 'other']).toContain(f.code);
        if (f.kind === 'request') expect(f.id).toMatch(/^[0-9a-f-]{36}$/);
      }),
    );
  });
});

describe('defaultAgentName', () => {
  it('names the agent after the client and the person', () => {
    expect(defaultAgentName('Claude Desktop', 'Wille')).toBe('Claude Desktop – Wille');
    expect(defaultAgentName(' Cursor ', '')).toBe('Cursor');
  });

  it('fits an agent name whatever the client calls itself', () => {
    fc.assert(
      fc.property(
        fc.string({ minLength: 1, maxLength: 200 }),
        fc.string({ maxLength: 200 }),
        (client, person) => {
          const name = defaultAgentName(client, person);
          expect(Array.from(name).length).toBeLessThanOrEqual(AGENT_NAME_MAX);
          expect(name).toBe(name.trim());
        },
      ),
    );
  });
});
