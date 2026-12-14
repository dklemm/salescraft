// Dates, lists and language names, formatted per locale by Intl (docs/SPEC.md §5.2), never by hand.
import type { Locale } from './locales';

/** A date (an API timestamp) as the locale writes it, e.g. "Dec 21, 2026" or "21.12.2026". */
export function formatDate(locale: Locale, iso: string): string {
  return new Intl.DateTimeFormat(locale, { dateStyle: 'medium' }).format(new Date(iso));
}

/** Names joined as the locale joins a list ("A, B, and C" or "A, B und C"). */
export function formatList(locale: Locale, items: readonly string[]): string {
  return new Intl.ListFormat(locale, { style: 'long', type: 'conjunction' }).format(items);
}

/** A locale's name in its own language ("Deutsch (Schweiz)"), so everyone finds theirs. */
export function languageName(locale: Locale): string {
  return (
    new Intl.DisplayNames([locale], { type: 'language', languageDisplay: 'standard' }).of(locale) ?? locale
  );
}
