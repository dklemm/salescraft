// What the record screens send on an update and in their filters: the nil id that clears a reference,
// the custom values that changed, and tags typed as a comma-separated list (docs/SPEC.md R-3.3.1,
// R-3.3.4, R-3.3.5, R-3.6.2).

/** The nil id: on an update it removes a reference such as the owner (R-3.3.5). */
export const NIL_ID = '00000000-0000-0000-0000-000000000000';

/** Tags typed as a comma-separated list: trimmed, blanks dropped (the server drops repeats). */
export function parseTags(text: string): string[] {
  return text
    .split(',')
    .map((t) => t.trim())
    .filter((t) => t !== '');
}

/** The custom values that differ from the record's, a cleared one as null (R-3.3.1). */
export function changedCustom(
  before: Readonly<Record<string, unknown>>,
  after: Readonly<Record<string, unknown>>,
): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const [key, value] of Object.entries(after)) {
    const was = before[key] ?? null;
    const now = value ?? null;
    if (JSON.stringify(was) !== JSON.stringify(now)) out[key] = now;
  }
  return out;
}
