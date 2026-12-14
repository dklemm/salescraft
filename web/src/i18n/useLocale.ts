import { useCallback } from 'react';
import { useTranslation } from 'react-i18next';

import { DEFAULT_LOCALE, isLocale, remember, type Locale } from './locales';

/** The locale the app shows, and switching it (remembered on this browser for the pages before sign-in). */
export function useLocale(): { locale: Locale; setLocale: (locale: Locale) => void } {
  const { i18n } = useTranslation();
  const locale = isLocale(i18n.language) ? i18n.language : DEFAULT_LOCALE;
  const setLocale = useCallback(
    (next: Locale) => {
      remember(next);
      void i18n.changeLanguage(next);
    },
    [i18n],
  );
  return { locale, setLocale };
}
