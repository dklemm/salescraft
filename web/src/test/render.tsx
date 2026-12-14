import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render } from '@testing-library/react';
import type { ReactNode } from 'react';
import { I18nextProvider } from 'react-i18next';

import type { Api } from '../api/client';
import { ApiProvider } from '../api/context';
import { RouterProvider } from '../app/router';
import { createI18n } from '../i18n';
import type { Locale } from '../i18n/locales';

/** Renders a screen with the app's providers: the fake server's API, a fresh cache, en-US texts. */
export function renderWith(
  ui: ReactNode,
  api: Api,
  { path = '/', locale = 'en-US' }: { path?: string; locale?: Locale } = {},
) {
  window.history.replaceState(null, '', path);
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const i18n = createI18n(locale);
  const result = render(
    <ApiProvider api={api}>
      <QueryClientProvider client={client}>
        <I18nextProvider i18n={i18n}>
          <RouterProvider>{ui}</RouterProvider>
        </I18nextProvider>
      </QueryClientProvider>
    </ApiProvider>,
  );
  return { ...result, client, i18n };
}
