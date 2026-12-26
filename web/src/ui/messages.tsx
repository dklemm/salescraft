import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { ApiError } from '../api/client';
import { Icon } from './base';
import styles from './messages.module.css';

/** Messages for the problem codes a screen expects, by code (docs/SPEC.md §5.3). */
export type Messages = Partial<Record<string, string>>;

/**
 * What went wrong, for a person: the screen's own message for the code, else a general one. The
 * general one quotes the answer's trace id when there is one, so the person can pass it on.
 */
export function useErrorText(): (error: unknown, messages?: Messages) => string {
  const { t } = useTranslation('common');
  return (error, messages) => {
    if (!(error instanceof ApiError)) return t('errors.generic');
    const own = messages?.[error.code];
    if (own !== undefined) return own;
    switch (error.code) {
      case 'network':
        return t('errors.network');
      case 'forbidden':
        return t('errors.forbidden');
      case 'version_conflict':
        return t('errors.versionConflict');
      case 'workspace_not_found':
        return t('errors.workspaceNotFound');
      case 'unauthenticated':
        return t('errors.unauthenticated');
      default:
        return error.traceId === undefined
          ? t('errors.generic')
          : t('errors.genericWithReference', { traceId: error.traceId });
    }
  };
}

/**
 * The message for invalid input: the password rule when the server named the password, else a general
 * request to check the entries (an over-long name or a mangled link token is no password problem).
 */
export function useInvalidInputText(passwordMessage: string): (error: unknown) => string {
  const { t } = useTranslation('common');
  return (error) =>
    error instanceof ApiError && error.locations.includes('body.password')
      ? passwordMessage
      : t('errors.invalidInput');
}

/** An error, announced to screen readers as it appears. */
export function ErrorMessage({ error, messages }: { error: unknown; messages?: Messages }) {
  const text = useErrorText();
  return (
    <p role="alert" className="error">
      {text(error, messages)}
    </p>
  );
}

/** A confirmation, announced politely. */
export function Notice({ children }: { children: ReactNode }) {
  return (
    <p role="status" className="notice">
      {children}
    </p>
  );
}

/** A caution to read before going on (a secret shown only once, no domain allowed), as a note. */
export function Caution({ children }: { children: ReactNode }) {
  return (
    <p role="note" className={styles['caution']}>
      <Icon.CircleAlert size={16} aria-hidden="true" />
      <span>{children}</span>
    </p>
  );
}
