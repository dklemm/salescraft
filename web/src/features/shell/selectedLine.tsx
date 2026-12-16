import { createContext, use } from 'react';

import { useBusinessLines } from '../../api/queries';

/** The business line the views below the top bar are scoped to: a line's id, or "all". */
export interface SelectedLine {
  line: string;
  select: (line: string) => void;
}

export const ALL_LINES = 'all';

export const SelectedLineContext = createContext<SelectedLine>({ line: ALL_LINES, select: () => undefined });

/** The selected business line (docs/SPEC.md §5.1: the switcher scopes the views below it). */
export function useSelectedLine(): SelectedLine {
  return use(SelectedLineContext);
}

/**
 * The line a form starts on (R-5.1.21 "the switcher's, else the first"): the line wanted (the switcher's,
 * a lead's) when it is one of the reader's lines in use, else the first of them, else '' (none yet, or
 * none at all). An archived line or one out of the reader's access is never offered.
 */
export function useStartLine(wanted: string | undefined): string {
  const lines = useBusinessLines();
  const own = lines.data ?? [];
  if (wanted !== undefined && wanted !== ALL_LINES && own.some((l) => l.id === wanted)) return wanted;
  return own[0]?.id ?? '';
}
