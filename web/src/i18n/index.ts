// i18next with ICU messages (i18next-icu). Catalogues: locales/<locale>/<namespace>.json, one set per
// locale of docs/SPEC.md §5.2, each written for its market (CLAUDE.md); catalogues.test.ts keeps their
// keys and placeholders in step with en-US.
import i18next, { type i18n } from 'i18next';
import ICU from 'i18next-icu';

import { DEFAULT_LOCALE, type Locale } from './locales';

export const NAMESPACES = [
  'common',
  'auth',
  'shell',
  'members',
  'deals',
  'today',
  'search',
  'leads',
  'integrations',
  'import',
  'lists',
  'connect',
  'agents',
  'approvals',
  'insights',
  'outreach',
  'reports',
] as const;

type Catalogue = Record<string, unknown>;

const files = import.meta.glob<Catalogue>('./locales/*/*.json', { eager: true, import: 'default' });

/** The catalogues by locale and namespace. */
export const resources: Record<string, Record<string, Catalogue>> = {};
for (const [path, catalogue] of Object.entries(files)) {
  const [, locale, file] = /\.\/locales\/([^/]+)\/([^/]+)\.json$/.exec(path) ?? [];
  if (locale === undefined || file === undefined) continue;
  resources[locale] = { ...resources[locale], [file]: catalogue };
}

/** A new i18next instance in the locale, with every catalogue loaded (they are bundled). */
export function createI18n(locale: Locale): i18n {
  const instance = i18next.createInstance();
  void instance.use(ICU).init({
    resources,
    lng: locale,
    fallbackLng: DEFAULT_LOCALE,
    ns: [...NAMESPACES],
    defaultNS: 'common',
    initAsync: false,
    interpolation: { escapeValue: false }, // React escapes
    returnNull: false,
  });
  return instance;
}
