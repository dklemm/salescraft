// The browser suite's fixtures (docs/proposals/design-system.md §3.9). Every spec imports `test` and
// `expect` from here, never from @playwright/test, so every page it drives is guarded (guard.ts):
//
//   page, context       guarded: the test fails on a console error or warning, an uncaught page error,
//                       a CSP violation, a failed same-origin request or a 5xx answer
//   guard               the default context's guard: guard.allowConsole(/…/) declares what a test causes
//   newContext()        another guarded browser context (a second person), checked like the first
//   expectServerError() declares an error line the test makes crmd log; scripts/e2e.sh fails the run on
//                       every other one, and on a declared one crmd never logged
//   owner               the default page, signed in as the workspace's owner
//   api                 REST commands and queries as the owner, for seeding (business_line.create, …)
//   signedIn({role, lines})  a new person invited through the API and accepted through the Mailpit link
//   mailpit             the latest message to an address, and the link in it (nextLink: once it came)
//   theme(light|dark)   the theme the next page load starts in
//   axe()               no WCAG 2.2 AA violation on the page
import { randomUUID } from 'node:crypto';
import { appendFileSync, mkdirSync } from 'node:fs';
import { dirname, join } from 'node:path';

import AxeBuilder from '@axe-core/playwright';
import {
  test as base,
  expect,
  type APIRequestContext,
  type APIResponse,
  type BrowserContext,
  type Page,
} from '@playwright/test';

import { env } from './env';
import { BrowserGuard } from './guard';

export { expect };

/**
 * Where tests declare the crmd error lines they cause, one fixed string per line; scripts/e2e.sh reads
 * it after the run (stack.sh, stack_server_errors).
 */
export const SERVER_ERRORS_FILE = join(import.meta.dirname, 'results', 'server-errors-expected.txt');

/**
 * The localStorage key of the theme choice: THEME_KEY of src/ui/theme/theme.ts, which this Node code
 * cannot import (it reads window when it loads). The theme journeys of design-system/12 fail if the
 * two part.
 */
const THEME_KEY = 'crm.theme';

/** The WCAG 2.2 level A and AA rules axe checks (docs/proposals/design-system.md §2). */
export const WCAG_TAGS = ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'];

/** A password for people the suite creates: 12 to 128 characters (R-4.5.16). */
export function newPassword(): string {
  return `e2e-${randomUUID()}`;
}

/** A unique email address under example.com (RFC 2606) for one test's person. */
export function newEmail(label: string): string {
  return `${label}-${randomUUID().slice(0, 8)}@e2e.example.com`;
}

/**
 * A client address of the browser context's own, sent as X-Forwarded-For (crmd's ClientIP reads it).
 * In production every person comes from an address of their own; without one, every test of the suite
 * would share the runner's address and its per-address sign-in and report limits.
 */
function clientAddress(): string {
  const bytes = randomUUID().replace(/-/g, '').slice(0, 6);
  const octet = (i: number) => String(parseInt(bytes.slice(i * 2, i * 2 + 2), 16));
  return `10.${octet(0)}.${octet(1)}.${octet(2)}`;
}

/** Throws with the answer's status and body unless it is a success. */
async function ok(response: APIResponse, what: string): Promise<APIResponse> {
  if (!response.ok()) {
    throw new Error(`${what}: HTTP ${String(response.status())}: ${(await response.text()).slice(0, 600)}`);
  }
  return response;
}

/** Signs a request context (a browser context's or a standalone one) in; its cookies carry the session. */
export async function signIn(request: APIRequestContext, email: string, password: string): Promise<void> {
  await ok(await request.post('/v1/auth/login', { data: { email, password } }), `signing ${email} in`);
}

/** REST as one signed-in person: commands with the session's CSRF token, and queries. */
export class Api {
  readonly #request: APIRequestContext;
  readonly #csrf: string;

  private constructor(request: APIRequestContext, csrf: string) {
    this.#request = request;
    this.#csrf = csrf;
  }

  /** The API as the person signed in on the request context. */
  static async of(request: APIRequestContext): Promise<Api> {
    const me = (await (await ok(await request.get('/v1/auth/me'), 'GET /v1/auth/me')).json()) as {
      csrfToken?: string;
    };
    if (me.csrfToken === undefined) throw new Error('GET /v1/auth/me has no csrfToken');
    return new Api(request, me.csrfToken);
  }

