// docs/SPEC.md R-3.4.1: the motion form's live value follows the server's rules. The golden cases are the
// server's own (server/internal/deal/value_property_test.go, TestValueGoldenCases and TestWeighted); the
// properties are those of docs/proposals/crm-core.md §5: value ≥ 0, ARR = 12 × MRR, T&M monotonic in the
// units, half-to-even rounding as an exact reference computes it.
import fc from 'fast-check';

import {
  motionFor,
  motionValue,
  mulRound,
  outOfRange,
  rescale,
  rescaleMotion,
  weighted,
  type Motion,
  type MotionType,
} from './motionValue';

const golden: {
  name: string;
  type: MotionType;
  m: Motion;
  value: number;
  tcv?: number;
  incomplete: string[];
}[] = [
  {
    name: 'fixed fee',
    type: 'consulting',
    m: { feeType: 'fixed', fixedFeeMinor: 1_200_000 },
    value: 1_200_000,
    incomplete: [],
  },
  {
    name: 'rate × units',
    type: 'consulting',
    m: { feeType: 'time_and_materials', rateMinor: 120_000, rateUnit: 'day', estimatedUnits: '12.5' },
    value: 1_500_000,
    incomplete: [],
  },
  {
    name: 'rate × units, half to even',
    type: 'consulting',
    m: { feeType: 'time_and_materials', rateMinor: 5, estimatedUnits: '0.5' },
    value: 2,
    incomplete: [],
  },
  {
    name: 'rate without units',
    type: 'consulting',
    m: { feeType: 'time_and_materials', rateMinor: 5 },
    value: 0,
    incomplete: ['estimatedUnits'],
  },
  {
    name: 'retainer',
    type: 'consulting',
    m: { feeType: 'retainer', monthlyFeeMinor: 500_000, retainerMonths: 6 },
    value: 3_000_000,
    incomplete: [],
  },
  {
    name: 'retainer without anything',
    type: 'consulting',
    m: { feeType: 'retainer' },
    value: 0,
    incomplete: ['monthlyFeeMinor', 'retainerMonths'],
  },
  { name: 'consulting without a fee type', type: 'consulting', m: {}, value: 0, incomplete: ['feeType'] },
  {
    name: 'fixed without a fee',
    type: 'consulting',
    m: { feeType: 'fixed' },
    value: 0,
    incomplete: ['fixedFeeMinor'],
  },
  { name: 'ARR', type: 'saas_sales', m: { mrrMinor: 9_900 }, value: 12 * 9_900, incomplete: [] },
  {
    name: 'ARR and TCV',
    type: 'saas_sales',
    m: { mrrMinor: 9_900, termMonths: 24 },
    value: 12 * 9_900,
    tcv: 24 * 9_900,
    incomplete: [],
  },
  { name: 'SaaS without MRR', type: 'saas_sales', m: { seats: 10 }, value: 0, incomplete: ['mrrMinor'] },
  { name: 'by hand', type: 'generic', m: { amountMinor: 4_200 }, value: 4_200, incomplete: [] },
  { name: 'by hand, missing', type: 'generic', m: {}, value: 0, incomplete: ['amountMinor'] },
];

