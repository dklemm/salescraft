// Today, the workspace's home page (docs/SPEC.md R-5.1.15).
import type { RouteDef } from '../../app/router';
import { Today } from './Today';

export const routes: readonly RouteDef[] = [{ path: '/', page: ({ me }) => <Today me={me} /> }];
