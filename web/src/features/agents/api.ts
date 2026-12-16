// Settings › Agents' reads and writes (docs/SPEC.md R-3.13.3 to R-3.13.5, R-3.13.14, R-5.1.23) as
// TanStack Query hooks over the generated client, and the pure pieces the screens show: the policy grid
// grouped by category, a credential's state, and the "Connect an agent" snippets made from the real URL.
import { useInfiniteQuery, useQuery, type QueryKey } from '@tanstack/react-query';

import { call, type Schemas } from '../../api/client';
import { useApi } from '../../api/context';
import type { paths } from '../../api/generated/schema';
import { pathOf } from '../../app/router';
import { proposalKeys } from '../approvals/api';

export type Agent = Schemas['Agent'];
export type AgentDetail = Schemas['AgentDetail'];
export type PolicyEntry = Schemas['PolicyEntry'];
export type Category = PolicyEntry['category'];
export type Policy = PolicyEntry['policy'];
export type AgentToken = Schemas['AgentToken'];
export type CreatedAgentToken = Schemas['CreatedAgentToken'];
export type ClientGrant = Schemas['ClientGrant'];
export type Scope = AgentToken['scopes'][number];

export const AGENTS_PATH = '/settings/agents';

/** An agent's page, on a tab (`?tab=`; Overview when left out). */
export function agentPath(id: string, tab?: AgentTab): string {
  const path = pathOf(`${AGENTS_PATH}/:id`, { id });
  return tab === undefined || tab === 'overview' ? path : `${path}?tab=${tab}`;
}

export const AGENT_TABS = ['overview', 'policy', 'credentials', 'activity'] as const;
export type AgentTab = (typeof AGENT_TABS)[number];

/** The tab `?tab=` names, Overview for anything else. */
export function tabOf(value: string | null): AgentTab {
  return (AGENT_TABS as readonly string[]).includes(value ?? '') ? (value as AgentTab) : 'overview';
}

export const agentKeys = {
  /** The connect page (features/connect) reads the list under this key too. */
  list: ['agents'] as const,
  one: (id: string) => ['agents', id] as const,
  tokens: (id: string) => ['agents', id, 'tokens'] as const,
  grants: (id: string) => ['agents', id, 'grants'] as const,
  activity: (id: string) => ['agents', id, 'activity'] as const,
};

/** What an agent command changes: the agents (their list, page, tokens and clients) and the proposals. */
export const agentChanges: readonly QueryKey[] = [agentKeys.list, proposalKeys.root];

/** The most characters an agent's name and description hold (R-3.13.3). */
export const AGENT_NAME_MAX = 100;
export const DESCRIPTION_MAX = 1000;
/** The most characters a token's name holds (R-3.13.5). */
export const TOKEN_NAME_MAX = 100;
/** How long a token may work, in days; 90 unless chosen (R-3.13.5, docs/assumptions/agents.md#a8). */
export const EXPIRY_DAYS = [30, 90, 365] as const;
export type ExpiryDays = (typeof EXPIRY_DAYS)[number];
export const DEFAULT_EXPIRY: ExpiryDays = 90;

/**
 * The workspace's agents, deactivated ones too, by name: the one definition of the list's query (the
 * timeline reads names from it too, `enabled` only for those who may read the list).
 */
export function useAgents({ enabled = true }: { enabled?: boolean } = {}) {
  const api = useApi();
  return useQuery({
    queryKey: agentKeys.list,
    queryFn: async () => (await call(api.GET('/v1/agents'))).agents,
    enabled,
  });
}

/** An agent with its policy grid. */
export function useAgent(id: string) {
  const api = useApi();
  return useQuery({
    queryKey: agentKeys.one(id),
    queryFn: () => call(api.GET('/v1/agents/{id}', { params: { path: { id } } })),
  });
}

/** An agent's API tokens, revoked and expired ones too, newest first. */
export function useAgentTokens(id: string) {
  const api = useApi();
  return useQuery({
    queryKey: agentKeys.tokens(id),
    queryFn: async () => (await call(api.GET('/v1/agents/{id}/tokens', { params: { path: { id } } }))).tokens,
  });
}

