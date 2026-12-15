// The deals pages (docs/SPEC.md R-5.1.13, R-5.1.14): the board or list of a pipeline, and each deal's page.
// Each page loads on first use (app/lazy.tsx).
import { lazyPage } from '../../app/lazy';
import type { RouteDef } from '../../app/router';

const DealsPage = lazyPage(() => import('./DealsPage').then((m) => m.DealsPage));
const DealDetail = lazyPage(() => import('./DealDetail').then((m) => m.DealDetail));

export const routes: readonly RouteDef[] = [
  { path: '/deals', page: ({ me }) => <DealsPage me={me} /> },
  {
    path: '/deals/:id',
    page: ({ me, params }) => <DealDetail key={params['id']} me={me} id={params['id'] ?? ''} />,
  },
];