describe('motionValue', () => {
  it.each(golden)('$name: the server’s golden case', ({ type, m, value, tcv, incomplete }) => {
    const v = motionValue(type, m);
    expect(v.valueMinor).toBe(value);
    expect(v.tcvMinor).toBe(tcv);
    expect(v.incomplete).toEqual(incomplete);
  });

  it.each([
    [1000, 40, 400],
    [1000, 0, 0],
    [1000, 100, 1000],
    [1, 50, 0],
    [3, 50, 2],
    [5, 50, 2],
  ])('weighted(%i, %i %%) is %i, half to even as the server', (value, p, want) => {
    expect(weighted(value, p)).toBe(want);
  });

  const amount = fc.integer({ min: 0, max: 1_000_000_000_000 });
  const units = fc
    .tuple(fc.integer({ min: 0, max: 99_999 }), fc.integer({ min: 0, max: 99 }))
    .map(([whole, cents]) => ({
      text: `${String(whole)}.${String(cents).padStart(2, '0')}`,
      hundredths: whole * 100 + cents,
    }));

  it('is never negative, whatever the motion', () => {
    const motion = fc.record(
      {
        feeType: fc.constantFrom('fixed', 'time_and_materials', 'retainer' as const),
        fixedFeeMinor: amount,
        rateMinor: amount,
        estimatedUnits: units.map((u) => u.text),
        monthlyFeeMinor: amount,
        retainerMonths: fc.integer({ min: 1, max: 600 }),
        mrrMinor: amount,
        termMonths: fc.integer({ min: 1, max: 600 }),
        amountMinor: amount,
      },
      { requiredKeys: [] },
    );
    fc.assert(
      fc.property(fc.constantFrom<MotionType>('consulting', 'saas_sales', 'generic'), motion, (type, m) => {
        const v = motionValue(type, m);
        expect(v.valueMinor).toBeGreaterThanOrEqual(0);
        expect(v.tcvMinor ?? 0).toBeGreaterThanOrEqual(0);
        if (v.incomplete.length > 0) expect(v.valueMinor).toBe(0);
      }),
    );
  });

  it('ARR is 12 × MRR, and TCV is MRR × the term', () => {
    fc.assert(
      fc.property(amount, fc.integer({ min: 1, max: 600 }), (mrr, term) => {
        const v = motionValue('saas_sales', { mrrMinor: mrr, termMonths: term });
        expect(v.valueMinor).toBe(12 * mrr);
        expect(v.tcvMinor).toBe(mrr * term);
      }),
    );
  });

  it('time and materials grows with the units', () => {
    fc.assert(
      fc.property(fc.integer({ min: 0, max: 10_000_000 }), units, units, (rate, a, b) => {
        const [low, high] = a.hundredths <= b.hundredths ? [a, b] : [b, a];
        const value = (u: string) =>
          motionValue('consulting', { feeType: 'time_and_materials', rateMinor: rate, estimatedUnits: u })
            .valueMinor;
        expect(value(low.text)).toBeLessThanOrEqual(value(high.text));
      }),
    );
  });

  it('rounds rate × units half to even, exactly', () => {
    fc.assert(
      fc.property(amount, units, (rate, u) => {
        // The reference: rate × hundredths / 100 in exact integers, ties to the even neighbour.
        const product = BigInt(rate) * BigInt(u.hundredths);
        const floor = product / 100n;
        const rest = product % 100n;
        const want = rest > 50n || (rest === 50n && floor % 2n === 1n) ? floor + 1n : floor;
        expect(mulRound(rate, u.text)).toBe(want);
      }),
    );
  });

  it('weighted is between 0 and the value, and the value itself at 100 %', () => {
    fc.assert(
      fc.property(amount, fc.integer({ min: 0, max: 100 }), (value, p) => {
        const w = weighted(value, p);
        expect(w).toBeGreaterThanOrEqual(0);
        expect(w).toBeLessThanOrEqual(value);
        expect(weighted(value, 100)).toBe(value);
      }),
    );
  });

  it('says when a value is beyond what the server takes', () => {
    expect(outOfRange(motionValue('generic', { amountMinor: 10 ** 15 }))).toBe(false);
    expect(outOfRange(motionValue('generic', { amountMinor: 10 ** 15 + 1 }))).toBe(true);
    expect(outOfRange(motionValue('saas_sales', { mrrMinor: 10 ** 15 }))).toBe(true);
    expect(outOfRange(motionValue('saas_sales', { mrrMinor: 10 ** 13, termMonths: 600 }))).toBe(false);
    expect(outOfRange(motionValue('saas_sales', { mrrMinor: 10 ** 14, termMonths: 600 }))).toBe(true);
  });

  it('refuses a factor that is no plain decimal', () => {
    expect(() => mulRound(1, '-1')).toThrow(RangeError);
    expect(() => mulRound(1, '1e3')).toThrow(RangeError);
  });
});

