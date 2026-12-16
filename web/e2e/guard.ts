// What makes a browser test fail besides its own assertions (docs/proposals/design-system.md §3.9;
// CLAUDE.md "Observable, with quiet logs"): any console error or warning, an uncaught page error, a
// Content Security Policy violation, a failed same-origin request and any 5xx answer, in every page of
// a browser context. A test that causes one on purpose declares it (allowConsole); everything else is a
// problem the test's fixture fails it on (fixtures.ts).
import type { BrowserContext, ConsoleMessage, Page, Request, Response } from '@playwright/test';

/** The binding the init script reports CSP violations through. */
const VIOLATION_BINDING = '__e2eCspViolation';

/**
 * The browser's own log line for an answer with a 4xx status (Chromium and WebKit write one for every
 * such answer). A 4xx is an expected outcome the app handles (signed out, a wrong password, not found:
 * CLAUDE.md "expected outcomes ... are never logged as errors"), so its log line is not the app's
 * error; a 5xx answer fails the test by its status (onResponse), whatever the console says.
 */
const CLIENT_ERROR_STATUS_LOG = /^Failed to load resource: the server responded with a status of 4\d\d\b/;

/**
 * A request the page itself gave up (a navigation away, React Query cancelling a stale fetch): not a
 * failure of the server or the network. Chromium says net::ERR_ABORTED, Firefox NS_BINDING_ABORTED,
 * WebKit "cancelled" or, for a load the page abandoned on navigating, "Load request cancelled".
 */
/**
 * WebKit's performance hint for a script it preloaded (a lazy page's chunk and the chunks it imports,
 * which Vite preloads with it) that ran more than "a few seconds" after the page's load event. Under a
 * loaded machine the page chunk can take that long, so the hint comes and goes with timing; it is not
 * an error of the app, which loads and runs the chunk all the same (decision "The browser tests ignore
 * WebKit's unused-preload hint for the app's own chunks"). Only the app's own /assets/ chunks.
 */
const UNUSED_PRELOAD_HINT =
  /^The resource (\S+) was preloaded using link preload but not used within a few seconds from the window's load event\. Please make sure it wasn't preloaded for nothing\.$/;

/** A chunk of the app: a script under /assets/. */
const APP_CHUNK_PATH = /^\/assets\/[\w.-]+\.js$/;

/**
 * Whether a console message is WebKit's unused-preload hint, in its exact words (Chromium's hint opens
 * with the same sentence and then names another fault, a wrong `as` value), for one of the app's
 * chunks on the app's own origin.
 */
export function unusedPreloadHint(text: string, origin: string): boolean {
  const url = UNUSED_PRELOAD_HINT.exec(text)?.[1];
  if (url === undefined || !URL.canParse(url)) return false;
  const u = new URL(url);
  return u.origin === origin && APP_CHUNK_PATH.test(u.pathname);
}

const ABORTED = /ERR_ABORTED|NS_BINDING_ABORTED|^(load request )?cancell?ed$/i;

/** Whether a failed request's reason (request.failure().errorText) says the page abandoned it. */
export function abandoned(reason: string): boolean {
  return ABORTED.test(reason);
}

/**
 * WebKit's warning that a page whose headers ask for cross-origin isolation (crmd's COOP and COEP)
 * is not isolated because plain HTTP is no secure context. The stack serves plain HTTP on a name of
 * its network (deploy/compose.e2e.yml) where production serves HTTPS; Chromium and Firefox are told
 * to count that origin as secure (playwright.config.ts), WebKit cannot be. Declared for http: origins
 * only: over HTTPS the warning would be the app's and fail the test.
 */
const PLAIN_HTTP_ISOLATION_WARNING =
  /^This document is not cross-origin isolated because the document is not a secure context \(cross-origin isolation requires HTTPS\)\./;

/** A URL without its query and fragment, which may carry tokens; relative to the app's origin. */
export function shortURL(url: string, origin: string): string {
  const u = new URL(url);
  const path = u.pathname;
  return u.origin === origin ? path : `${u.origin}${path}`;
}

/** The problems seen in one browser context, and the console messages a test declared it causes. */
export class BrowserGuard {
  readonly #problems: string[] = [];
  readonly #allowed: RegExp[] = [];
  readonly #origin: string;

  private constructor(origin: string) {
    this.#origin = origin;
    if (new URL(origin).protocol === 'http:') this.#allowed.push(PLAIN_HTTP_ISOLATION_WARNING);
  }

  /** Watches every page of the context, those open now and those opened later. */
  static async attach(context: BrowserContext, baseURL: string): Promise<BrowserGuard> {
    const guard = new BrowserGuard(new URL(baseURL).origin);
    await context.exposeBinding(VIOLATION_BINDING, (_source, directive: unknown, blocked: unknown) => {
      guard.#add(`CSP violation: ${String(directive)} blocked ${String(blocked)}`);
    });
    await context.addInitScript((binding) => {
      document.addEventListener(
        'securitypolicyviolation',
        (e) => {
          const report = (window as unknown as Record<string, (d: string, b: string) => void>)[binding];
          report?.(e.effectiveDirective, e.blockedURI);
        },
        true,
      );
    }, VIOLATION_BINDING);
    context.on('response', (response) => {
      guard.#onResponse(response);
    });
    context.on('requestfailed', (request) => {
      guard.#onRequestFailed(request);
    });
    const watch = (page: Page) => {
      page.on('console', (message) => {
        guard.#onConsole(message);
      });
      page.on('pageerror', (error) => {
        guard.#add(`uncaught page error: ${error.name}: ${error.message}`);
      });
    };
    context.pages().forEach(watch);
    context.on('page', watch);
    return guard;
  }

  /** Declares console errors or warnings matching the pattern as caused on purpose by the test. */
  allowConsole(pattern: RegExp): void {
    this.#allowed.push(pattern);
  }

  /** The problems so far. */
  get problems(): readonly string[] {
    return [...this.#problems];
  }

  /** The problems so far, which the guard then forgets (for tests of the guard itself). */
  take(): string[] {
    return this.#problems.splice(0);
  }

  #add(problem: string): void {
    this.#problems.push(problem);
  }

  #onConsole(message: ConsoleMessage): void {
    const type = message.type();
    if (type !== 'error' && type !== 'warning') return;
    const text = message.text();
    if (CLIENT_ERROR_STATUS_LOG.test(text)) return;
    if (type === 'warning' && unusedPreloadHint(text, this.#origin)) return;
    if (this.#allowed.some((pattern) => pattern.test(text))) return;
    this.#add(`console ${type}: ${text}`);
  }

  #onResponse(response: Response): void {
    if (response.status() < 500) return;
    const request = response.request();
    this.#add(
      `${String(response.status())} answer: ${request.method()} ${shortURL(response.url(), this.#origin)}`,
    );
  }

  #onRequestFailed(request: Request): void {
    if (new URL(request.url()).origin !== this.#origin) return;
    const reason = request.failure()?.errorText ?? 'unknown';
    if (abandoned(reason)) return;
    this.#add(`request failed: ${request.method()} ${shortURL(request.url(), this.#origin)} (${reason})`);
  }
}
