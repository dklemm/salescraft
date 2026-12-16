// The leads inbox's reads and writes (docs/SPEC.md R-3.5.1 to R-3.5.6, R-5.1.18) as TanStack Query hooks
// over the generated client: the list of a line's leads, a page at a time; one lead; the counts per line
// and status (the tabs and the navigation's badge). Every write is one command, sent with the version
// read as If-Match. The triage moves (qualify, disqualify, reopen, assign, delete) show at once in the
// lists and are put back when the server refuses them; whatever happens, the leads are read again.
import {
  keepPreviousData,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
  type InfiniteData,
  type QueryKey,
} from '@tanstack/react-query';

import { catalogueKeys } from '../../api/catalogue';
import { call, sendCommand, type CommandCall, type CommandPath, type Schemas } from '../../api/client';
import { useApi } from '../../api/context';
import { timelineKeys } from '../timeline/api';
import { ALL_LINES } from '../shell/selectedLine';

export type Lead = Schemas['Lead'];
export type LeadStatus = Lead['status'];
export type LeadSource = Lead['source'];
export type DisqualifyReason = Schemas['DisqualifyInput']['reason'];
export type InboxCounts = Schemas['InboxCounts'];

/** The statuses in the order a lead goes through them (R-3.5.3). */
export const STATUSES: readonly LeadStatus[] = ['new', 'qualified', 'disqualified', 'converted'];

/** The tabs of the inbox: a status each, then every lead. */
export const TABS = [...STATUSES, 'all'] as const;
export type Tab = (typeof TABS)[number];

export const SOURCES: readonly LeadSource[] = ['manual', 'import', 'ingest', 'agent', 'api'];

/** The reasons a lead is disqualified for, in the order offered (docs/assumptions/inbound.md#a13). */
export const REASONS: readonly DisqualifyReason[] = [
  'not_a_fit',
  'no_budget',
  'no_response',
  'competitor',
  'duplicate',
  'spam',
  'other',
];

/** The most characters a disqualification's note has (R-3.5.3). */
export const NOTE_MAX = 1000;

/** The leads the list asks for at a time (the API's page). */
export const PAGE = 50;

/** What narrows the inbox; the address keeps it (R-5.1.18). */
export interface LeadFilters {
  /** A line's id; absent: every line the reader may see. */
  businessLine?: string | undefined;
  tab: Tab;
  /** true: PQLs only; false: the others; absent: both. */
  pql?: boolean | undefined;
  owner?: string | undefined;
  source?: LeadSource | undefined;
  q?: string | undefined;
}

/** The query parameters of GET /v1/leads for the filters, only those with a value. */
export function leadQuery(f: LeadFilters) {
  const q = (f.q ?? '').trim();
  return {
    ...(f.businessLine !== undefined && { businessLine: f.businessLine }),
    ...(f.tab !== 'all' && { status: f.tab }),
    ...(f.pql !== undefined && { pql: f.pql ? ('true' as const) : ('false' as const) }),
    ...(f.owner !== undefined && { owner: f.owner }),
    ...(f.source !== undefined && { source: f.source }),
    ...(q !== '' && { q }),
  };
}

export type LeadQuery = ReturnType<typeof leadQuery>;

export const leadKeys = {
  root: ['leads'] as const,
  lists: ['leads', 'list'] as const,
  list: (query: LeadQuery): QueryKey => ['leads', 'list', query],
  detail: (id: string): QueryKey => ['leads', 'detail', id],
  signals: (id: string): QueryKey => ['leads', 'signals', id],
  counts: ['leads', 'counts'] as const,
};

/**
 * What a lead command may change: the leads and their counts, the timelines that show its event, and,
 * for a conversion, the deals, people and organisations (the deal and the relationships it opens).
 */
export const leadChanges: readonly QueryKey[] = [
  leadKeys.root,
  timelineKeys.root,
  catalogueKeys.deals,
  catalogueKeys.people,
  catalogueKeys.organisations,
  ['today'],
];

interface ListPage {
  rows: Lead[];
  next?: string;
}
type ListData = InfiniteData<ListPage, string | undefined>;

/** The inbox's leads, PQLs first among the new ones, then newest first, a page at a time. */
export function useLeads(f: LeadFilters) {
  const api = useApi();
  const query = leadQuery(f);
  return useInfiniteQuery({
    queryKey: leadKeys.list(query),
    initialPageParam: undefined as string | undefined,
    placeholderData: keepPreviousData,
    queryFn: async ({ pageParam }): Promise<ListPage> => {
      const page = await call(
        api.GET('/v1/leads', {
          params: { query: { ...query, limit: PAGE, ...(pageParam !== undefined && { cursor: pageParam }) } },
        }),
      );
      return { rows: page.leads, ...(page.nextCursor !== undefined && { next: page.nextCursor }) };
    },
    getNextPageParam: (last) => last.next,
  });
}

/** One lead, deleted or not, with its person and organisation (R-3.5.6). */
export function useLead(id: string | null, placeholder?: Lead) {
  const api = useApi();
  return useQuery({
    queryKey: leadKeys.detail(id ?? ''),
    enabled: id !== null,
    ...(placeholder !== undefined && { placeholderData: placeholder }),
    queryFn: () => call(api.GET('/v1/leads/{id}', { params: { path: { id: id ?? '' } } })),
  });
}

export type Signal = Schemas['Signal'];

/** A lead's product signals, the 50 newest by when they happened (R-3.10.7); none asked for without one. */
export function useLeadSignals(id: string | null) {
  const api = useApi();
  return useQuery({
    queryKey: leadKeys.signals(id ?? ''),
    enabled: id !== null,
    queryFn: async () =>
      (await call(api.GET('/v1/leads/{id}/signals', { params: { path: { id: id ?? '' } } }))).signals,
  });
}

