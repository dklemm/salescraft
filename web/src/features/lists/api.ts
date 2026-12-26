// Prospect lists and logged touches (docs/SPEC.md R-3.11.1 to R-3.11.5, R-5.1.21) as TanStack Query hooks
// over the generated client, and the pure pieces of the screens: the statuses and channels in the order
// they are offered, a list's count of a status, the member ids of a bulk action in the batches a
// command takes, and what is wrong with a touch's summary before it is sent. The server decides
// everything else (who may, what an archived list takes, the outreach rules).
import { keepPreviousData, useInfiniteQuery, useQuery, type QueryKey } from '@tanstack/react-query';

import { catalogueKeys } from '../../api/catalogue';
import { call, type Schemas } from '../../api/client';
import { useApi } from '../../api/context';
import { timelineKeys } from '../timeline/api';

export type ProspectList = Schemas['ListWithCounts'];
/** A member as the list's members answer it: with the outreach rules' answer on the list's channel. */
export type ListMember = Schemas['ProspectListMemberWithOutreach'];
export type MemberStatus = ListMember['status'];
export type Channel = ProspectList['channel'];
export type MemberCounts = Schemas['ProspectListMemberCounts'];

/** The channels a list is worked on and a touch is made on (§3.14's channels), in the order offered. */
export const CHANNELS: readonly Channel[] = ['email', 'phone', 'linkedin', 'sms'];

/** A member's statuses in the order a member goes through them (R-3.11.3). */
export const MEMBER_STATUSES: readonly MemberStatus[] = [
  'to_contact',
  'contacted',
  'replied',
  'converted',
  'excluded',
];

/** The most members one bulk command names (R-3.11.2, R-3.11.3). */
export const BATCH = 500;
/** The most characters of a list's name, its description, an exclusion's reason and a touch's summary. */
export const NAME_MAX = 100;
export const DESCRIPTION_MAX = 2000;
export const REASON_MAX = 500;
export const SUMMARY_MAX = 2000;
/** The members the list page asks for at a time. */
export const PAGE = 50;

/** Where a list's page is. */
export const listPath = (id: string): string => `/lists/${encodeURIComponent(id)}`;
export const LISTS_PATH = '/lists';

const countKey: Record<MemberStatus, keyof MemberCounts> = {
  to_contact: 'toContact',
  contacted: 'contacted',
  replied: 'replied',
  converted: 'converted',
  excluded: 'excluded',
};

/** A list's number of members with the status, or all of them. */
export function countOf(counts: MemberCounts, status: MemberStatus | 'all'): number {
  return status === 'all' ? counts.total : counts[countKey[status]];
}

/** The ids in batches of at most `size`, in their order, each id once (a bulk action over many rows). */
export function batches(ids: readonly string[], size = BATCH): string[][] {
  const unique = [...new Set(ids)];
  const out: string[][] = [];
  for (let i = 0; i < unique.length; i += size) out.push(unique.slice(i, i + size));
  return out;
}

/** Go's unicode.IsControl (C0, DEL and C1) but a tab, a line feed and a carriage return. */
// eslint-disable-next-line no-control-regex -- matching the control characters the server refuses is the point
const CONTROL = /[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f-\u009f]/;

export type SummaryProblem = 'required' | 'tooLong' | 'control';

/**
 * What the server would refuse in a touch's summary (R-3.11.4): blank, over 2,000 characters (code points,
 * as Go counts runes), or a control character other than a tab or a line break. Undefined: it may be sent.
 */
export function summaryProblem(summary: string): SummaryProblem | undefined {
  if (summary.trim() === '') return 'required';
  if (Array.from(summary).length > SUMMARY_MAX) return 'tooLong';
  if (CONTROL.test(summary)) return 'control';
  return undefined;
}

export const listKeys = {
  root: ['prospect-lists'] as const,
  lists: (businessLine: string | undefined, archived: boolean): QueryKey => [
    'prospect-lists',
    'lists',
    businessLine ?? 'all',
    archived,
  ],
  members: (id: string, status: MemberStatus | undefined): QueryKey => [
    'prospect-lists',
    'members',
    id,
    status ?? 'all',
  ],
};

/** What a list command changes: the lists and their counts, and their members. */
export const listChanges: readonly QueryKey[] = [listKeys.root];

/**
 * What a logged touch changes: a member's status (the lists), the timelines that show its activity,
 * Today's lists, and the activity types (the first touch on LinkedIn or SMS registers one; R-3.11.4).
 */
export const touchChanges: readonly QueryKey[] = [
  listKeys.root,
  timelineKeys.root,
  catalogueKeys.activityTypes,
  ['today'],
];

/** The lists of a line (or of every line the reader may see), each with its members counted by status. */
export function useProspectLists(businessLine: string | undefined, archived = false, enabled = true) {
  const api = useApi();
  return useQuery({
    queryKey: listKeys.lists(businessLine, archived),
    enabled,
    placeholderData: keepPreviousData,
    queryFn: async () =>
      (
        await call(
          api.GET('/v1/prospect-lists', {
            params: {
              query: {
                ...(businessLine !== undefined && { businessLine }),
                ...(archived && { archived: true }),
              },
            },
          }),
        )
      ).prospectLists,
  });
}

/**
 * One list, archived or not, as GET /v1/prospect-lists answers it (there is no query of one list):
 * undefined when the reader may see no such list.
 */
export function useProspectList(id: string) {
  const lists = useProspectLists(undefined, true);
  return { ...lists, data: lists.data?.find((l) => l.id === id) };
}

interface MembersPage {
  rows: ListMember[];
  next?: string;
}

/** A list's members in the order they were added (only those with the status, if one is given). */
export function useListMembers(id: string, status: MemberStatus | undefined) {
  const api = useApi();
  return useInfiniteQuery({
    queryKey: listKeys.members(id, status),
    initialPageParam: undefined as string | undefined,
    placeholderData: keepPreviousData,
    queryFn: async ({ pageParam }): Promise<MembersPage> => {
      const page = await call(
        api.GET('/v1/prospect-lists/{id}/members', {
          params: {
            path: { id },
            query: {
              limit: PAGE,
              ...(status !== undefined && { status }),
              ...(pageParam !== undefined && { cursor: pageParam }),
            },
          },
        }),
      );
      return { rows: page.members, ...(page.nextCursor !== undefined && { next: page.nextCursor }) };
    },
    getNextPageParam: (last) => last.next,
  });
}

/** Whom a member is: a person or an organisation, by id. */
export function memberTarget(m: Pick<ListMember, 'personId' | 'organisationId'>): {
  kind: 'person' | 'organisation';
  id: string;
} {
  return m.personId === undefined
    ? { kind: 'organisation', id: m.organisationId ?? '' }
    : { kind: 'person', id: m.personId };
}
