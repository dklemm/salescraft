// The Conversion tab (docs/SPEC.md R-3.16.11, R-5.1.27): with a pipeline, its stage funnel over the deals
// that entered it in the period (docs/assumptions/reports.md#a2), the conversion to the next stage under
// each bar, and beside it the agents' median days per stage (R-3.13, stage_durations); in any case the
// lead-to-deal conversion by source, as tiles and a table.
import { useTranslation } from 'react-i18next';

import {
  BarList,
  ChartFrame,
  datumTable,
  StatTile,
  type ChartDatum,
  type ChartSeries,
} from '../../ui/charts';
import { Table, type Column } from '../../ui/data';
import { Notice } from '../../ui/messages';
import {
  useConversion,
  useStageDurations,
  type ConversionReport,
  type DealsQuery,
  type StageDurations,
} from './api';
import { useReportFormat } from './format';
import { ReportError, ReportLoading, Tiles, type TabContext } from './parts';
import styles from './Reports.module.css';

type Source = ConversionReport['leads']['sources'][number];
type Duration = StageDurations['stages'][number];

export function ConversionTab({ ctx }: { ctx: TabContext }) {
  const { t } = useTranslation('reports');
  const report = useConversion(ctx.scope, ctx.period, ctx.ready);
  if (report.isError) return <ReportError error={report.error} />;
  if (report.data === undefined) return <ReportLoading />;
  const r = report.data;
  return (
    <div className={styles['report']}>
      {r.funnel === undefined ? (
        <Notice>{t('conversion.choosePipeline')}</Notice>
      ) : (
        <Funnel ctx={ctx} funnel={r.funnel} />
      )}
      <Leads leads={r.leads} />
    </div>
  );
}

function Funnel({ ctx, funnel }: { ctx: TabContext; funnel: NonNullable<ConversionReport['funnel']> }) {
  const { t } = useTranslation('reports');
  const f = useReportFormat();
  const count = (n: number) => f.count(n);
  const entered = (title: string, more: DealsQuery = {}) => {
    ctx.open({
      title,
      sections: [{ query: { when: 'entered', period: ctx.period, ...more } }],
      board: ctx.scope.pipeline,
    });
  };
  const reached: ChartSeries = { key: 'reached', label: t('conversion.reached'), colour: 1, fill: 'solid' };
  const last = funnel.stages.length - 1;
  const data: ChartDatum[] = funnel.stages.map((s, i) => ({
    key: s.key.id ?? String(i),
    label: s.key.name,
    values: { reached: s.reached },
    note:
      s.conversion.value === null
        ? undefined
        : t(i === last ? 'conversion.wonShare' : 'conversion.nextShare', { rate: f.rate(s.conversion) }),
  }));
  return (
    <>
      <Tiles label={t('conversion.funnelFigures')}>
        <StatTile
          label={t('conversion.cohort')}
          value={count(funnel.cohort)}
          onSelect={() => {
            entered(t('conversion.cohort'));
          }}
        />
        <StatTile
          label={t('conversion.won')}
          value={count(funnel.won)}
          onSelect={() => {
            entered(t('conversion.won'), { status: 'won' });
          }}
        />
        <StatTile
          label={t('conversion.lost')}
          value={count(funnel.lost)}
          onSelect={() => {
            entered(t('conversion.lost'), { status: 'lost' });
          }}
        />
        <StatTile
          label={t('conversion.open')}
          value={count(funnel.open)}
          onSelect={() => {
            entered(t('conversion.open'), { status: 'open' });
          }}
        />
        <StatTile
          label={t('conversion.winRate')}
          value={f.rate(funnel.winRate)}
          numerator={count(funnel.winRate.numerator)}
          denominator={count(funnel.winRate.denominator)}
        />
      </Tiles>
      <div className={styles['beside']}>
        <ChartFrame
          title={t('conversion.funnel')}
          table={datumTable({
            data,
            series: [reached],
            formatValue: count,
            labelHeader: t('groupBy.stage'),
            noteHeader: t('conversion.rate'),
          })}
        >
          <BarList
            data={data}
            series={reached}
            formatValue={count}
            onSelect={(d) => {
              const stage = funnel.stages.find((s) => s.key.id === d.key);
              if (stage?.key.id !== undefined) entered(d.label, { reachedStage: stage.key.id });
            }}
          />
        </ChartFrame>
        <Durations ctx={ctx} />
      </div>
    </>
  );
}

/** The median and 75th-percentile days per stage, from the agents' stage_durations. */
function Durations({ ctx }: { ctx: TabContext }) {
  const { t } = useTranslation('reports');
  const f = useReportFormat();
  const durations = useStageDurations(ctx.scope, ctx.period, ctx.ready);
  const columns: Column<Duration>[] = [
    { key: 'stage', header: t('groupBy.stage'), cell: (s) => s.name },
    { key: 'stays', header: t('conversion.stays'), numeric: true, cell: (s) => f.count(s.stays) },
    { key: 'median', header: t('conversion.median'), numeric: true, cell: (s) => f.days(s.medianDays) },
    { key: 'p75', header: t('conversion.p75'), numeric: true, cell: (s) => f.days(s.p75Days) },
  ];
  return (
    <section className={styles['durations']} aria-labelledby="report-durations">
      <h3 id="report-durations" className={styles['subheading']}>
        {t('conversion.durations')}
      </h3>
      {durations.isError ? <ReportError error={durations.error} /> : null}
      <Table
        caption={t('conversion.durations')}
        columns={columns}
        rows={durations.data?.stages ?? []}
        rowKey={(s) => s.stageId}
        loading={durations.isPending}
      />
    </section>
  );
}

function Leads({ leads }: { leads: ConversionReport['leads'] }) {
  const { t } = useTranslation('reports');
  const f = useReportFormat();
  const columns: Column<Source>[] = [
    { key: 'source', header: t('conversion.source'), cell: (s) => t(`leads:source.${s.source}`) },
    { key: 'created', header: t('conversion.created'), numeric: true, cell: (s) => f.count(s.created) },
    { key: 'converted', header: t('conversion.converted'), numeric: true, cell: (s) => f.count(s.converted) },
    {
      key: 'disqualified',
      header: t('conversion.disqualified'),
      numeric: true,
      cell: (s) => f.count(s.disqualified),
    },
    { key: 'open', header: t('conversion.openLeads'), numeric: true, cell: (s) => f.count(s.open) },
    { key: 'rate', header: t('conversion.leadRate'), numeric: true, cell: (s) => f.rate(s.conversionRate) },
  ];
  return (
    <section className={styles['report']} aria-labelledby="report-leads">
      <h3 id="report-leads" className={styles['subheading']}>
        {t('conversion.leads')}
      </h3>
      <p className={styles['muted']}>{t('conversion.leadsScope')}</p>
      <Tiles label={t('conversion.leadFigures')}>
        <StatTile label={t('conversion.created')} value={f.count(leads.total.created)} />
        <StatTile label={t('conversion.converted')} value={f.count(leads.total.converted)} />
        <StatTile
          label={t('conversion.leadRate')}
          value={f.rate(leads.total.conversionRate)}
          numerator={f.count(leads.total.conversionRate.numerator)}
          denominator={f.count(leads.total.conversionRate.denominator)}
        />
      </Tiles>
      <Table
        caption={t('conversion.bySource')}
        columns={columns}
        rows={leads.sources}
        rowKey={(s) => s.source}
        empty={<p className={styles['muted']}>{t('conversion.noLeads')}</p>}
      />
    </section>
  );
}
