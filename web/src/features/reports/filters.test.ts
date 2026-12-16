// docs/SPEC.md R-5.1.27 (docs/proposals/reports.md §5 "Web"): the Reports page's filters live in the
// address and come back the same (filters ↔ URL round trip, for any filters); anything else in the address
// is read as the defaults, never an error; the period presets are calendar months, quarters and years
// around today (docs/assumptions/reports.md#a5); the currency and kind the charts show default to the
// line's currency, else the largest.
import fc from 'fast-check';

import { queryString } from '../../app/router';
import {
  chooseKey,
  DEFAULT_INTERVAL,
  DEFAULT_PRESET,
  filterParams,
  INTERVALS,
  isDay,
  keysOf,
  KINDS,
  parseFilters,
  PERIOD_GROUPINGS,
  periodGrouping,
  PIPELINE_GROUPINGS,
  pipelineGrouping,
  presetRange,
  PRESETS,
  quarterOf,
  type ReportFilters,
  type SizedKey,
} from './filters';

/** A real day, YYYY-MM-DD, between the years 1900 and 2200. */
const dayArb = fc
  .date({ min: new Date(Date.UTC(1900, 0, 1)), max: new Date(Date.UTC(2200, 11, 31)), noInvalidDate: true })
  .map((d) => d.toISOString().slice(0, 10));

const idArb = fc.stringMatching(/^[0-9a-f-]{1,40}$/);

const filtersArb: fc.Arbitrary<ReportFilters> = fc
  .record({
    pipeline: fc.option(idArb, { nil: undefined }),
    // The owner is a user id, a UUID (the report endpoints' `owner` is `format: uuid` in api/openapi.yaml).
    owner: fc.option(fc.uuid(), { nil: undefined }),
    period: fc.constantFrom(...PRESETS),
    from: dayArb,
    to: dayArb,
    interval: fc.constantFrom(...INTERVALS),
    groupBy: fc.option(fc.constantFrom(...PIPELINE_GROUPINGS, ...PERIOD_GROUPINGS), { nil: undefined }),
    key: fc.option(
      fc.record({ currency: fc.stringMatching(/^[A-Z]{3}$/), kind: fc.constantFrom(...KINDS) }),
      { nil: undefined },
    ),
  })
  .map(({ key, from, to, ...f }) => ({
    ...f,
    // Days only with a custom period: the presets say their own.
    from: f.period === 'custom' ? from : undefined,
    to: f.period === 'custom' ? to : undefined,
    currency: key?.currency,
    kind: key?.kind,
  }));

const roundTrip = (f: ReportFilters) => parseFilters(new URLSearchParams(queryString(filterParams(f))));

describe('report filters in the address', () => {
  it('come back the same for any filters', () => {
    fc.assert(
      fc.property(filtersArb, (f) => {
        expect(roundTrip(f)).toEqual(f);
      }),
    );
  });

  it('leave the defaults out, so a plain report has a plain address', () => {
    const plain: ReportFilters = { period: DEFAULT_PRESET, interval: DEFAULT_INTERVAL };
    expect(queryString(filterParams(plain))).toBe('');
    expect(parseFilters(new URLSearchParams(''))).toEqual(plain);
  });

  it('read anything else in the address as the defaults, never failing', () => {
    fc.assert(
      fc.property(fc.dictionary(fc.string(), fc.string()), (raw) => {
        const f = parseFilters(new URLSearchParams(raw));
        expect(PRESETS).toContain(f.period);
        expect(INTERVALS).toContain(f.interval);
        if (f.from !== undefined) expect(isDay(f.from)).toBe(true);
        if (f.to !== undefined) expect(isDay(f.to)).toBe(true);
        // A currency comes with its kind, or neither.
        expect(f.currency === undefined).toBe(f.kind === undefined);
      }),
    );
  });

  it('read an owner that is not a user id as anyone, so the server never refuses it as bad dates', () => {
    const read = (q: string) => parseFilters(new URLSearchParams(q)).owner;
    expect(read('owner=olive')).toBeUndefined();
    expect(read('owner=01900000-0000-7000-8000-0000000000a7')).toBe('01900000-0000-7000-8000-0000000000a7');
    fc.assert(
      fc.property(fc.string(), (raw) => {
        const owner = parseFilters(new URLSearchParams({ owner: raw })).owner;
        if (owner !== undefined) expect(owner).toMatch(/^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i);
      }),
    );
  });

  it('keep days only with a custom period, and only real ones', () => {
    const read = (q: string) => parseFilters(new URLSearchParams(q));
    expect(read('period=custom&from=2027-02-01&to=2027-02-28')).toMatchObject({
      period: 'custom',
      from: '2027-02-01',
      to: '2027-02-28',
    });
    expect(read('period=custom&from=2027-02-30&to=2027-13-01')).toMatchObject({
      from: undefined,
      to: undefined,
    });
    expect(read('period=last-month&from=2027-02-01&to=2027-02-28')).toMatchObject({
      period: 'last-month',
      from: undefined,
      to: undefined,
    });
    expect(read('currency=eur&kind=arr')).toMatchObject({ currency: undefined, kind: undefined });
    expect(read('currency=EUR')).toMatchObject({ currency: undefined, kind: undefined });
  });

  it('tells real days from others', () => {
    fc.assert(
      fc.property(dayArb, (d) => {
        expect(isDay(d)).toBe(true);
      }),
    );
    for (const bad of ['2027-02-29', '2027-00-10', '2027-1-01', '27-01-01', '2027-01-32', '']) {
      expect(isDay(bad), bad).toBe(false);
    }
    expect(isDay('2028-02-29')).toBe(true);
  });
});