describe('motionFor', () => {
  const everything: Motion = {
    feeType: 'retainer',
    fixedFeeMinor: 1,
    rateMinor: 2,
    rateUnit: 'hour',
    estimatedUnits: '3',
    monthlyFeeMinor: 4,
    retainerMonths: 5,
    expectedStart: '2027-01-01',
    productId: 'p',
    plan: 'Pro',
    seats: 6,
    mrrMinor: 7,
    termMonths: 8,
    trialStart: '2027-01-01',
    trialEnd: '2027-01-31',
    amountMinor: 9,
  };

  it('keeps only the fields of the motion and the fee type (R-3.4.1)', () => {
    expect(motionFor('consulting', everything)).toEqual({
      feeType: 'retainer',
      monthlyFeeMinor: 4,
      retainerMonths: 5,
      expectedStart: '2027-01-01',
    });
    expect(motionFor('consulting', { ...everything, feeType: 'fixed' })).toEqual({
      feeType: 'fixed',
      fixedFeeMinor: 1,
      expectedStart: '2027-01-01',
    });
    expect(motionFor('consulting', { ...everything, feeType: 'time_and_materials' })).toEqual({
      feeType: 'time_and_materials',
      rateMinor: 2,
      rateUnit: 'hour',
      estimatedUnits: '3',
      expectedStart: '2027-01-01',
    });
    const { feeType: _fee, ...noFee } = everything;
    expect(_fee).toBe('retainer');
    expect(motionFor('consulting', noFee)).toEqual({ expectedStart: '2027-01-01' });
    expect(motionFor('saas_sales', everything)).toEqual({
      productId: 'p',
      plan: 'Pro',
      seats: 6,
      mrrMinor: 7,
      termMonths: 8,
      trialStart: '2027-01-01',
      trialEnd: '2027-01-31',
    });
    expect(motionFor('generic', everything)).toEqual({ amountMinor: 9 });
  });

  it('computes the same value from what it keeps as from the whole draft', () => {
    for (const type of ['consulting', 'saas_sales', 'generic'] as const) {
      expect(motionValue(type, motionFor(type, everything))).toEqual(motionValue(type, everything));
    }
  });
});

describe('rescale', () => {
  it('keeps an amount when a currency with more places is chosen, and back again', () => {
    fc.assert(
      fc.property(
        fc.integer({ min: 0, max: 1_000_000_000_000 }),
        fc.integer({ min: 0, max: 2 }),
        fc.integer({ min: 0, max: 2 }),
        (minor, from, extra) => {
          const to = from + extra;
          expect(rescale(minor, from, to)).toBe(minor * 10 ** extra);
          expect(rescale(rescale(minor, from, to), to, from)).toBe(minor);
        },
      ),
    );
  });

  it('rounds half to even when a currency with fewer places is chosen', () => {
    fc.assert(
      fc.property(fc.integer({ min: 0, max: 1_000_000_000_000 }), (minor) => {
        const down = rescale(minor, 2, 0);
        const floor = Math.floor(minor / 100);
        const rest = minor % 100;
        expect(down).toBe(rest > 50 || (rest === 50 && floor % 2 === 1) ? floor + 1 : floor);
      }),
    );
  });

  it('carries every amount of a motion, and nothing else', () => {
    expect(
      rescaleMotion({ fixedFeeMinor: 150, feeType: 'fixed', expectedStart: '2027-01-01' }, 2, 0),
    ).toEqual({
      fixedFeeMinor: 2,
      feeType: 'fixed',
      expectedStart: '2027-01-01',
    });
  });
});
