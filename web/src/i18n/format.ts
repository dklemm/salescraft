// Dates, whole numbers, percentages, lists and language names, formatted per locale by Intl (docs/SPEC.md §5.2), never by hand.
import type { Locale } from './locales';

/** A date (an API timestamp) as the locale writes it, e.g. "Dec 21, 2026" or "21.12.2026". */
export function formatDate(locale: Locale, iso: string): string {
  return new Intl.DateTimeFormat(locale, { dateStyle: 'medium' }).format(new Date(iso));
}

/** A day (YYYY-MM-DD, no time zone) as the locale writes it: the same day on every reader's clock. */
export function formatDay(locale: Locale, isoDay: string): string {
  return new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeZone: 'UTC' }).format(
    new Date(`${isoDay}T00:00:00Z`),
  );
}

/**
 * The day a moment falls on, on the reader's clock, as the API writes a day (YYYY-MM-DD, the year in four
 * digits): not a locale's form, so it is the one place this is done by hand.
 */
export function localDay(moment: Date): string {
  const pad = (n: number, width = 2) => String(n).padStart(width, '0');
  return `${pad(moment.getFullYear(), 4)}-${pad(moment.getMonth() + 1)}-${pad(moment.getDate())}`;
}

/** A moment (an API timestamp) as the locale writes a day and a time, on the reader's clock. */
export function formatDateTime(locale: Locale, iso: string): string {
  return new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(iso));
}

/** A whole number grouped as the locale groups digits ("1,500,000", "1’500’000", "1 500 000"). */
export function formatInteger(locale: Locale, n: number): string {
  return new Intl.NumberFormat(locale, { maximumFractionDigits: 0 }).format(n);
}

/** A percentage given as a whole number from 0 to 100, as the locale writes it ("40%", "40 %"). */
export function formatPercent(locale: Locale, percent: number): string {
  return new Intl.NumberFormat(locale, { style: 'percent', maximumFractionDigits: 0 }).format(percent / 100);
}

/**
 * Names joined as the locale joins a list ("A, B, and C" or "A, B und C"); `disjunction` for one of
 * them ("A, B, or C"), as for the domain an email address is in.
 */
export function formatList(
  locale: Locale,
  items: readonly string[],
  type: 'conjunction' | 'disjunction' = 'conjunction',
): string {
  return new Intl.ListFormat(locale, { style: 'long', type }).format(items);
}

/** A locale's name in its own language ("Deutsch (Schweiz)"), so everyone finds theirs. */
export function languageName(locale: Locale): string {
  return (
    new Intl.DisplayNames([locale], { type: 'language', languageDisplay: 'standard' }).of(locale) ?? locale
  );
}

/** A country's name in the locale, or its code when the platform has no name for it. */
export function countryName(locale: Locale, code: string): string {
  try {
    return new Intl.DisplayNames([locale], { type: 'region', fallback: 'code' }).of(code) ?? code;
  } catch {
    return code;
  }
}

/** The units a relative time is said in, each with its length in milliseconds, largest first. */
const RELATIVE_UNITS: readonly [Intl.RelativeTimeFormatUnit, number][] = [
  ['day', 86_400_000],
  ['hour', 3_600_000],
  ['minute', 60_000],
];

/**
 * A moment (an API timestamp) relative to `now`, in the largest whole unit that fits, as the locale says
 * it: "3 hours ago", "in 6 days", "vor 5 Minuten". Under a minute it is "now" (0 minutes). Days are
 * whole 24 hours, so they are always counted ("1 day ago", "in 1 day"), never "yesterday" or "tomorrow":
 * 25 hours ago at half past midnight was the day before yesterday.
 */
export function formatRelative(locale: Locale, iso: string, now: Date): string {
  const diff = Date.parse(iso) - now.getTime();
  const counted = new Intl.RelativeTimeFormat(locale, { numeric: 'always' });
  const spoken = new Intl.RelativeTimeFormat(locale, { numeric: 'auto' });
  for (const [unit, length] of RELATIVE_UNITS) {
    const amount = Math.trunc(diff / length);
    if (amount !== 0) return (unit === 'day' ? counted : spoken).format(amount, unit);
  }
  return spoken.format(0, 'minute');
}
