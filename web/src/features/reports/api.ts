// The Reports page's reads (docs/SPEC.md R-3.16, R-5.1.27) as TanStack Query hooks over the generated
// client: the four reports, the agents' stage durations beside the funnel, and the deals behind a figure.
// The server computes every figure; the page only shows them (CLAUDE.md "Clients contain no business
// logic").
import { keepPreviousData, useQuery } from '@tanstack/react-query';

import { call, type Schemas } from '../../api/client';
import { useApi } from '../../api/context';
import { readerZone } from '../timeline/api';
import type { Interval, Kind, PeriodGrouping, PipelineGrouping } from './filters';

export type PipelineReport = Schemas['PipelineReport'];
export type ForecastReport = Schemas['ForecastReport'];
export type WinLossReport = Schemas['WinLossReport'];
export type ConversionReport = Schemas['ConversionReport'];
export type StageDurations = Schemas['StageDurations'];
export type DealsReport = Schemas['DealsReport'];
export type MoneyFigure = Schemas['MoneyFigure'];
export type AmountFigure = Schemas['AmountFigure'];
export type Rate = Schemas['Rate'];
export type RowKey = Schemas['RowKey'];

/** The deals every report counts: the switcher's line, a pipeline, an owner (R-3.16.1). */
export interface Scope {
  businessLine?: string | undefined;
  pipeline?: string | undefined;
  owner?: string | undefined;
}

/** A period: its first and last day, read in the reader's zone. */
export interface Period {
  from: string;
  to: string;
}

/** What identifies the deals behind a figure (R-3.16.12), beyond the scope. */
export interface DealsQuery {
  status?: 'open' | 'won' | 'lost';
  stage?: string;
  currency?: string;
  kind?: Kind;
  lostReason?: string;
  unowned?: boolean;
  when?: 'closed' | 'expected' | 'overdue' | 'undated' | 'entered';
  reachedStage?: string;
  /** With when closed, expected or entered. */
  period?: Period;
  /** Narrows the scope (a row's line, pipeline or owner). */
  businessLine?: string;
  pipeline?: string;
  owner?: string;
}

/** Under one key, so a deal's change can read every report again. */
export const reportKeys = {
  root: ['reports'] as const,
  of: (report: string, query: object) => ['reports', report, query] as const,
};

/** The scope's parameters, only those with a value. */
function scopeQuery(s: Scope) {
  return {
    ...(s.businessLine !== undefined && { businessLine: s.businessLine }),
    ...(s.pipeline !== undefined && { pipeline: s.pipeline }),
    ...(s.owner !== undefined && { owner: s.owner }),
  };
}

const periodQuery = (p: Period) => ({ from: p.from, to: p.to, tz: readerZone() });

/** A report's query: the previous answer stays while the next filters are read. */
function useReport<T>(name: string, query: object, read: () => Promise<T>, enabled = true) {
  return useQuery({
    queryKey: reportKeys.of(name, query),
    queryFn: read,
    placeholderData: keepPreviousData,
    enabled,
  });
}

export function usePipelineReport(scope: Scope, groupBy: PipelineGrouping, enabled: boolean) {
  const api = useApi();
  const query = { ...scopeQuery(scope), groupBy };
  return useReport(
    'pipeline',
    query,
    () => call(api.GET('/v1/reports/pipeline', { params: { query } })),
    enabled,
  );
}

export function useForecast(scope: Scope, period: Period, interval: Interval, enabled: boolean) {
  const api = useApi();
  const query = { ...scopeQuery(scope), ...periodQuery(period), interval };
  return useReport(
    'forecast',
    query,
    () => call(api.GET('/v1/reports/forecast', { params: { query } })),
    enabled,
  );
}

export function useWinLoss(
  scope: Scope,
  period: Period,
  interval: Interval,
  groupBy: PeriodGrouping,
  enabled: boolean,
) {
  const api = useApi();
  const query = { ...scopeQuery(scope), ...periodQuery(period), interval, groupBy };
  return useReport(
    'win-loss',
    query,
    () => call(api.GET('/v1/reports/win-loss', { params: { query } })),
    enabled,
  );
}

export function useConversion(scope: Scope, period: Period, enabled: boolean) {
  const api = useApi();
  const query = { ...scopeQuery(scope), ...periodQuery(period) };
  return useReport(
    'conversion',
    query,
    () => call(api.GET('/v1/reports/conversion', { params: { query } })),
    enabled,
  );
}

/** The agents' stage durations (R-3.13, agents/07) of the funnel's pipeline, period and owner. */
export function useStageDurations(scope: Scope, period: Period, enabled: boolean) {
  const api = useApi();
  const pipeline = scope.pipeline ?? '';
  const query = {
    pipeline,
    ...(scope.owner !== undefined && { owner: scope.owner }),
    ...periodQuery(period),
  };
  return useReport(
    'stage-durations',
    query,
    () => call(api.GET('/v1/analysis/stage-durations', { params: { query } })),
    enabled && pipeline !== '',
  );
}

/** The query parameters of the deals behind a figure. */
export function dealsQuery(scope: Scope, d: DealsQuery) {
  const { period, ...rest } = d;
  return {
    ...scopeQuery(scope),
    ...rest,
    ...(period === undefined ? { tz: readerZone() } : periodQuery(period)),
  };
}

/** The deals behind a figure: at most 200, the largest first (R-3.16.12). */
export function useReportDeals(scope: Scope, d: DealsQuery) {
  const api = useApi();
  const query = dealsQuery(scope, d);
  return useQuery({
    queryKey: reportKeys.of('deals', query),
    queryFn: () => call(api.GET('/v1/reports/deals', { params: { query } })),
  });
}
