// axe (WCAG 2.2 A and AA) on every screen, in the light and the dark theme (docs/proposals/design-system.md
// §2, §3.9): the pages before sign-in, with their errors; the signed-in pages; and each overlay open
// (the invite dialog, the member drawer, the revoke confirmation, the palette, the shortcuts, the user
// menu, the line switcher), at desktop width, and the sidebar's drawer at phone width. Each screen is
// opened as a person gets there, then checked once its content has shown.
import type { Page } from '@playwright/test';

import { env } from './env';
import { expect, newEmail, signIn, test, type Api } from './fixtures';
import { memberAction, newLine, openMemberActions, openPalette, openUserMenu, ownName } from './app';

interface Screen {
  name: string;
  /** Signed in as the owner, or signed out. */
  owner: boolean;
  /** At phone width (390 × 844) rather than the projects' 1280 × 800. */
  phone?: boolean;
  /** Opens the screen and waits for what it shows. */
  show: (page: Page, api: Api) => Promise<void>;
}

async function heading(page: Page, path: string, name: string | RegExp): Promise<void> {
  await page.goto(path);
  await expect(page.getByRole('heading', { level: 1, name })).toBeVisible();
}

async function members(page: Page): Promise<void> {
  await heading(page, '/members', 'Members');
  await expect(page.getByRole('table', { name: 'Team' }).getByRole('row').nth(1)).toBeVisible();
}

