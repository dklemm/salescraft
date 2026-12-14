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

/**
 * What a CSP violation event tells: the directive that blocked, what it blocked, and the file whose
 * code caused it (empty or absent when the browser does not say).
 */
export type Violation = Pick<SecurityPolicyViolationEvent, 'effectiveDirective' | 'blockedURI'> &
  Partial<Pick<SecurityPolicyViolationEvent, 'sourceFile'>>;

/** A browser extension's URL scheme: chrome-extension:, moz-extension:, safari-web-extension:, … */
const extensionScheme = /^[a-z][a-z0-9+.-]*-extension:/i;

/**
 * Whether a violation comes from outside the app's own code (docs/SPEC.md §5.3: the app reports its
 * own failures): its code ran from a file that is no web page's (a sourceFile whose scheme is not
 * http or https, such as a browser extension's), or what it blocked is a browser extension's. Those are
 * extensions injecting styles or scripts into the page, not failures of ours.
 */
export function foreignViolation(violation: Violation): boolean {
  if (extensionScheme.test(violation.blockedURI)) return true;
  const source = violation.sourceFile ?? '';
  if (source === '') return false;
  let url: URL;
  try {
    url = new URL(source);
  } catch {
    return false; // not a URL the browser gave us: report it rather than guess
  }
  return url.protocol !== 'http:' && url.protocol !== 'https:';
}

/** A keyword the browser gives instead of a URL for what it blocked: inline, eval, wasm-eval, … */
const blockedKeyword = /^[a-z][a-z-]{0,39}$/;

/**
 * What a CSP violation blocked, without personal data: a URL's origin (never its path or query), the
 * scheme of a URL that has no origin (data:, blob:), or the browser's keyword (inline, eval); anything
 * else is "unknown".
 */
export function blockedOf(blockedURI: string): string {
  if (blockedKeyword.test(blockedURI)) return blockedURI;
  let url: URL;
  try {
    url = new URL(blockedURI);
  } catch {
    return 'unknown';
  }
  return url.origin === 'null' ? url.protocol : url.origin;
}

/** The report of a CSP violation (docs/SPEC.md §5.3): the directive as its name, what was blocked as its message. */
export function violationReport(
  violation: Violation,
  path: string = window.location.pathname,
): Schemas['ClientErrorInput'] {
  return {
    kind: 'csp',
    name: (violation.effectiveDirective || 'unknown').slice(0, 100),
    message: blockedOf(violation.blockedURI).slice(0, 1000),
    path: path.slice(0, 500),
  };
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
  send(api, errorReport(kind, error));
}

/**
 * Sends the report of a CSP violation, like report: once per page load for each directive and what it
 * blocked. A violation means part of the app silently does not work. One from outside the app's own
 * code (foreignViolation: a browser extension's) is not sent.
 */
export function reportViolation(api: Api, violation: Violation): void {
  if (foreignViolation(violation)) return;
  send(api, violationReport(violation));
}

function send(api: Api, body: Schemas['ClientErrorInput']): void {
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
