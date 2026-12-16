// The Insights feed's reads and writes (docs/SPEC.md R-3.13.8, R-5.1.26) as TanStack Query hooks over the
// generated client, and where an insight's scope links to.
import { useInfiniteQuery, useMutation, useQueryClient } from '@tanstack/react-query';

import { call, sendCommand, type Schemas } from '../../api/client';
import { useApi } from '../../api/context';
import { proposalKeys } from '../approvals/api';
import { contactPath } from '../contacts/api';
import { dealPath } from '../deals/api';

export type Insight = Schemas['Insight'];
export type InsightStatus = Insight['status'];
export type Severity = Insight['severity'];

/** Where the feed is. */
export const INSIGHTS_PATH = '/insights';

export const STATUSES: readonly InsightStatus[] = ['new', 'accepted', 'dismissed'];
export const SEVERITIES: readonly Severity[] = ['critical', 'warning', 'info'];

/** The feed's filters, as its address keeps them (`?status=&severity=`), and the switcher's line. */
export interface InsightFilters {
  status?: InsightStatus | undefined;
  severity?: Severity | undefined;
  businessLine?: string | undefined;
}

/** Under the insights' key, which Today's panel shares, so deciding one reads both again. */
export const insightKeys = {
  root: ['insights'] as const,
  list: (f: InsightFilters) => ['insights', 'list', f] as const,
};

/** How many insights a page of the feed holds. */
const PAGE = 20;

/** The insights of the lines the reader may all work in, newest first. */
export function useInsights(filters: InsightFilters) {
  const api = useApi();
  return useInfiniteQuery({
    queryKey: insightKeys.list(filters),
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      call(
        api.GET('/v1/insights', {
          params: {
            query: {
              limit: PAGE,
              ...(filters.status !== undefined && { status: filters.status }),
              ...(filters.severity !== undefined && { severity: filters.severity }),
              ...(filters.businessLine !== undefined && { businessLine: filters.businessLine }),
              ...(pageParam !== undefined && { cursor: pageParam }),
            },
          },
        }),
      ),
    getNextPageParam: (page) => page.nextCursor,
  });
}

/**
 * Accepts an insight with the version read: its suggestions become pending Proposals (R-3.13.8,
 * docs/assumptions/agents.md#a7), so the insights and the proposals are read again.
 */
export function useAcceptInsight() {
  const api = useApi();
  const client = useQueryClient();
  return useMutation({
    mutationFn: (insight: Pick<Insight, 'id' | 'version'>) =>
      sendCommand(api, '/v1/commands/insight.accept', {
        body: { insightId: insight.id },
        version: insight.version,
      }),
    onSettled: () =>
      Promise.all([
        client.invalidateQueries({ queryKey: insightKeys.root }),
        client.invalidateQueries({ queryKey: proposalKeys.root }),
      ]),
  });
}

/** Dismisses an insight with the version read: its suggestions never become Proposals. */
export function useDismissInsight() {
  const api = useApi();
  const client = useQueryClient();
  return useMutation({
    mutationFn: (insight: Pick<Insight, 'id' | 'version'>) =>
      sendCommand(api, '/v1/commands/insight.dismiss', {
        body: { insightId: insight.id },
        version: insight.version,
      }),
    onSettled: () => client.invalidateQueries({ queryKey: insightKeys.root }),
  });
}

/** Where an insight's scope links to: a deal's, person's or organisation's page; else nowhere. */
export function scopePath(i: Pick<Insight, 'scopeType' | 'scopeId'>): string | null {
  if (i.scopeId === undefined) return null;
  switch (i.scopeType) {
    case 'deal':
      return dealPath(i.scopeId);
    case 'person':
    case 'organisation':
      return contactPath(i.scopeType, i.scopeId);
    default:
      return null;
  }
}
