// The CSV import (docs/SPEC.md R-5.1.20): `/import` for a new file, `/import/:id` for an upload's mapping,
// dry run and result; loaded on first use (app/lazy.tsx).
import { lazyPage } from '../../app/lazy';
import type { RouteDef } from '../../app/router';

const ImportWizard = lazyPage(() => import('./ImportWizard').then((m) => m.ImportWizard));

export const routes: readonly RouteDef[] = [
  { path: '/import', page: () => <ImportWizard /> },
  { path: '/import/:id', page: ({ params }) => <ImportWizard key={params['id']} importId={params['id']} /> },
];
