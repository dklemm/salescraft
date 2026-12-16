// A record's timeline (docs/SPEC.md R-3.7.9) and the writes of the composer and the timeline: notes and
// activities, each one command. After a write the timelines, the activity lists, Today and the deals
// (whose next activity and rotting a done activity changes) are read again. Also the record's audit
// trail, read from the `history` query agents use (R-3.13.9), and the agents' names, which name an
// agent's changes on both.
import { useInfiniteQuery, type QueryKey } from '@tanstack/react-query';
import { useMemo } from 'react';

import { catalogueKeys } from '../../api/catalogue';
import { call, type Me, type Schemas } from '../../api/client';
import { useApi } from '../../api/context';
import { mayConfigure } from '../../ui/people';
import { useAgents } from '../agents/api';

export type EntityType = 'deal' | 'person' | 'organisation';
export type Activity = Schemas['Activity'];
export type Note = Schemas['Note'];
export type TimelineItem = Schemas['TimelineItem'];
export type HistoryEvent = Schemas['HistoryEvent'];

/** The record a timeline and a composer are about; a deal's business line decides its assignees. */
export interface Subject {
  type: EntityType;
  id: string;
  /** The deal's line (activities of people and organisations have none). */
  line?: string | undefined;
}

export const timelineKeys = {
  root: ['timeline'] as const,
  of: (s: Subject): QueryKey => ['timeline', s.type, s.id],
  /** Under the timeline's root, so every write that reads the timelines again reads it again too. */
  audit: (s: Subject): QueryKey => ['timeline', s.type, s.id, 'audit'],
};

/** What a note or activity command may change. */
export const activityChanges: readonly QueryKey[] = [
  timelineKeys.root,
  ['activities'],
  ['today'],
  catalogueKeys.deals,
];

/** The reader's IANA time zone, which decides overdue and today (R-3.7.6). */
export function readerZone(): string {
  return Intl.DateTimeFormat().resolvedOptions().timeZone;
}

/** The links a new note or activity takes: the record it is written on. */
export function linksOf(s: Subject): { dealId?: string; personId?: string; organisationId?: string } {
  switch (s.type) {
    case 'deal':
      return { dealId: s.id };
    case 'person':
      return { personId: s.id };
    case 'organisation':
      return { organisationId: s.id };
  }
}

/** The first page: planned activities, pinned notes and the newest history; then older history. */
export interface TimelinePage {
  planned: Activity[];
  /** The record has more open activities than `planned` holds (the server shows the first 100). */
  plannedMore: boolean;
  pinned: Note[];
  /** The record has more pinned notes than `pinned` holds. */
  pinnedMore: boolean;
  items: TimelineItem[];
  next?: string;
}

/** A record's timeline, a page of history at a time (R-3.7.9). */
export function useTimeline(subject: Subject) {
  const api = useApi();
  return useInfiniteQuery({
    queryKey: timelineKeys.of(subject),
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }): Promise<TimelinePage> => {
      const page = await call(
        api.GET('/v1/timeline', {
          params: {
            query: {
              entityType: subject.type,
              entityId: subject.id,
              tz: readerZone(),
              ...(pageParam !== undefined && { cursor: pageParam }),
            },
          },
        }),
      );
      return {
        planned: page.planned,
        plannedMore: page.plannedMore,
        pinned: page.pinned,
        pinnedMore: page.pinnedMore,
        items: page.items,
        ...(page.nextCursor !== undefined && { next: page.nextCursor }),
      };
    },
    getNextPageParam: (last) => last.next,
  });
}

/** How many events a page of the audit trail holds. */
export const AUDIT_PAGE = 50;

/**
 * A record's audit trail: every command that named it, newest first, a page at a time, from the same
 * `history` query agents read (R-3.13.9), each with who ran it and who approved it.
 */
export function useAuditTrail(subject: Subject) {
  const api = useApi();
  return useInfiniteQuery({
    queryKey: timelineKeys.audit(subject),
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      call(
        api.GET('/v1/analysis/history', {
          params: {
            query: {
              entityType: subject.type,
              entityId: subject.id,
              limit: AUDIT_PAGE,
              ...(pageParam !== undefined && { cursor: pageParam }),
            },
          },
        }),
      ),
    getNextPageParam: (page) => page.nextCursor,
  });
}

/**
 * The workspace's agents' names by id, read for owners and admins only: the agent list is theirs
 * (R-3.13.3), so for a member the map stays empty and an agent is named as one
 * (docs/assumptions/agents.md, agents/15).
 */
export function useAgentNames(me: Pick<Me, 'role'>): ReadonlyMap<string, string> {
  const agents = useAgents({ enabled: mayConfigure(me) });
  return useMemo(() => new Map((agents.data ?? []).map((a) => [a.id, a.name])), [agents.data]);
}
