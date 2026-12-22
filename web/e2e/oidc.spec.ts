// The sign-in journeys with an identity provider (docs/proposals/auth.md §5; R-4.5.18 to R-4.5.35,
// R-5.1.1, R-5.1.3, R-5.1.28), against the stack's Keycloak (deploy/compose.e2e.yml): the owner sets the
// provider up, checks it with a test sign-in and switches the workspace to it; a newcomer signs in and
// sees no lines until an admin gives them one; someone outside the allowed domains is refused; removing
// a member blocks them and letting them back in works; the owner switches back to passwords. axe checks
// the screens only this journey reaches (docs/SPEC.md §4.6), in both themes: Settings › Sign-in in the
// provider's mode, the switch, remove and let-back-in confirmations, the Blocked table, and the
// sign-in page that offers only the provider, with and without its refusal.
//
// One journey, in its steps, because the workspace is the suite's only one: once it signs in with the
// provider, password sign-in is refused, so nothing may run beside it (the project oidc runs it after
// every other journey, playwright.config.ts) and it ends where it began, in password mode.
import { request as playwrightRequest, type Page } from '@playwright/test';

import { env } from './env';
import { expect, test } from './fixtures';
import { memberAction, newLine, switcherChoices, toast } from './app';

/** The stack's Keycloak realm, its confidential client and its users (deploy/compose.e2e.yml). */
const keycloak = {
  issuer: 'https://keycloak.e2e.test:8443/realms/crm',
  clientId: 'crm-confidential',
  clientSecret: 'crm-confidential-secret',
  /** The name the sign-in button shows. */
  name: 'Keycloak',
};

interface ProviderUser {
  username: string;
  password: string;
  name: string;
}

/** The owner's account at the provider, linked by the check; its email is in the allowed domain. */
const alice: ProviderUser = { username: 'alice', password: 'alice-test-password', name: 'Alice Adams' };
/** A newcomer in the allowed domain (dora@one.test). */
const dora: ProviderUser = { username: 'dora', password: 'dora-test-password', name: 'Dora Diaz' };
/** Verified, but in a domain the workspace doesn't allow (bruno@two.test). */
const bruno: ProviderUser = { username: 'bruno', password: 'bruno-test-password', name: 'Bruno Berg' };

/** Waits until Keycloak serves the realm's discovery document: it starts beside crmd, more slowly. */
async function keycloakReady(): Promise<void> {
  const api = await playwrightRequest.newContext({ ignoreHTTPSErrors: true });
  try {
    await expect
      .poll(
        async () =>
          api.get(`${keycloak.issuer}/.well-known/openid-configuration`, { timeout: 5_000 }).then(
            (r) => r.status(),
            () => 0,
          ),
        { message: `Keycloak at ${keycloak.issuer}`, timeout: 120_000, intervals: [1_000] },
      )
      .toBe(200);
  } finally {
    await api.dispose();
  }
}

/**
 * axe on the page in the light and then the dark theme. No browser here has a theme stored, so the page
 * follows the system's, which emulateMedia switches in place (tokens.css); it ends light, as it began.
 */
async function axeBothThemes(axe: (page?: Page) => Promise<void>, page: Page): Promise<void> {
  await expect(page.locator('html')).not.toHaveAttribute('data-theme');
  for (const colorScheme of ['light', 'dark'] as const) {
    await page.emulateMedia({ colorScheme });
    expect(await page.evaluate(() => window.matchMedia('(prefers-color-scheme: dark)').matches)).toBe(
      colorScheme === 'dark',
    );
    await axe(page);
  }
  await page.emulateMedia({ colorScheme: 'light' });
}

/** Signs in on Keycloak's own page, where the app has just sent the browser. */
async function atProvider(page: Page, user: ProviderUser): Promise<void> {
  await page.waitForURL((url) => url.href.startsWith(`${keycloak.issuer}/`));
  await page.locator('#username').fill(user.username);
  await page.locator('#password').fill(user.password);
  await page.locator('#kc-login').click();
}

/** From a signed-out page: the sign-in page offers only the provider, and its button goes there. */
async function signInWithProvider(page: Page, user?: ProviderUser): Promise<void> {
  await page.goto('/login');
  await expect(page.getByText(`This workspace signs in with ${keycloak.name}.`)).toBeVisible();
  await expect(page.getByLabel('Password', { exact: true })).toBeHidden();
  await page.getByRole('button', { name: `Sign in with ${keycloak.name}` }).click();
  // Without a user, the provider still has the browser signed in and sends it straight back.
  if (user !== undefined) await atProvider(page, user);
}

