// What an agent did (docs/proposals/agents.md §3.8, docs/SPEC.md R-3.13.9, R-5.1.23): the events it ran,
// newest first, from the same `history` query agents read: each command in words, when, the person who
// approved it if it was a proposal, the record it changed and what changed, field by field.
import { useTranslation } from 'react-i18next';

import { useMembers } from '../../api/queries';
import { formatDateTime } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import { Button } from '../../ui/base';
import { EmptyState, Skeleton } from '../../ui/data';
import { ErrorMessage } from '../../ui/messages';
import { displayName } from '../../ui/people';
import { RecordLink, useCommandWords } from '../approvals/labels';
import { Changes } from '../timeline/events';
import { useAgentActivity, type AgentDetail } from './api';
import styles from './Agents.module.css';

export function AgentActivity({ agent }: { agent: AgentDetail }) {
  const { t } = useTranslation('agents');
  const { locale } = useLocale();
  const words = useCommandWords();
  const members = useMembers();
  const history = useAgentActivity(agent.id);
  const events = history.data?.pages.flatMap((p) => p.events) ?? [];
  const approver = (id: string) => {
    const m = members.data?.find((x) => x.userId === id);
    return m === undefined ? t('activity.someone') : displayName(m);
  };
  if (history.isPending) {
    return (
      <div className={styles['tab']} aria-busy="true">
        <Skeleton shape="text" width="full" />
        <Skeleton shape="text" width="threeQuarters" />
      </div>
    );
  }
  return (
    <div className={styles['tab']}>
      {/* A failed read (or "Show older") is said above the events already read, which stay. */}
      {history.isError ? <ErrorMessage error={history.error} /> : null}
      {history.data === undefined ? null : events.length === 0 ? (
        <EmptyState headingLevel={3} title={t('activity.emptyTitle')} description={t('activity.emptyText')} />
      ) : (
        <ol className={styles['events']} aria-label={t('activity.label', { name: agent.name })}>
          {events.map((e) => (
            <li key={e.id} className={styles['event']}>
              <p className={styles['eventHead']}>
                <span className={styles['eventTitle']}>{words(e.command)}</span>
                <RecordLink entities={e.entities} />
              </p>
              <p className={styles['muted']}>
                <time dateTime={e.occurredAt}>{formatDateTime(locale, e.occurredAt)}</time>
                {e.approvedBy === undefined ? null : (
                  <> · {t('activity.approvedBy', { person: approver(e.approvedBy) })}</>
                )}
              </p>
              <Changes changes={e.changes} entities={e.entities} />
            </li>
          ))}
        </ol>
      )}
      {history.hasNextPage ? (
        <Button
          className={styles['more']}
          loading={history.isFetchingNextPage}
          onClick={() => {
            void history.fetchNextPage();
          }}
        >
          {t('activity.more')}
        </Button>
      ) : null}
    </div>
  );
}
