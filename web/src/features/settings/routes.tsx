// The settings pages (docs/SPEC.md R-5.1.8): /settings opens the first section.
// The section list (Settings) and each section load on first use (app/lazy.tsx), together.
import type { Me } from '../../api/client';
import { lazyPage, type LazyPage } from '../../app/lazy';
import { Navigate, type RouteDef } from '../../app/router';

const SettingsPage = lazyPage(() => import('./Settings').then((m) => m.SettingsPage));
const BusinessLines = lazyPage(() => import('./BusinessLines').then((m) => m.BusinessLines));
const Pipelines = lazyPage(() => import('./Pipelines').then((m) => m.Pipelines));
const Products = lazyPage(() => import('./Products').then((m) => m.Products));
const CustomFields = lazyPage(() => import('./CustomFields').then((m) => m.CustomFields));
const ActivityTypes = lazyPage(() => import('./ActivityTypes').then((m) => m.ActivityTypes));
const LostReasons = lazyPage(() => import('./LostReasons').then((m) => m.LostReasons));
const SignIn = lazyPage(() => import('./SignIn').then((m) => m.SignIn));
const LinkOutcome = lazyPage(() => import('./SignIn').then((m) => m.LinkOutcome));

/**
 * A section inside the settings page. Both chunks start loading at once (the section's would otherwise
 * wait for the page's to render it); the settings page shows placeholders for a section still loading,
 * so its header and section list stay.
 */
function section(me: Me, Section: LazyPage<object>) {
  SettingsPage.preload();
  Section.preload();
  return (
    <SettingsPage me={me}>
      <Section />
    </SettingsPage>
  );
}

/**
 * Sign-in reads who is signed in (only owners switch the mode); a member who linked their identity from
 * the user menu comes back here too (R-4.5.28), and sees how it went.
 */
function signIn(me: Me) {
  SettingsPage.preload();
  SignIn.preload();
  return (
    <SettingsPage me={me} forMembers={<LinkOutcome />}>
      <SignIn me={me} />
    </SettingsPage>
  );
}

export const routes: readonly RouteDef[] = [
  { path: '/settings', page: () => <Navigate to="/settings/lines" /> },
  { path: '/settings/lines', page: ({ me }) => section(me, BusinessLines) },
  { path: '/settings/pipelines', page: ({ me }) => section(me, Pipelines) },
  { path: '/settings/products', page: ({ me }) => section(me, Products) },
  { path: '/settings/fields', page: ({ me }) => section(me, CustomFields) },
  { path: '/settings/activity-types', page: ({ me }) => section(me, ActivityTypes) },
  { path: '/settings/lost-reasons', page: ({ me }) => section(me, LostReasons) },
  // The path is written out: a routes module imports no feature module eagerly (app/bundle.test.ts).
  { path: '/settings/sign-in', page: ({ me }) => signIn(me) },
];
