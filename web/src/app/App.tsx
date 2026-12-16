import { QueryClientProvider } from '@tanstack/react-query';
import { Suspense, useEffect, useState } from 'react';
import { I18nextProvider, useTranslation } from 'react-i18next';

import type { Api } from '../api/client';
import { ApiProvider } from '../api/context';
import { createQueryClient, useMe } from '../api/queries';
import { report } from '../api/report';
import { AcceptInvite } from '../features/auth/AcceptInvite';
import { ForgotPassword } from '../features/auth/ForgotPassword';
import { Login } from '../features/auth/Login';
import { SetPassword } from '../features/auth/SetPassword';
import { NotFound } from '../features/shell/NotFound';
import { Shell } from '../features/shell/Shell';
import { createI18n } from '../i18n';
import { initialLocale, isLocale, type Locale } from '../i18n/locales';
import { ErrorBoundary } from '../ui/ErrorBoundary';
import { ErrorMessage } from '../ui/messages';
import { listenForViolations } from './csp';
import { PageLoading } from './lazy';
import { Navigate, resolve, RouterProvider, useRouter } from './router';
import { hasReturn, rememberReturn, takeReturn } from './returnTo';
import { ROUTES } from './routes';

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

/**
 * The page of the path, in an error boundary that starts afresh on every page. Signed in, the boundary
 * is inside the shell, so the shell stays as the pages change: its toasts, the chosen business line
 * (R-5.1.2) and the palette last while the app is open. The outer boundary catches a shell that fails
 * (its palette results or a quick-add dialog, say) and renders it again once the path changes, without
 * building the shell afresh on every page.
 */
function Page() {
  const { path } = useRouter();
  return (
    <ErrorBoundary resetKey={path}>
      <Routes />
    </ErrorBoundary>
  );
}

function Routes() {
  const { path, visit } = useRouter();
  const { t, i18n } = useTranslation('common');
  const me = useMe();
  // Signed in, the person's own locale wins over the browser's.
  const userLocale = me.data?.user.locale;
  useEffect(() => {
    if (isLocale(userLocale) && userLocale !== i18n.language) void i18n.changeLanguage(userLocale);
  }, [userLocale, i18n]);

  const page = publicPages[path];
  if (page) return <ErrorBoundary key={path}>{page()}</ErrorBoundary>;
  if (me.isPending) return <p className="loading">{t('loading')}</p>;
  if (me.isError) {
    return (
      <main className="auth">
        <ErrorMessage error={me.error} />
      </main>
    );
  }
  if (me.data === null) return <ToLogin />;
  if (path === '/' && hasReturn()) return <ReturnAfterLogin />;
  const signedIn = me.data;
  const found = resolve(ROUTES, path);
  const content = found ? found.route.page({ me: signedIn, params: found.params }) : <NotFound />;
  return (
    <Shell me={signedIn}>
      {/* Built afresh on each page (key), and rendered again after a failure on any navigation
          (resetKey), a link to the same page included: going to it again tries a failed chunk again. */}
      <ErrorBoundary key={path} resetKey={visit} inside>
        {/* A page's chunk loads on first use (app/lazy.tsx): placeholders meanwhile. */}
        <Suspense fallback={<PageLoading />}>{content}</Suspense>
      </ErrorBoundary>
    </Shell>
  );
}

/** Signed out: to sign-in, remembering the consent page to come back to (app/returnTo.ts). */
function ToLogin() {
  useState(() => {
    rememberReturn(window.location.pathname, window.location.hash);
  });
  return <Navigate to="/login" />;
}

/** Just signed in, at `/`: back to the page remembered before sign-in, else stay. */
function ReturnAfterLogin() {
  const [to] = useState(() => takeReturn() ?? '/');
  return <Navigate to={to} />;
}
