// A value as it was typed a moment ago, for the searches and lookups of the record screens
// (docs/SPEC.md R-5.1.9): it follows its input once typing pauses.
import { useEffect, useState } from 'react';

/** How long typing pauses before the search runs (docs/proposals/crm-core.md §3.5: 150 ms). */
export const SEARCH_DEBOUNCE_MS = 150;

/** A value as it was typed a moment ago: it follows `value` once typing pauses for `ms`. */
export function useDebounced<T>(value: T, ms: number): T {
  const [settled, setSettled] = useState(value);
  useEffect(() => {
    const timer = window.setTimeout(() => {
      setSettled(value);
    }, ms);
    return () => {
      window.clearTimeout(timer);
    };
  }, [value, ms]);
  return settled;
}
