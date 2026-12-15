// A deal's value from its motion fields, live in the motion form (docs/proposals/crm-core.md §3.5,
// docs/SPEC.md R-3.4.1): the same rules as the server's (server/internal/deal/value.go), so the value the
// form shows while typing is the one the server will store. The server stays the authority: the deal's
// page shows the value it answered, and this only previews an edit before it is sent. Integer minor units
// and decimal strings throughout, never a binary float (CLAUDE.md "Money").
import type { Schemas } from '../../api/client';

export type Motion = Schemas['Motion'];
export type MotionType = Schemas['Deal']['motionType'];
export type FeeType = NonNullable<Motion['feeType']>;

/** The value a motion computes, the total contract value of a SaaS deal with a term, and what is missing. */
export interface Valuation {
  valueMinor: number;
  tcvMinor?: number;
  /** The motion fields the value still needs (in the server's order); empty when it is complete. */
  incomplete: string[];
}

/** The largest amount a deal takes or is worth (10^15 minor units, as the server). */
export const MAX_AMOUNT_MINOR = 1_000_000_000_000_000;

/** The digits estimated units have after the point at most (R-3.4.1). */
export const UNITS_SCALE = 2;

/**
 * minor × a non-negative decimal ("12.5"), rounded half to even to a whole minor unit, as the server's
 * money.MulRound. Exact: computed in BigInt. Throws on a factor that is no plain decimal.
 */
export function mulRound(minor: number, factor: string): bigint {
  const match = /^(\d+)(?:\.(\d+))?$/.exec(factor);
  if (!match) throw new RangeError(`not a decimal: ${factor}`);
  const whole = match[1] ?? '0';
  const fraction = match[2] ?? '';
  const coefficient = BigInt(whole + fraction);
  const divisor = 10n ** BigInt(fraction.length);
  const product = BigInt(minor) * coefficient;
  const negative = product < 0n;
  const magnitude = negative ? -product : product;
  let quotient = magnitude / divisor;
  const twice = (magnitude % divisor) * 2n;
  if (twice > divisor || (twice === divisor && quotient % 2n === 1n)) quotient += 1n;
  return negative ? -quotient : quotient;
}

/** A BigInt known to fit a safe integer, as a number; anything larger as Infinity, which no limit passes. */
function toNumber(value: bigint): number {
  return value > BigInt(Number.MAX_SAFE_INTEGER) ? Infinity : Number(value);
}

/**
 * The deal's value as the server computes it: a fixed fee; rate × estimated units (half to even); monthly
 * fee × retainer months; ARR = MRR × 12 with TCV = MRR × term months; or the amount entered by hand.
 * Missing inputs give 0 and are listed, so a deal can be saved before it is priced.
 */
export function motionValue(type: MotionType, m: Motion): Valuation {
  const incomplete: string[] = [];
  const missing = (...names: string[]) => {
    incomplete.push(...names);
  };
  let value = 0n;
  let tcv: bigint | undefined;
  switch (type) {
    case 'consulting':
      switch (m.feeType) {
        case 'fixed':
          if (m.fixedFeeMinor === undefined) missing('fixedFeeMinor');
          else value = BigInt(m.fixedFeeMinor);
          break;
        case 'time_and_materials':
          if (m.rateMinor === undefined) missing('rateMinor');
          if (m.estimatedUnits === undefined) missing('estimatedUnits');
          if (m.rateMinor !== undefined && m.estimatedUnits !== undefined) {
            value = mulRound(m.rateMinor, m.estimatedUnits);
          }
          break;
        case 'retainer':
          if (m.monthlyFeeMinor === undefined) missing('monthlyFeeMinor');
          if (m.retainerMonths === undefined) missing('retainerMonths');
          if (m.monthlyFeeMinor !== undefined && m.retainerMonths !== undefined) {
            value = BigInt(m.monthlyFeeMinor) * BigInt(m.retainerMonths);
          }
          break;
        case undefined:
          missing('feeType');
          break;
      }
      break;
    case 'saas_sales':
      if (m.mrrMinor === undefined) {
        missing('mrrMinor');
        break;
      }
      value = BigInt(m.mrrMinor) * 12n;
      if (m.termMonths !== undefined) tcv = BigInt(m.mrrMinor) * BigInt(m.termMonths);
      break;
    case 'generic':
      if (m.amountMinor === undefined) missing('amountMinor');
      else value = BigInt(m.amountMinor);
      break;
  }
  return {
    valueMinor: toNumber(value),
    ...(tcv !== undefined && { tcvMinor: toNumber(tcv) }),
    incomplete,
  };
}

