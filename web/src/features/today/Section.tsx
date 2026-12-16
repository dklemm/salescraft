// One panel of Today (docs/SPEC.md R-5.1.15): its heading with how many, the rows, or a sentence when
// there are none. The day's lists and the agent panels (AgentPanels) all render through it, so loading,
// emptiness, a failed read and the count badge look and behave alike everywhere on the page.
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { Badge, Card, type BadgeTone } from '../../ui/base';
import { ErrorMessage } from '../../ui/messages';
import styles from './Today.module.css';

export function Section({
  id,
  title,
  count,
  badge,
  tone = 'neutral',
  empty,
  error,
  alerts,
  footer,
  children,
}: {
  id: string;
  title: string;
  /** Undefined while the list loads (or when it could not be read). */
  count: number | undefined;
  /** What the heading's badge says when there are rows; the count unless given (e.g. "5+"). */
  badge?: ReactNode;
  tone?: BadgeTone;
  empty: string;
  /** Why the list could not be read: said in the panel, which then no longer says "Loading…". */
  error?: unknown;
  /** Other messages above the rows (e.g. a refused approval). */
  alerts?: ReactNode;
  /** Below the rows (e.g. a link to the whole list). */
  footer?: ReactNode;
  children: ReactNode;
}) {
  const { t } = useTranslation('common');
  const failed = error !== undefined && error !== null;
  return (
    <Card className={styles['section']}>
      <section aria-labelledby={id}>
        <h2 id={id} className={styles['heading']}>
          {title}
          {count === undefined || count === 0 ? null : <Badge tone={tone}>{badge ?? count}</Badge>}
        </h2>
        {failed ? <ErrorMessage error={error} /> : null}
        {alerts}
        {count === undefined ? (
          failed ? null : (
            <p className={styles['muted']}>{t('loading')}</p>
          )
        ) : count === 0 ? (
          <p className={styles['muted']}>{empty}</p>
        ) : (
          <ul className={styles['rows']}>{children}</ul>
        )}
        {footer}
      </section>
    </Card>
  );
}
