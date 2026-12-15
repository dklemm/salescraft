// What the journeys do in the app, in one place (docs/proposals/design-system.md §3.9): the shell's
// menus, the palette's chord, toasts, a fresh business line. The specs read as the steps of a journey;
// the labels they find things by are the en-US texts (the projects' locale).
import { randomUUID } from 'node:crypto';

import type { Locator, Page } from '@playwright/test';

import { expect, type Api } from './fixtures';

/** A business line of the test's own (business_line.create), with a name no other test shares. */
export async function newLine(api: Api, label = 'Line'): Promise<{ id: string; name: string }> {
  const name = `${label} ${randomUUID().slice(0, 8)}`;
  const line = await api.command<{ id: string }>('business_line.create', { name });
  return { id: line.id, name };
}

/** A person's name of the test's own, so their row and their menus are theirs alone. */
export function newName(label: string): string {
  return `${label} ${randomUUID().slice(0, 8)}`;
}

/** The toast with the text, in the toasts' region (Radix Toast; the shell's ToastProvider). */
export function toast(page: Page, text: string): Locator {
  return page.getByRole('region', { name: /^Notifications/ }).getByText(text, { exact: true });
}

/**
 * Opens the user menu at the foot of the sidebar: its name is the person's, then what it is ("…, account
 * menu"), in en-US unless given.
 */
export async function openUserMenu(page: Page, label = 'account menu'): Promise<void> {
  await page.getByRole('button', { name: new RegExp(`, ${label}$`) }).click();
  await expect(page.getByRole('menu')).toBeVisible();
}

/** Chooses the theme in the user menu (Theme ▸ System / Light / Dark). */
export async function chooseTheme(page: Page, theme: 'System' | 'Light' | 'Dark'): Promise<void> {
  await openUserMenu(page);
  await page.getByRole('menuitem', { name: 'Theme' }).click();
  await page.getByRole('menuitemradio', { name: theme, exact: true }).click();
}

/**
 * Chooses the language in the user menu (Language ▸ the language, named in itself, so found by its
 * lang attribute); the menu's labels are those of the language showing.
 */
export async function chooseLanguage(
  page: Page,
  locale: string,
  labels: { menu: string; language: string } = { menu: 'account menu', language: 'Language' },
): Promise<void> {
  await openUserMenu(page, labels.menu);
  await page.getByRole('menuitem', { name: labels.language }).click();
  await page.locator(`[role="menuitemradio"][lang="${locale}"]`).click();
}

/**
 * The palette's chord as the page announces it on the sidebar's search button (aria-keyshortcuts):
 * Meta+K where the browser says it is on an Apple platform (WebKit's Desktop Safari), Control+K
 * elsewhere.
 */
export async function paletteChord(page: Page): Promise<string> {
  const search = page.getByRole('button', { name: /^Search or jump to/ }).first();
  const chord = await search.getAttribute('aria-keyshortcuts');
  if (chord !== 'Meta+K' && chord !== 'Control+K') {
    throw new Error(`the search button announces ${String(chord)}, not Meta+K or Control+K`);
  }
  return chord.replace(/K$/, 'k');
}

/** Opens the command palette with its chord and answers its search field, focused. */
export async function openPalette(page: Page): Promise<Locator> {
  await page.keyboard.press(await paletteChord(page));
  const palette = page.getByRole('dialog', { name: 'Search or jump to' });
  const field = palette.getByRole('combobox');
  await expect(field).toBeFocused();
  return field;
}

/** Opens the Members page's row action menu of the member with the name. */
export async function openMemberActions(page: Page, name: string): Promise<void> {
  await page.getByRole('button', { name: `Actions for ${name}`, exact: true }).click();
  await expect(page.getByRole('menu')).toBeVisible();
}

/** The Members page's row action menu of the member with the name, then its item. */
export async function memberAction(page: Page, name: string, item: string): Promise<void> {
  await openMemberActions(page, name);
  await page.getByRole('menuitem', { name: item }).click();
}

/** The name of the person the API client is signed in as (GET /v1/auth/me). */
export async function ownName(api: Api): Promise<string> {
  const me = await api.get<{ user: { name: string } }>('/v1/auth/me');
  return me.user.name;
}

/** The names of the business-line switcher's choices, as the person whose page it is sees them. */
export async function switcherChoices(page: Page): Promise<string[]> {
  await page.getByRole('button', { name: /, business line$/ }).click();
  const choices = page.getByRole('menuitemradio');
  await expect(choices.first()).toBeVisible();
  const names = await choices.allInnerTexts();
  await page.keyboard.press('Escape');
  return names.map((n) => n.trim());
}

/** The member with the email, as GET /v1/members answers the owner. */
export async function memberOf(
  api: Api,
  email: string,
): Promise<{ role: string; access: { allLines: boolean; businessLines: string[] } }> {
  const { members } = await api.get<{
    members: { email: string; role: string; access: { allLines: boolean; businessLines: string[] } }[];
  }>('/v1/members');
  const member = members.find((m) => m.email === email);
  if (member === undefined) throw new Error(`${email} is no member`);
  return member;
}

/**
 * Answers the reads that decide what Today shows (docs/SPEC.md R-5.1.15) as a workspace that has no
 * pipeline, person, deal or activity yet: the first-run checklist and four empty lists. The other tests
 * add pipelines, people and deals to the same workspace while a test runs, so a test or a picture of
 * Today's first run must not read the real ones. The day comes from GET /v1/today, the checklist from
 * GET /v1/pipelines, /v1/people and /v1/deals.
 */
export async function emptyWorkspace(page: Page): Promise<void> {
  const reads: Record<string, unknown> = {
    '/v1/today': { overdue: [], today: [], dealsWithoutNextActivity: [], rottingDeals: [] },
    '/v1/pipelines': { pipelines: [] },
    '/v1/people': { people: [] },
    '/v1/deals': { deals: [] },
    // The navigation's new-leads badge (R-5.1.18): none, whatever leads the other tests add.
    '/v1/leads/counts': { counts: [] },
  };
  await page.route(
    (url) => url.pathname in reads,
    (route) =>
      route.request().method() === 'GET'
        ? route.fulfill({ status: 200, json: reads[new URL(route.request().url()).pathname] })
        : route.fallback(),
  );
}
