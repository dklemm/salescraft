// The browser end-to-end suite (make e2e; docs/proposals/design-system.md §3.9), run by scripts/e2e.sh
// in the runner image (web/e2e/Dockerfile) against the Compose stack. Chromium runs every journey;
// Firefox and WebKit run the journeys tagged @cross. The owner's first password is set once, by the
// setup project, before any of them. The sign-in journeys with the identity provider (oidc.spec.ts)
// run last and alone: they switch the one workspace to its provider, which ends every other password
// session in it and refuses password sign-in until they switch back (R-4.5.31, R-4.5.32).
import { defineConfig, devices } from '@playwright/test';

import { env } from './env';

/** Only the tests whose title matches E2E_GREP, when it is set. */
const narrowed = env.grep === '' ? undefined : new RegExp(env.grep);
/** The @cross journeys, narrowed by E2E_GREP as well (both must match). */
const cross = env.grep === '' ? /@cross/ : new RegExp(`^(?=.*@cross)(?=.*(?:${env.grep}))`);

/** What every browser starts with: the app's origin, a fixed locale, zone and size, no motion. */
const common = {
  baseURL: env.baseURL,
  locale: 'en-US',
  timezoneId: 'UTC',
  colorScheme: 'light',
  viewport: { width: 1280, height: 800 },
  contextOptions: { reducedMotion: 'reduce' },
  trace: 'retain-on-failure',
  screenshot: 'only-on-failure',
} as const;

/**
 * The stack serves the app over plain HTTP on a name of its network (deploy/compose.e2e.yml), which
 * browsers do not count as a secure context; production is HTTPS behind the shared Caddy, which they
 * do. Where a browser allows it, the app's origin counts as secure, so pages behave as in production
 * (without it, Chromium logs that it ignored crmd's Cross-Origin-Opener-Policy header).
 */
const origin = new URL(env.baseURL);
const chromiumSecure = { args: [`--unsafely-treat-insecure-origin-as-secure=${origin.origin}`] };
const firefoxSecure = { firefoxUserPrefs: { 'dom.securecontext.allowlist': origin.hostname } };

/** The journeys that switch the workspace to its identity provider: the project oidc runs them. */
const provider = /oidc\.spec\.ts$/;

export default defineConfig({
  testDir: '.',
  outputDir: 'results/test-output',
  // A failure is investigated, never retried until green (CLAUDE.md "Every failure is ours").
  retries: 0,
  forbidOnly: true,
  fullyParallel: true,
  workers: env.ci ? 2 : 4,
  timeout: 30_000,
  expect: {
    timeout: 10_000,
    // Baselines are made in the runner image, so fonts and rendering are the same everywhere.
    toHaveScreenshot: { animations: 'disabled', caret: 'hide', maxDiffPixelRatio: 0.01 },
  },
  snapshotPathTemplate: '{testDir}/__screenshots__/{projectName}/{testFilePath}/{arg}{ext}',
  reporter: [['list'], ['html', { outputFolder: 'results/report', open: 'never' }]],
  globalSetup: './global-setup.ts',
  use: common,
  projects: [
    // Sets the owner's first password through the link crmd printed; every other project needs it.
    {
      name: 'setup',
      testMatch: /\.setup\.ts$/,
      use: { ...devices['Desktop Chrome'], ...common, launchOptions: chromiumSecure },
    },
    {
      name: 'chromium',
      testMatch: /\.spec\.ts$/,
      testIgnore: provider,
      dependencies: ['setup'],
      ...(narrowed ? { grep: narrowed } : {}),
      use: { ...devices['Desktop Chrome'], ...common, launchOptions: chromiumSecure },
    },
    {
      name: 'firefox',
      testMatch: /\.spec\.ts$/,
      testIgnore: provider,
      dependencies: ['setup'],
      grep: cross,
      use: { ...devices['Desktop Firefox'], ...common, launchOptions: firefoxSecure },
    },
    {
      name: 'webkit',
      testMatch: /\.spec\.ts$/,
      testIgnore: provider,
      dependencies: ['setup'],
      grep: cross,
      // No automatic screenshot: in WebKit Playwright takes it by injecting a <style> (to hide the
      // caret), which the app's CSP blocks and the app reports to crmd as a violation (R-4.2.3). The
      // trace of a failure has the page's screenshots.
      use: { ...devices['Desktop Safari'], ...common, screenshot: 'off' },
    },
    // After every other journey, in Chromium. Keycloak's certificate is one the stack made for itself
    // (deploy/compose.e2e.yml), which crmd trusts and the browser is told to accept.
    {
      name: 'oidc',
      testMatch: provider,
      dependencies: ['chromium', 'firefox', 'webkit'],
      ...(narrowed ? { grep: narrowed } : {}),
      use: {
        ...devices['Desktop Chrome'],
        ...common,
        launchOptions: chromiumSecure,
        ignoreHTTPSErrors: true,
      },
    },
  ],
});
