// The deals pages (docs/SPEC.md R-5.1.13, R-5.1.14): the board or list of a pipeline, and each deal's page.
import type { RouteDef } from '../../app/router';
import { DealDetail } from './DealDetail';
import { DealsPage } from './DealsPage';

export const routes: readonly RouteDef[] = [
  { path: '/deals', page: ({ me }) => <DealsPage me={me} /> },
  {
    path: '/deals/:id',
    page: ({ me, params }) => <DealDetail key={params['id']} me={me} id={params['id'] ?? ''} />,
  },
];