describe('groupings', () => {
  it('group the pipeline report by stage with a pipeline, else by pipeline', () => {
    expect(pipelineGrouping({})).toBe('pipeline');
    expect(pipelineGrouping({ pipeline: 'p' })).toBe('stage');
    expect(pipelineGrouping({ groupBy: 'stage' })).toBe('pipeline');
    expect(pipelineGrouping({ groupBy: 'owner', pipeline: 'p' })).toBe('owner');
    expect(pipelineGrouping({ groupBy: 'none', pipeline: 'p' })).toBe('stage');
  });

  it('group the won and lost deals by nothing unless asked', () => {
    expect(periodGrouping({})).toBe('none');
    expect(periodGrouping({ groupBy: 'stage' })).toBe('none');
    expect(periodGrouping({ groupBy: 'businessLine' })).toBe('businessLine');
  });
});

describe('period presets', () => {
  const range = (preset: (typeof PRESETS)[number], today: string) => presetRange(preset, today);

  it('are real days, the first on or before the last, for any today', () => {
    fc.assert(
      fc.property(dayArb, fc.constantFrom(...PRESETS), (today, preset) => {
        const { from, to } = range(preset, today);
        expect(isDay(from) && isDay(to)).toBe(true);
        expect(from <= to).toBe(true);
      }),
    );
  });

  it('this month, quarter and year hold today; the ones before end the day before they start', () => {
    fc.assert(
      fc.property(dayArb, (today) => {
        for (const p of ['this-month', 'this-quarter', 'this-year', 'last-12-months'] as const) {
          const { from, to } = range(p, today);
          expect(from <= today && today <= to, p).toBe(true);
        }
        const dayBefore = (d: string) =>
          new Date(Date.parse(`${d}T00:00:00Z`) - 86_400_000).toISOString().slice(0, 10);
        expect(range('last-month', today).to).toBe(dayBefore(range('this-month', today).from));
        expect(range('last-quarter', today).to).toBe(dayBefore(range('this-quarter', today).from));
        // Whole months and quarters: each starts on the 1st.
        expect(range('this-month', today).from.slice(8)).toBe('01');
        expect(range('last-quarter', today).from.slice(8)).toBe('01');
        expect(quarterOf(range('this-quarter', today).from)).toBe(quarterOf(today));
      }),
    );
  });

  it('take the last 12 months as this month and the 11 whole ones before it', () => {
    expect(range('last-12-months', '2027-03-15')).toEqual({ from: '2026-04-01', to: '2027-03-31' });
    expect(range('last-12-months', '2027-12-31')).toEqual({ from: '2027-01-01', to: '2027-12-31' });
  });

  it('cut the calendar where people expect it', () => {
    expect(range('this-quarter', '2027-02-14')).toEqual({ from: '2027-01-01', to: '2027-03-31' });
    expect(range('last-quarter', '2027-02-14')).toEqual({ from: '2026-10-01', to: '2026-12-31' });
    expect(range('last-month', '2027-01-31')).toEqual({ from: '2026-12-01', to: '2026-12-31' });
    expect(range('this-month', '2028-02-10')).toEqual({ from: '2028-02-01', to: '2028-02-29' });
    expect(range('this-year', '2027-06-30')).toEqual({ from: '2027-01-01', to: '2027-12-31' });
  });

  it('take the custom days when both are given, else this quarter', () => {
    expect(presetRange('custom', '2027-02-14', { from: '2027-01-05', to: '2027-01-20' })).toEqual({
      from: '2027-01-05',
      to: '2027-01-20',
    });
    expect(presetRange('custom', '2027-02-14', { from: '2027-01-05' })).toEqual(
      range('this-quarter', '2027-02-14'),
    );
  });
});

describe('the currency and kind the charts show', () => {
  const keyArb = fc.record({
    currency: fc.constantFrom('EUR', 'CHF', 'USD', 'JPY'),
    kind: fc.constantFrom(...KINDS),
    size: fc.nat(),
  });

  it('is always one of the report’s keys, and none only without money', () => {
    fc.assert(
      fc.property(
        fc.array(keyArb),
        fc.option(fc.constantFrom('EUR', 'CHF', 'GBP'), { nil: undefined }),
        (figures, line) => {
          const keys = keysOf(figures);
          const chosen = chooseKey(keys, {}, line);
          if (keys.length === 0) expect(chosen).toBeUndefined();
          else expect(keys.some((k) => k.currency === chosen?.currency && k.kind === chosen.kind)).toBe(true);
        },
      ),
    );
  });

  it('lists each key once', () => {
    fc.assert(
      fc.property(fc.array(keyArb), (figures) => {
        const keys = keysOf(figures);
        expect(new Set(keys.map((k) => `${k.currency}:${k.kind}`)).size).toBe(keys.length);
      }),
    );
  });

  const keys: SizedKey[] = [
    { currency: 'CHF', kind: 'arr', size: 900 },
    { currency: 'EUR', kind: 'arr', size: 100 },
    { currency: 'EUR', kind: 'contract', size: 300 },
  ];

  it('is the one in the address when the report has it', () => {
    expect(chooseKey(keys, { currency: 'EUR', kind: 'arr' }, 'CHF')).toEqual({
      currency: 'EUR',
      kind: 'arr',
    });
  });

  it('is else the largest of the line’s currency, else the largest of all', () => {
    expect(chooseKey(keys, { currency: 'USD', kind: 'arr' }, 'EUR')).toEqual({
      currency: 'EUR',
      kind: 'contract',
    });
    expect(chooseKey(keys, {}, 'GBP')).toEqual({ currency: 'CHF', kind: 'arr' });
    expect(chooseKey(keys, {})).toEqual({ currency: 'CHF', kind: 'arr' });
    expect(chooseKey([], {}, 'EUR')).toBeUndefined();
  });
});
