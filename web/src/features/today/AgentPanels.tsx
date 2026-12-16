// Today's agent panels (docs/proposals/agents.md §3.8, docs/SPEC.md R-5.1.15): the proposals waiting for
// a person, approved in place or opened in Approvals, and the agents' new insights, both of the line the
// switcher shows.
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { Link } from '../../app/router';
import { hasRoute } from '../../app/routes';
import { formatRelative } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import { Badge, Button, type BadgeTone } from '../../ui/base';
import { ErrorMessage } from '../../ui/messages';
import { useToast } from '../../ui/overlay';
import {
  APPROVALS_PATH,
  approvalsPath,
  useApprove,
  useProposals,
  type ListedProposal,
} from '../approvals/api';
import { RecordLink, useCommandWords, useDecisionErrors } from '../approvals/labels';
import { useNewInsights } from './api';
import { Section } from './Section';
import styles from './Today.module.css';

/** How many waiting proposals Today shows; Approvals has the rest. */
export const PROPOSALS_SHOWN = 5;
const INSIGHTS = '/insights';

const severityTone: Record<'info' | 'warning' | 'critical', BadgeTone> = {
  info: 'neutral',
  warning: 'warning',
  critical: 'danger',
};

export function PendingProposals({ line }: { line: string | undefined }) {
  const { t } = useTranslation('today');
  const words = useCommandWords();
  const errors = useDecisionErrors();
  const toast = useToast();
  const { locale } = useLocale();
  const query = useProposals({ status: 'pending', businessLine: line });
  const approve = useApprove();
  const [now] = useState(() => new Date());
  const page = query.data?.pages[0];
  const shown = page?.proposals.slice(0, PROPOSALS_SHOWN);
  const more =
    page !== undefined && (page.proposals.length > PROPOSALS_SHOWN || page.nextCursor !== undefined);
  const approveOne = (p: ListedProposal) => {
    approve.mutate(p.id, {
      onSuccess: () => {
        toast.success(t('proposals.approved', { command: words(p.command) }));
      },
    });
  };
  return (
    <Section
      id="today-proposals"
      title={t('proposals.title')}
      count={shown?.length}
      badge={more ? t('proposals.many', { count: shown?.length ?? 0 }) : undefined}
      tone="accent"
      empty={t('proposals.empty')}
      error={query.error}
      alerts={approve.isError ? <ErrorMessage error={approve.error} messages={errors} /> : null}
      footer={
        hasRoute(APPROVALS_PATH) ? (
          <p className={styles['more']}>
            <Link to={approvalsPath({ line })} className={styles['link']}>
              {t('proposals.open')}
            </Link>
          </p>
        ) : null
      }
    >
      {shown?.map((p) => (
        <li key={p.id} className={styles['row']}>
          <div className={styles['body']}>
            <p className={styles['title']}>{words(p.command)}</p>
            <p className={styles['meta']}>
              {t('proposals.meta', {
                agent: p.agentName,
                when: formatRelative(locale, p.createdAt, now),
              })}{' '}
              <RecordLink entities={p.preview.entities} />
            </p>
          </div>
          <Button
            size="sm"
            variant="primary"
            disabled={approve.isPending}
            aria-label={t('proposals.approveNamed', { command: words(p.command), agent: p.agentName })}
            onClick={() => {
              approveOne(p);
            }}
          >
            {t('proposals.approve')}
          </Button>
        </li>
      ))}
    </Section>
  );
}

export function NewInsights({ line }: { line: string | undefined }) {
  const { t } = useTranslation('today');
  const { locale } = useLocale();
  const query = useNewInsights(line);
  const [now] = useState(() => new Date());
  const insights = query.data?.insights;
  return (
    <Section
      id="today-insights"
      title={t('insights.title')}
      count={insights?.length}
      badge={
        query.data?.nextCursor === undefined
          ? undefined
          : t('proposals.many', { count: insights?.length ?? 0 })
      }
      empty={t('insights.empty')}
      error={query.error}
      footer={
        hasRoute(INSIGHTS) ? (
          <p className={styles['more']}>
            <Link to={INSIGHTS} className={styles['link']}>
              {t('insights.open')}
            </Link>
          </p>
        ) : null
      }
    >
      {insights?.map((i) => (
        <li key={i.id} className={styles['row']}>
          <div className={styles['body']}>
            <p className={styles['title']}>
              <Badge tone={severityTone[i.severity]}>{t(`insights.severity.${i.severity}`)}</Badge> {i.title}
            </p>
            <p className={styles['meta']}>
              {t('insights.meta', {
                agent: i.agentName,
                when: formatRelative(locale, i.createdAt, now),
              })}
            </p>
          </div>
        </li>
      ))}
    </Section>
  );
}
