// A fake of the server for component tests: a table of routes answering JSON, and every request
// recorded. The real server's behaviour is tested in server/ against Postgres; here the screens are
// tested against the answers the API documents (api/openapi.yaml).
import { createApi, type Api, type Me, type Schemas } from '../api/client';

export interface Sent {
  method: string;
  path: string;
  query: URLSearchParams;
  body: unknown;
  headers: Headers;
}

type Answer = Response | ((sent: Sent) => Response | Promise<Response>);

export const json = (status: number, body?: unknown): Response =>
  body === undefined
    ? new Response(null, { status })
    : new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

export const problem = (status: number, code: string, extra: Record<string, unknown> = {}): Response =>
  new Response(JSON.stringify({ type: 'about:blank', title: 'x', status, code, ...extra }), {
    status,
    headers: { 'Content-Type': 'application/problem+json' },
  });

export interface FakeServer {
  api: Api;
  sent: Sent[];
  /** Sets (or replaces) the answer of "METHOD /path". */
  on: (route: string, answer: Answer) => void;
  /** The requests sent to "METHOD /path". */
  to: (route: string) => Sent[];
}

export function fakeServer(routes: Record<string, Answer> = {}): FakeServer {
  const table = new Map(Object.entries(routes));
  const sent: Sent[] = [];
  const api = createApi(async (request) => {
    const url = new URL(request.url);
    const text = await request.text();
    const s: Sent = {
      method: request.method,
      path: url.pathname,
      query: url.searchParams,
      body: text === '' ? undefined : (JSON.parse(text) as unknown),
      headers: request.headers,
    };
    sent.push(s);
    const answer = table.get(`${s.method} ${s.path}`);
    if (answer === undefined) return problem(404, 'not_found');
    return typeof answer === 'function' ? answer(s) : answer.clone();
  });
  return {
    api,
    sent,
    on: (route, answer) => table.set(route, answer),
    to: (route) => sent.filter((s) => `${s.method} ${s.path}` === route),
  };
}

export const LINE_A: Schemas['BusinessLine'] = {
  id: '01900000-0000-7000-8000-00000000000a',
  name: 'Consulting',
  colour: 'indigo',
  defaultCurrency: 'EUR',
  version: 1,
  createdAt: '2026-12-01T10:00:00Z',
};
export const LINE_B: Schemas['BusinessLine'] = {
  id: '01900000-0000-7000-8000-00000000000b',
  name: 'Product X',
  colour: 'teal',
  defaultCurrency: 'EUR',
  version: 1,
  createdAt: '2026-12-02T10:00:00Z',
};
/** An archived line: listed only with ?archived=true. */
export const LINE_OLD: Schemas['BusinessLine'] = {
  id: '01900000-0000-7000-8000-00000000000c',
  name: 'Training',
  colour: 'amber',
  defaultCurrency: 'EUR',
  version: 2,
  createdAt: '2026-11-02T10:00:00Z',
  archivedAt: '2026-12-10T10:00:00Z',
};

const allLines = { allLines: true, businessLines: [] };

export function me(role: Me['role'] = 'owner', overrides: Partial<Me['user']> = {}): Me {
  return {
    user: {
      id: 'user-olive',
      email: 'olive@example.com',
      name: 'Olive Owner',
      locale: 'en-US',
      ...overrides,
    },
    workspace: {
      id: 'ws-acme',
      slug: 'acme',
      name: 'Acme',
      defaultLocale: 'en-US',
      version: 1,
      createdAt: '2026-12-01T10:00:00Z',
    },
    role,
    access: allLines,
    csrfToken: 'csrf-token',
  };
}

export function member(
  name: string,
  role: Schemas['Member']['role'],
  access: Schemas['Access'] = allLines,
  userId = `user-${name.toLowerCase()}`,
): Schemas['Member'] {
  return {
    id: `m-${name.toLowerCase()}`,
    userId,
    name,
    email: `${name.toLowerCase()}@example.com`,
    role,
    access,
    version: 3,
    createdAt: '2026-12-01T10:00:00Z',
  };
}