/** The leads in use per line and status (R-3.5.6): the inbox's tabs and the navigation's badge. */
export function useLeadCounts(enabled = true) {
  const api = useApi();
  return useQuery({
    queryKey: leadKeys.counts,
    enabled,
    queryFn: async () => (await call(api.GET('/v1/leads/counts'))).counts,
  });
}

/** The counts of one line, or summed over every line ("all"). */
export function countsOf(counts: readonly InboxCounts[], line: string): Record<LeadStatus | 'all', number> {
  const of = counts.filter((c) => line === ALL_LINES || c.businessLineId === line);
  const sum = (status: LeadStatus) => of.reduce((n, c) => n + c[status], 0);
  const by = {
    new: sum('new'),
    qualified: sum('qualified'),
    disqualified: sum('disqualified'),
    converted: sum('converted'),
  };
  return { ...by, all: by.new + by.qualified + by.disqualified + by.converted };
}

/** What a triage move does to a lead as shown, before the server answers. */
export interface LeadPatch {
  status?: LeadStatus;
  /** The new owner's user id, or null for nobody. */
  ownerId?: string | null;
  /** The lead leaves the inbox (deleted). */
  removed?: boolean;
}

/** Whether a lead with the patch still belongs in a list asked with the query. */
function stillListed(lead: Lead, query: LeadQuery): boolean {
  if (query.status !== undefined && lead.status !== query.status) return false;
  if (query.owner !== undefined && lead.ownerId !== query.owner) return false;
  return true;
}

/** The list with one lead patched as the move will leave it (or gone from it, if it no longer belongs). */
export function patchList(data: ListData, query: LeadQuery, id: string, patch: LeadPatch): ListData {
  return {
    ...data,
    pages: data.pages.map((page) => ({
      ...page,
      rows: page.rows.flatMap((lead) => {
        if (lead.id !== id) return [lead];
        if (patch.removed === true) return [];
        const next: Lead = { ...lead, ...(patch.status !== undefined && { status: patch.status }) };
        if (patch.ownerId === null) delete next.ownerId;
        else if (patch.ownerId !== undefined) next.ownerId = patch.ownerId;
        return stillListed(next, query) ? [next] : [];
      }),
    })),
  };
}

/**
 * Where a lead was in a list before a move: its page, the leads listed after it (so it goes back before
 * the first of them still listed, wherever other moves left them), and the lead as it was.
 */
export interface Place {
  page: number;
  after: readonly string[];
  lead: Lead;
}

/** The lead's place in a list, if the list has it. */
export function placeOf(data: ListData, id: string): Place | undefined {
  const ids = data.pages.flatMap((p) => p.rows.map((l) => l.id));
  const at = ids.indexOf(id);
  if (at < 0) return undefined;
  const page = data.pages.findIndex((p) => p.rows.some((l) => l.id === id));
  const lead = data.pages[page]?.rows.find((l) => l.id === id);
  return lead === undefined ? undefined : { page, after: ids.slice(at + 1), lead };
}

/**
 * The list with one move undone: the lead back at its place as it was, whatever else changed in the
 * list meanwhile (another move still waiting for the server keeps its effect).
 */
export function restoreList(data: ListData, place: Place): ListData {
  const id = place.lead.id;
  const pages = data.pages.map((p) => ({ ...p, rows: p.rows.filter((l) => l.id !== id) }));
  const listed = new Set(pages.flatMap((p) => p.rows.map((l) => l.id)));
  const next = place.after.find((n) => listed.has(n));
  const own = Math.min(place.page, pages.length - 1);
  const nextPage = pages.findIndex((p) => p.rows.some((l) => l.id === next));
  // Before the next lead when it is on the lead's own page (or one before it); else at its page's end.
  const before = nextPage >= 0 && nextPage <= own;
  const at = before ? nextPage : own;
  const target = pages[at];
  if (target === undefined) return data;
  const rows = [...target.rows];
  rows.splice(before ? rows.findIndex((l) => l.id === next) : rows.length, 0, place.lead);
  pages[at] = { ...target, rows };
  return { ...data, pages };
}

/**
 * A lead command whose effect shows at once: the patch is applied to every cached list (a lead that no
 * longer matches a list's tab leaves it), and undone if the server refuses the command (a 409 among
 * them: someone else moved the lead first). Only this move is undone: a refused move puts its own lead
 * back where it was and leaves the effect of other moves still in flight. The leads are read again
 * either way.
 */
export function useLeadMove<P extends CommandPath>(path: P) {
  const api = useApi();
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ call: input }: { call: CommandCall<P>; leadId: string; patch: LeadPatch }) =>
      sendCommand(api, path, input),
    onMutate: async ({ leadId, patch }) => {
      await client.cancelQueries({ queryKey: leadKeys.lists });
      const places: [QueryKey, Place][] = [];
      for (const [key, data] of client.getQueriesData<ListData>({ queryKey: leadKeys.lists })) {
        if (data === undefined) continue;
        const place = placeOf(data, leadId);
        if (place === undefined) continue;
        places.push([key, place]);
        client.setQueryData<ListData>(key, patchList(data, key[2] as LeadQuery, leadId, patch));
      }
      return { places };
    },
    onError: (_error, _input, context) => {
      for (const [key, place] of context?.places ?? []) {
        const data = client.getQueryData<ListData>(key);
        if (data !== undefined) client.setQueryData<ListData>(key, restoreList(data, place));
      }
    },
    onSettled: () => Promise.all(leadChanges.map((queryKey) => client.invalidateQueries({ queryKey }))),
  });
}
