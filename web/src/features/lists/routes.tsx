// The prospect lists (docs/SPEC.md R-5.1.21): `/lists` for the lists of a line, `/lists/:id` for a list's
// members; loaded on first use (app/lazy.tsx).
import { lazyPage } from '../../app/lazy';
import type { RouteDef } from '../../app/router';

const ListsPage = lazyPage(() => import('./ListsPage').then((m) => m.ListsPage));
const ListPage = lazyPage(() => import('./ListPage').then((m) => m.ListPage));

export const routes: readonly RouteDef[] = [
  { path: '/lists', page: () => <ListsPage /> },
  { path: '/lists/:id', page: ({ params }) => <ListPage key={params['id']} id={params['id'] ?? ''} /> },
];
