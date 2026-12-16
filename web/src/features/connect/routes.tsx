// The consent page of an MCP client connecting over OAuth (docs/SPEC.md R-3.13.14, R-5.1.22):
// `/connect`, where crmd's /oauth/authorize sends the browser with `#request=<id>` (or `#error=<code>`).
import { lazyPage } from '../../app/lazy';
import type { RouteDef } from '../../app/router';

const Connect = lazyPage(() => import('./Connect').then((m) => m.Connect));

export const routes: readonly RouteDef[] = [{ path: '/connect', page: ({ me }) => <Connect me={me} /> }];
