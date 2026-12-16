// The Insights feed (`/insights`, docs/proposals/agents.md §3.8, docs/SPEC.md R-3.13.8, R-5.1.26): the
// agents' analyses of the line the switcher shows, newest first, the new ones by default; filtered by
// status and severity, kept in the address. Each is a card: its severity, its title, its agent and age,
// what it is about (linked to the record's page where it has one), its body as safe Markdown set apart as
// the agent's words, and how many changes it suggests. A new one is accepted (its suggestions become
// proposals; Approvals then opens on the agent's proposals) or dismissed; a decided one says by whom and
// when. With none, it says what agents can post and, for owners and admins, links to connecting one.
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useRecordName } from '../../api/catalogue';
import type { Me } from '../../api/client';
import { useAllBusinessLines, useMembers } from '../../api/queries';
import { Link, useRouter, useSearchParams } from '../../app/router';
import { hasRoute } from '../../app/routes';
import { formatDate, formatRelative } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import { Badge, Button, Card, FormField, Select, type BadgeTone } from '../../ui/base';
import { EmptyState, PageHeader } from '../../ui/data';
import { ErrorMessage, type Messages } from '../../ui/messages';
import { useToast } from '../../ui/overlay';
import { displayName, mayConfigure } from '../../ui/people';
import { AGENTS_PATH } from '../agents/api';
import { approvalsPath } from '../approvals/api';
import { useCommandWords, Written } from '../approvals/labels';
import { LineName } from '../records/dialogs';
import { ALL_LINES, useSelectedLine } from '../shell/selectedLine';
import {
  INSIGHTS_PATH,
  scopePath,
  SEVERITIES,
  STATUSES,
  useAcceptInsight,
  useDismissInsight,
  useInsights,
  type Insight,
  type InsightFilters,
  type Severity,
} from './api';
import { InsightMarkdown } from './InsightMarkdown';
import styles from './Insights.module.css';

/** The status filter's value for every status. */
export const ANY = 'any';

export const severityTone: Record<Severity, BadgeTone> = {
  info: 'neutral',
  warning: 'warning',
  critical: 'danger',
};

/** The filters from the address: `?status=` (new unless another or `any`), `?severity=`. */
export function filtersOf(params: URLSearchParams): Omit<InsightFilters, 'businessLine'> {
  const status = params.get('status');
  const severity = params.get('severity');
  return {
    status: status === ANY ? undefined : (STATUSES.find((s) => s === status) ?? 'new'),
    severity: SEVERITIES.find((s) => s === severity),
  };
}

/** The refusals of accepting and dismissing an insight, for a person. */
function useInsightErrors(): Messages {
  const { t } = useTranslation('insights');
  return {
    insight_not_found: t('errors.gone'),
    insight_not_new: t('errors.decided'),
    version_conflict: t('errors.changed'),
    agent_deactivated: t('errors.agentDeactivated'),
    business_line_forbidden: t('errors.lineForbidden'),
    invalid_input: t('errors.suggestion'),
    invalid_suggestion: t('errors.suggestion'),
    agent_policy_denied: t('errors.suggestion'),
  };
}

