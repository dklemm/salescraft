// The API client: openapi-fetch typed by the client generated from api/openapi.yaml (`make gen`). It
// holds no business rules: the server decides, the client sends and shows what the server answered.
import createClient, { type Client, type Middleware } from 'openapi-fetch';

import type { components, paths } from './generated/schema';

export type Schemas = components['schemas'];
export type Api = Client<paths>;
export type Me = Schemas['Me'];
export type Role = Me['role'];

/** The cookies that carry the session's CSRF token (R-4.5.8): `__Host-` prefixed over HTTPS. */
const csrfCookies = ['__Host-crm_csrf', 'crm_csrf'];

/** The session's CSRF token, from the cookie the server set at sign-in. */
export function csrfToken(cookies: string = document.cookie): string | undefined {
  for (const part of cookies.split(';')) {
    const eq = part.indexOf('=');
    if (eq < 0) continue;
    const name = part.slice(0, eq).trim();
    if (csrfCookies.includes(name)) return decodeURIComponent(part.slice(eq + 1).trim());
  }
  return undefined;
}

/** Every write made with the session cookie carries the CSRF token in X-CSRF-Token. */
const csrf: Middleware = {
  onRequest({ request }) {
    if (request.method === 'GET' || request.method === 'HEAD') return undefined;
    const token = csrfToken();
    if (token !== undefined) request.headers.set('X-CSRF-Token', token);
    return request;
  },
};

/** A problem+json answer of the API (docs/SPEC.md §5.3): its status and stable code. */
export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly traceId: string | undefined;
  /** Where the input broke its rules (invalid_input), e.g. body.password. */
  readonly locations: readonly string[];

  constructor(status: number, code: string, traceId?: string, locations: readonly string[] = []) {
    super(`${String(status)} ${code}`);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.traceId = traceId;
    this.locations = locations;
  }
}

/** The locations of a problem's errors (invalid_input: `errors: [{location, message}]`). */
function locationsOf(problem: object): string[] {
  if (!('errors' in problem) || !Array.isArray(problem.errors)) return [];
  return (problem.errors as unknown[]).flatMap((e) =>
    typeof e === 'object' && e !== null && 'location' in e && typeof e.location === 'string'
      ? [e.location]
      : [],
  );
}

/** The server could not be reached, or answered something that is no problem+json. */
export const networkError = (status = 0): ApiError => new ApiError(status, 'network');

/**
 * The data of an answer, or its problem as an ApiError: what openapi-fetch returns, turned into a
 * value or a thrown error for TanStack Query.
 */
export function unwrap<T>(result: { data?: T; error?: unknown; response: Response }): T {
  if (result.response.ok) return result.data as T;
  const problem = result.error;
  if (
    typeof problem === 'object' &&
    problem !== null &&
    'code' in problem &&
    typeof problem.code === 'string'
  ) {
    const traceId = 'traceId' in problem && typeof problem.traceId === 'string' ? problem.traceId : undefined;
    throw new ApiError(result.response.status, problem.code, traceId, locationsOf(problem));
  }
  throw networkError(result.response.status);
}

/** The API of the page's own origin; tests pass their own fetch. */
export function createApi(fetchImpl?: (request: Request) => Promise<Response>): Api {
  const client = createClient<paths>({
    baseUrl: window.location.origin,
    credentials: 'same-origin',
    ...(fetchImpl ? { fetch: fetchImpl } : {}),
  });
  client.use(csrf);
  return client;
}

/** Awaits a request: its data, or an ApiError (also when the server cannot be reached at all). */
export async function call<T>(
  request: Promise<{ data?: T; error?: unknown; response: Response }>,
): Promise<T> {
  let result: { data?: T; error?: unknown; response: Response };
  try {
    result = await request;
  } catch {
    throw networkError();
  }
  return unwrap(result);
}

export type CommandPath = Extract<keyof paths, `/v1/commands/${string}`>;
type CommandOf<P extends CommandPath> = paths[P]['post'];
export type BodyOf<P extends CommandPath> = CommandOf<P>['requestBody']['content']['application/json'];
type AnswerOf<P extends CommandPath> = CommandOf<P>['responses'][200]['content']['application/json'];

/** A command's input, and the version of the record it changes as the screen read it (If-Match). */
export interface CommandCall<P extends CommandPath> {
  body: BodyOf<P>;
  version?: number | undefined;
}

/** The version a command expects the record at, as the If-Match entity tag. */
export const ifMatch = (version: number) => ({ 'If-Match': `"${String(version)}"` });

/** Sends one command: its answer, or its problem as an ApiError. */
export function sendCommand<P extends CommandPath>(
  api: Api,
  path: P,
  { body, version }: CommandCall<P>,
): Promise<AnswerOf<P>> {
  const init = { body, ...(version !== undefined && { params: { header: ifMatch(version) } }) };
  // openapi-fetch cannot narrow its overloads for a path that is itself generic; the types above tie
  // the body and the answer to the path instead.
  const post = api.POST as unknown as (
    path: string,
    init: object,
  ) => Promise<{ data?: AnswerOf<P>; error?: unknown; response: Response }>;
  return call(post.call(api, path, init));
}
