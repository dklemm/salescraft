// Visual smoke (docs/proposals/design-system.md §3.9): screenshot baselines of the key screens, in the
// light and the dark theme, at 1280 × 800 (sign-in, Today, Members, the invite dialog, the member drawer,
// the palette) and at phone width, 390 × 844 (sign-in, Members). Chromium only; the baselines are made
// in the runner image (make e2e-update), so fonts and rendering match wherever the suite runs.
//
// The screens run against the real app and crmd, signed in as the owner, but the team, the invitations,
// the business lines and what Today reads (a workspace with no pipeline, person, deal or activity yet:
// app.ts, emptyWorkspace) are answered by the test (page.route), and the clock is fixed: the other
// tests add people, lines, pipelines and deals to the same workspace while these run, and a picture
// must not depend on which of them came first.
import type { Page, Route } from '@playwright/test';

import { env } from './env';
import { expect, signIn, test } from './fixtures';
import { emptyWorkspace, memberAction, openPalette } from './app';

/** The moment the pictures are taken at (the invitation's expiry is shown as a date after it). */
const NOW = new Date('2026-06-01T09:00:00Z');

const LINES = [
  {
    id: '00000000-0000-4000-8000-000000000001',
    name: 'Consulting',
    colour: 'indigo',
    defaultCurrency: 'CHF',
    createdAt: '2026-05-01T08:00:00Z',
    version: 1,
  },
  {
    id: '00000000-0000-4000-8000-000000000002',
    name: 'Product',
    colour: 'teal',
    defaultCurrency: 'EUR',
    createdAt: '2026-05-02T08:00:00Z',
    version: 1,
  },
];

/** The team besides the owner, whose own row is crmd's. */
const TEAM = [
  {
    id: '00000000-0000-4000-8000-000000000011',
    userId: '00000000-0000-4000-8000-000000000021',
    name: 'Ada Lovelace',
    email: 'ada@example.com',
    role: 'admin',
    access: { allLines: true, businessLines: [] },
    createdAt: '2026-05-03T08:00:00Z',
    version: 1,
  },
  {
    id: '00000000-0000-4000-8000-000000000012',
    userId: '00000000-0000-4000-8000-000000000022',
    name: 'Grace Hopper',
    email: 'grace@example.com',
    role: 'member',
    access: { allLines: false, businessLines: ['00000000-0000-4000-8000-000000000001'] },
    createdAt: '2026-05-04T08:00:00Z',
    version: 1,
  },
];

const INVITES = [
  {
    id: '00000000-0000-4000-8000-000000000031',
    email: 'new.hire@example.com',
    role: 'member',
    access: { allLines: false, businessLines: ['00000000-0000-4000-8000-000000000002'] },
    createdAt: '2026-05-31T08:00:00Z',
    expiresAt: '2026-06-07T08:00:00Z',
  },
];

function at(path: string): (url: URL) => boolean {
  return (url) => url.pathname === path;
}

async function answer(route: Route, body: unknown): Promise<void> {
  await route.fulfill({ status: 200, contentType: 'application/json', json: body });
}

/** Fixes the clock and what the signed-in screens show (the team, the invitations, the lines, Today). */
async function fixWorld(page: Page): Promise<void> {
  await page.clock.setFixedTime(NOW);
  await emptyWorkspace(page);
  await page.route(at('/v1/business-lines'), (route) => answer(route, { businessLines: LINES }));
  await page.route(at('/v1/invites'), (route) => answer(route, { invites: INVITES }));
  await page.route(at('/v1/members'), async (route) => {
    const real = (await (await route.fetch()).json()) as { members: { email: string }[] };
    const owner = real.members.filter((m) => m.email === env.ownerEmail);
    await answer(route, { members: [...owner, ...TEAM] });
  });
}

/** Takes the picture once the fonts are in and the pointer is out of the way. */
async function picture(page: Page, name: string): Promise<void> {
  await page.mouse.move(0, 0);
  await page.evaluate(async () => {
    await document.fonts.ready;
  });
  await expect(page).toHaveScreenshot(`${name}.png`);
}

async function members(page: Page): Promise<void> {
  await page.goto('/members');
  await expect(page.getByRole('row').filter({ hasText: 'grace@example.com' })).toBeVisible();
  await expect(page.getByRole('row').filter({ hasText: 'new.hire@example.com' })).toBeVisible();
}

for (const theme of ['light', 'dark'] as const) {
  test.describe(`${theme} theme`, () => {
    test.beforeEach(async ({ page, theme: setTheme }) => {
      await setTheme(theme);
      await fixWorld(page);
    });

    test(`sign-in, ${theme}`, async ({ page }) => {
      await page.goto('/login');
      await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible();
      await picture(page, `sign-in-${theme}`);
    });

    test.describe('signed in', () => {
      test.beforeEach(async ({ context }) => {
        await signIn(context.request, env.ownerEmail, env.ownerPassword);
      });

      test(`Today, ${theme}`, async ({ page }) => {
        await page.goto('/');
        await expect(page.getByText('Someone besides you has joined or been invited.')).toBeVisible();
        await expect(page.getByText('None of your open deals is rotting.')).toBeVisible();
        await picture(page, `today-${theme}`);
      });

      test(`Members, ${theme}`, async ({ page }) => {
        await members(page);
        await picture(page, `members-${theme}`);
      });

      test(`the invite dialog, ${theme}`, async ({ page }) => {
        await members(page);
        await page.getByRole('button', { name: 'Invite member' }).click();
        const dialog = page.getByRole('dialog', { name: 'Invite someone' });
        await dialog.getByRole('radio', { name: 'Only selected business lines' }).click();
        await expect(dialog.getByRole('checkbox', { name: 'Product' })).toBeVisible();
        await picture(page, `invite-dialog-${theme}`);
      });

      test(`the member drawer, ${theme}`, async ({ page }) => {
        await members(page);
        await memberAction(page, 'Grace Hopper', 'Change role and access');
        await expect(page.getByRole('dialog', { name: 'Role and access for Grace Hopper' })).toBeVisible();
        await picture(page, `member-drawer-${theme}`);
      });

      test(`the palette, ${theme}`, async ({ page }) => {
        await page.goto('/');
        await expect(page.getByRole('heading', { level: 1, name: /^Welcome/ })).toBeVisible();
        await openPalette(page);
        await expect(page.getByRole('option', { name: 'Switch to Product' })).toBeAttached();
        await picture(page, `palette-${theme}`);
      });
    });

    test.describe('at phone width', () => {
      test.use({ viewport: { width: 390, height: 844 } });

      test(`sign-in at phone width, ${theme}`, async ({ page }) => {
        await page.goto('/login');
        await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible();
        await picture(page, `sign-in-phone-${theme}`);
      });

      test(`Members at phone width, ${theme}`, async ({ page, context }) => {
        await signIn(context.request, env.ownerEmail, env.ownerPassword);
        await members(page);
        await picture(page, `members-phone-${theme}`);
      });
    });
  });
}