export function InsightsPage({ me }: { me: Me }) {
  const { t } = useTranslation('insights');
  const { line } = useSelectedLine();
  const [params, setParams] = useSearchParams();
  const filters = filtersOf(params);
  const query = useInsights({ ...filters, businessLine: line === ALL_LINES ? undefined : line });
  const insights = query.data?.pages.flatMap((p) => p.insights) ?? [];
  const [now] = useState(() => new Date());
  const narrowed = filters.status !== 'new' || filters.severity !== undefined;
  const set = (next: Record<string, string | undefined>) => {
    setParams({ ...Object.fromEntries(params), ...next });
  };
  return (
    <>
      <PageHeader title={t('title')} description={t('description')} />
      <div className={styles['filters']} role="group" aria-label={t('filters.label')}>
        <FormField label={t('filters.status')}>
          <Select
            value={filters.status ?? ANY}
            options={[
              ...STATUSES.map((s) => ({ value: s, label: t(`status.${s}`) })),
              { value: ANY, label: t('filters.anyStatus') },
            ]}
            onValueChange={(status) => {
              set({ status: status === 'new' ? undefined : status });
            }}
          />
        </FormField>
        <FormField label={t('filters.severity')}>
          <Select
            value={filters.severity ?? ANY}
            options={[
              { value: ANY, label: t('filters.anySeverity') },
              ...SEVERITIES.map((s) => ({ value: s, label: t(`today:insights.severity.${s}`) })),
            ]}
            onValueChange={(severity) => {
              set({ severity: severity === ANY ? undefined : severity });
            }}
          />
        </FormField>
      </div>
      {query.isError ? <ErrorMessage error={query.error} /> : null}
      {query.isPending ? <p className={styles['muted']}>{t('common:loading')}</p> : null}
      {query.isSuccess && insights.length === 0 ? (
        narrowed ? (
          <EmptyState title={t('empty.filtered')} description={t('empty.filteredText')} />
        ) : (
          <EmptyState
            title={t('empty.title')}
            description={t('empty.text')}
            action={
              mayConfigure(me) && hasRoute(AGENTS_PATH) ? (
                <Link to={AGENTS_PATH} className={styles['link']}>
                  {t('empty.connect')}
                </Link>
              ) : undefined
            }
          />
        )
      ) : null}
      {insights.length === 0 ? null : (
        <ul className={styles['list']} aria-label={t('list')}>
          {insights.map((i) => (
            <li key={i.id}>
              <InsightCard insight={i} now={now} />
            </li>
          ))}
        </ul>
      )}
      {query.hasNextPage ? (
        <div className={styles['more']}>
          <Button
            loading={query.isFetchingNextPage}
            onClick={() => {
              void query.fetchNextPage();
            }}
          >
            {t('more')}
          </Button>
        </div>
      ) : null}
    </>
  );
}

/** What an insight is about: its kind, the record's name or line where known, linked where it has a page. */
function Scope({ insight }: { insight: Insight }) {
  const { t } = useTranslation('insights');
  const lines = useAllBusinessLines();
  const contact =
    insight.scopeType === 'person' || insight.scopeType === 'organisation' ? insight.scopeType : null;
  const name = useRecordName(contact ?? 'person', contact === null ? null : (insight.scopeId ?? null));
  const kind =
    insight.scopeType === 'deal' || contact !== null || insight.scopeType === 'lead'
      ? t(`approvals:record.${insight.scopeType}`)
      : insight.scopeType === 'pipeline'
        ? t('deals:board.pipeline')
        : insight.scopeType === 'business_line'
          ? t('shell:lineSwitcher.label')
          : t('scope.workspace');
  const path = scopePath(insight);
  const named = name.data !== undefined && name.data !== '';
  const label = named ? name.data : kind;
  return (
    <span className={styles['scope']}>
      <span className={styles['muted']}>{t('scope.label')}</span>{' '}
      {named ? <span className={styles['muted']}>{kind}</span> : null}{' '}
      {insight.scopeType === 'business_line' && lines.data !== undefined ? (
        <LineName line={lines.data.find((l) => l.id === insight.scopeId)} />
      ) : path === null ? (
        <span>{label}</span>
      ) : (
        <Link to={path} className={styles['link']}>
          {label}
        </Link>
      )}
    </span>
  );
}

/** Who decided an insight and when, in words. */
function Decided({ insight }: { insight: Insight }) {
  const { t } = useTranslation('insights');
  const { locale } = useLocale();
  const members = useMembers();
  if (insight.status === 'new') return null;
  const m = members.data?.find((x) => x.userId === insight.decidedBy);
  return (
    <p className={styles['meta']}>
      <Badge tone={insight.status === 'accepted' ? 'success' : 'neutral'}>
        {t(`status.${insight.status}`)}
      </Badge>
      {insight.decidedAt === undefined ? null : (
        <span>
          {t('card.decided', {
            status: t(`status.${insight.status}`),
            name: m === undefined ? t('card.someone') : displayName(m),
            date: formatDate(locale, insight.decidedAt),
          })}
        </span>
      )}
      {insight.status === 'accepted' && insight.proposalIds.length > 0 ? (
        <Link to={approvalsPath({ agent: insight.agentId })} className={styles['link']}>
          {t('card.openProposals')}
        </Link>
      ) : null}
    </p>
  );
}

