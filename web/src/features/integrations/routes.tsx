// Settings › Integrations (docs/SPEC.md R-5.1.19): `/settings/integrations`, a section of the settings
// page (features/settings), loaded on first use with it (app/lazy.tsx).
import type { Me } from '../../api/client';
import { lazyPage } from '../../app/lazy';
import type { RouteDef } from '../../app/router';

const SettingsPage = lazyPage(() => import('../settings/Settings').then((m) => m.SettingsPage));
const Integrations = lazyPage(() => import('./Integrations').then((m) => m.Integrations));

function page(me: Me) {
  SettingsPage.preload();
  Integrations.preload();
  return (
    <SettingsPage me={me}>
      <Integrations />
    </SettingsPage>
  );
}

export const routes: readonly RouteDef[] = [{ path: '/settings/integrations', page: ({ me }) => page(me) }];
