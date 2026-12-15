// The people and organisations screens' reads (docs/SPEC.md R-3.3.6) as TanStack Query hooks over the
// generated client. Every write is one command (`useCommand`), after which the contact answers, the
// timelines and the deals lists are read again: a link, a merge or a relationship changes several.
import { useInfiniteQuery, useQuery, type QueryKey } from '@tanstack/react-query';

import { catalogueKeys } from '../../api/catalogue';
import { call, type Schemas } from '../../api/client';
import { useApi } from '../../api/context';
import { pathOf } from '../../app/router';
import { timelineKeys } from '../timeline/api';

export type ContactKind = 'person' | 'organisation';
export type Person = Schemas['Person'];
export type Organisation = Schemas['Organisation'];
export type OrganisationDetail = Schemas['OrganisationDetail'];
export type Relationship = Schemas['Relationship'];
export type RelationshipStatus = Relationship['status'];
export type ContactBasis = Relationship['contactBasis'];
export type OrganisationSize = NonNullable<Organisation['size']>;

/** The relationship statuses, in the order §3.3 lists them. */
export const STATUSES: readonly RelationshipStatus[] = [
  'prospect',
  'active',
  'customer',
  'former',
  'partner',
  'do_not_contact',
];

/** The contact bases (§3.14), `cold` first: what a new relationship has unless another is chosen. */
export const BASES: readonly ContactBasis[] = ['cold', 'inbound', 'consent', 'existing_customer', 'referral'];

/** The organisation sizes, in employees (R-3.3.3). */
export const SIZES: readonly OrganisationSize[] = [
  '1-10',
  '11-50',
  '51-200',
  '201-500',
  '501-1000',
  '1001-5000',
  '5001+',
];

/** The nil id: on an update it removes the owner (R-3.3.5). */
export const NIL_ID = '00000000-0000-0000-0000-000000000000';

/** The page of a list the screens ask for (the API's default too). */
export const PAGE_SIZE = 50;

/** What narrows a list of people or organisations (all optional; the URL keeps them). */
export interface ContactFilters {
  q?: string | undefined;
  businessLine?: string | undefined;
  status?: RelationshipStatus | undefined;
  owner?: string | undefined;
  country?: string | undefined;
  deleted?: boolean | undefined;
}

export const contactKeys = {
  root: (kind: ContactKind): QueryKey =>
    kind === 'person' ? catalogueKeys.people : catalogueKeys.organisations,
  list: (kind: ContactKind, filters: ContactFilters): QueryKey => [
    ...contactKeys.root(kind),
    'list',
    filters,
  ],
  detail: (kind: ContactKind, id: string): QueryKey => [...contactKeys.root(kind), 'detail', id],
};

/**
 * What a command on a person or organisation may change: both kinds (links and merges touch both),
 * the timelines that show its event, and the deals lists (a merge moves deals).
 */
export const contactChanges: readonly QueryKey[] = [
  catalogueKeys.people,
  catalogueKeys.organisations,
  timelineKeys.root,
  catalogueKeys.deals,
];

/** The query parameters of a list, only those with a value. */
function listQuery(filters: ContactFilters, cursor: string | undefined) {
  return {
    ...(filters.q !== undefined && filters.q.trim() !== '' && { q: filters.q.trim() }),
    ...(filters.businessLine !== undefined && { businessLine: filters.businessLine }),
    ...(filters.status !== undefined && { status: filters.status }),
    ...(filters.owner !== undefined && { owner: filters.owner }),
    ...(filters.country !== undefined && { country: filters.country }),
    ...(filters.deleted === true && { deleted: true }),
    ...(cursor !== undefined && { cursor }),
    limit: PAGE_SIZE,
  };
}

/** People or organisations by name, a page at a time (R-3.3.6). */
export function useContactList(kind: ContactKind, filters: ContactFilters) {
  const api = useApi();
  return useInfiniteQuery({
    queryKey: contactKeys.list(kind, filters),
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }): Promise<{ rows: (Person | Organisation)[]; next?: string }> => {
      const query = listQuery(filters, pageParam);
      if (kind === 'person') {
        const page = await call(api.GET('/v1/people', { params: { query } }));
        return { rows: page.people, ...(page.nextCursor !== undefined && { next: page.nextCursor }) };
      }
      const page = await call(api.GET('/v1/organisations', { params: { query } }));
      return { rows: page.organisations, ...(page.nextCursor !== undefined && { next: page.nextCursor }) };
    },
    getNextPageParam: (last) => last.next,
  });
}

/** One person, deleted or not (R-3.3.6). */
export function usePerson(id: string) {
  const api = useApi();
  return useQuery({
    queryKey: contactKeys.detail('person', id),
    queryFn: () => call(api.GET('/v1/people/{id}', { params: { path: { id } } })),
  });
}

