// The shared date formatters (docs/SPEC.md §5.2): a day is the same day on every clock, and a moment is
// written with its day and its time.
import fc from 'fast-check';
import { describe, expect, it } from 'vitest';

import { formatDateTime, formatDay } from './format';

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