  /** Runs a command (POST /v1/commands/<name>) and answers its result. */
  async command<T = Record<string, unknown>>(name: string, body: Record<string, unknown>): Promise<T> {
    const response = await this.#request.post(`/v1/commands/${name}`, {
      data: body,
      headers: { 'X-CSRF-Token': this.#csrf, Origin: env.baseURL },
    });
    return (await (await ok(response, `command ${name}`)).json()) as T;
  }

  /** A query (GET <path>). */
  async get<T = Record<string, unknown>>(path: string): Promise<T> {
    return (await (await ok(await this.#request.get(path), `GET ${path}`)).json()) as T;
  }
}

/** A message as Mailpit's API answers it (the fields the suite reads). */
export interface MailMessage {
  ID: string;
  Subject: string;
  Text: string;
}

/** Mailpit, which catches every email crmd sends on the stack. */
export class Mailpit {
  readonly #request: APIRequestContext;

  constructor(request: APIRequestContext) {
    this.#request = request;
  }

  /** The latest message to the address, waiting up to 20 s for it to arrive. */
  async latestTo(address: string): Promise<MailMessage> {
    let id = '';
    await expect
      .poll(
        async () => {
          const response = await this.#request.get(`${env.mailpitURL}/api/v1/search`, {
            params: { query: `to:"${address}"` },
          });
          const found = (await (await ok(response, 'Mailpit search')).json()) as {
            messages?: { ID: string }[];
          };
          id = found.messages?.[0]?.ID ?? '';
          return id;
        },
        { message: `a message to ${address} in Mailpit`, timeout: 20_000 },
      )
      .not.toBe('');
    const message = await ok(
      await this.#request.get(`${env.mailpitURL}/api/v1/message/${id}`),
      'Mailpit message',
    );
    return (await message.json()) as MailMessage;
  }

  /** The link into the app at the path (…/<path>#token=…) in the latest message to the address. */
  async link(address: string, path: string): Promise<string> {
    const message = await this.latestTo(address);
    const prefix = `${env.baseURL}${path}#token=`;
    const link = message.Text.split(/\s+/).find((word) => word.startsWith(prefix));
    if (link === undefined) {
      throw new Error(`the message "${message.Subject}" to ${address} holds no link to ${prefix}…`);
    }
    return link;
  }

  /**
   * The link at the path once a message holding one is the latest to the address: for a second email
   * to someone who has one already (a reset link after the invitation), waiting up to 20 s.
   */
  async nextLink(address: string, path: string): Promise<string> {
    let link = '';
    await expect
      .poll(
        async () => {
          link = await this.link(address, path).catch(() => '');
          return link;
        },
        { message: `a message to ${address} with a link to ${path}`, timeout: 20_000 },
      )
      .not.toBe('');
    return link;
  }
}

/** A person the suite created: their own browser context and page, signed in. */
export interface Person {
  email: string;
  password: string;
  context: BrowserContext;
  page: Page;
}

/** Who signedIn() invites: their role and, for a member, the business lines (ids) they may work in. */
export interface Invitee {
  role: 'owner' | 'admin' | 'member';
  /** The lines of a member restricted to some; absent: every line. */
  lines?: string[];
  name?: string;
}

interface Fixtures {
  guard: BrowserGuard;
  newContext: () => Promise<{ context: BrowserContext; page: Page; guard: BrowserGuard }>;
  expectServerError: (marker: string) => void;
  mailpit: Mailpit;
  api: Api;
  owner: Page;
  signedIn: (invitee: Invitee) => Promise<Person>;
  theme: (theme: 'light' | 'dark') => Promise<void>;
  axe: (page?: Page) => Promise<void>;
}

/** The problems of each guard, as the failure message names them. */
function expectNoProblems(guards: readonly BrowserGuard[]): void {
  const problems = guards.flatMap((g) => g.problems);
  expect(problems, 'the browser met problems no test declared (web/e2e/guard.ts)').toEqual([]);
}

/** The guards of one test, by browser context. */
type Guards = Map<BrowserContext, BrowserGuard>;

