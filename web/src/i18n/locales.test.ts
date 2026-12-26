import fc from 'fast-check';

import { formatDate, formatList, languageName } from './format';
import {
  DEFAULT_LOCALE,
  initialLocale,
  isLocale,
  LOCALES,
  negotiate,
  remember,
  STORAGE_KEY,
} from './locales';

// R-5.2.1: the locale before sign-in.
describe('negotiate', () => {
  it.each([
    [['de-CH', 'de'], 'de-CH'],
    [['de-AT'], 'de-DE'],
    [['de'], 'de-DE'],
    [['en-GB'], 'en-GB'],
    [['en-AU'], 'en-GB'],
    [['en'], 'en-US'],
    [['fr-CA', 'en'], 'fr'],
    [['no'], 'nb'],
    [['nb-NO'], 'nb'],
    // Assumed 2026-12-15, not confirmed (docs/assumptions/): Liechtenstein reads de-CH, and Nynorsk
    // readers read Bokmål.
    [['de-LI'], 'de-CH'],
    [['nn'], 'nb'],
    [['nn-NO', 'en'], 'nb'],
    [['pt-BR', 'sv-SE'], 'sv'],
    [['pt-BR', 'ja'], 'en-US'],
    [[], 'en-US'],
    // Found by the property below: tags that name an Object.prototype member are no locale.
    [['__proto__'], 'en-US'],
    [['constructor', 'toString-x'], 'en-US'],
  ])('%j → %s', (preferred, want) => {
    expect(negotiate(preferred)).toBe(want);
  });

  it('always picks a supported locale', () => {
    fc.assert(
      fc.property(fc.array(fc.string()), (preferred) => {
        expect(LOCALES).toContain(negotiate(preferred));
      }),
    );
  });

  it('takes a supported locale as it is, in any case, first in the list', () => {
    fc.assert(
      fc.property(fc.constantFrom(...LOCALES), fc.array(fc.string()), fc.boolean(), (locale, rest, upper) => {
        const tag = upper ? locale.toUpperCase() : locale;
        expect(negotiate([tag, ...rest])).toBe(locale);
      }),
    );
  });

  it('skips languages it does not support', () => {
    fc.assert(
      fc.property(
        fc.array(fc.constantFrom('ja', 'pt-BR', 'zh-Hans', 'ko', 'xx', '')),
        fc.constantFrom(...LOCALES),
        (unsupported, locale) => {
          expect(negotiate([...unsupported, locale])).toBe(locale);
        },
      ),
    );
  });
});

describe('initialLocale', () => {
  it("prefers the locale last used on this browser, then the browser's", () => {
    expect(initialLocale('fi', ['de'])).toBe('fi');
    expect(initialLocale('xx', ['de'])).toBe('de-DE');
    expect(initialLocale(null, [])).toBe(DEFAULT_LOCALE);
    remember('nl');
    expect(window.localStorage.getItem(STORAGE_KEY)).toBe('nl');
    expect(initialLocale()).toBe('nl');
  });

  it('knows its locales', () => {
    expect(isLocale('de-CH')).toBe(true);
    expect(isLocale('de')).toBe(false);
    expect(isLocale(3)).toBe(false);
  });
});

describe('formats', () => {
  it('formats dates, lists and language names with Intl', () => {
    expect(formatDate('en-US', '2026-12-21T10:00:00Z')).toBe('Dec 21, 2026');
    expect(formatDate('de-DE', '2026-12-21T10:00:00Z')).toBe('21.12.2026');
    expect(formatList('en-US', ['A', 'B', 'C'])).toBe('A, B, and C');
    expect(formatList('de-DE', ['A', 'B', 'C'])).toBe('A, B und C');
    expect(formatList('en-US', ['A', 'B'], 'disjunction')).toBe('A or B');
    expect(formatList('fi', ['A', 'B'], 'disjunction')).toBe('A tai B');
    expect(languageName('de-CH')).toBe('Deutsch (Schweiz)');
    expect(languageName('fi')).toBe('suomi');
  });
});
