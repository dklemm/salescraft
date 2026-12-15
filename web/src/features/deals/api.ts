// The deals screens' reads (docs/SPEC.md R-3.6.8) as TanStack Query hooks over the generated client: a
// pipeline's board, the deals list and one deal. Every write is one command (`useCommand`), after which
// the deals answers, the timelines (a deal's events) and Today are read again.
import { keepPreviousData, useInfiniteQuery, useQuery, type QueryKey } from '@tanstack/react-query';

import { catalogueKeys } from '../../api/catalogue';
import { call, type Api, type Schemas } from '../../api/client';
import { useApi } from '../../api/context';
import { pathOf } from '../../app/router';
import { readerZone, timelineKeys } from '../timeline/api';

export type Deal = Schemas['Deal'];
export type Board = Schemas['Board'];
export type BoardColumnData = Schemas['Column'];
export type Stage = Schemas['Stage'];
export type DealStatus = Deal['status'];
export type Role = Schemas['Participant']['role'];

/** The roles a person has on a deal (R-3.6.7), `other` (the default) last. */
export const ROLES: readonly Role[] = [
  'decision_maker',
  'champion',
  'influencer',
  'user',
  'blocker',
  'other',
];

/** The statuses, in the order a deal goes through them. */
export const STATUSES: readonly DealStatus[] = ['open', 'won', 'lost'];

/** The cards of a column the board asks for at a time (the API's default too). */
export const COLUMN_PAGE = 100;

/** The deals of the list view asked for at a time. */
export const LIST_PAGE = 50;

/** What narrows the board's cards and the list (owner and tags; the URL keeps them). */
export interface DealFilters {
  owner?: string | undefined;
  tags?: readonly string[] | undefined;
}

export const dealKeys = {
  board: (pipeline: string, filters: DealFilters, more: Readonly<Record<string, number>>): QueryKey => [
    ...catalogueKeys.deals,
    'board',
    pipeline,
    filters,
    more,
  ],
  list: (query: object): QueryKey => [...catalogueKeys.deals, 'list', query],
  detail: (id: string): QueryKey => [...catalogueKeys.deals, 'detail', id],
};

/**
 * What a deal command may change: every deals answer (boards, lists, a contact's deals), the
 * timelines that show its event, and Today (a deal's flags).
 */
export const dealChanges: readonly QueryKey[] = [catalogueKeys.deals, timelineKeys.root, ['today']];

/** The query parameters of the filters, only those with a value. */
function filterQuery(f: DealFilters) {
  return {
    ...(f.owner !== undefined && { owner: f.owner }),
    ...(f.tags !== undefined && f.tags.length > 0 && { tag: [...f.tags] }),
  };
}

/** One column's next cards after `cursor`. */
async function columnPage(api: Api, pipeline: string, stage: string, cursor: string, filters: DealFilters) {
  const page = await call(
    api.GET('/v1/pipelines/{id}/board', {
      params: {
        path: { id: pipeline },
        query: { ...filterQuery(filters), stage, cursor, limit: COLUMN_PAGE, tz: readerZone() },
      },
    }),
  );
  return page.stages[0];
}

/**
 * A pipeline's board (R-3.6.8): a column per stage with its count and totals, and its first cards; a
 * column given in `more` also has that many further pages of cards ("Show more"). One answer, read
 * again as a whole after a change, so a column keeps the cards it showed.
 */
export function useBoard(pipeline: string, filters: DealFilters, more: Readonly<Record<string, number>>) {
  const api = useApi();
  return useQuery({
    queryKey: dealKeys.board(pipeline, filters, more),
    enabled: pipeline !== '',
    placeholderData: keepPreviousData,
    queryFn: async (): Promise<Board> => {
      const board = await call(
        api.GET('/v1/pipelines/{id}/board', {
          params: {
            path: { id: pipeline },
            query: { ...filterQuery(filters), limit: COLUMN_PAGE, tz: readerZone() },
          },
        }),
      );
      const stages = await Promise.all(
        board.stages.map(async (column) => {
          const deals = [...column.deals];
          let cursor = column.nextCursor;
          for (let page = 0; page < (more[column.stage.id] ?? 0) && cursor !== undefined; page++) {
            const next = await columnPage(api, pipeline, column.stage.id, cursor, filters);
            deals.push(...(next?.deals ?? []));
            cursor = next?.nextCursor;
          }
          return {
            stage: column.stage,
            count: column.count,
            totals: column.totals,
            deals,
            ...(cursor !== undefined && { nextCursor: cursor }),
          };
        }),
      );
      return { ...board, stages };
    },
  });
}

/** What the list view narrows by: the board's filters, the pipeline and a status. */
export interface ListFilters extends DealFilters {
  pipeline: string;
  status?: DealStatus | undefined;
}

/** The deals of a pipeline as a list, newest first, a page at a time (R-3.6.8). */
export function useDealList(f: ListFilters) {
  const api = useApi();
  const query = {
    pipeline: f.pipeline,
    ...filterQuery(f),
    ...(f.status !== undefined && { status: f.status }),
  };
  return useInfiniteQuery({
    queryKey: dealKeys.list(query),
    enabled: f.pipeline !== '',
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const page = await call(
        api.GET('/v1/deals', {
          params: {
            query: {
              ...query,
              limit: LIST_PAGE,
              tz: readerZone(),
              ...(pageParam !== undefined && { cursor: pageParam }),
            },
          },
        }),
      );
      return { rows: page.deals, ...(page.nextCursor !== undefined && { next: page.nextCursor }) };
    },
    getNextPageParam: (last) => last.next,
  });
}

/** One deal, deleted or not, with its flags in the reader's time zone (R-3.6.8, R-3.6.11). */
export function useDeal(id: string) {
  const api = useApi();
  return useQuery({
    queryKey: dealKeys.detail(id),
    queryFn: () => call(api.GET('/v1/deals/{id}', { params: { path: { id }, query: { tz: readerZone() } } })),
  });
}

/** The path of a deal's page. */
export function dealPath(id: string): string {
  return pathOf('/deals/:id', { id });
}

/**
 * The neighbour a card moved to `index` of a column is placed after (R-3.6.3): the card above it once
 * it is there, or none at the top (the server's default place). `cards` is the column as shown before
 * the move, the moved card included when it moves within its own column.
 */
export function neighbours(
  cards: readonly { id: string }[],
  cardId: string,
  index: number,
): { afterDealId?: string } {
  const others = cards.filter((c) => c.id !== cardId);
  const at = Math.min(Math.max(index, 0), others.length);
  const above = others[at - 1];
  return above === undefined ? {} : { afterDealId: above.id };
}
