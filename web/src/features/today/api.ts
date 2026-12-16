// What Today reads (docs/SPEC.md R-3.7.8, R-5.1.15): the reader's day from GET /v1/today in their time
// zone and the line the switcher shows, and whether the workspace has had its first pipeline, person and
// deal yet (the first-run checklist). Every command that may change one of these reads it again: Today
// is under `today` (activity and deal commands), the first-run reads under the keys of what they count.
import { useQuery } from '@tanstack/react-query';

import { catalogueKeys } from '../../api/catalogue';
import { call, type Schemas } from '../../api/client';
import { useApi } from '../../api/context';
import { readerZone } from '../timeline/api';

export type TodayAnswer = Schemas['Today'];

export const todayKeys = {
  root: ['today'] as const,
  of: (line: string | undefined) => ['today', line ?? 'all'] as const,
  /** Under the people's key, so creating, merging or deleting one reads it again. */
  anyPerson: [...catalogueKeys.people, 'first-run'] as const,
  /** Under the deals' key, so every deal command reads it again. */
  anyDeal: [...catalogueKeys.deals, 'first-run'] as const,
};

/** The reader's day: overdue and today's activities, deals without a next activity, rotting deals. */
export function useToday(businessLine: string | undefined) {
  const api = useApi();
  return useQuery({
    queryKey: todayKeys.of(businessLine),
    queryFn: () =>
      call(
        api.GET('/v1/today', {
          params: {
            query: { tz: readerZone(), ...(businessLine !== undefined && { businessLine }) },
          },
        }),
      ),
  });
}

/** Whether the reader can see at least one person (deleted ones left out). */
export function useAnyPerson(enabled = true) {
  const api = useApi();
  return useQuery({
    queryKey: todayKeys.anyPerson,
    queryFn: async () =>
      (await call(api.GET('/v1/people', { params: { query: { limit: 1 } } }))).people.length > 0,
    enabled,
  });
}

/** Whether the reader can see at least one deal, open or closed (deleted ones left out). */
export function useAnyDeal(enabled = true) {
  const api = useApi();
  return useQuery({
    queryKey: todayKeys.anyDeal,
    queryFn: async () =>
      (await call(api.GET('/v1/deals', { params: { query: { limit: 1 } } }))).deals.length > 0,
    enabled,
  });
}

/** How many new insights Today shows. */
export const INSIGHTS_SHOWN = 5;

/**
 * The newest insights no one has decided yet, of the line the switcher shows (docs/SPEC.md R-3.13.8,
 * R-5.1.15), under the insights' key so deciding one reads it again.
 */
export function useNewInsights(businessLine: string | undefined) {
  const api = useApi();
  return useQuery({
    queryKey: ['insights', 'today', businessLine ?? 'all'],
    queryFn: () =>
      call(
        api.GET('/v1/insights', {
          params: {
            query: {
              status: 'new',
              limit: INSIGHTS_SHOWN,
              ...(businessLine !== undefined && { businessLine }),
            },
          },
        }),
      ),
  });
}
