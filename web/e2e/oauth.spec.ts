// Connecting an MCP client over OAuth on the real stack (docs/proposals/agents.md §5 "OAuth"; docs/SPEC.md
// R-3.13.12 to R-3.13.16, R-5.1.22): a client registers itself (RFC 7591) and sends the owner's browser
// to /oauth/authorize; crmd takes it to the consent page, where the owner binds it to a new agent and
// approves; the browser goes back to the client's redirect URI with a code, which the client exchanges
// (PKCE) for tokens that call /mcp as the agent; the agent and its grant are read back as stored. A second request is denied and comes back with
// access_denied. The consent page passes axe (WCAG 2.2 AA); no console errors (the fixtures' guard).
import { createHash, randomBytes } from 'node:crypto';

import type { APIRequestContext, Page } from '@playwright/test';

import { newName } from './app';
import { env } from './env';
import { expect, test } from './fixtures';

/** The client's loopback redirect URI (RFC 8252 §7.3): the test answers it in place of the client. */
const REDIRECT = 'http://127.0.0.1:33418/oauth/callback';

function pkce() {
  const verifier = randomBytes(32).toString('base64url');
  return { verifier, challenge: createHash('sha256').update(verifier).digest('base64url') };
}

/** Opens /oauth/authorize as the client sends the browser there, and waits for the consent page. */
async function authorize(page: Page, clientId: string, challenge: string, state: string) {
  const query = new URLSearchParams({
    response_type: 'code',
    client_id: clientId,
    redirect_uri: REDIRECT,
    code_challenge: challenge,
    code_challenge_method: 'S256',
    scope: 'crm:read crm:write',
    state,
  });
  await page.goto(`/oauth/authorize?${query.toString()}`);
  await expect(page).toHaveURL(/\/connect#request=[0-9a-f-]{36}$/);
}

/** Answers the client's redirect URI with a page of its own, and hands back the URL it was opened at. */
async function catchCallback(page: Page): Promise<() => URL> {
  let opened: URL | undefined;
  await page.route(`${REDIRECT}**`, async (route) => {
    opened = new URL(route.request().url());
    await route.fulfill({
      status: 200,
      contentType: 'text/html',
      body: '<!doctype html><title>Connected</title><p>Done</p>',
    });
  });
  return () => {
    if (opened === undefined) throw new Error('the browser never came back to the client');
    return opened;
  };
}

async function register(request: APIRequestContext, name: string): Promise<string> {
  const response = await request.post('/oauth/register', {
    data: {
      client_name: name,
      redirect_uris: [REDIRECT],
      token_endpoint_auth_method: 'none',
      grant_types: ['authorization_code', 'refresh_token'],
      response_types: ['code'],
    },
  });
  expect(response.status()).toBe(201);
  const body = (await response.json()) as { client_id: string };
  return body.client_id;
}

interface Agent {
  id: string;
  name: string;
  status: string;
  allLines: boolean;
}

interface ClientGrant {
  agentId: string;
  clientId: string;
  clientKind: string;
  clientName: string;
  redirectHost: string;
  scopes: string[];
  createdBy: { kind: string; id?: string };
  revokedAt?: string;
}

test('an MCP client connects over OAuth as a new agent, and a denied one is told so', async ({
  owner,
  api,
  playwright,
  axe,
}) => {
  const client = await playwright.request.newContext({ baseURL: env.baseURL });
  try {
    const clientName = newName('Claude Desktop');
    const clientId = await register(client, clientName);
    const { verifier, challenge } = pkce();
    const callback = await catchCallback(owner);

    // The consent page: the client by the name it gave, marked as such, where it goes back and what it asks.
    await authorize(owner, clientId, challenge, 'first');
    await expect(owner.getByRole('heading', { name: 'Connect an app', level: 1 })).toBeVisible();
    await expect(owner.getByText(clientName, { exact: true })).toBeVisible();
    await expect(owner.getByText('Name given by the app')).toBeVisible();
    await expect(owner.getByText('127.0.0.1:33418', { exact: true })).toBeVisible();
    await expect(owner.getByText("Make changes, as far as the agent's policy allows")).toBeVisible();
    await expect(owner.getByRole('radio', { name: 'A new agent' })).toBeChecked();
    await axe(owner);

    const agentName = newName('Claude');
    await owner.getByRole('textbox', { name: 'Name of the new agent' }).fill(agentName);
    await owner.getByRole('button', { name: 'Approve' }).click();
    await expect(owner).toHaveURL(new RegExp(`^${REDIRECT}\\?`));
    const back = callback();
    expect(back.searchParams.get('state')).toBe('first');
    expect(back.searchParams.get('iss')).toBe(new URL(env.baseURL).origin);
    const code = back.searchParams.get('code') ?? '';
    expect(code).toMatch(/^crm_oc_[A-Za-z0-9_-]{43}$/);

    // The client exchanges the code with its verifier, and calls /mcp with the access token.
    const token = await client.post('/oauth/token', {
      form: {
        grant_type: 'authorization_code',
        code,
        redirect_uri: REDIRECT,
        client_id: clientId,
        code_verifier: verifier,
      },
    });
    expect(token.status()).toBe(200);
    const tokens = (await token.json()) as { access_token: string; refresh_token: string; scope: string };
    expect(tokens.scope).toBe('crm:read crm:write');
    const mcp = await client.post('/mcp', {
      headers: {
        Authorization: `Bearer ${tokens.access_token}`,
        Accept: 'application/json, text/event-stream',
        'Content-Type': 'application/json',
      },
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
    expect(await mcp.text()).toContain('serverInfo');

    // What the consent page made the server store. R-5.1.22: the new agent is active, with every
    // business line. R-3.13.14, R-3.13.15: one grant of it, for this client, its redirect URI and the
    // scopes asked for, connected by the owner.
    const { agents } = await api.get<{ agents: Agent[] }>('/v1/agents');
    const made = agents.filter((a) => a.name === agentName);
    expect(made).toHaveLength(1);
    const [agent] = made;
    if (agent === undefined) throw new Error('no agent');
    expect(agent).toMatchObject({ status: 'active', allLines: true });
    const { user } = await api.get<{ user: { id: string } }>('/v1/auth/me');
    const { grants } = await api.get<{ grants: ClientGrant[] }>(`/v1/agents/${agent.id}/oauth-grants`);
    expect(grants).toHaveLength(1);
    expect(grants[0]).toMatchObject({
      agentId: agent.id,
      clientId,
      clientKind: 'registered',
      clientName,
      redirectHost: '127.0.0.1:33418',
      scopes: ['crm:read', 'crm:write'],
      createdBy: { kind: 'user', id: user.id },
    });
    expect(grants[0]?.revokedAt).toBeUndefined();

    // Without a token, /mcp says where to find its authorisation server.
    const challengeResponse = await client.post('/mcp', { data: {} });
    expect(challengeResponse.status()).toBe(401);
    expect(challengeResponse.headers()['www-authenticate']).toContain(
      `resource_metadata="${new URL(env.baseURL).origin}/.well-known/oauth-protected-resource/mcp"`,
    );

    // A second request, denied: the client is told access_denied, and its code never comes.
    const again = pkce();
    await authorize(owner, clientId, again.challenge, 'second');
    await expect(owner.getByRole('radio', { name: agentName })).toBeVisible();
    await owner.getByRole('button', { name: 'Deny' }).click();
    await expect(owner).toHaveURL(new RegExp(`^${REDIRECT}\\?`));
    const denied = callback();
    expect(denied.searchParams.get('error')).toBe('access_denied');
    expect(denied.searchParams.get('state')).toBe('second');
    expect(denied.searchParams.get('code')).toBeNull();
  } finally {
    await client.dispose();
  }
});
