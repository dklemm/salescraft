import { createContext, use } from 'react';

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
