// The Won/lost tab (docs/SPEC.md R-3.16.10, R-5.1.27): tiles for the value won, the deals won and lost,
// the win rate, the average won deal and the median sales cycle; won beside lost per bucket; the lost
// reasons as bars; with a grouping, its rows in a table. Every figure opens its deals.
import { useTranslation } from 'react-i18next';

import {
  BarList,
  ChartFrame,
  ColumnChart,
  datumTable,
  StatTile,
  type ChartDatum,
  type ChartSeries,
} from '../../ui/charts';
import { Table, type Column } from '../../ui/data';
import { useWinLoss, type WinLossReport } from './api';
import { periodGrouping } from './filters';
import { useReportFormat } from './format';
import { rowQuery } from './PipelineTab';
import {
  amountOf,
  NothingInPeriod,
  ReportError,
  ReportLoading,
  Tiles,
  useChosenKey,
  RowDeals,
  useRowName,
  type TabContext,
} from './parts';
import styles from './Reports.module.css';

type Row = WinLossReport['rows'][number];
type Bucket = WinLossReport['series'][number];

export function WinLossTab({ ctx }: { ctx: TabContext }) {
  const { t } = useTranslation('reports');
  const f = useReportFormat();
  const rowName = useRowName();
  const interval = ctx.filters.interval;
  const groupBy = periodGrouping(ctx.filters);
  const report = useWinLoss(ctx.scope, ctx.period, interval, groupBy, ctx.ready);
  const r = report.data;
  const { key, picker } = useChosenKey(
    ctx,
    (r?.total.values ?? []).map((v) => ({
      currency: v.currency,
      kind: v.kind,
      size: v.wonMinor + v.lostMinor,
    })),
  );
  if (report.isError) return <ReportError error={report.error} />;
  if (r === undefined) return <ReportLoading />;
  const keyed = key === undefined ? {} : { currency: key.currency, kind: key.kind };
  const total = r.total;
  const closed = (status: 'won' | 'lost', title: string, more = {}) => {
    ctx.open({ title, sections: [{ query: { when: 'closed', status, period: ctx.period, ...more } }] });
  };
  const money = (value: number) => (key === undefined ? f.count(value) : f.money(key.currency, value));
  const count = (value: number) => f.count(value);
  // No average without won deals (R-3.16.10), whether or not lost deals gave the period a key.
  const average =
    key === undefined || total.won === 0
      ? Number.NaN
      : amountOf(total.values, key, (v) => v.averageWonMinor ?? Number.NaN);
  const wonSeries: ChartSeries = { key: 'won', label: t('winLoss.won'), colour: 2, fill: 'solid' };
  const lostSeries: ChartSeries = { key: 'lost', label: t('winLoss.lost'), colour: 4, fill: 'hatch' };
  const label = (b: Bucket) => f.bucket(b.from, interval);
  const buckets: ChartDatum[] = r.series.map((b) => ({
    key: b.from,
    label: label(b),
    values: { won: b.won, lost: b.lost },
    note: b.partial ? t('partial') : undefined,
  }));
  const reasons: ChartDatum[] = r.lostReasons.map((row) => ({
    key: row.key.id ?? row.key.name,
    label: row.archived ? t('winLoss.archived', { name: row.key.name }) : row.key.name,
    values: { lost: row.count },
  }));
  const columns: Column<Row>[] = [
    { key: 'name', header: t(`groupBy.${groupBy}`), cell: (row) => rowName(row.key) },
    { key: 'won', header: t('winLoss.won'), numeric: true, cell: (row) => count(row.won) },
    { key: 'lost', header: t('winLoss.lost'), numeric: true, cell: (row) => count(row.lost) },
    { key: 'rate', header: t('winLoss.winRate'), numeric: true, cell: (row) => f.rate(row.winRate) },
    {
      key: 'value',
      header: t('winLoss.wonValue'),
      numeric: true,
      cell: (row) => f.moneyList(row.values.map((v) => ({ ...v, amountMinor: v.wonMinor }))),
    },
    {
      key: 'cycle',
      header: t('winLoss.cycle'),
      numeric: true,
      cell: (row) => f.days(row.salesCycleDays.median),
    },
  ];
  return (
    <div className={styles['report']}>
      {picker}
      <Tiles label={t('figures')}>
        <StatTile
          label={t('winLoss.wonValue')}
          value={money(amountOf(total.values, key, (v) => v.wonMinor))}
          onSelect={() => {
            closed('won', t('winLoss.wonValue'), keyed);
          }}
        />
        <StatTile
          label={t('winLoss.wonDeals')}
          value={count(total.won)}
          onSelect={() => {
            closed('won', t('winLoss.wonDeals'));
          }}
        />
        <StatTile
          label={t('winLoss.lostDeals')}
          value={count(total.lost)}
          onSelect={() => {
            closed('lost', t('winLoss.lostDeals'));
          }}
        />
        <StatTile
          label={t('winLoss.winRate')}
          value={f.rate(total.winRate)}
          numerator={count(total.winRate.numerator)}
          denominator={count(total.winRate.denominator)}
        />
        <StatTile label={t('winLoss.average')} value={Number.isNaN(average) ? f.none : money(average)} />
        <StatTile label={t('winLoss.cycle')} value={f.days(total.salesCycleDays.median)} />
      </Tiles>
      {total.won + total.lost === 0 ? <NothingInPeriod ctx={ctx} text={t('winLoss.nothing')} /> : null}
      {buckets.length === 0 ? null : (
        <ChartFrame
          title={t('winLoss.chart', { interval })}
          series={[wonSeries, lostSeries]}
          table={datumTable({
            data: buckets,
            series: [wonSeries, lostSeries],
            formatValue: count,
            labelHeader: t(`interval.${interval}`),
            noteHeader: t('note'),
          })}
        >
          <ColumnChart
            data={buckets}
            series={[wonSeries, lostSeries]}
            layout="grouped"
            integer
            formatValue={count}
            onSelect={(d) => {
              const b = r.series.find((x) => x.from === d.key);
              if (b === undefined) return;
              const period = { from: b.from, to: b.to };
              ctx.open({
                title: label(b),
                sections: [
                  { label: t('winLoss.won'), query: { when: 'closed', status: 'won', period } },
                  { label: t('winLoss.lost'), query: { when: 'closed', status: 'lost', period } },
                ],
              });
            }}
          />
        </ChartFrame>
      )}
      {reasons.length === 0 ? null : (
        <ChartFrame
          title={t('winLoss.reasons')}
          table={datumTable({
            data: reasons,
            series: [lostSeries],
            formatValue: count,
            labelHeader: t('winLoss.reason'),
          })}
        >
          <BarList
            data={reasons}
            series={lostSeries}
            formatValue={count}
            onSelect={(d) => {
              closed('lost', d.label, { lostReason: d.key });
            }}
          />
        </ChartFrame>
      )}
      {groupBy === 'none' || r.rows.length === 0 ? null : (
        <Table
          caption={t('winLoss.table', { grouping: groupBy })}
          columns={columns}
          rows={r.rows}
          rowKey={(row) => row.key.id ?? '-'}
          rowActions={(row) => (
            <RowDeals
              name={rowName(row.key)}
              onOpen={() => {
                ctx.open({
                  title: rowName(row.key),
                  sections: [
                    {
                      label: t('winLoss.won'),
                      query: {
                        when: 'closed',
                        status: 'won',
                        period: ctx.period,
                        ...rowQuery(groupBy, row.key),
                      },
                    },
                    {
                      label: t('winLoss.lost'),
                      query: {
                        when: 'closed',
                        status: 'lost',
                        period: ctx.period,
                        ...rowQuery(groupBy, row.key),
                      },
                    },
                  ],
                });
              }}
            />
          )}
        />
      )}
    </div>
  );
}