/** The MCP clients connected to an agent over OAuth, disconnected ones too, newest first. */
export function useAgentGrants(id: string) {
  const api = useApi();
  return useQuery({
    queryKey: agentKeys.grants(id),
    queryFn: async () =>
      (await call(api.GET('/v1/agents/{id}/oauth-grants', { params: { path: { id } } }))).grants,
  });
}

/** What the agent did: the events it ran, newest first, a page at a time (the `history` query). */
export function useAgentActivity(id: string) {
  const api = useApi();
  return useInfiniteQuery({
    queryKey: agentKeys.activity(id),
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      call(
        api.GET('/v1/analysis/history', {
          params: {
            query: {
              actorKind: 'agent',
              actor: id,
              limit: 50,
              ...(pageParam !== undefined && { cursor: pageParam }),
            },
          },
        }),
      ),
    getNextPageParam: (page) => page.nextCursor,
  });
}

/** The categories in the grid's order (R-3.13.1). */
export const CATEGORIES: readonly Category[] = [
  'read',
  'note',
  'activity',
  'lead_create',
  'enrich',
  'move',
  'value',
  'close',
  'convert',
  'merge',
  'delete',
  'other',
];

/**
 * The policy grid as the screen groups it: each category that has entries, in the order of R-3.13.1,
 * with its entries in the order the server gave them.
 */
export function policyGroups(
  policy: readonly PolicyEntry[],
): { category: Category; entries: PolicyEntry[] }[] {
  return CATEGORIES.map((category) => ({
    category,
    entries: policy.filter((e) => e.category === category),
  })).filter((g) => g.entries.length > 0);
}

/** The policies an entry may take: a query never `propose` (proposing a read means nothing). */
export function choicesOf(entry: Pick<PolicyEntry, 'kind'>): Policy[] {
  return entry.kind === 'query' ? ['auto', 'deny'] : ['auto', 'propose', 'deny'];
}

export type CredentialState = 'active' | 'expired' | 'revoked';

/** Whether a token still works at `now`: revoked for good, past its expiry, or in use. */
export function tokenState(token: Pick<AgentToken, 'revokedAt' | 'expiresAt'>, now: Date): CredentialState {
  if (token.revokedAt !== undefined) return 'revoked';
  if (Date.parse(token.expiresAt) <= now.getTime()) return 'expired';
  return 'active';
}

/** The REST query the connect guide's `curl` example reads: one the generated client knows. */
export const REST_EXAMPLE_PATH = '/v1/deals' satisfies keyof paths;
/** Where the workspace serves MCP (R-3.13.11): its origin's `/mcp`. */
export const MCP_PATH = '/mcp';
/** The name the guide gives the server in the MCP client's own list. */
export const MCP_SERVER_NAME = 'crm';

/**
 * The ways to connect an agent to the workspace at `origin` (docs/proposals/agents.md §3.8): the MCP URL;
 * the command that adds it to an MCP client that speaks remote servers and signs in over OAuth (Claude
 * Code's `claude mcp add --transport http <name> <url>`); and a REST call with an API token. The origin
 * is the page's own (`window.location.origin`), so the snippets name the real host. `token` fills the
 * REST example with a token just made; otherwise it holds a placeholder.
 */
export function connectSnippets(
  origin: string,
  token?: string,
): { mcpUrl: string; mcpCommand: string; mcpWithToken: string; curl: string } {
  const base = new URL(origin).origin;
  const mcpUrl = `${base}${MCP_PATH}`;
  const bearer = token ?? '<token>';
  return {
    mcpUrl,
    mcpCommand: `claude mcp add --transport http ${MCP_SERVER_NAME} ${mcpUrl}`,
    mcpWithToken: `claude mcp add --transport http ${MCP_SERVER_NAME} ${mcpUrl} --header "Authorization: Bearer ${bearer}"`,
    curl: `curl -H "Authorization: Bearer ${bearer}" ${base}${REST_EXAMPLE_PATH}`,
  };
}
