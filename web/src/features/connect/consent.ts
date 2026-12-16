// The pure pieces of the consent page: what the fragment crmd sent the browser with asks, and the name a
// new agent is offered. The server decides everything else (R-3.13.14).

/** The most characters an agent's name has (agent.create). */
export const AGENT_NAME_MAX = 100;

/** The codes /oauth/authorize sends the browser here with when it cannot answer the client safely. */
export const AUTHORIZE_ERRORS = [
  'invalid_client',
  'invalid_redirect_uri',
  'client_metadata_unavailable',
  'invalid_request',
] as const;
export type AuthorizeError = (typeof AUTHORIZE_ERRORS)[number];

export type Fragment =
  { kind: 'request'; id: string } | { kind: 'error'; code: AuthorizeError | 'other' } | { kind: 'none' };

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/** What the location's fragment (`#request=<id>`, `#error=<code>`) asks the page to show. */
export function readFragment(hash: string): Fragment {
  const params = new URLSearchParams(hash.startsWith('#') ? hash.slice(1) : hash);
  const id = params.get('request');
  if (id !== null && UUID.test(id)) return { kind: 'request', id: id.toLowerCase() };
  const code = params.get('error');
  if (code !== null) {
    return {
      kind: 'error',
      code: (AUTHORIZE_ERRORS as readonly string[]).includes(code) ? (code as AuthorizeError) : 'other',
    };
  }
  return { kind: 'none' };
}

/**
 * The name a new agent for the client is offered: the client's name and the person's, "Claude Desktop –
 * Wille" (docs/proposals/agents.md §3.4), cut to what an agent's name may hold.
 */
export function defaultAgentName(clientName: string, personName: string): string {
  const client = clientName.trim();
  const person = personName.trim();
  const full = person === '' ? client : `${client} – ${person}`;
  // Code points, as the server counts an agent name's length (huma's maxLength).
  return Array.from(full).slice(0, AGENT_NAME_MAX).join('').trim();
}