test('the owner switches sign-in to the provider; people join, are removed, let back in; back to passwords', async ({
  owner,
  api,
  newContext,
  axe,
}) => {
  test.setTimeout(180_000);
  await keycloakReady();

  await test.step('the owner sets up the provider and checks it with a test sign-in', async () => {
    await owner.goto('/settings/sign-in');
    await expect(owner.getByText('People sign in with their email address and password.')).toBeVisible();
    await expect(owner.getByLabel('Redirect URI', { exact: true })).toHaveValue(
      `${env.baseURL}/v1/auth/oidc/callback`,
    );
    await owner.getByLabel('Name on the button', { exact: true }).fill(keycloak.name);
    await owner.getByLabel('Issuer URL', { exact: true }).fill(keycloak.issuer);
    await owner.getByLabel('Client ID', { exact: true }).fill(keycloak.clientId);
    await owner.getByLabel('Client secret', { exact: true }).fill(keycloak.clientSecret);
    const noDomains = owner.getByText(/^With no domains, anyone the provider lets in can join/);
    await expect(noDomains).toBeVisible();
    await owner.getByLabel('Allowed email domains', { exact: true }).fill('one.test');
    await expect(noDomains).toBeHidden();
    // Newcomers get no lines until an admin gives them some (the default).
    await expect(
      owner.getByRole('radiogroup', { name: 'Business lines for newcomers' }).getByRole('radio', {
        name: 'Only selected business lines',
      }),
    ).toBeChecked();

    await owner.getByRole('button', { name: 'Save and check' }).click();
    await atProvider(owner, alice);
    await expect(owner).toHaveURL(`${env.baseURL}/settings/sign-in`);
    await expect(owner.getByText(`Your account is now linked to ${keycloak.name}.`)).toBeVisible();
  });

  await test.step('the owner switches to the provider, told first what happens', async () => {
    await owner.getByRole('button', { name: `Switch to ${keycloak.name}` }).click();
    const confirm = owner.getByRole('alertdialog', { name: `Switch sign-in to ${keycloak.name}?` });
    await expect(confirm).toContainText(
      `Passwords stop working. People sign in with ${keycloak.name}. Everyone ${keycloak.name} lets in with a verified email address in one.test can join.`,
    );
    await axeBothThemes(axe, owner);
    await confirm.getByRole('button', { name: `Switch to ${keycloak.name}` }).click();
    await expect(confirm).toBeHidden();
    await expect(
      owner
        .getByRole('region', { name: /^Notifications/ })
        .getByText(new RegExp(`^Sign-in switched to ${keycloak.name}\\.`)),
    ).toBeVisible();
    await expect(
      owner.getByText(`People sign in with ${keycloak.name}. Passwords don't work in this workspace.`),
    ).toBeVisible();
    await axeBothThemes(axe, owner);

    // Passwords are refused now, the owner's own too; the owner's sessions go on (R-4.5.31).
    const refused = await owner.context().request.post('/v1/auth/login', {
      data: { email: env.ownerEmail, password: env.ownerPassword },
    });
    expect(refused.status()).toBe(403);
    expect(((await refused.json()) as { code?: string }).code).toBe('password_signin_disabled');
  });

  const newcomer = await newContext();
  await test.step('a newcomer signs in with the provider and sees no lines', async () => {
    await signInWithProvider(newcomer.page, dora);
    await expect(newcomer.page).toHaveURL(`${env.baseURL}/`);
    await expect(
      newcomer.page.getByRole('heading', { level: 1, name: `Welcome, ${dora.name}` }),
    ).toBeVisible();
    expect(await switcherChoices(newcomer.page)).toEqual(['All lines']);
  });

  await test.step('someone outside the allowed domains is refused, and not signed in', async () => {
    const outsider = await newContext();
    // The sign-in page that offers only the provider, before and after its refusal.
    await outsider.page.goto('/login');
    await expect(outsider.page.getByRole('button', { name: `Sign in with ${keycloak.name}` })).toBeVisible();
    await axeBothThemes(axe, outsider.page);
    await signInWithProvider(outsider.page, bruno);
    await expect(outsider.page).toHaveURL(`${env.baseURL}/login`);
    await expect(outsider.page.getByRole('alert')).toHaveText(
      "This workspace doesn't accept that account. Sign in with an account whose email address is verified and in a domain the workspace allows.",
    );
    await axeBothThemes(axe, outsider.page);
    expect((await outsider.page.request.get('/v1/auth/me')).status()).toBe(401);
  });

  await test.step('an admin gives the newcomer a line, which they then see', async () => {
    const line = await newLine(api, 'Newcomers');
    await owner.goto('/members');
    await memberAction(owner, dora.name, 'Change role and access');
    const drawer = owner.getByRole('dialog', { name: `Role and access for ${dora.name}` });
    await drawer.getByRole('checkbox', { name: line.name, exact: true }).click();
    await drawer.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(drawer).toBeHidden();
    await expect(toast(owner, `Role and access saved for ${dora.name}.`)).toBeVisible();

    await newcomer.page.reload();
    expect(await switcherChoices(newcomer.page)).toEqual(['All lines', line.name]);
  });

  await test.step('removing the newcomer blocks them: the provider no longer gets them in', async () => {
    await memberAction(owner, dora.name, 'Remove from workspace');
    const confirm = owner.getByRole('alertdialog', { name: `Remove ${dora.name} from the workspace?` });
    await expect(confirm).toContainText(
      `Because this workspace signs in with ${keycloak.name}, they're also blocked`,
    );
    await confirm.getByLabel('Reason (optional)', { exact: true }).fill('Left the team');
    await axeBothThemes(axe, owner);
    await confirm.getByRole('button', { name: 'Remove', exact: true }).click();
    await expect(confirm).toBeHidden();
    await expect(toast(owner, `${dora.name} was removed and blocked.`)).toBeVisible();
    const blocked = owner.getByRole('table', { name: 'Blocked' });
    await expect(blocked.getByRole('row').filter({ hasText: dora.name })).toContainText('Left the team');
    await axeBothThemes(axe, owner);

    // Signed out at once; signing in again (the provider's own session still lives) is refused.
    await newcomer.page.goto('/');
    await expect(newcomer.page).toHaveURL(`${env.baseURL}/login`);
    await signInWithProvider(newcomer.page);
    await expect(newcomer.page).toHaveURL(`${env.baseURL}/login`);
    await expect(newcomer.page.getByRole('alert')).toHaveText(
      'You were removed from this workspace. Ask an owner or admin to let you back in.',
    );
  });

  await test.step('letting them back in: they rejoin on their next sign-in, as a newcomer', async () => {
    await owner.getByRole('button', { name: `Let back in: ${dora.name}` }).click();
    const confirm = owner.getByRole('alertdialog', { name: `Let ${dora.name} back in?` });
    await expect(confirm).toBeVisible();
    await axeBothThemes(axe, owner);
    await confirm.getByRole('button', { name: 'Let back in', exact: true }).click();
    await expect(confirm).toBeHidden();
    await expect(toast(owner, `${dora.name} can join again.`)).toBeVisible();

    await signInWithProvider(newcomer.page);
    await expect(newcomer.page).toHaveURL(`${env.baseURL}/`);
    await expect(
      newcomer.page.getByRole('heading', { level: 1, name: `Welcome, ${dora.name}` }),
    ).toBeVisible();
    expect(await switcherChoices(newcomer.page)).toEqual(['All lines']);
  });

  await test.step('the owner switches back to passwords, and they work again', async () => {
    await owner.goto('/settings/sign-in');
    await owner.getByRole('button', { name: 'Switch to passwords' }).click();
    const confirm = owner.getByRole('alertdialog', { name: 'Switch sign-in back to passwords?' });
    await expect(confirm).toContainText('People sign in with their email address and password again.');
    await axeBothThemes(axe, owner);
    await confirm.getByRole('button', { name: 'Switch to passwords' }).click();
    await expect(confirm).toBeHidden();
    await expect(toast(owner, 'Sign-in switched back to passwords.')).toBeVisible();

    const fresh = await newContext();
    await fresh.page.goto('/login');
    await fresh.page.getByLabel('Email', { exact: true }).fill(env.ownerEmail);
    await fresh.page.getByLabel('Password', { exact: true }).fill(env.ownerPassword);
    await fresh.page.getByRole('button', { name: 'Sign in', exact: true }).click();
    await expect(fresh.page).toHaveURL(`${env.baseURL}/`);
    // The newcomer's session with the provider goes on until it ends (R-4.5.29, R-4.5.31).
    await newcomer.page.reload();
    await expect(
      newcomer.page.getByRole('heading', { level: 1, name: `Welcome, ${dora.name}` }),
    ).toBeVisible();
  });
});
