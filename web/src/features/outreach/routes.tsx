// Settings › Outreach (docs/SPEC.md R-5.1.25): `/settings/outreach`, a section of the settings page
// (features/settings), loaded on first use with it (app/lazy.tsx). The path is written out here because a
// routes module imports no feature module eagerly (app/bundle.test.ts); everything else links through
// OUTREACH_PATH (./api), and the outreach tests fail if the two part.
import type { Me } from '../../api/client';
import { lazyPage } from '../../app/lazy';
import type { RouteDef } from '../../app/router';

const SettingsPage = lazyPage(() => import('../settings/Settings').then((m) => m.SettingsPage));
const OutreachSettings = lazyPage(() => import('./OutreachSettings').then((m) => m.OutreachSettings));

function outreach(me: Me) {
  SettingsPage.preload();
  OutreachSettings.preload();
  return (
    <SettingsPage me={me}>
      <OutreachSettings />
    </SettingsPage>
  );
}

export const routes: readonly RouteDef[] = [{ path: '/settings/outreach', page: ({ me }) => outreach(me) }];
