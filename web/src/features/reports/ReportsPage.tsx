// The Reports page (`/reports/<tab>`, docs/proposals/reports.md §3.5, docs/SPEC.md R-5.1.27): the
// pipeline, forecast, won/lost and conversion reports as tabs, over the line chosen in the switcher,
// narrowed by the filter bar (pipeline, owner, period, interval, grouping), all kept in the address. Every
// figure opens the deals behind it in a drawer. A workspace without a pipeline in the line is led to
// set one up; a member without lines is told to ask for access to one.
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { usePipelines } from '../../api/catalogue';
import type { Me, Schemas } from '../../api/client';
import { useAllBusinessLines, useMembers } from '../../api/queries';
import { Link, useRouter, useSearchParams } from '../../app/router';
import { localDay } from '../../i18n/format';
import { FormField, Select } from '../../ui/base';
import { EmptyState, PageHeader, Tab as TabTrigger, TabList, TabPanel, Tabs } from '../../ui/data';
import { ErrorMessage } from '../../ui/messages';
import { displayName, mayConfigure } from '../../ui/people';
import { DateInput } from '../deals/MotionForm';
import { ALL_LINES, useSelectedLine } from '../shell/selectedLine';
import type { Scope } from './api';
import { ConversionTab } from './ConversionTab';
import { DealsDrawer, type Drill } from './DealsDrawer';
import {
  filterParams,
  INTERVALS,
  parseFilters,
  PERIOD_GROUPINGS,
  periodGrouping,
  PIPELINE_GROUPINGS,
  pipelineGrouping,
  presetRange,
  PRESETS,
  REPORTS_PATH,
  TABS,
  type ReportFilters,
  type Tab,
} from './filters';
import { ForecastTab } from './ForecastTab';
import { useReportFormat } from './format';
import type { TabContext } from './parts';
import { PipelineTab } from './PipelineTab';
import styles from './Reports.module.css';
import { WinLossTab } from './WinLossTab';

/** The Select value for "every pipeline" and "anyone": option values may not be empty. */
const ALL = '-';

/** The address of a tab with the filters kept. */
export function reportPath(tab: Tab, search = ''): string {
  return `${REPORTS_PATH}/${tab}${search}`;
}

export function ReportsPage({ me, tab }: { me: Me; tab: Tab }) {
  const { t } = useTranslation('reports');
  const { line } = useSelectedLine();
  const { navigate, search } = useRouter();
  const [params, setParams] = useSearchParams();
  const pipelines = usePipelines();
  const lines = useAllBusinessLines();
  const filters = parseFilters(params);
  const [today] = useState(() => localDay(new Date()));
  const [drill, setDrill] = useState<Drill | null>(null);

  // The pipelines of the switcher's line; one in the address of another line counts as none chosen.
  const visible = (pipelines.data ?? []).filter((p) => line === ALL_LINES || p.businessLineId === line);
  const pipeline = visible.find((p) => p.id === filters.pipeline);
  const scope: Scope = {
    businessLine: line === ALL_LINES ? undefined : line,
    pipeline: pipeline?.id,
    owner: filters.owner,
  };
  const period = presetRange(filters.period, today, { from: filters.from, to: filters.to });
  const lineCurrency = lines.data?.find((l) => l.id === (pipeline?.businessLineId ?? line))?.defaultCurrency;
  const update = (next: Partial<ReportFilters>) => {
    setParams(filterParams({ ...filters, pipeline: pipeline?.id, ...next }));
  };
  const ctx: TabContext = {
    me,
    scope,
    period,
    filters: { ...filters, pipeline: pipeline?.id },
    lineCurrency,
    ready: pipelines.isSuccess,
    update,
    open: setDrill,
  };

  const content = () => {
    if (pipelines.isError) return <ErrorMessage error={pipelines.error} />;
    if (withoutLines(me)) return <NoLines />;
    if (pipelines.isSuccess && visible.length === 0) return <NoPipeline me={me} />;
    switch (tab) {
      case 'pipeline':
        return <PipelineTab ctx={ctx} />;
      case 'forecast':
        return <ForecastTab ctx={ctx} />;
      case 'win-loss':
        return <WinLossTab ctx={ctx} />;
      case 'conversion':
        return <ConversionTab ctx={ctx} />;
    }
  };

  return (
    <>
      <PageHeader title={t('title')} description={t('description')} />
      <Tabs
        value={tab}
        onValueChange={(next) => {
          const chosen = TABS.find((x) => x === next);
          if (chosen !== undefined) navigate(reportPath(chosen, search));
        }}
      >
        <TabList label={t('tabs.label')}>
          {TABS.map((x) => (
            <TabTrigger key={x} value={x}>
              {t(`tabs.${x}`)}
            </TabTrigger>
          ))}
        </TabList>
        {TABS.map((x) => (
          <TabPanel key={x} value={x}>
            {x === tab ? (
              <>
                <FilterBar tab={tab} ctx={ctx} pipelines={visible} allLines={line === ALL_LINES} />
                {content()}
              </>
            ) : null}
          </TabPanel>
        ))}
      </Tabs>
      <DealsDrawer
        drill={drill}
        scope={scope}
        onClose={() => {
          setDrill(null);
        }}
      />
    </>
  );
}

