// Global search (docs/SPEC.md R-3.3.9): GET /v1/search?q= answers up to five people, organisations and
// deals each, typo-tolerant, of the lines the reader may see. The palette asks with what is typed,
// once typing pauses.
import { keepPreviousData, useQuery } from '@tanstack/react-query';

import { call, type Schemas } from '../../api/client';
import { useApi } from '../../api/context';

export type SearchAnswer = Schemas['SearchOutput'];

/** The most characters a search term may have (R-3.3.9). */
export const TERM_MAX = 100;

/**
 * The term sent for what is typed: without surrounding spaces, control characters (the server refuses
 * them) turned into spaces, at most TERM_MAX characters; "" when there is nothing to search for.
 */
export function searchTerm(typed: string): string {
  // eslint-disable-next-line no-control-regex -- control characters are what this removes
  const cleaned = typed.replace(/[\u0000-\u001f\u007f-\u009f]/g, ' ').trim();
  // The server counts characters as Unicode code points.
  return Array.from(cleaned).slice(0, TERM_MAX).join('').trim();
}

export const searchKeys = {
  of: (term: string) => ['search', term] as const,
};

/** The records matching the term; nothing is asked for an empty one. */
export function useSearch(term: string) {
  const api = useApi();
  return useQuery({
    queryKey: searchKeys.of(term),
    queryFn: () => call(api.GET('/v1/search', { params: { query: { q: term } } })),
    enabled: term !== '',
    // The last answer stays while the next is on its way, so the results do not flicker as one types.
    placeholderData: keepPreviousData,
    staleTime: 30_000,
  });
}
