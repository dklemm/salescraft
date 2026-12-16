// The arithmetic of the charts (docs/proposals/reports.md §3.5, docs/SPEC.md R-5.1.17): "nice" axis
// ticks, a linear scale that never leaves the plot, bands for columns and stacks of values. Pure, so
// scale.test.ts checks it with fast-check for any data.

/** The largest value the scales take; beyond it the ticks would overflow to Infinity. */
export const MAX_VALUE = 1e300;
/** The smallest value above 0 they take; below it a tick's step would underflow to 0. */
export const MIN_VALUE = 1e-300;

/** The steps a tick interval may take, times a power of ten. */
const MULTIPLIERS = [1, 2, 5, 10] as const;

/**
 * A value made safe to plot: 0 or a finite number from MIN_VALUE to MAX_VALUE (negatives, NaN, Infinity
 * and anything below MIN_VALUE are 0).
 */
export function plottable(value: number): number {
  if (!Number.isFinite(value) || value < MIN_VALUE) return 0;
  return Math.min(value, MAX_VALUE);
}

export interface TickOptions {
  /** At most this many ticks, 0 included (at least 2); 6 by default. */
  maxTicks?: number;
  /** Counts: no step below 1, so no tick falls between whole numbers. */
  integer?: boolean;
}

/** The i-th multiple of m × 10^exp, as exact as a double allows (10^-n divides rather than multiplies). */
function multiple(i: number, m: number, exp: number): number {
  return exp >= 0 ? i * m * 10 ** exp : (i * m) / 10 ** -exp;
}

/**
 * The ticks of an axis from 0 to cover `max`: ascending, starting at 0, the last at or above max,
 * evenly spaced by a step of 1, 2 or 5 × 10ⁿ, at most `maxTicks` of them. A max of 0 or below (or
 * not a number) gives [0, 1], so a chart of zeros still has an axis.
 */
export function niceTicks(max: number, { maxTicks = 6, integer = false }: TickOptions = {}): number[] {
  const top = plottable(max);
  if (top === 0) return [0, 1];
  const intervals = Math.max(1, Math.floor(maxTicks) - 1);
  let exp = Math.floor(Math.log10(top / intervals));
  if (integer) exp = Math.max(exp, 0);
  for (;;) {
    for (const m of MULTIPLIERS) {
      let n = Math.max(1, Math.ceil(top / multiple(1, m, exp)));
      // Division can land a hair either side of a whole number: settle on the fewest steps that cover.
      while (n > 1 && multiple(n - 1, m, exp) >= top) n--;
      while (multiple(n, m, exp) < top) n++;
      if (n <= intervals) {
        return Array.from({ length: n + 1 }, (_, i) => multiple(i, m, exp));
      }
    }
    exp++;
  }
}

/**
 * A linear scale from [0, domainMax] onto [0, range]: values below 0 (or not numbers) map to 0, values
 * above domainMax to range, so a bar never leaves the plot. A domainMax of 0 or below maps all to 0.
 */
export function linearScale(domainMax: number, range: number): (value: number) => number {
  const top = plottable(domainMax);
  const size = Math.max(0, Number.isFinite(range) ? range : 0);
  // The ratio is capped before it is scaled: a value far above a tiny domain overflows to Infinity,
  // and Infinity times a range of 0 is NaN.
  return (value) => (top === 0 ? 0 : Math.min(1, plottable(value) / top) * size);
}

export interface Bands {
  /** The distance from one band's start to the next one's. */
  step: number;
  /** A band's width (the step less the padding between bands). */
  bandwidth: number;
  /** Where the i-th band starts. */
  start: (index: number) => number;
}

/**
 * `count` bands across `size`, in order, each `step` apart with `padding` (a fraction of the step,
 * 0 to 1) shared out on either side, so the first and last keep half a padding from the edges.
 */
export function bandLayout(count: number, size: number, padding = 0.2): Bands {
  const n = Math.max(0, Math.floor(count));
  const width = Math.max(0, Number.isFinite(size) ? size : 0);
  const pad = Math.min(1, Math.max(0, padding));
  const step = n === 0 ? 0 : width / n;
  return {
    step,
    bandwidth: step * (1 - pad),
    start: (index) => index * step + (step * pad) / 2,
  };
}

/** Values stacked in order: each segment's start and end, negatives and non-numbers counting as 0. */
export function stack(values: readonly number[]): { start: number; end: number }[] {
  let total = 0;
  return values.map((value) => {
    const start = total;
    total = Math.min(MAX_VALUE, total + plottable(value));
    return { start, end: total };
  });
}
