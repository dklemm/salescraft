// The charts' arithmetic (docs/proposals/reports.md §5, docs/SPEC.md R-5.1.17): nice ticks ascending,
// at most six, covering 0 and the maximum, stepping by 1, 2 or 5 × 10ⁿ; scales and bands that never
// put a bar below 0 or outside the plot, for any data.
import fc from 'fast-check';

import { columnGeometry } from './ColumnChart';
import { bandLayout, linearScale, MAX_VALUE, niceTicks, plottable, stack } from './scale';
import type { ChartDatum, ChartSeries } from './series';

/** Any number, the awkward ones included: negatives, zero, tiny, huge, NaN and the infinities. */
const anyNumber = fc.oneof(
  fc.double(),
  fc.integer({ min: 0, max: 10 ** 13 }),
  fc.double({ min: 0, max: 1e-6, noNaN: true }),
  fc.constantFrom(0, -1, Number.NaN, Infinity, -Infinity, Number.MAX_VALUE, Number.MIN_VALUE),
);

/** Whether step is 1, 2 or 5 times a power of ten (to the precision of a double). */
function isNiceStep(step: number): boolean {
  const exp = Math.floor(Math.log10(step));
  const mantissa = step / 10 ** exp;
  return [1, 2, 5, 10].some((m) => Math.abs(mantissa - m) < 1e-9 * m);
}

describe('niceTicks', () => {
  it('ascends from 0 to cover the maximum in at most six evenly spaced nice steps', () => {
    fc.assert(
      fc.property(anyNumber, fc.boolean(), (max, integer) => {
        const ticks = niceTicks(max, { integer });
        const top = plottable(max);
        expect(ticks[0]).toBe(0);
        expect(ticks.length).toBeGreaterThanOrEqual(2);
        expect(ticks.length).toBeLessThanOrEqual(6);
        expect(ticks.at(-1)).toBeGreaterThanOrEqual(top);
        const step = (ticks[1] ?? 0) - (ticks[0] ?? 0);
        expect(isNiceStep(step), `step ${String(step)} of ${String(max)}`).toBe(true);
        if (integer) expect(step).toBeGreaterThanOrEqual(1);
        for (let i = 1; i < ticks.length; i++) {
          const gap = (ticks[i] ?? 0) - (ticks[i - 1] ?? 0);
          expect(gap).toBeGreaterThan(0);
          expect(Math.abs(gap - step)).toBeLessThanOrEqual(step * 1e-9);
        }
      }),
    );
  });

  it('uses no more room than it needs: one step fewer would not cover the maximum', () => {
    fc.assert(
      fc.property(fc.double({ min: 1e-6, max: 1e15, noNaN: true }), (max) => {
        const ticks = niceTicks(max);
        expect(ticks.at(-2)).toBeLessThan(max);
      }),
    );
  });

  it.each([
    [0, [0, 1]],
    [-5, [0, 1]],
    // Regression: a denormal maximum made the step underflow to 0 and the search never end.
    [Number.MIN_VALUE, [0, 1]],
    [1, [0, 0.2, 0.4, 0.6, 0.8, 1]],
    [7, [0, 2, 4, 6, 8]],
    [10, [0, 2, 4, 6, 8, 10]],
    [11, [0, 5, 10, 15]],
    [42, [0, 10, 20, 30, 40, 50]],
    [0.3, [0, 0.1, 0.2, 0.3]],
    [999_999, [0, 200_000, 400_000, 600_000, 800_000, 1_000_000]],
    [4_000_000_00, [0, 100_000_000, 200_000_000, 300_000_000, 400_000_000]],
  ])('gives %s the ticks %j', (max, ticks) => {
    expect(niceTicks(max)).toEqual(ticks);
  });

  it('keeps counts on whole numbers', () => {
    expect(niceTicks(3, { integer: true })).toEqual([0, 1, 2, 3]);
    expect(niceTicks(0.4, { integer: true })).toEqual([0, 1]);
    expect(niceTicks(3)).toEqual([0, 1, 2, 3]);
  });

  it('takes a smaller number of ticks', () => {
    expect(niceTicks(10, { maxTicks: 3 })).toEqual([0, 5, 10]);
    expect(niceTicks(10, { maxTicks: 1 })).toEqual([0, 10]);
  });
});

describe('linearScale', () => {
  it('maps any value into [0, range], 0 to 0 and the domain maximum to the range', () => {
    fc.assert(
      fc.property(
        anyNumber,
        anyNumber,
        fc.double({ min: 0, max: 5000, noNaN: true }),
        (domain, value, range) => {
          const scale = linearScale(domain, range);
          const out = scale(value);
          expect(out).toBeGreaterThanOrEqual(0);
          expect(out).toBeLessThanOrEqual(range);
          expect(scale(0)).toBe(0);
          if (plottable(domain) > 0) expect(scale(domain)).toBeCloseTo(range, 6);
        },
      ),
    );
  });

  it('maps a value far above a tiny domain into a range of 0 as 0, not NaN', () => {
    // Found by the property above: 1e300 / 1e-300 overflows to Infinity, and Infinity * 0 is NaN.
    expect(linearScale(1e-300, 0)(1e300)).toBe(0);
    expect(linearScale(1e-300, 300)(1e300)).toBe(300);
  });

  it('keeps the order of values', () => {
    fc.assert(
      fc.property(anyNumber, anyNumber, fc.double({ min: 1, max: 1e15, noNaN: true }), (a, b, domain) => {
        const scale = linearScale(domain, 300);
        const [low, high] = plottable(a) <= plottable(b) ? [a, b] : [b, a];
        expect(scale(low)).toBeLessThanOrEqual(scale(high));
      }),
    );
  });

  it('maps everything to 0 over an empty domain or no room', () => {
    expect(linearScale(0, 100)(50)).toBe(0);
    expect(linearScale(100, Number.NaN)(50)).toBe(0);
    expect(linearScale(100, -10)(50)).toBe(0);
  });
});

