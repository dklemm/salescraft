// The harness's own test (docs/proposals/design-system.md §3.9, §5): each condition that must fail a
// browser test does, both as the guard records it (guard.ts) and through the page fixture, which fails
// a test that meets it (test.fail: the test passes only when the guards fixture's teardown fails it,
// after the default context's guard recorded the condition). A declared console message and a clean
// page pass. The fixtures the journeys build on (api, signedIn, mailpit, owner, theme, axe) are run
// once each against the stack, in Chromium. That crmd error lines no test declared fail the run is shown by
// scripts/deploy_test.sh (stack_server_errors). Tagged @cross: the guard is shown to work in every
// browser the suite runs.
import { randomUUID } from 'node:crypto';

import type { Page } from '@playwright/test';

import { env } from './env';
import { expect, test } from './fixtures';
import { abandoned, unusedPreloadHint } from './guard';

/** A condition, how a test causes it, and how the guard names it. */
interface Condition {
  name: string;
  named: RegExp;
  /** Causes the condition on a page showing the app; marker makes what it causes its own. */
  cause: (page: Page, marker: string, expectServerError: (marker: string) => void) => Promise<void>;
}

/** Writes text to the page's console at the level, as the app's own code would. */
async function log(page: Page, level: 'error' | 'warn', text: string): Promise<void> {
  await page.evaluate(
    ([l, t]) => {
      console[l](t); // eslint-disable-line no-console -- the harness makes the page log on purpose
    },
    [level, text] as const,
  );
}

/** Runs action and waits for the report it makes the app send (POST /v1/client-errors) to be answered. */
async function reported(page: Page, action: () => Promise<void>): Promise<void> {
  const answered = page.waitForResponse((r) => r.url().endsWith('/v1/client-errors'));
  await action();
  expect((await answered).status(), 'the app reports what it met to crmd').toBe(204);
}

