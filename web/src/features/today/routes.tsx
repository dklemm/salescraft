// Today, the workspace's home page (docs/SPEC.md R-5.1.15).
// The page loads on first use (app/lazy.tsx).
import { lazyPage } from '../../app/lazy';
import type { RouteDef } from '../../app/router';

const Today = lazyPage(() => import('./Today').then((m) => m.Today));

export const routes: readonly RouteDef[] = [{ path: '/', page: ({ me }) => <Today me={me} /> }];