/** Whether the value (or TCV) is beyond what the server accepts (it refuses `amount_out_of_range`). */
export function outOfRange(v: Valuation): boolean {
  return (
    v.valueMinor > MAX_AMOUNT_MINOR || (v.tcvMinor !== undefined && v.tcvMinor > Number.MAX_SAFE_INTEGER)
  );
}

/** The value × a win probability in percent, rounded half to even (docs/assumptions/crm-core.md#a11). */
export function weighted(valueMinor: number, winProbability: number): number {
  const p = Math.trunc(winProbability);
  const percent = `${String(Math.trunc(p / 100))}.${String(p % 100).padStart(2, '0')}`;
  return toNumber(mulRound(valueMinor, percent));
}

/**
 * The motion fields of a motion type and, for consulting, of its fee type, the others left out: what the
 * server accepts (R-3.4.1 refuses a field of another motion or fee type). The form keeps what was typed
 * for every fee type while it is open, so switching back and forth loses nothing; only this is sent.
 */
export function motionFor(type: MotionType, m: Motion): Motion {
  const pick = (...keys: (keyof Motion)[]): Motion =>
    Object.fromEntries(keys.filter((k) => m[k] !== undefined).map((k) => [k, m[k]]));
  switch (type) {
    case 'consulting':
      return pick(...consultingFields(m.feeType), 'expectedStart');
    case 'saas_sales':
      return pick('productId', 'plan', 'seats', 'mrrMinor', 'termMonths', 'trialStart', 'trialEnd');
    case 'generic':
      return pick('amountMinor');
  }
}

/** The fields of a consulting deal's fee type (with the fee type), none without one. */
function consultingFields(fee: FeeType | undefined): (keyof Motion)[] {
  switch (fee) {
    case 'fixed':
      return ['feeType', 'fixedFeeMinor'];
    case 'time_and_materials':
      return ['feeType', 'rateMinor', 'rateUnit', 'estimatedUnits'];
    case 'retainer':
      return ['feeType', 'monthlyFeeMinor', 'retainerMonths'];
    case undefined:
      return [];
  }
}

/** The amount fields of a motion: what a change of currency carries over. */
export const AMOUNT_FIELDS = [
  'fixedFeeMinor',
  'rateMinor',
  'monthlyFeeMinor',
  'mrrMinor',
  'amountMinor',
] as const;

/**
 * An amount in minor units of a currency with one exponent as minor units of one with another, the same
 * amount in the major unit (12.34 EUR → 12.34 CHF, 1234 → 1234; 12.34 EUR → 12 JPY): a change of the
 * deal's currency keeps what was typed. Fewer places round half to even, as the server rounds.
 */
export function rescale(minor: number, from: number, to: number): number {
  if (to >= from) return toNumber(BigInt(minor) * 10n ** BigInt(to - from));
  return toNumber(mulRound(minor, `0.${'0'.repeat(from - to - 1)}1`));
}

/** The motion with every amount carried over from one currency's exponent to another's. */
export function rescaleMotion(m: Motion, from: number, to: number): Motion {
  if (from === to) return m;
  const out: Motion = { ...m };
  for (const key of AMOUNT_FIELDS) {
    const value = m[key];
    if (value !== undefined) out[key] = rescale(value, from, to);
  }
  return out;
}
