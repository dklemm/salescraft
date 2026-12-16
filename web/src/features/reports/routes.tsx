// The Reports page (docs/SPEC.md R-5.1.27): a path per tab, `/reports` opening the first with the query
// string kept; loaded on first use (app/lazy.tsx). The paths are written out here because a routes
// module imports no feature module eagerly (app/bundle.test.ts); Reports.test.tsx keeps them in step with
// filters.ts's TABS.
import { lazyPage } from '../../app/lazy';
import { Navigate, useRouter, type RouteDef } from '../../app/router';

const ReportsPage = lazyPage(() => import('./ReportsPage').then((m) => m.ReportsPage));

/** `/reports` opens the first tab with the same query string. */
function FirstTab() {
  const { search } = useRouter();
  return <Navigate to={`/reports/pipeline${search}`} />;
}

export const routes: readonly RouteDef[] = [
  { path: '/reports', page: () => <FirstTab /> },
  { path: '/reports/pipeline', page: ({ me }) => <ReportsPage me={me} tab="pipeline" /> },
  { path: '/reports/forecast', page: ({ me }) => <ReportsPage me={me} tab="forecast" /> },
  { path: '/reports/win-loss', page: ({ me }) => <ReportsPage me={me} tab="win-loss" /> },
  { path: '/reports/conversion', page: ({ me }) => <ReportsPage me={me} tab="conversion" /> },
];
