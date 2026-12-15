// The leads inbox (docs/SPEC.md R-5.1.18): `/leads`, loaded on first use (app/lazy.tsx).
import { lazyPage } from '../../app/lazy';
import type { RouteDef } from '../../app/router';

const LeadsPage = lazyPage(() => import('./LeadsPage').then((m) => m.LeadsPage));

export const routes: readonly RouteDef[] = [{ path: '/leads', page: ({ me }) => <LeadsPage me={me} /> }];