const screens: Screen[] = [
  { name: 'sign-in', owner: false, show: (p) => heading(p, '/login', 'Sign in') },
  {
    name: 'sign-in with a wrong password',
    owner: false,
    show: async (p) => {
      await heading(p, '/login', 'Sign in');
      // Someone with no account: the owner's own sign-ins stay clear of any limit on failures.
      await p.getByLabel('Email', { exact: true }).fill(newEmail('nobody'));
      await p.getByLabel('Password', { exact: true }).fill('not-the-password-at-all');
      await p.getByRole('button', { name: 'Sign in', exact: true }).click();
      await expect(p.getByRole('alert')).toBeVisible();
    },
  },
  {
    name: 'forgot password',
    owner: false,
    show: (p) => heading(p, '/forgot-password', 'Reset your password'),
  },
  {
    name: 'forgot password, link sent',
    owner: false,
    show: async (p) => {
      await heading(p, '/forgot-password', 'Reset your password');
      await p.getByLabel('Email', { exact: true }).fill(newEmail('nobody'));
      await p.getByRole('button', { name: 'Send link' }).click();
      await expect(p.getByRole('status')).toBeVisible();
    },
  },
  {
    name: 'reset password',
    owner: false,
    show: (p) => heading(p, '/reset-password#token=a-token-from-an-email', 'Choose a new password'),
  },
  {
    name: 'set password without its token',
    owner: false,
    show: async (p) => {
      await heading(p, '/set-password', 'Set your password');
      await expect(p.getByRole('alert')).toBeVisible();
    },
  },
  {
    name: 'accept invitation',
    owner: false,
    show: (p) => heading(p, '/accept-invite#token=a-token-from-an-email', 'Join the workspace'),
  },
  { name: 'Today', owner: true, show: (p) => heading(p, '/', /^Welcome/) },
  { name: 'Members', owner: true, show: members },
  {
    name: 'the invite dialog',
    owner: true,
    show: async (p, api) => {
      // A line to choose, so the chosen lines show.
      await newLine(api, 'Shown');
      await members(p);
      await p.getByRole('button', { name: 'Invite member' }).first().click();
      const dialog = p.getByRole('dialog', { name: 'Invite someone' });
      await dialog.getByRole('radio', { name: 'Only selected business lines' }).click();
      await expect(dialog).toBeVisible();
    },
  },
  {
    name: 'the member drawer',
    owner: true,
    show: async (p, api) => {
      const name = await ownName(api);
      await members(p);
      await memberAction(p, name, 'Change role and access');
      await expect(p.getByRole('dialog', { name: `Role and access for ${name}` })).toBeVisible();
    },
  },
  {
    name: 'the revoke confirmation',
    owner: true,
    show: async (p, api) => {
      const email = newEmail('a11y');
      await api.command('invite.create', { email, role: 'member', allLines: true, businessLines: [] });
      await members(p);
      await p.getByRole('button', { name: `Revoke the invitation for ${email}` }).click();
      await expect(p.getByRole('alertdialog')).toBeVisible();
    },
  },
  {
    name: 'the row menu',
    owner: true,
    show: async (p, api) => {
      await members(p);
      await openMemberActions(p, await ownName(api));
    },
  },
  {
    name: 'the palette',
    owner: true,
    show: async (p) => {
      await heading(p, '/', /^Welcome/);
      await openPalette(p);
    },
  },
  {
    name: 'the shortcuts',
    owner: true,
    show: async (p) => {
      await heading(p, '/', /^Welcome/);
      await p.keyboard.press('?');
      await expect(p.getByRole('dialog', { name: 'Keyboard shortcuts' })).toBeVisible();
    },
  },
  {
    name: 'the user menu with its theme choices',
    owner: true,
    show: async (p) => {
      await heading(p, '/', /^Welcome/);
      await openUserMenu(p);
      await p.getByRole('menuitem', { name: 'Theme' }).click();
      await expect(p.getByRole('menuitemradio', { name: 'Dark', exact: true })).toBeVisible();
    },
  },
  {
    name: 'the line switcher',
    owner: true,
    show: async (p) => {
      await heading(p, '/', /^Welcome/);
      await p.getByRole('button', { name: /, business line$/ }).click();
      await expect(p.getByRole('menuitemradio', { name: 'All lines' })).toBeVisible();
    },
  },
  {
    name: 'Not found',
    owner: true,
    show: async (p) => {
      await p.goto('/no-such-page');
      await expect(p.getByRole('heading', { name: 'Page not found' })).toBeVisible();
    },
  },
  // The CRM's own pages (crm-core), empty here: crm-core's journeys check them with data.
  { name: 'Leads', owner: true, show: (p) => heading(p, '/leads', 'Leads') },
  { name: 'Deals', owner: true, show: (p) => heading(p, '/deals', 'Deals') },
  { name: 'People', owner: true, show: (p) => heading(p, '/people', 'People') },
  { name: 'Organizations', owner: true, show: (p) => heading(p, '/organisations', 'Organizations') },
  { name: 'Settings', owner: true, show: (p) => heading(p, '/settings', 'Settings') },
  // The inbound pages (inbound/10): their journeys check them with data, in one theme.
  { name: 'Import', owner: true, show: (p) => heading(p, '/import', 'Import a CSV') },
  // The lists (inbound/12): its journey checks them with data.
  { name: 'Lists', owner: true, show: (p) => heading(p, '/lists', 'Lists') },
  // The agents' pages (agents/11): agents.spec.ts checks them with data, in one theme.
  { name: 'Approvals', owner: true, show: (p) => heading(p, '/approvals', 'Approvals') },
  {
    name: 'Settings › Agents',
    owner: true,
    show: async (p) => {
      await p.goto('/settings/agents');
      await expect(p.getByRole('heading', { level: 2, name: 'Agents' })).toBeVisible();
    },
  },
  {
    name: 'Settings › Integrations',
    owner: true,
    show: async (p) => {
      await p.goto('/settings/integrations');
      await expect(p.getByRole('heading', { level: 2, name: 'Products' })).toBeVisible();
    },
  },
  // In password mode; oidc.spec.ts checks it, its confirmations and the provider's /login in oidc mode.
  {
    name: 'Settings › Sign-in',
    owner: true,
    show: async (p) => {
      await p.goto('/settings/sign-in');
      await expect(p.getByRole('heading', { level: 2, name: 'Sign-in' })).toBeVisible();
      await expect(p.getByRole('heading', { level: 3, name: 'Identity provider' })).toBeVisible();
      await expect(p.getByLabel('Issuer URL', { exact: true })).toBeVisible();
    },
  },
  { name: 'sign-in at phone width', owner: false, phone: true, show: (p) => heading(p, '/login', 'Sign in') },
  { name: 'Members at phone width', owner: true, phone: true, show: members },
  {
    name: 'the sidebar drawer at phone width',
    owner: true,
    phone: true,
    show: async (p) => {
      await heading(p, '/', /^Welcome/);
      await p.getByRole('button', { name: 'Open the menu' }).click();
      await expect(p.getByRole('dialog').getByRole('navigation')).toBeVisible();
    },
  },
];

for (const theme of ['light', 'dark'] as const) {
  for (const screen of screens) {
    test(`axe: ${screen.name}, ${theme}`, async ({ page, context, api, theme: setTheme, axe }) => {
      if (screen.phone === true) await page.setViewportSize({ width: 390, height: 844 });
      if (screen.owner) await signIn(context.request, env.ownerEmail, env.ownerPassword);
      await setTheme(theme);
      await screen.show(page, api);
      await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
      await axe();
    });
  }
}
