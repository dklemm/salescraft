// Settings › Agents (docs/SPEC.md R-5.1.23): `/settings/agents`, the workspace's agents, and
// `/settings/agents/:id`, one agent on a tab (`?tab=`). Sections of the settings page (features/settings),
// loaded on first use with it (app/lazy.tsx). The paths are written out here because a routes module
// imports no feature module eagerly (app/bundle.test.ts); everything else links through AGENTS_PATH and
// agentPath (./api), and the agents tests fail if the two part.
import type { Me } from '../../api/client';
import { lazyPage } from '../../app/lazy';
import type { RouteDef } from '../../app/router';

const SettingsPage = lazyPage(() => import('../settings/Settings').then((m) => m.SettingsPage));
const AgentsPage = lazyPage(() => import('./AgentsPage').then((m) => m.AgentsPage));
const AgentPage = lazyPage(() => import('./AgentPage').then((m) => m.AgentPage));

function agents(me: Me) {
  SettingsPage.preload();
  AgentsPage.preload();
  return (
    <SettingsPage me={me}>
      <AgentsPage />
    </SettingsPage>
  );
}

function agent(me: Me, id: string) {
  SettingsPage.preload();
  AgentPage.preload();
  return (
    <SettingsPage me={me}>
      <AgentPage id={id} />
    </SettingsPage>
  );
}

export const routes: readonly RouteDef[] = [
  { path: '/settings/agents', page: ({ me }) => agents(me) },
  { path: '/settings/agents/:id', page: ({ me, params }) => agent(me, params['id'] ?? '') },
];