function InsightCard({ insight, now }: { insight: Insight; now: Date }) {
  const { t } = useTranslation('insights');
  const { locale } = useLocale();
  const words = useCommandWords();
  const toast = useToast();
  const errors = useInsightErrors();
  const { navigate } = useRouter();
  const accept = useAcceptInsight();
  const dismiss = useDismissInsight();
  const titleId = `insight-${insight.id}`;
  const busy = accept.isPending || dismiss.isPending;
  const error = accept.error ?? dismiss.error;
  return (
    <Card>
      <article aria-labelledby={titleId} className={styles['card']}>
        <div className={styles['head']}>
          <Badge tone={severityTone[insight.severity]}>
            {t(`today:insights.severity.${insight.severity}`)}
          </Badge>
          <h2 id={titleId} className={styles['title']}>
            {insight.title}
          </h2>
        </div>
        <p className={styles['meta']}>
          <span>
            {t('card.meta', {
              agent: insight.agentName,
              when: formatRelative(locale, insight.createdAt, now),
            })}
          </span>
          <Scope insight={insight} />
        </p>
        {insight.body === '' ? null : (
          <Written by={t('card.writtenBy', { agent: insight.agentName })}>
            <InsightMarkdown text={insight.body} />
          </Written>
        )}
        {insight.suggestions.length === 0 ? null : (
          <div className={styles['suggestions']}>
            <p className={styles['subheading']}>
              {t('card.suggestions', { count: insight.suggestions.length })}
            </p>
            <ul className={styles['suggestionList']}>
              {insight.suggestions.map((s, n) => (
                // Suggestions have no id: their place is theirs, fixed once the insight is posted.
                <li key={n}>
                  <span className={styles['command']}>{words(s.command)}</span>
                  {s.rationale === undefined || s.rationale === '' ? null : (
                    <span className={styles['rationale']}>{s.rationale}</span>
                  )}
                </li>
              ))}
            </ul>
          </div>
        )}
        <Decided insight={insight} />
        {insight.status === 'new' ? (
          <div className={styles['actions']}>
            <Button
              variant="primary"
              size="sm"
              disabled={busy}
              loading={accept.isPending}
              aria-label={t('card.acceptNamed', { title: insight.title })}
              onClick={() => {
                dismiss.reset();
                // mutateAsync, not mutate's callbacks: the refetch that follows drops the card from
                // the New feed, and a callback given to mutate never runs once its card has unmounted.
                accept.mutateAsync(insight).then(
                  (answer) => {
                    toast.success(t('accepted', { count: answer.proposals.length }));
                    // Only while the person is still on the feed: an answer that comes after they went
                    // elsewhere does not pull them off the page they chose.
                    if (answer.proposals.length > 0 && window.location.pathname === INSIGHTS_PATH) {
                      navigate(approvalsPath({ agent: insight.agentId }));
                    }
                  },
                  () => undefined, // said on the card through accept.error
                );
              }}
            >
              {t('card.accept')}
            </Button>
            <Button
              size="sm"
              disabled={busy}
              loading={dismiss.isPending}
              aria-label={t('card.dismissNamed', { title: insight.title })}
              onClick={() => {
                accept.reset();
                dismiss.mutateAsync(insight).then(
                  () => {
                    toast.success(t('dismissed'));
                  },
                  () => undefined, // said on the card through dismiss.error
                );
              }}
            >
              {t('card.dismiss')}
            </Button>
          </div>
        ) : null}
        {error === null ? null : <ErrorMessage error={error} messages={errors} />}
      </article>
    </Card>
  );
}
