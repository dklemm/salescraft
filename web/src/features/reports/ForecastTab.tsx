// The Forecast tab (docs/SPEC.md R-3.16.9, R-5.1.27): won so far and the weighted open value expected
// per week, month or quarter, stacked; tiles for what was won and is expected, and for the overdue and
// undated open deals, kept out of every bucket (docs/assumptions/reports.md#a3), each opening its deals.
import { useTranslation } from 'react-i18next';

import {
  ChartFrame,
  ColumnChart,
  datumTable,
  StatTile,
  type ChartDatum,
  type ChartSeries,
} from '../../ui/charts';
import { Table, type Column } from '../../ui/data';
import { useForecast, type ForecastReport } from './api';
import { useReportFormat } from './format';
import {
  amountOf,
  NothingInPeriod,
  ReportError,
  ReportLoading,
  Tiles,
  useChosenKey,
  type TabContext,
} from './parts';
import styles from './Reports.module.css';

type Bucket = ForecastReport['buckets'][number];

export function ForecastTab({ ctx }: { ctx: TabContext }) {
  const { t } = useTranslation('reports');
  const f = useReportFormat();
  const interval = ctx.filters.interval;
  const report = useForecast(ctx.scope, ctx.period, interval, ctx.ready);
  const r = report.data;
  const { key, picker } = useChosenKey(ctx, [
    ...(r?.total.won.values ?? []).map((v) => ({ currency: v.currency, kind: v.kind, size: v.amountMinor })),
    ...[...(r?.total.open.values ?? []), ...(r?.overdue.values ?? []), ...(r?.undated.values ?? [])].map(
      (v) => ({ currency: v.currency, kind: v.kind, size: v.totalMinor }),
    ),
  ]);
  if (report.isError) return <ReportError error={report.error} />;
  if (r === undefined) return <ReportLoading />;
  const keyed = key === undefined ? {} : { currency: key.currency, kind: key.kind };
  const money = (value: number) => (key === undefined ? f.count(value) : f.money(key.currency, value));
  const won: ChartSeries = { key: 'won', label: t('forecast.won'), colour: 2, fill: 'solid' };
  const open: ChartSeries = { key: 'open', label: t('forecast.weighted'), colour: 1, fill: 'hatch' };
  const label = (b: Bucket) => f.bucket(b.from, interval);
  const data: ChartDatum[] = r.buckets.map((b) => ({
    key: b.from,
    label: label(b),
    values: {
      won: amountOf(b.won.values, key, (v) => v.amountMinor),
      open: amountOf(b.open.values, key, (v) => v.weightedMinor),
    },
    note: b.partial ? t('partial') : undefined,
  }));
  const bucketDeals = (b: Bucket) => {
    const period = { from: b.from, to: b.to };
    ctx.open({
      title: label(b),
      sections: [
        { label: t('forecast.won'), query: { when: 'closed', status: 'won', period } },
        { label: t('forecast.expected'), query: { when: 'expected', period } },
      ],
    });
  };
  const columns: Column<Bucket>[] = [
    { key: 'bucket', header: t(`interval.${interval}`), cell: (b) => label(b) },
    {
      key: 'won',
      header: t('forecast.won'),
      numeric: true,
      cell: (b) => f.moneyList(b.won.values),
    },
    {
      key: 'open',
      header: t('forecast.expected'),
      numeric: true,
      cell: (b) => f.moneyList(b.open.values.map((v) => ({ ...v, amountMinor: v.totalMinor }))),
    },
    {
      key: 'weighted',
      header: t('forecast.weighted'),
      numeric: true,
      cell: (b) => f.moneyList(b.open.values.map((v) => ({ ...v, amountMinor: v.weightedMinor }))),
    },
  ];
  const nothing = r.total.won.count === 0 && r.total.open.count === 0;
  return (
    <div className={styles['report']}>
      {picker}
      <Tiles label={t('figures')}>
        <StatTile
          label={t('forecast.wonInPeriod')}
          value={money(amountOf(r.total.won.values, key, (v) => v.amountMinor))}
          onSelect={() => {
            ctx.open({
              title: t('forecast.wonInPeriod'),
              sections: [{ query: { when: 'closed', status: 'won', period: ctx.period, ...keyed } }],
            });
          }}
        />
        <StatTile
          label={t('forecast.weightedInPeriod')}
          value={money(amountOf(r.total.open.values, key, (v) => v.weightedMinor))}
          onSelect={() => {
            ctx.open({
              title: t('forecast.weightedInPeriod'),
              sections: [{ query: { when: 'expected', period: ctx.period, ...keyed } }],
            });
          }}
        />
        <StatTile
          label={t('forecast.overdue')}
          value={t('dealCount', { count: r.overdue.count })}
          onSelect={() => {
            ctx.open({ title: t('forecast.overdue'), sections: [{ query: { when: 'overdue' } }] });
          }}
        />
        <StatTile
          label={t('forecast.undated')}
          value={t('dealCount', { count: r.undated.count })}
          onSelect={() => {
            ctx.open({ title: t('forecast.undated'), sections: [{ query: { when: 'undated' } }] });
          }}
        />
      </Tiles>
      {nothing ? <NothingInPeriod ctx={ctx} text={t('forecast.nothing')} /> : null}
      <ChartFrame
        title={t('forecast.chart', { interval })}
        series={[won, open]}
        table={datumTable({
          data,
          series: [won, open],
          formatValue: money,
          labelHeader: t(`interval.${interval}`),
          noteHeader: t('note'),
        })}
      >
        <ColumnChart
          data={data}
          series={[won, open]}
          layout="stacked"
          formatValue={money}
          formatTick={key === undefined ? undefined : f.tick(key.currency)}
          onSelect={(d) => {
            const b = r.buckets.find((x) => x.from === d.key);
            if (b !== undefined) bucketDeals(b);
          }}
        />
      </ChartFrame>
      <Table caption={t('forecast.table')} columns={columns} rows={r.buckets} rowKey={(b) => b.from} />
    </div>
  );
}