const conditions: Condition[] = [
  {
    name: 'a console error',
    named: /^console error: e2e-harness-/m,
    cause: async (page, marker) => {
      await log(page, 'error', marker);
    },
  },
  {
    name: 'a console warning',
    named: /^console warning: e2e-harness-/m,
    cause: async (page, marker) => {
      await log(page, 'warn', marker);
    },
  },
  {
    // The app reports it (kind unhandled), so crmd logs it at error level: declared by its message.
    name: 'an uncaught page error',
    named: /^uncaught page error: Error: e2e-harness-/m,
    cause: async (page, marker, expectServerError) => {
      expectServerError(marker);
      await reported(page, async () => {
        await page.evaluate((m) => {
          setTimeout(() => {
            throw new Error(m);
          }, 0);
        }, marker);
      });
    },
  },
  {
    // A <style> element without the page's nonce (R-4.2.3). The app reports it (kind csp) with the
    // page's path, which the test makes its own, so crmd's error line is declared by it.
    name: 'a CSP violation',
    named: /^CSP violation: style-src-elem blocked inline$/m,
    cause: async (page, marker, expectServerError) => {
      expectServerError(marker);
      await reported(page, async () => {
        await page.evaluate((m) => {
          window.history.replaceState(null, '', `/${m}`);
          const style = document.createElement('style');
          style.textContent = 'body { outline: 0 }';
          document.head.append(style);
        }, marker);
      });
    },
  },
  {
    // crmd answers no 5xx on purpose, so the test answers one for a path of its own.
    name: 'a 5xx answer',
    named: /^500 answer: GET \/e2e-harness-/m,
    cause: async (page, marker) => {
      await page.route(`**/${marker}`, (route) => route.fulfill({ status: 500, body: 'failed on purpose' }));
      await page.evaluate(async (m) => {
        await fetch(`/${m}`);
      }, marker);
    },
  },
  {
    name: 'a failed same-origin request',
    named: /^request failed: GET \/e2e-harness-\S+ \(/m,
    cause: async (page, marker) => {
      await page.route(`**/${marker}`, (route) => route.abort('failed'));
      await page.evaluate(async (m) => {
        await fetch(`/${m}`).catch(() => undefined);
      }, marker);
    },
  },
];

// The tests that fail on purpose take no screenshot: in Firefox and WebKit Playwright injects a
// <style> to take one, a CSP violation of its own that the app would report to crmd.
test.use({ screenshot: 'off' });

function newMarker(): string {
  return `e2e-harness-${randomUUID()}`;
}

for (const condition of conditions) {
  test(`@cross the guard names ${condition.name}`, async ({ newContext, expectServerError }) => {
    const { page, guard } = await newContext();
    await page.goto('/login');
    await condition.cause(page, newMarker(), expectServerError);
    await expect.poll(() => guard.problems.join('\n')).toMatch(condition.named);
    guard.take(); // shown: this test's own guard is not what fails it
  });

  test(`@cross the page fixture fails a test that meets ${condition.name}`, async ({
    page,
    guard,
    expectServerError,
  }) => {
    test.fail();
    await page.goto('/login');
    await condition.cause(page, newMarker(), expectServerError);
    try {
      await expect.poll(() => guard.problems.join('\n')).toMatch(condition.named);
    } catch (error) {
      // The default context's guard recorded nothing: the wiring every journey relies on is broken.
      // That is a real failure, not the expected one, which only the guards fixture's teardown makes.
      test.info().expectedStatus = 'passed';
      throw error;
    }
  });
}

test('@cross a page without problems passes', async ({ page }) => {
  await page.goto('/login');
  await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible();
});

test('@cross a console error the test declares passes', async ({ page, guard }) => {
  const marker = newMarker();
  guard.allowConsole(new RegExp(`^${marker}$`));
  await page.goto('/login');
  await log(page, 'error', marker);
  await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible();
  expect(guard.problems).toEqual([]);
});

// A request the page abandoned (a navigation away, a cancelled fetch) is no failure, in the words of
// each engine; one that failed still is. WebKit's "Load request cancelled", for a load cut short by a
// navigation, once failed a journey (members.spec.ts) that met nothing wrong.
test('the guard tells a request the page abandoned from one that failed', () => {
  for (const reason of ['net::ERR_ABORTED', 'NS_BINDING_ABORTED', 'cancelled', 'Load request cancelled']) {
    expect(abandoned(reason), reason).toBe(true);
  }
  for (const reason of [
    'net::ERR_FAILED',
    'net::ERR_CONNECTION_REFUSED',
    'NS_ERROR_FAILURE',
    'NS_ERROR_CONNECTION_REFUSED',
    'Load request failed',
    'Could not connect to the server.',
    'Load request cancelled by a timeout',
    'unknown',
  ]) {
    expect(abandoned(reason), reason).toBe(false);
  }
});

// WebKit's hint that a preloaded chunk of the app ran late is timing, not a fault (it once failed
// leads.spec.ts on a loaded machine); the same hint for another origin's or a non-chunk resource,
// Chromium's hint for a wrong `as` value, and every other warning, still fails a test. The hint for
// another host's /assets/ fails since the decision "The browser tests ignore WebKit's unused-preload
// hint for the app's own chunks" says another origin's hint still fails the test.
test("the guard lets WebKit's unused-preload hint for the app's chunks pass, and nothing else", () => {
  const origin = 'http://crm.e2e.test:8080';
  const hint = (url: string) =>
    `The resource ${url} was preloaded using link preload but not used within a few seconds from the window's load event. Please make sure it wasn't preloaded for nothing.`;
  expect(unusedPreloadHint(hint('http://crm.e2e.test:8080/assets/markdown-DE9zZMYZ.js'), origin)).toBe(true);
  for (const text of [
    hint('https://acme.crm.example/assets/LeadsPage-a1b2.js'),
    hint('https://cdn.example/assets/x.js'),
    hint('https://cdn.example/tracker.js'),
    hint('http://crm.e2e.test:8080/assets/app.css'),
    hint('http://crm.e2e.test:8080/fonts/x.js'),
    hint('not a url'),
    "The resource http://crm.e2e.test:8080/assets/markdown-DE9zZMYZ.js was preloaded using link preload but not used within a few seconds from the window's load event. Please make sure it has an appropriate `as` value and it is preloaded intentionally.",
    'Warning: Each child in a list should have a unique "key" prop.',
    'The resource was preloaded using link preload but not used',
  ]) {
    expect(unusedPreloadHint(text, origin), text).toBe(false);
  }
});

// The fixtures' self-test (docs/proposals/design-system.md §3.9): each runs against the stack, so a
// fault in the harness shows here rather than as a failing journey.
test('the api fixture runs a command, and signedIn invites a member restricted to it through Mailpit', async ({
  api,
  signedIn,
  mailpit,
}) => {
  const line = await api.command<{ id: string }>('business_line.create', {
    name: `E2E line ${randomUUID()}`,
  });
  expect(line.id).toMatch(/^[0-9a-f-]{36}$/);

  const member = await signedIn({ role: 'member', lines: [line.id] });
  await expect(member.page.getByRole('heading', { level: 1, name: /^Welcome/ })).toBeVisible();
  const me = (await (await member.context.request.get('/v1/auth/me')).json()) as {
    role: string;
    access: { allLines: boolean; businessLines: string[] };
  };
  expect(me.role).toBe('member');
  expect(me.access).toEqual({ allLines: false, businessLines: [line.id] });

  await expect(mailpit.link(member.email, '/no-such-page')).rejects.toThrow(
    `holds no link to ${env.baseURL}/no-such-page#token=`,
  );
});

test('the owner fixture is a page signed in as the owner, on Today', async ({ owner }) => {
  await expect(owner).toHaveURL(`${env.baseURL}/`);
  await expect(owner.getByRole('heading', { level: 1, name: /^Welcome/ })).toBeVisible();
});

test('the theme fixture sets the theme the page loads in, and it holds across a reload', async ({
  page,
  theme,
}) => {
  await theme('dark');
  await page.goto('/login');
  await page.reload();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
});

test('the axe fixture passes the sign-in page', async ({ page, axe }) => {
  await page.goto('/login');
  await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible();
  await axe();
});
