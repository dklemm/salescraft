import { QueryClientProvider } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import { I18nextProvider, useTranslation } from 'react-i18next';

import type { Api } from '../api/client';
import { ApiProvider } from '../api/context';
import { createQueryClient, useMe } from '../api/queries';
import { report } from '../api/report';
import { AcceptInvite } from '../features/auth/AcceptInvite';
import { ForgotPassword } from '../features/auth/ForgotPassword';
import { Login } from '../features/auth/Login';
import { SetPassword } from '../features/auth/SetPassword';
import { Members } from '../features/members/Members';
import { Home } from '../features/shell/Home';
import { NotFound } from '../features/shell/NotFound';
import { Shell } from '../features/shell/Shell';
import { createI18n } from '../i18n';
import { initialLocale, isLocale, type Locale } from '../i18n/locales';
import { ErrorBoundary } from '../ui/ErrorBoundary';
import { ErrorMessage } from '../ui/messages';
import { listenForViolations } from './csp';
import { Navigate, RouterProvider, useRouter } from './router';

/** The app: the API, data cache, translations and routes. */
export function App({ api, locale = initialLocale() }: { api: Api; locale?: Locale }) {
  const [queryClient] = useState(() => createQueryClient(api));
  const [i18n] = useState(() => createI18n(locale));
  useEffect(() => {
    const setLang = (lng: string) => {
      document.documentElement.lang = lng;
    };
    setLang(i18n.language);
    i18n.on('languageChanged', setLang);
    return () => {
      i18n.off('languageChanged', setLang);
    };
  }, [i18n]);
  // Errors nothing caught, and what the CSP blocked, are reported (CLAUDE.md "Observable, with quiet logs").
  useEffect(() => {
    // An error event without its error carries nothing to act on: a cross-origin script's
    // "Script error." or the browser's benign "ResizeObserver loop completed with undelivered
    // notifications", which can fire over and over.
    const onError = (e: ErrorEvent) => {
      if (e.error === null || e.error === undefined) return;
      report(api, 'unhandled', e.error);
    };
    const onRejection = (e: PromiseRejectionEvent) => {
      report(api, 'unhandled', e.reason);
    };
    window.addEventListener('error', onError);
    window.addEventListener('unhandledrejection', onRejection);
    const stopViolations = listenForViolations(api);
    return () => {
      stopViolations();
      window.removeEventListener('error', onError);
      window.removeEventListener('unhandledrejection', onRejection);
    };
  }, [api]);
  return (
    <ApiProvider api={api}>
      <QueryClientProvider client={queryClient}>
        <I18nextProvider i18n={i18n}>
          <RouterProvider>
            <Page />
          </RouterProvider>
        </I18nextProvider>
      </QueryClientProvider>
    </ApiProvider>
  );
}

/** The pages before sign-in, by path. */
const publicPages: Record<string, () => React.ReactNode> = {
  '/login': () => <Login />,
  '/forgot-password': () => <ForgotPassword />,
  '/reset-password': () => <SetPassword mode="reset" />,
  '/set-password': () => <SetPassword mode="set" />,
  '/accept-invite': () => <AcceptInvite />,
};

/** The page of the path, in an error boundary that starts afresh on every page. */
function Page() {
  const { path } = useRouter();
  return (
    <ErrorBoundary key={path}>
      <Routes />
    </ErrorBoundary>
  );
}

function Routes() {
  const { path } = useRouter();
  const { t, i18n } = useTranslation('common');
  const me = useMe();
  // Signed in, the person's own locale wins over the browser's.
  const userLocale = me.data?.user.locale;
  useEffect(() => {
    if (isLocale(userLocale) && userLocale !== i18n.language) void i18n.changeLanguage(userLocale);
  }, [userLocale, i18n]);

  const page = publicPages[path];
  if (page) return page();
  if (me.isPending) return <p className="loading">{t('loading')}</p>;
  if (me.isError) {
    return (
      <main className="auth">
        <ErrorMessage error={me.error} />
      </main>
    );
  }
  if (me.data === null) return <Navigate to="/login" />;
  const signedIn = me.data;
  let content: React.ReactNode;
  switch (path) {
    case '/':
      content = <Home me={signedIn} />;
      break;
    case '/members':
      content = <Members me={signedIn} />;
      break;
    default:
      content = <NotFound />;
  }
  return <Shell me={signedIn}>{content}</Shell>;
}
