// Money and decimals as people read and type them, per locale (docs/SPEC.md R-5.2.3). Amounts are
// integer minor units plus an ISO 4217 code whose exponent comes from GET /v1/currencies (CLAUDE.md
// "Money"); nothing here goes through a binary float: amounts are formatted from decimal strings
// (Intl.NumberFormat formats a string exactly) and parsed digit by digit.
import type { Locale } from '../../i18n/locales';

/** The largest amount in minor units a JavaScript number holds exactly (the API's int64 beyond it). */
export const MAX_MINOR = Number.MAX_SAFE_INTEGER;

/** The currency of the last resort, while the workspace has no business line to take one from. */
export const FALLBACK_CURRENCY = 'EUR';

/** The digits after the point a number custom field keeps (docs/SPEC.md R-3.8.6). */
export const MAX_DECIMALS = 18;

/** An amount: integer minor units of a currency. */
export interface Money {
  amountMinor: number;
  currency: string;
}

/** Why a typed amount or number was not read. */
export type ParseProblem = 'invalid' | 'precision' | 'range' | 'negative';

export type Parsed<T> = { ok: true; value: T } | { ok: false; problem: ParseProblem };

/** An amount in minor units as a plain decimal string: 123456 with exponent 2 is "1234.56". */
export function minorToDecimal(minor: number, exponent: number): string {
  if (!Number.isSafeInteger(minor)) throw new RangeError(`not a safe integer: ${String(minor)}`);
  const digits = Math.abs(minor)
    .toString()
    .padStart(exponent + 1, '0');
  const whole = digits.slice(0, digits.length - exponent);
  const fraction = digits.slice(digits.length - exponent);
  return (minor < 0 ? '-' : '') + whole + (exponent > 0 ? `.${fraction}` : '');
}

/** Intl formats a decimal string exactly; the lib types know only numbers and bigints. */
const exact = (decimal: string) => decimal as unknown as number;

/** An amount as the locale writes it, without the currency: 123456 (EUR) is "1,234.56" or "1.234,56". */
export function formatAmount(locale: Locale, minor: number, exponent: number): string {
  return new Intl.NumberFormat(locale, {
    minimumFractionDigits: exponent,
    maximumFractionDigits: exponent,
  }).format(exact(minorToDecimal(minor, exponent)));
}

/** An amount with its currency as the locale writes it: "€1,234.56", "1.234,56 €", "CHF 1’234.56". */
export function formatMoney(locale: Locale, money: Money, exponent: number): string {
  return new Intl.NumberFormat(locale, {
    style: 'currency',
    currency: money.currency,
    minimumFractionDigits: exponent,
    maximumFractionDigits: exponent,
  }).format(exact(minorToDecimal(money.amountMinor, exponent)));
}

/** A plain decimal string ("-12.5") as the locale writes it, every digit kept. */
export function formatDecimal(locale: Locale, decimal: string): string {
  const point = decimal.indexOf('.');
  const digits = point < 0 ? 0 : decimal.length - point - 1;
  const kept = Math.min(digits, 100);
  return new Intl.NumberFormat(locale, {
    minimumFractionDigits: kept,
    maximumFractionDigits: kept,
  }).format(exact(decimal));
}

interface Separators {
  group: string;
  decimal: string;
}

const separatorCache = new Map<string, Separators>();

/** The locale's group and decimal separators, as Intl writes them. */
export function separators(locale: Locale): Separators {
  const cached = separatorCache.get(locale);
  if (cached) return cached;
  const parts = new Intl.NumberFormat(locale).formatToParts(1234567.5);
  const found = {
    group: parts.find((p) => p.type === 'group')?.value ?? ',',
    decimal: parts.find((p) => p.type === 'decimal')?.value ?? '.',
  };
  separatorCache.set(locale, found);
  return found;
}

/** Spaces of every kind: locales group with a space, a no-break space or a narrow one. */
const SPACES = /[\s\u00a0\u202f\u2009]/g;
/** Minus signs: the hyphen-minus people type and the minus sign Intl writes. */
const MINUS = /^[-\u2212]/;

/**
 * A typed number as a plain decimal string, or why it is not one. Read in the locale's own way: its
 * decimal separator is the point; its group separator, spaces and apostrophes are dropped wherever they
 * are; a locale that does not group with "." also takes "." as the point when its own is absent
 * ("12.50" in French). At most `maxDecimals` digits after the point.
 */
export function parseDecimal(
  locale: Locale,
  text: string,
  { maxDecimals = MAX_DECIMALS, negative = true }: { maxDecimals?: number; negative?: boolean } = {},
): Parsed<string> {
  const { group, decimal } = separators(locale);
  let rest = text.replace(SPACES, '');
  const minus = MINUS.test(rest);
  if (minus) rest = rest.slice(1);
  rest = rest.split(group).join('').replace(/['’]/g, '');
  let point = decimal;
  if (!rest.includes(decimal) && group !== '.' && rest.includes('.')) point = '.';
  const pieces = rest.split(point);
  if (pieces.length > 2) return { ok: false, problem: 'invalid' };
  const whole = pieces[0] ?? '';
  const fraction = pieces[1] ?? '';
  if (!/^\d*$/.test(whole) || !/^\d*$/.test(fraction) || whole + fraction === '') {
    return { ok: false, problem: 'invalid' };
  }
  if (fraction.length > maxDecimals) return { ok: false, problem: 'precision' };
  if (minus && !negative && /[1-9]/.test(whole + fraction)) return { ok: false, problem: 'negative' };
  const plainWhole = whole.replace(/^0+(?=\d)/, '') || '0';
  const plain = plainWhole + (fraction === '' ? '' : `.${fraction}`);
  return { ok: true, value: minus && /[1-9]/.test(plain) ? `-${plain}` : plain };
}

/**
 * A typed amount in minor units of a currency with the exponent, or why it is not one: more digits
 * after the point than the currency has is "precision", an amount beyond what the app can hold exactly
 * is "range" (docs/SPEC.md R-5.2.3).
 */
export function parseAmount(
  locale: Locale,
  text: string,
  exponent: number,
  { negative = false }: { negative?: boolean } = {},
): Parsed<number> {
  const decimal = parseDecimal(locale, text, { maxDecimals: exponent, negative });
  if (!decimal.ok) return decimal;
  const minus = decimal.value.startsWith('-');
  const [whole = '0', fraction = ''] = (minus ? decimal.value.slice(1) : decimal.value).split('.');
  const digits = (whole + fraction.padEnd(exponent, '0')).replace(/^0+(?=\d)/, '');
  if (digits.length > String(MAX_MINOR).length || BigInt(digits) > BigInt(MAX_MINOR)) {
    return { ok: false, problem: 'range' };
  }
  const minor = Number(digits);
  return { ok: true, value: minus ? -minor : minor };
}

/** A currency's name in the locale ("Euro", "Schweizer Franken"), or its code. */
export function currencyName(locale: Locale, code: string): string {
  try {
    return new Intl.DisplayNames([locale], { type: 'currency' }).of(code) ?? code;
  } catch {
    return code;
  }
}
