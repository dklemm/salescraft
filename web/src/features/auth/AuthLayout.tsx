import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { Button, Card } from '../../ui/base';
import { ErrorMessage, Notice, type Messages } from '../../ui/messages';
import styles from './AuthLayout.module.css';

/**
 * The frame of the pages before sign-in (R-5.1.1): the product's name as a wordmark above a centred
 * card with the page's title, its content and, at the card's foot, its links.
 */
export function AuthLayout({
  title,
  children,
  links,
}: {
  title: string;
  children: ReactNode;
  /** The links to the other pages before sign-in ("Forgot your password?", "Back to sign in"). */
  links?: ReactNode;
}) {
  const { t } = useTranslation('common');
  return (
    <main className={styles['page']}>
      <div className={styles['column']}>
        <p className={styles['wordmark']}>
          <span className={styles['mark']} aria-hidden="true" />
          {t('appName')}
        </p>
        <Card className={styles['card']}>
          <h1 className={styles['title']}>{title}</h1>
          {children}
          {links === undefined ? null : <p className={styles['links']}>{links}</p>}
        </Card>
      </div>
    </main>
  );
}

/** A line under the title that says what the page is for. */
export function AuthIntro({ children }: { children: ReactNode }) {
  return <p className={styles['intro']}>{children}</p>;
}

/**
 * A page's form: its fields, the error of the last attempt (announced as it appears, R-5.1.1) and one
 * full-width primary button, busy while the request runs.
 */
export function AuthForm({
  onSubmit,
  submit,
  pending,
  error,
  children,
}: {
  onSubmit: () => void;
  /** The button's label. */
  submit: string;
  pending: boolean;
  /** The last attempt's error, or null. */
  error: ReactNode;
  children: ReactNode;
}) {
  return (
    <form
      className={styles['form']}
      onSubmit={(e) => {
        e.preventDefault();
        onSubmit();
      }}
    >
      {children}
      {error}
      <Button type="submit" variant="primary" fullWidth loading={pending}>
        {submit}
      </Button>
    </form>
  );
}

/** What went wrong, in a tinted box, for the codes the page expects in its own words. */
export function AuthError({ error, messages }: { error: unknown; messages?: Messages }) {
  return (
    <div className={styles['problem']}>
      <ErrorMessage error={error} {...(messages === undefined ? {} : { messages })} />
    </div>
  );
}

/** A problem known before any request (a link without its token), announced as the page shows. */
export function AuthAlert({ children }: { children: ReactNode }) {
  return (
    <div className={styles['problem']}>
      <p role="alert">{children}</p>
    </div>
  );
}

/** A confirmation, in a tinted box, announced politely. */
export function AuthNotice({ children }: { children: ReactNode }) {
  return (
    <div className={styles['notice']}>
      <Notice>{children}</Notice>
    </div>
  );
}
