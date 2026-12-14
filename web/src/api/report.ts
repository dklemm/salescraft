// Failures of the web app that no server log has seen are reported to POST /v1/client-errors, where
// they are logged once (CLAUDE.md "Observable, with quiet logs"; docs/decisions/2026-12-14-client-
// error-reports-go-to-post-v1-client-errors-without-a-s.md).
import { ApiError, type Api, type Schemas } from './client';

export type ReportKind = Schemas['ClientErrorInput']['kind'];

/** The report of an error: its class and message, the page's path (never its query or fragment). */
export function errorReport(
  kind: ReportKind,
  error: unknown,
  path: string = window.location.pathname,
): Schemas['ClientErrorInput'] {
  const e = error instanceof Error ? error : null;
  const message = e?.message ?? (typeof error === 'string' ? error : 'a value that is no Error was thrown');
  const out: Schemas['ClientErrorInput'] = {
    kind,
    name: (e?.name ?? typeof error).slice(0, 100),
    message: message.slice(0, 1000),
    path: path.slice(0, 500),
  };
  if (error instanceof ApiError) {
    out.status = error.status;
    if (error.traceId !== undefined) out.traceId = error.traceId.slice(0, 64);
  }
  return out;
}

/** The most reports one page load sends: an error that keeps changing its message stops there. */
export const maxReportsPerLoad = 20;

/** The reports each API client (one per page load) has sent, by kind, name and message. */
const sent = new WeakMap<Api, Set<string>>();

/**
 * Sends the report, once per page load for each kind, name and message and at most maxReportsPerLoad
 * in all, so an error that repeats (in a timer, an animation frame) does not use up the server's
 * per-address limit with copies of itself and keep the next real failure out of the log. One that
 * fails is dropped: there is no one left to tell.
 */
export function report(api: Api, kind: ReportKind, error: unknown): void {
  const body = errorReport(kind, error);
  let seen = sent.get(api);
  if (seen === undefined) {
    seen = new Set();
    sent.set(api, seen);
  }
  const key = JSON.stringify([body.kind, body.name, body.message]);
  if (seen.has(key) || seen.size >= maxReportsPerLoad) return;
  seen.add(key);
  api.POST('/v1/client-errors', { body }).catch(() => undefined);
}

/**
 * Whether an API failure is one no server log has seen: an answer that was no answer of the API (a
 * proxy's 502 page). Problems of the API were logged by the server (its 500s, once); a request that got
 * no answer at all (status 0) would not get its report through either.
 */
export function unseenByServer(error: unknown): boolean {
  return error instanceof ApiError && error.code === 'network' && error.status !== 0;
}
