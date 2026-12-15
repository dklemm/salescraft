// The people and organisations pages (docs/SPEC.md R-5.1.10): their lists and each one's page.
// Each page loads on first use (app/lazy.tsx).
import { lazyPage } from '../../app/lazy';
import type { RouteDef } from '../../app/router';

const ContactList = lazyPage(() => import('./ContactList').then((m) => m.ContactList));
const PersonDetail = lazyPage(() => import('./PersonDetail').then((m) => m.PersonDetail));
const OrganisationDetail = lazyPage(() => import('./OrganisationDetail').then((m) => m.OrganisationDetail));

export const routes: readonly RouteDef[] = [
  { path: '/people', page: ({ me }) => <ContactList key="people" kind="person" me={me} /> },
  {
    path: '/people/:id',
    page: ({ me, params }) => <PersonDetail key={params['id']} me={me} id={params['id'] ?? ''} />,
  },
  {
    path: '/organisations',
    page: ({ me }) => <ContactList key="organisations" kind="organisation" me={me} />,
  },
  {
    path: '/organisations/:id',
    page: ({ me, params }) => <OrganisationDetail key={params['id']} me={me} id={params['id'] ?? ''} />,
  },
];
