// Which lead keyboard triage works on (docs/SPEC.md R-5.1.18): `j` and `k` move the current lead down and
// up the list; a lead that leaves the list (qualified out of the "New" tab) hands its place to the lead
// that took it, so triage carries on where it was. Pure, so the moves are property-tested.

/**
 * The lead `delta` rows from the current one, kept within the list. Without a current lead (or one no
 * longer listed), moving down starts at the first and moving up at the last.
 */
export function step(ids: readonly string[], current: string | null, delta: number): string | null {
  if (ids.length === 0) return null;
  const at = current === null ? -1 : ids.indexOf(current);
  if (at < 0) return (delta > 0 ? ids[0] : ids[ids.length - 1]) ?? null;
  return ids[Math.min(Math.max(at + delta, 0), ids.length - 1)] ?? null;
}

/**
 * The current lead once the list changed: the same one while it is listed; otherwise the lead now at
 * its place (the last one when it was at the end); none when nothing is listed or there was none.
 */
export function follow(
  ids: readonly string[],
  before: readonly string[],
  current: string | null,
): string | null {
  if (current === null || ids.includes(current)) return current;
  if (ids.length === 0) return null;
  const was = before.indexOf(current);
  if (was < 0) return null;
  return ids[Math.min(was, ids.length - 1)] ?? null;
}