/** A member with access to no business line sees no pipeline, whatever the workspace has. */
function withoutLines(me: Me): boolean {
  return !me.access.allLines && me.access.businessLines.length === 0;
}

/** What a member without lines needs is access to one, not a new pipeline. */
function NoLines() {
  const { t } = useTranslation('reports');
  return <EmptyState title={t('empty.noLines')} description={t('empty.noLinesText')} />;
}

/** No pipeline in the line: owners and admins set one up; members are told who can. */
function NoPipeline({ me }: { me: Me }) {
  const { t } = useTranslation('reports');
  const admin = mayConfigure(me);
  return (
    <EmptyState
      title={t('empty.noPipeline')}
      description={admin ? t('empty.noPipelineText') : t('empty.noPipelineMember')}
      action={
        admin ? (
          <Link to="/settings/pipelines" className={styles['link']}>
            {t('empty.setUpPipeline')}
          </Link>
        ) : undefined
      }
    />
  );
}

/** The filters a tab takes: the pipeline report is now, so it has no period. */
function FilterBar({
  tab,
  ctx,
  pipelines,
  allLines,
}: {
  tab: Tab;
  ctx: TabContext;
  pipelines: readonly Schemas['Pipeline'][];
  allLines: boolean;
}) {
  const { t } = useTranslation('reports');
  const f = useReportFormat();
  const members = useMembers();
  const lines = useAllBusinessLines();
  const { filters, update } = ctx;
  const lineName = (p: Schemas['Pipeline']) => lines.data?.find((l) => l.id === p.businessLineId)?.name ?? '';
  const periodic = tab !== 'pipeline';
  const grouping =
    tab === 'pipeline'
      ? {
          value: pipelineGrouping(filters),
          options: PIPELINE_GROUPINGS.filter((g) => g !== 'stage' || filters.pipeline !== undefined),
        }
      : tab === 'win-loss'
        ? { value: periodGrouping(filters), options: PERIOD_GROUPINGS }
        : null;
  return (
    <div className={styles['filters']} role="search" aria-label={t('filters.label')}>
      <FormField label={t('filters.pipeline')}>
        <Select
          value={filters.pipeline ?? ALL}
          options={[
            { value: ALL, label: t('filters.allPipelines') },
            ...pipelines.map((p) => ({
              value: p.id,
              label: allLines ? t('filters.pipelineOfLine', { line: lineName(p), pipeline: p.name }) : p.name,
            })),
          ]}
          onValueChange={(id) => {
            update({ pipeline: id === ALL ? undefined : id });
          }}
        />
      </FormField>
      <FormField label={t('filters.owner')}>
        <Select
          value={filters.owner ?? ALL}
          options={[
            { value: ALL, label: t('filters.anyone') },
            ...(members.data ?? []).map((m) => ({ value: m.userId, label: displayName(m) })),
          ]}
          onValueChange={(owner) => {
            update({ owner: owner === ALL ? undefined : owner });
          }}
        />
      </FormField>
      {periodic ? (
        <FormField
          label={t('filters.period')}
          hint={t('periodRange', { from: f.day(ctx.period.from), to: f.day(ctx.period.to) })}
        >
          <Select
            value={filters.period}
            options={PRESETS.map((p) => ({ value: p, label: t(`presets.${p}`) }))}
            onValueChange={(next) => {
              const preset = PRESETS.find((p) => p === next);
              if (preset === undefined) return;
              // A custom period starts from the days shown, to be changed from there.
              update(
                preset === 'custom'
                  ? { period: preset, from: ctx.period.from, to: ctx.period.to }
                  : { period: preset, from: undefined, to: undefined },
              );
            }}
          />
        </FormField>
      ) : null}
      {periodic && filters.period === 'custom' ? (
        <>
          <DateInput
            key={`from-${ctx.period.from}`}
            label={t('filters.from')}
            value={ctx.period.from}
            onChange={(from, valid) => {
              if (valid && from !== undefined) update({ from, to: ctx.period.to });
            }}
          />
          <DateInput
            key={`to-${ctx.period.to}`}
            label={t('filters.to')}
            value={ctx.period.to}
            onChange={(to, valid) => {
              if (valid && to !== undefined) update({ from: ctx.period.from, to });
            }}
          />
        </>
      ) : null}
      {tab === 'forecast' || tab === 'win-loss' ? (
        <FormField label={t('filters.interval')}>
          <Select
            value={filters.interval}
            options={INTERVALS.map((i) => ({ value: i, label: t(`interval.${i}`) }))}
            onValueChange={(next) => {
              const interval = INTERVALS.find((i) => i === next);
              if (interval !== undefined) update({ interval });
            }}
          />
        </FormField>
      ) : null}
      {grouping === null ? null : (
        <FormField label={t('filters.groupBy')}>
          <Select
            value={grouping.value}
            options={grouping.options.map((g) => ({ value: g, label: t(`groupBy.${g}`) }))}
            onValueChange={(groupBy) => {
              update({ groupBy });
            }}
          />
        </FormField>
      )}
    </div>
  );
}