describe('bandLayout', () => {
  it('lays bands in order inside the size, none overlapping', () => {
    fc.assert(
      fc.property(
        fc.integer({ min: 0, max: 200 }),
        fc.double({ min: 0, max: 5000, noNaN: true }),
        fc.double({ min: -1, max: 2, noNaN: true }),
        (count, size, padding) => {
          const bands = bandLayout(count, size, padding);
          expect(bands.bandwidth).toBeGreaterThanOrEqual(0);
          for (let i = 0; i < count; i++) {
            const start = bands.start(i);
            expect(start).toBeGreaterThanOrEqual(0);
            expect(start + bands.bandwidth).toBeLessThanOrEqual(size + 1e-9);
            if (i > 0) expect(start).toBeGreaterThanOrEqual(bands.start(i - 1) + bands.bandwidth - 1e-9);
          }
        },
      ),
    );
  });
});

describe('stack', () => {
  it('stacks values end to end from 0, never going down', () => {
    fc.assert(
      fc.property(fc.array(anyNumber, { maxLength: 6 }), (values) => {
        const parts = stack(values);
        let previous = 0;
        for (const part of parts) {
          expect(part.start).toBe(previous);
          expect(part.end).toBeGreaterThanOrEqual(part.start);
          expect(part.end).toBeLessThanOrEqual(MAX_VALUE);
          previous = part.end;
        }
      }),
    );
  });
});

const series: ChartSeries[] = [
  { key: 'won', label: 'Won', colour: 1, fill: 'solid' },
  { key: 'open', label: 'Weighted open', colour: 2, fill: 'hatch' },
  { key: 'lost', label: 'Lost', colour: 4, fill: 'outline' },
];

const data = fc.array(
  fc.record({
    won: anyNumber,
    open: anyNumber,
    lost: anyNumber,
  }),
  { maxLength: 60 },
);

describe('columnGeometry', () => {
  it.each(['stacked', 'grouped'] as const)(
    '%s: no column is negative or outside the plot, for any data and any room',
    (layout) => {
      fc.assert(
        fc.property(
          data,
          fc.integer({ min: 0, max: 2000 }),
          fc.integer({ min: 40, max: 600 }),
          (rows, room, height) => {
            const chart: ChartDatum[] = rows.map((values, i) => ({
              key: String(i),
              label: `B${String(i)}`,
              values,
            }));
            const g = columnGeometry({
              data: chart,
              series,
              layout,
              room,
              height,
              integer: false,
              tickLabel: String,
            });
            expect(g.width).toBeGreaterThanOrEqual(room);
            const top = 8;
            for (const column of g.columns) {
              for (const s of column.segments) {
                expect(s.height).toBeGreaterThanOrEqual(0);
                expect(s.width).toBeGreaterThanOrEqual(0);
                expect(s.y).toBeGreaterThanOrEqual(top - 1e-6);
                expect(s.y + s.height).toBeLessThanOrEqual(top + g.plotHeight + 1e-6);
                expect(s.x).toBeGreaterThanOrEqual(g.left - 1e-6);
                expect(s.x + s.width).toBeLessThanOrEqual(g.left + g.plotWidth + 1e-6);
              }
            }
          },
        ),
      );
    },
  );

  it('stacks the series of a column on each other, the total on the scale', () => {
    const g = columnGeometry({
      data: [{ key: 'q1', label: 'Q1', values: { won: 30, open: 10, lost: 0 } }],
      series,
      layout: 'stacked',
      room: 400,
      height: 240,
      integer: false,
      tickLabel: String,
    });
    expect(g.ticks).toEqual([0, 10, 20, 30, 40]);
    const [won, open] = g.columns[0]?.segments ?? [];
    // 208 px of plot (240 less 8 above and 24 below) for 40: won 30 → 156 px, open 10 → 52 px on top.
    expect(won?.height).toBeCloseTo(156, 6);
    expect(open?.height).toBeCloseTo(52, 6);
    expect(open?.y).toBe(8);
    expect((open?.y ?? 0) + (open?.height ?? 0)).toBeCloseTo(won?.y ?? 0, 6);
  });

  it('scrolls rather than squeezing columns below their minimum width', () => {
    const many: ChartDatum[] = Array.from({ length: 52 }, (_, i) => ({
      key: String(i),
      label: '',
      values: { won: i },
    }));
    const g = columnGeometry({
      data: many,
      series,
      layout: 'grouped',
      room: 320,
      height: 240,
      integer: true,
      tickLabel: String,
    });
    expect(g.width).toBeGreaterThan(320);
    expect(g.plotWidth / many.length).toBeGreaterThanOrEqual(32);
  });
});
