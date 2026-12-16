// The lists' pure pieces (docs/SPEC.md R-3.11.3, R-3.11.4), as properties (fast-check): a bulk action's
// batches keep every member once, in order, none over the command's limit; a summary is refused exactly
// where the server refuses it (blank, over 2,000 code points, a control character other than a tab or a
// line break); a list's count of a status is its own, "all" its total.
import fc from 'fast-check';

import {
  BATCH,
  batches,
  countOf,
  MEMBER_STATUSES,
  SUMMARY_MAX,
  summaryProblem,
  type MemberCounts,
} from './api';

/** Go's unicode.IsControl, less the tab, line feed and carriage return the server lets through. */
const refused = (c: number) =>
  (c <= 0x1f || (c >= 0x7f && c <= 0x9f)) && c !== 0x09 && c !== 0x0a && c !== 0x0d;

const text = fc.string({ unit: 'binary', maxLength: 60 });

describe('batches', () => {
  it('keeps each id once, in its first place, in batches of at most the limit, all full but the last', () => {
    fc.assert(
      fc.property(
        fc.array(fc.constantFrom('a', 'b', 'c', 'd', 'e', 'f'), { maxLength: 40 }),
        fc.integer({ min: 1, max: 7 }),
        (ids, size) => {
          const out = batches(ids, size);
          expect(out.flat()).toEqual([...new Set(ids)]);
          for (const batch of out) expect(batch.length).toBeGreaterThan(0);
          for (const batch of out.slice(0, -1)) expect(batch).toHaveLength(size);
          expect((out.at(-1) ?? []).length).toBeLessThanOrEqual(size);
        },
      ),
    );
  });

  it('sends up to 500 members a command by default', () => {
    const ids = Array.from({ length: 1201 }, (_, i) => `m-${String(i)}`);
    expect(batches(ids).map((b) => b.length)).toEqual([BATCH, BATCH, 201]);
    expect(batches([])).toEqual([]);
  });
});

describe('summaryProblem', () => {
  it('refuses a blank summary, whatever spaces it holds', () => {
    fc.assert(
      fc.property(fc.string({ unit: fc.constantFrom(' ', '\t', '\n', '\r', ' ', ' ') }), (s) => {
        expect(summaryProblem(s)).toBe('required');
      }),
    );
  });

  it('refuses a summary exactly when it is too long or holds a control character the server refuses', () => {
    const summaries = fc.oneof(
      text,
      fc.string({ unit: 'grapheme', minLength: SUMMARY_MAX - 2, maxLength: SUMMARY_MAX + 2 }),
    );
    fc.assert(
      fc.property(summaries, (s) => {
        const points = Array.from(s);
        const want =
          s.trim() === ''
            ? 'required'
            : points.length > SUMMARY_MAX
              ? 'tooLong'
              : points.some((p) => refused(p.codePointAt(0) ?? 0))
                ? 'control'
                : undefined;
        expect(summaryProblem(s)).toBe(want);
      }),
    );
  });

  it('counts code points, as the server counts runes, so 2,000 emoji pass and 2,001 do not', () => {
    expect(summaryProblem('😀'.repeat(SUMMARY_MAX))).toBeUndefined();
    expect(summaryProblem('😀'.repeat(SUMMARY_MAX + 1))).toBe('tooLong');
    expect(summaryProblem('a\tb\r\nc')).toBeUndefined();
    expect(summaryProblem('a\u0085b')).toBe('control');
  });
});

describe('countOf', () => {
  it('answers each status’s own count and the total for all', () => {
    const count = fc.nat({ max: 1000 });
    fc.assert(
      fc.property(
        fc.tuple(count, count, count, count, count),
        ([toContact, contacted, replied, converted, excluded]) => {
          const counts: MemberCounts = {
            toContact,
            contacted,
            replied,
            converted,
            excluded,
            total: toContact + contacted + replied + converted + excluded,
          };
          expect(MEMBER_STATUSES.map((s) => countOf(counts, s))).toEqual([
            toContact,
            contacted,
            replied,
            converted,
            excluded,
          ]);
          expect(countOf(counts, 'all')).toBe(MEMBER_STATUSES.reduce((n, s) => n + countOf(counts, s), 0));
        },
      ),
    );
  });
});
