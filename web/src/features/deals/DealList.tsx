// The deals of a pipeline as a table (`/deals?view=list`, docs/SPEC.md R-5.1.13): open ones by default,
// won, lost or all by the status filter (`?status=`, `all` for every one), newest first, 50 at a time with
// "Show more" (R-3.6.8).
import { useTranslation } from 'react-i18next';

import { useMembers } from '../../api/queries';
import type { Schemas } from '../../api/client';
import { Link, useSearchParams } from '../../app/router';
import { formatDay } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import { Badge, Button, FormField, Select } from '../../ui/base';
import { EmptyState, Table, type Column } from '../../ui/data';
import { ErrorMessage } from '../../ui/messages';
import { displayName } from '../../ui/people';
import { MoneyValue } from '../records/CustomFieldValue';
import { dealPath, STATUSES, useDealList, type Deal, type DealFilters, type DealStatus } from './api';
import { DealFlags } from './DealCard';
import styles from './Deals.module.css';
import { statusTone, useDealLabels } from './labels';

const ALL = 'all';

/** The status the list shows: `?status=` (`all`: any), open when absent. */
export function statusFrom(params: URLSearchParams): DealStatus | undefined {
  const asked = params.get('status');
  if (asked === ALL) return undefined;
  return STATUSES.find((s) => s === asked) ?? 'open';
}

export function DealList({ pipeline, filters }: { pipeline: Schemas['Pipeline']; filters: DealFilters }) {
  const { t } = useTranslation('deals');
  const { locale } = useLocale();
  const labels = useDealLabels();
  const members = useMembers();
  const [params, setParams] = useSearchParams();
  const status = statusFrom(params);
  const list = useDealList({ pipeline: pipeline.id, ...filters, status });
  const stageName = (id: string) => pipeline.stages.find((s) => s.id === id)?.name ?? '';
  const owner = (id: string | undefined) => {
    const m = id === undefined ? undefined : members.data?.find((x) => x.userId === id);
    return m === undefined ? '' : displayName(m);
  };
  const columns: Column<Deal>[] = [
    {
      key: 'title',
      header: t('list.title'),
      cell: (d) => (
        <Link to={dealPath(d.id)} className={styles['link']}>
          {d.title}
        </Link>
      ),
    },
    { key: 'stage', header: t('list.stage'), cell: (d) => stageName(d.stageId) },
    { key: 'organisation', header: t('list.organisation'), cell: (d) => d.organisationName ?? '' },
    {
      key: 'value',
      header: t('list.value'),
      numeric: true,
      cell: (d) => <MoneyValue amountMinor={d.valueMinor} currency={d.currency} />,
    },
    {
      key: 'weighted',
      header: t('list.weighted'),
      numeric: true,
      cell: (d) => <MoneyValue amountMinor={d.weightedValueMinor} currency={d.currency} />,
    },
    { key: 'owner', header: t('list.owner'), cell: (d) => owner(d.ownerId) },
    {
      key: 'close',
      header: t('list.expectedClose'),
      cell: (d) => (d.expectedCloseDate === undefined ? '' : formatDay(locale, d.expectedCloseDate)),
    },
    {
      key: 'status',
      header: t('list.status'),
      cell: (d) => (
        <span className={styles['flags']}>
          <Badge tone={statusTone[d.status]}>{labels.status(d.status)}</Badge>
          <DealFlags deal={d} />
        </span>
      ),
    },
  ];
  const rows = list.data?.pages.flatMap((p) => p.rows) ?? [];
  return (
    <>
      <div className={styles['filters']}>
        <FormField label={t('list.statusFilter')}>
          <Select
            value={status ?? ALL}
            options={[
              ...STATUSES.map((s) => ({ value: s, label: labels.status(s) })),
              { value: ALL, label: t('list.anyStatus') },
            ]}
            onValueChange={(next) => {
              setParams({ ...Object.fromEntries(params), status: next === 'open' ? undefined : next });
            }}
          />
        </FormField>
      </div>
      {list.isError ? <ErrorMessage error={list.error} /> : null}
      <Table
        caption={t('list.caption', { pipeline: pipeline.name })}
        columns={columns}
        rows={rows}
        rowKey={(d) => d.id}
        loading={list.isPending}
        empty={<EmptyState title={t('list.emptyTitle')} description={t('list.emptyText')} />}
      />
      {list.hasNextPage ? (
        <div className={styles['more']}>
          <Button
            loading={list.isFetchingNextPage}
            onClick={() => {
              void list.fetchNextPage();
            }}
          >
            {t('list.showMore')}
          </Button>
        </div>
      ) : null}
    </>
  );
}
