// The shared formatters (docs/SPEC.md §5.2): a day is the same day on every clock, a moment is written
// with its day and its time, and whole numbers and percentages keep their digits in every locale.
import fc from 'fast-check';
import { describe, expect, it } from 'vitest';

import {
  formatDateTime,
  formatDay,
  formatInteger,
  formatList,
  formatPercent,
  formatRelative,
  localDay,
} from './format';
import { LOCALES } from './locales';

const days = fc
  .date({ min: new Date('1900-01-01T00:00:00Z'), max: new Date('2999-12-31T00:00:00Z'), noInvalidDate: true })
  .map((d) => d.toISOString().slice(0, 10));

describe('formatDay', () => {
  it('writes the day itself, whatever the reader’s time zone', () => {
    fc.assert(
      fc.property(days, (day) => {
        const [y, m, d] = day.split('-').map(Number) as [number, number, number];
        const parts = new Intl.DateTimeFormat('en-GB', {
          dateStyle: 'medium',
          timeZone: 'UTC',
        }).formatToParts(new Date(Date.UTC(y, m - 1, d)));
        const text = formatDay('en-GB', day);
        expect(text).toBe(parts.map((p) => p.value).join(''));
        expect(text).toContain(String(d));
        expect(text).toContain(String(y));
      }),
    );
  });

  it('is written for the locale', () => {
    expect(formatDay('en-US', '2026-12-21')).toBe('Dec 21, 2026');
    expect(formatDay('de-DE', '2026-12-21')).toBe('21.12.2026');
  });
});

describe('localDay', () => {
  it('writes the day a moment falls on, on the reader’s clock, as YYYY-MM-DD, and reads back as that day', () => {
    fc.assert(
      fc.property(
        fc.date({
          min: new Date('0001-01-02T00:00:00Z'),
          max: new Date('9999-12-30T00:00:00Z'),
          noInvalidDate: true,
        }),
        (moment) => {
          const day = localDay(moment);
          expect(day).toMatch(/^\d{4}-\d{2}-\d{2}$/);
          const [y = 0, m = 1, d = 1] = day.split('-').map(Number);
          const back = new Date(0);
          back.setFullYear(y, m - 1, d);
          back.setHours(0, 0, 0, 0);
          expect([back.getFullYear(), back.getMonth(), back.getDate()]).toEqual([
            moment.getFullYear(),
            moment.getMonth(),
            moment.getDate(),
          ]);
          expect(moment.getTime()).toBeGreaterThanOrEqual(back.getTime());
        },
      ),
      { numRuns: 1000 },
    );
  });

  it('pads a year before 1000 to four digits', () => {
    const early = new Date(0);
    early.setFullYear(987, 0, 5);
    expect(localDay(early)).toBe('0987-01-05');
  });
});

describe('formatDateTime', () => {
  it('writes a moment with its day and time', () => {
    const iso = '2026-12-21T09:30:00Z';
    const want = new Intl.DateTimeFormat('en-GB', { dateStyle: 'medium', timeStyle: 'short' }).format(
      new Date(iso),
    );
    expect(formatDateTime('en-GB', iso)).toBe(want);
    expect(formatDateTime('en-GB', iso)).toMatch(/\d{2}:\d{2}/);
  });
});

describe('formatInteger', () => {
  it('keeps every digit, in order, in every locale', () => {
    fc.assert(
      fc.property(fc.constantFrom(...LOCALES), fc.integer({ min: 0, max: 10_000_000_000 }), (locale, n) => {
        expect(formatInteger(locale, n).replace(/\D/g, '')).toBe(String(n));
      }),
    );
  });

  it('groups digits as the locale does', () => {
    expect(formatInteger('en-US', 1_500_000)).toBe('1,500,000');
    expect(formatInteger('de-DE', 1_500_000)).toBe('1.500.000');
  });
});

describe('formatPercent', () => {
  it('keeps the whole percentage in every locale', () => {
    fc.assert(
      fc.property(fc.constantFrom(...LOCALES), fc.integer({ min: 0, max: 100 }), (locale, p) => {
        const text = formatPercent(locale, p);
        expect(text.replace(/\D/g, '')).toBe(String(p));
        expect(text).toContain('%');
      }),
    );
  });

  it('is written for the locale', () => {
    expect(formatPercent('en-US', 40)).toBe('40%');
    expect(formatPercent('de-DE', 40)).toBe('40\u00a0%');
  });
});

