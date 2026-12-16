// The Pipeline tab (docs/SPEC.md R-3.16.7, R-5.1.27): the open deals now: tiles for the deals, their
// value and weighted value, a BarList of the weighted value in front of the total by stage (or the
// grouping chosen), and every currency and kind in the table below.
import { useTranslation } from 'react-i18next';

import { Button } from '../../ui/base';
import {
  BarList,
  ChartFrame,
  datumTable,
  StatTile,
  type ChartDatum,
  type ChartSeries,
} from '../../ui/charts';
import { EmptyState, Table, type Column } from '../../ui/data';
import { useQuickAdd } from '../search/QuickAdd';
import { usePipelineReport, type DealsQuery, type PipelineReport, type RowKey } from './api';
import { pipelineGrouping, type PipelineGrouping } from './filters';
import { useReportFormat } from './format';
import {
  amountOf,
  ReportError,
  ReportLoading,
  RowDeals,
  Tiles,
  useChosenKey,
  useRowName,
  type TabContext,
} from './parts';
import styles from './Reports.module.css';

type Row = PipelineReport['rows'][number];

/** The deals behind a row of the grouping. */
export function rowQuery(groupBy: PipelineGrouping, key: RowKey): DealsQuery {
  switch (groupBy) {
    case 'stage':
      return key.id === undefined ? {} : { stage: key.id };
    case 'pipeline':
      return key.id === undefined ? {} : { pipeline: key.id };
    case 'businessLine':
      return key.id === undefined ? {} : { businessLine: key.id };
    case 'owner':
      return key.id === undefined ? { unowned: true } : { owner: key.id };
  }
}

export function PipelineTab({ ctx }: { ctx: TabContext }) {
  const { t } = useTranslation('reports');
  const f = useReportFormat();
  const quickAdd = useQuickAdd();
  const rowName = useRowName();
  const groupBy = pipelineGrouping(ctx.filters);
  const report = usePipelineReport(ctx.scope, groupBy, ctx.ready);
  const values = report.data?.total.values ?? [];
  const { key, picker } = useChosenKey(
    ctx,
    values.map((v) => ({ currency: v.currency, kind: v.kind, size: v.totalMinor })),
  );
  if (report.isError) return <ReportError error={report.error} />;
  if (report.data === undefined) return <ReportLoading />;
  const r = report.data;
  if (r.total.count === 0 && ctx.scope.pipeline === undefined && ctx.scope.owner === undefined) {
    return (
      <EmptyState
        title={t('empty.noDeals')}
        description={t('empty.noDealsText')}
        action={
          <Button
            variant="primary"
            onClick={() => {
              quickAdd('deal');
            }}
          >
            {t('empty.addDeal')}
          </Button>
        }
      />
    );
  }
  const open = (title: string, query: DealsQuery, board?: string) => {
    ctx.open({ title, sections: [{ query: { status: 'open', ...query } }], board });
  };
  const keyed = key === undefined ? {} : { currency: key.currency, kind: key.kind };
  const weighted: ChartSeries = { key: 'weighted', label: t('pipeline.weighted'), colour: 1, fill: 'hatch' };
  const total: ChartSeries = { key: 'total', label: t('pipeline.value'), colour: 1, fill: 'outline' };
  const data: ChartDatum[] = r.rows.map((row) => ({
    key: row.key.id ?? '-',
    label: rowName(row.key),
    values: {
      weighted: amountOf(row.values, key, (v) => v.weightedMinor),
      total: amountOf(row.values, key, (v) => v.totalMinor),
    },
  }));
  const money = (value: number) => (key === undefined ? f.count(value) : f.money(key.currency, value));
  const columns: Column<Row>[] = [
    { key: 'name', header: t(`groupBy.${groupBy}`), cell: (row) => rowName(row.key) },
    { key: 'count', header: t('pipeline.deals'), numeric: true, cell: (row) => f.count(row.count) },
    {
      key: 'total',
      header: t('pipeline.value'),
      numeric: true,
      cell: (row) => f.moneyList(row.values.map((v) => ({ ...v, amountMinor: v.totalMinor }))),
    },
    {
      key: 'weighted',
      header: t('pipeline.weighted'),
      numeric: true,
      cell: (row) => f.moneyList(row.values.map((v) => ({ ...v, amountMinor: v.weightedMinor }))),
    },
  ];
  return (
    <div className={styles['report']}>
      {picker}
      <Tiles label={t('figures')}>
        <StatTile
          label={t('pipeline.openDeals')}
          value={f.count(r.total.count)}
          onSelect={() => {
            open(t('pipeline.openDeals'), {});
          }}
        />
        <StatTile
          label={
            key === undefined
              ? t('pipeline.value')
              : t('withKind', { label: t('pipeline.value'), kind: f.kind(key.kind) })
          }
          value={money(amountOf(values, key, (v) => v.totalMinor))}
          onSelect={() => {
            open(t('pipeline.value'), keyed);
          }}
        />
        <StatTile
          label={t('pipeline.weighted')}
          value={money(amountOf(values, key, (v) => v.weightedMinor))}
          onSelect={() => {
            open(t('pipeline.weighted'), keyed);
          }}
        />
      </Tiles>
      {r.total.unpriced > 0 ? (
        <p className={styles['muted']}>{t('unpriced', { count: r.total.unpriced })}</p>
      ) : null}
      {data.length === 0 ? null : (
        <ChartFrame
          title={t('pipeline.chart', { grouping: groupBy })}
          series={[weighted, total]}
          table={datumTable({
            data,
            series: [weighted, total],
            formatValue: money,
            labelHeader: t(`groupBy.${groupBy}`),
          })}
        >
          <BarList
            data={data}
            series={weighted}
            behind={total}
            formatValue={money}
            onSelect={(d) => {
              const row = r.rows.find((x) => (x.key.id ?? '-') === d.key);
              if (row === undefined) return;
              const board = groupBy === 'stage' ? ctx.scope.pipeline : undefined;
              open(d.label, rowQuery(groupBy, row.key), board);
            }}
          />
        </ChartFrame>
      )}
      {r.rows.length === 0 ? null : (
        <Table
          caption={t('pipeline.table')}
          columns={columns}
          rows={r.rows}
          rowKey={(row) => row.key.id ?? '-'}
          rowActions={(row) => (
            <RowDeals
              name={rowName(row.key)}
              onOpen={() => {
                open(
                  rowName(row.key),
                  rowQuery(groupBy, row.key),
                  groupBy === 'stage' ? ctx.scope.pipeline : undefined,
                );
              }}
            />
          )}
        />
      )}
    </div>
  );
}
