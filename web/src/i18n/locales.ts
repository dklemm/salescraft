// The supported locales (docs/SPEC.md §5.2) and how the app picks one: the signed-in person's own
// setting, otherwise the browser's preferences, otherwise en-US.
import type { Schemas } from '../api/client';

export const LOCALES = [
  'en-US',
  'en-GB',
  'de-CH',
  'de-DE',
  'fr',
  'es',
  'it',
  'sv',
  'fi',
  'nb',
  'nl',
  'da',
] as const;

export type Locale = (typeof LOCALES)[number];

export const DEFAULT_LOCALE: Locale = 'en-US';

// The server's list (user.set_locale's enum) and this one are the same set: either changing alone
// fails to compile.
type ServerLocale = Schemas['SetLocaleInput']['locale'];
type Same<A, B> = [A] extends [B] ? ([B] extends [A] ? true : false) : false;
export const localesMatchServer: Same<Locale, ServerLocale> = true;

export function isLocale(value: unknown): value is Locale {
  return typeof value === 'string' && (LOCALES as readonly string[]).includes(value);
}

/** Languages whose bare tag means one of our regional locales (a browser asking for "de" gets de-DE). */
const regionalDefaults = new Map<string, Locale>([
  ['en', 'en-US'],
  ['de', 'de-DE'],
]);

/**
 * Norwegian: Bokmål is what "no" means in practice, and every Nynorsk ("nn") reader reads it
 * (assumed 2026-12-15, not confirmed; see docs/assumptions/). Maps, so a tag such as "__proto__" is
 * no key.
 */
const aliases = new Map<string, Locale>([
  ['no', 'nb'],
  ['nb-no', 'nb'],
  ['no-no', 'nb'],
  ['nn', 'nb'],
  ['nn-no', 'nb'],
]);

/** One browser language tag as a supported locale, if it is one. */
function match(tag: string): Locale | undefined {
  const lower = tag.trim().toLowerCase();
  const exact = LOCALES.find((l) => l.toLowerCase() === lower);
  if (exact) return exact;
  const aliased = aliases.get(lower);
  if (aliased) return aliased;
  const language = lower.split('-')[0] ?? '';
  // Liechtenstein writes "ss" like Switzerland (assumed 2026-12-15, not confirmed; docs/assumptions/).
  if (language === 'de' && /-(ch|li)$/.test(lower)) return 'de-CH';
  if (language === 'en' && /-(gb|uk|ie|au|nz)$/.test(lower)) return 'en-GB';
  return regionalDefaults.get(language) ?? aliases.get(language) ?? LOCALES.find((l) => l === language);
}

/** The first of the browser's preferred languages that we support, else en-US. */
export function negotiate(preferred: readonly string[]): Locale {
  for (const tag of preferred) {
    const locale = match(tag);
    if (locale) return locale;
  }
  return DEFAULT_LOCALE;
}

/** Where the last locale used on this browser is kept, for the pages before sign-in. */
export const STORAGE_KEY = 'crm.locale';

/** The locale before anyone signs in: the one last used on this browser, else the browser's languages. */
export function initialLocale(
  stored: string | null = safeStorage()?.getItem(STORAGE_KEY) ?? null,
  preferred: readonly string[] = navigator.languages,
): Locale {
  return isLocale(stored) ? stored : negotiate(preferred);
}

/** Remembers the locale on this browser (ignored where storage is unavailable). */
export function remember(locale: Locale) {
  safeStorage()?.setItem(STORAGE_KEY, locale);
}

function safeStorage(): Storage | undefined {
  try {
    return window.localStorage;
  } catch {
    return undefined;
  }
}
