// Rendering the base components in tests: with the app's catalogues, in a locale.
import { render } from '@testing-library/react';
import type { ReactNode } from 'react';
import { I18nextProvider } from 'react-i18next';

import { createI18n } from '../../i18n';
import type { Locale } from '../../i18n/locales';

/** Renders components with the texts of the locale (en-US by default). */
export function renderUi(ui: ReactNode, locale: Locale = 'en-US') {
  return render(<I18nextProvider i18n={createI18n(locale)}>{ui}</I18nextProvider>);
}