/** One organisation, deleted or not, with the first 100 people who work for it (R-3.3.6). */
export function useOrganisation(id: string) {
  const api = useApi();
  return useQuery({
    queryKey: contactKeys.detail('organisation', id),
    queryFn: () => call(api.GET('/v1/organisations/{id}', { params: { path: { id } } })),
  });
}

/** One person or organisation, as the merge dialog compares them; off while `id` is null. */
export function useContact(kind: ContactKind, id: string | null) {
  const api = useApi();
  return useQuery({
    queryKey: contactKeys.detail(kind, id ?? ''),
    enabled: id !== null,
    queryFn: async (): Promise<Person | OrganisationDetail> => {
      const params = { params: { path: { id: id ?? '' } } };
      return kind === 'person'
        ? call(api.GET('/v1/people/{id}', params))
        : call(api.GET('/v1/organisations/{id}', params));
    },
  });
}

/** The query of a contact's deals: the person's or the organisation's. */
function dealsQuery(kind: ContactKind, id: string) {
  return kind === 'person' ? { person: id } : { organisation: id };
}

/**
 * The deals a person is on, or an organisation's (R-5.1.10): every open one (all their pages), then the
 * closed ones a page at a time, newest first as the API lists them (R-3.6.8), with "Show more".
 */
export function useContactDeals(kind: ContactKind, id: string) {
  const api = useApi();
  const open = useQuery({
    queryKey: [...catalogueKeys.deals, kind, id, 'open'],
    queryFn: async () => {
      const deals: Schemas['Deal'][] = [];
      let cursor: string | undefined;
      do {
        const page = await call(
          api.GET('/v1/deals', {
            params: {
              query: {
                ...dealsQuery(kind, id),
                status: 'open' as const,
                limit: PAGE_SIZE,
                ...(cursor !== undefined && { cursor }),
              },
            },
          }),
        );
        deals.push(...page.deals.filter((d) => d.status === 'open'));
        cursor = page.nextCursor;
      } while (cursor !== undefined);
      return deals;
    },
  });
  // The API filters by one status only, so the closed ones are every deal's pages without the open ones.
  // A page of all deals can hold only open ones (newest first, R-3.6.8): such pages are skipped, so each
  // "Show more" adds at least one closed deal or is the last page.
  const closed = useInfiniteQuery({
    queryKey: [...catalogueKeys.deals, kind, id, 'closed'],
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const rows: Schemas['Deal'][] = [];
      let cursor = pageParam;
      do {
        const page = await call(
          api.GET('/v1/deals', {
            params: {
              query: {
                ...dealsQuery(kind, id),
                limit: PAGE_SIZE,
                ...(cursor !== undefined && { cursor }),
              },
            },
          }),
        );
        rows.push(...page.deals.filter((d) => d.status !== 'open'));
        cursor = page.nextCursor;
      } while (rows.length === 0 && cursor !== undefined);
      return { rows, ...(cursor !== undefined && { next: cursor }) };
    },
    getNextPageParam: (last) => last.next,
  });
  return { open, closed };
}

/**
 * The people whose email address is exactly the one typed, deleted ones too: the duplicate hint of a
 * new person (R-3.3.2). The server normalises addresses; here only case and spaces are ignored.
 */
export function useEmailHolder(email: string) {
  const api = useApi();
  const term = email.trim().toLowerCase();
  return useQuery({
    queryKey: [...catalogueKeys.people, 'holder', term],
    enabled: term.includes('@'),
    queryFn: async () => {
      const page = await call(
        api.GET('/v1/people', { params: { query: { q: term, deleted: true, limit: 5 } } }),
      );
      return page.people.find((p) => p.emails.includes(term)) ?? null;
    },
  });
}

/**
 * The organisation whose domain is exactly the one typed, deleted ones too: the duplicate hint of a new
 * organisation (R-3.3.3). A web address is read as its domain only by the server, on create.
 */
export function useDomainHolder(domain: string) {
  const api = useApi();
  const term = domain.trim().toLowerCase();
  return useQuery({
    queryKey: [...catalogueKeys.organisations, 'holder', term],
    enabled: term.includes('.'),
    queryFn: async () => {
      const page = await call(
        api.GET('/v1/organisations', { params: { query: { q: term, deleted: true, limit: 5 } } }),
      );
      return page.organisations.find((o) => o.domains.includes(term)) ?? null;
    },
  });
}

/** The path of a person's or an organisation's page. */
export function contactPath(kind: ContactKind, id: string): string {
  return pathOf(kind === 'person' ? '/people/:id' : '/organisations/:id', { id });
}