export const test = base.extend<Fixtures & { guards: Guards }>({
  // Every guard of the test, checked once the test and every fixture using a context have ended.
  // eslint-disable-next-line no-empty-pattern -- Playwright reads a fixture's dependencies from this pattern; it has none
  guards: async ({}, use) => {
    const guards: Guards = new Map();
    await use(guards);
    expectNoProblems([...guards.values()]);
  },

  context: async ({ context, guards }, use) => {
    await context.setExtraHTTPHeaders({ 'X-Forwarded-For': clientAddress() });
    guards.set(context, await BrowserGuard.attach(context, env.baseURL));
    await use(context);
  },

  guard: async ({ context, guards }, use) => {
    const guard = guards.get(context);
    if (guard === undefined) throw new Error('the default context has no guard');
    await use(guard);
  },

  // The project's settings (playwright.config.ts) carried over, as the default context has them.
  newContext: async (
    { browser, guards, locale, timezoneId, viewport, colorScheme, contextOptions, ignoreHTTPSErrors },
    use,
  ) => {
    const opened: BrowserContext[] = [];
    await use(async () => {
      const context = await browser.newContext({
        ...contextOptions,
        baseURL: env.baseURL,
        ignoreHTTPSErrors,
        ...(locale === undefined ? {} : { locale }),
        ...(timezoneId === undefined ? {} : { timezoneId }),
        viewport,
        colorScheme,
        extraHTTPHeaders: { 'X-Forwarded-For': clientAddress() },
      });
      opened.push(context);
      const guard = await BrowserGuard.attach(context, env.baseURL);
      guards.set(context, guard);
      return { context, page: await context.newPage(), guard };
    });
    // The guards fixture checks their problems after this teardown: what the pages met stays recorded.
    for (const context of opened) await context.close();
  },

  // eslint-disable-next-line no-empty-pattern -- Playwright reads a fixture's dependencies from this pattern; it has none
  expectServerError: async ({}, use, testInfo) => {
    await use((marker: string) => {
      if (marker.includes('\n') || marker.trim() === '')
        throw new Error('a server error marker is one non-empty line');
      mkdirSync(dirname(SERVER_ERRORS_FILE), { recursive: true });
      appendFileSync(SERVER_ERRORS_FILE, `${marker}\n`);
      testInfo.annotations.push({ type: 'expected crmd error', description: marker });
    });
  },

  mailpit: async ({ playwright }, use) => {
    const request = await playwright.request.newContext();
    await use(new Mailpit(request));
    await request.dispose();
  },

  api: async ({ playwright }, use) => {
    const request = await playwright.request.newContext({
      baseURL: env.baseURL,
      extraHTTPHeaders: { 'X-Forwarded-For': clientAddress() },
    });
    await signIn(request, env.ownerEmail, env.ownerPassword);
    await use(await Api.of(request));
    await request.dispose();
  },

  owner: async ({ page, context }, use) => {
    await signIn(context.request, env.ownerEmail, env.ownerPassword);
    await page.goto('/');
    await use(page);
  },

  signedIn: async ({ api, mailpit, newContext }, use) => {
    await use(async ({ role, lines, name = 'E2E Person' }) => {
      const email = newEmail(role);
      const password = newPassword();
      await api.command('invite.create', {
        email,
        role,
        allLines: lines === undefined,
        businessLines: lines ?? [],
      });
      const link = await mailpit.link(email, '/accept-invite');
      const { context, page } = await newContext();
      await page.goto(link);
      await page.getByLabel('Your name', { exact: true }).fill(name);
      await page.getByLabel('Password', { exact: true }).fill(password);
      await page.getByRole('button', { name: 'Accept invitation' }).click();
      await expect(page).toHaveURL(`${env.baseURL}/`);
      return { email, password, context, page };
    });
  },

  theme: async ({ page }, use) => {
    await use(async (theme) => {
      await page.emulateMedia({ colorScheme: theme });
      await page.addInitScript(
        ([key, value]) => {
          window.localStorage.setItem(key, value);
        },
        [THEME_KEY, theme] as const,
      );
    });
  },

  axe: async ({ page }, use) => {
    await use(async (target = page) => {
      const results = await new AxeBuilder({ page: target }).withTags(WCAG_TAGS).analyze();
      const violations = results.violations.map((v) => ({
        rule: v.id,
        impact: v.impact,
        help: v.help,
        targets: v.nodes.map((n) => n.target.join(' ')),
      }));
      expect(violations, `axe (WCAG 2.2 AA) on ${target.url()}`).toEqual([]);
    });
  },
});