describe('formatList', () => {
  const names = fc.uniqueArray(fc.stringMatching(/^[a-z]{1,8}\.(com|org)$/u), { minLength: 1, maxLength: 5 });

  it('keeps every name, in order, joined with "and" or with "or"', () => {
    fc.assert(
      fc.property(
        fc.constantFrom(...LOCALES),
        names,
        fc.constantFrom('conjunction', 'disjunction'),
        (locale, items, type) => {
          const text = formatList(locale, items, type);
          let from = 0;
          for (const item of items) {
            const at = text.indexOf(item, from);
            expect(at).toBeGreaterThanOrEqual(from);
            from = at + item.length;
          }
          if (items.length === 1) expect(text).toBe(items[0]);
          else expect(text).toBe(new Intl.ListFormat(locale, { style: 'long', type }).format(items));
        },
      ),
    );
  });

  it('says "or" for one of several, "and" by default', () => {
    expect(formatList('en-US', ['a.com', 'b.org'])).toBe('a.com and b.org');
    expect(formatList('en-US', ['a.com', 'b.org'], 'disjunction')).toBe('a.com or b.org');
  });
});

describe('formatRelative', () => {
  const now = new Date('2026-12-16T12:00:00Z');

  it('says a moment in the largest whole unit, past or to come', () => {
    expect(formatRelative('en-US', '2026-12-16T09:00:00Z', now)).toBe('3 hours ago');
    expect(formatRelative('en-US', '2026-12-22T13:00:00Z', now)).toBe('in 6 days');
    expect(formatRelative('en-US', '2026-12-16T11:55:00Z', now)).toBe('5 minutes ago');
    expect(formatRelative('en-US', '2026-12-16T12:00:20Z', now)).toBe('this minute');
    expect(formatRelative('de-DE', '2026-12-16T09:00:00Z', now)).toBe('vor 3 Stunden');
  });

  it('counts whole days, never saying "yesterday" or "tomorrow" for a day that is not the next one', () => {
    // At 00:30, 25 hours ago was 23:30 the day before yesterday; at 20:00, 40 hours on is noon the day
    // after tomorrow (on every clock: the gaps are what matter, not the zone).
    const halfPastMidnight = new Date(2026, 11, 16, 0, 30);
    const twentyHundred = new Date(2026, 11, 16, 20, 0);
    const before = new Date(halfPastMidnight.getTime() - 25 * 3_600_000).toISOString();
    const after = new Date(twentyHundred.getTime() + 40 * 3_600_000).toISOString();
    expect(formatRelative('en-US', before, halfPastMidnight)).toBe('1 day ago');
    expect(formatRelative('en-US', after, twentyHundred)).toBe('in 1 day');
    expect(formatRelative('de-DE', before, halfPastMidnight)).toBe('vor 1 Tag');
    expect(formatRelative('de-DE', after, twentyHundred)).toBe('in 1 Tag');
    fc.assert(
      fc.property(
        fc.constantFrom(...LOCALES),
        fc.integer({ min: 86_400_000, max: 400 * 86_400_000 }),
        fc.boolean(),
        (locale, offset, past) => {
          const at = new Date(now.getTime() + (past ? -offset : offset)).toISOString();
          const days = Math.trunc(offset / 86_400_000);
          const counted = new Intl.RelativeTimeFormat(locale, { numeric: 'always' }).format(
            past ? -days : days,
            'day',
          );
          expect(formatRelative(locale, at, now)).toBe(counted);
        },
      ),
    );
  });

  it('says every moment in every locale, in the direction it lies', () => {
    fc.assert(
      fc.property(
        fc.constantFrom(...LOCALES),
        fc.integer({ min: -400 * 86_400_000, max: 400 * 86_400_000 }),
        (locale, offset) => {
          const at = new Date(now.getTime() + offset).toISOString();
          const text = formatRelative(locale, at, now);
          expect(text.trim()).not.toBe('');
          // The same distance the other way round is said differently, unless both are "now".
          const back = new Date(now.getTime() - offset).toISOString();
          if (Math.abs(offset) >= 60_000) expect(formatRelative(locale, back, now)).not.toBe(text);
        },
      ),
    );
  });
});
