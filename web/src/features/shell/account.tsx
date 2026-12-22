import { createContext, use, useMemo, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { useLogout, useSetLocale } from '../../api/queries';
import { useRouter } from '../../app/router';
import type { Locale } from '../../i18n/locales';
import { useLocale } from '../../i18n/useLocale';
import { ErrorMessage } from '../../ui/messages';
import { useStartOidc } from '../auth/api';

/** What the user menu and the palette both do for the signed-in person. */
export interface Account {
  /** Shows the app in the locale at once and saves it as their setting (`user.set_locale`, R-5.2.1). */
  changeLanguage: (locale: Locale) => void;
  /** Ends the session and goes to sign-in; stays when that fails. */
  signOut: () => void;
  /**
   * Links the person's identity at the workspace's provider (purpose `link`, R-4.5.27): off to the
   * provider, back at Settings › Sign-in with how it went.
   */
  linkProvider: () => void;
}

const AccountContext = createContext<Account | null>(null);
const FailureContext = createContext<ReactNode>(null);

/** The account actions of the shell. Needs the shell's AccountProvider above. */
export function useAccount(): Account {
  const account = use(AccountContext);
  if (account === null) throw new Error('useAccount outside the shell');
  return account;
}

/** Why the last language change or sign-out failed, where the shell shows it: above the page. */
export function AccountFailure() {
  return use(FailureContext);
}

/**
 * Holds the account actions for the menu and the palette; their failures show in one place
 * (AccountFailure), whichever of the two started them.
 */
export function AccountProvider({ children }: { children: ReactNode }) {
  const { t } = useTranslation();
  const { setLocale } = useLocale();
  const { navigate } = useRouter();
  const saveLocale = useSetLocale();
  const logout = useLogout();
  const link = useStartOidc();
  const { mutate: save } = saveLocale;
  const { mutate: end } = logout;
  const { mutate: startLink } = link;
  const account = useMemo<Account>(
    () => ({
      changeLanguage: (locale) => {
        setLocale(locale);
        save({ locale });
      },
      signOut: () => {
        end(undefined, {
          onSuccess: () => {
            navigate('/login', { replace: true });
          },
        });
      },
      linkProvider: () => {
        startLink({ purpose: 'link' });
      },
    }),
    [setLocale, save, end, navigate, startLink],
  );
  const failure = (
    <>
      {saveLocale.isError ? <ErrorMessage error={saveLocale.error} /> : null}
      {logout.isError ? <ErrorMessage error={logout.error} /> : null}
      {link.isError ? (
        <ErrorMessage
          error={link.error}
          messages={{
            oidc_unavailable: t('auth:callback.unavailable'),
            too_many_attempts: t('auth:login.tooManyAttempts'),
          }}
        />
      ) : null}
    </>
  );
  return (
    <AccountContext value={account}>
      <FailureContext value={failure}>{children}</FailureContext>
    </AccountContext>
  );
}
