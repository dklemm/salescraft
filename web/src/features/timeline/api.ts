// A record's timeline (docs/SPEC.md R-3.7.9) and the writes of the composer and the timeline: notes and
// activities, each one command. After a write the timelines, the activity lists, Today and the deals
// (whose next activity and rotting a done activity changes) are read again.
import { useInfiniteQuery, type QueryKey } from '@tanstack/react-query';

import { catalogueKeys } from '../../api/catalogue';
import { call, type Schemas } from '../../api/client';
import { useApi } from '../../api/context';

export type EntityType = 'deal' | 'person' | 'organisation';
export type Activity = Schemas['Activity'];
export type Note = Schemas['Note'];
export type TimelineItem = Schemas['TimelineItem'];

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
