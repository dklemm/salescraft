// The people and organisations pages (docs/SPEC.md R-5.1.10): their lists and each one's page.
import type { RouteDef } from '../../app/router';
import { ContactList } from './ContactList';
import { OrganisationDetail } from './OrganisationDetail';
import { PersonDetail } from './PersonDetail';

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
