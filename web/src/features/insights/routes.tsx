// The Insights feed (docs/SPEC.md R-5.1.26): `/insights`, loaded on first use (app/lazy.tsx). The path is
// written out here because a routes module imports no feature module eagerly (app/bundle.test.ts);
// everything else links through INSIGHTS_PATH (./api), and the insights tests fail if the two part.
import { lazyPage } from '../../app/lazy';
import type { RouteDef } from '../../app/router';

const InsightsPage = lazyPage(() => import('./InsightsPage').then((m) => m.InsightsPage));

export const routes: readonly RouteDef[] = [
  { path: '/insights', page: ({ me }) => <InsightsPage me={me} /> },
];
