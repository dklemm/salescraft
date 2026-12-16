// The Approvals queue (docs/SPEC.md R-5.1.24): `/approvals`, loaded on first use (app/lazy.tsx). The path
// is written out here because a routes module imports no feature module eagerly (app/bundle.test.ts);
// everything else links through APPROVALS_PATH and approvalsPath (./api), and the Shell and Today tests
// fail if the two part.
import { lazyPage } from '../../app/lazy';
import type { RouteDef } from '../../app/router';

const ApprovalsPage = lazyPage(() => import('./ApprovalsPage').then((m) => m.ApprovalsPage));

export const routes: readonly RouteDef[] = [
  { path: '/approvals', page: ({ me }) => <ApprovalsPage me={me} /> },
];
