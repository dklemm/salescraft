import { useBusinessLines } from '../../api/queries';
import { ALL_LINES, useSelectedLine } from '../shell/selectedLine';

/** The currency of the last resort, while the workspace has no business line to take one from. */
export const FALLBACK_CURRENCY = 'EUR';

/**
 * The currency a new custom money value of a person or an organisation starts in (the input lets it
 * be changed): the default currency of the line the switcher shows, else of the first line, since
 * people and organisations belong to no line (assumed 2026-12-15, not confirmed).
 */
export function useDefaultCurrency(): string {
  const { line } = useSelectedLine();
  const lines = useBusinessLines().data ?? [];
  const chosen = line === ALL_LINES ? undefined : lines.find((l) => l.id === line);
  return (chosen ?? lines[0])?.defaultCurrency ?? FALLBACK_CURRENCY;
}
