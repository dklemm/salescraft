// The Reports page's filters as its address keeps them (docs/proposals/reports.md §3.5, docs/SPEC.md
// R-5.1.27): the tab is the path (`/reports/<tab>`), the rest the query string, so a report can be
// bookmarked or pasted into a message. The line is the shell's switcher's, as on every other page. Pure:
// parsing never throws, and what it writes it reads back the same (filters.test.ts).

/** The tabs, each a path of its own. */
export const TABS = ['pipeline', 'forecast', 'win-loss', 'conversion'] as const;
export type Tab = (typeof TABS)[number];

/** Where the Reports page is; `/reports` opens its first tab. */
export const REPORTS_PATH = '/reports';

/** The period presets (calendar months, quarters and years: docs/assumptions/reports.md#a5). */
export const PRESETS = [
  'this-month',
  'last-month',
  'this-quarter',
  'last-quarter',
  'this-year',
  'last-12-months',
  'custom',
] as const;
export type Preset = (typeof PRESETS)[number];
export const DEFAULT_PRESET: Preset = 'this-quarter';

export const INTERVALS = ['week', 'month', 'quarter'] as const;
export type Interval = (typeof INTERVALS)[number];
export const DEFAULT_INTERVAL: Interval = 'month';

/** The pipeline report's groupings the page offers (stage only with a pipeline). */
export const PIPELINE_GROUPINGS = ['stage', 'pipeline', 'businessLine', 'owner'] as const;
export type PipelineGrouping = (typeof PIPELINE_GROUPINGS)[number];

/** The won/lost report's groupings; none (the default) has no rows. */
export const PERIOD_GROUPINGS = ['none', 'pipeline', 'businessLine', 'owner'] as const;
export type PeriodGrouping = (typeof PERIOD_GROUPINGS)[number];

export const KINDS = ['arr', 'contract'] as const;
export type Kind = (typeof KINDS)[number];

/** What the address says, each part checked; anything it does not understand is left out. */
export interface ReportFilters {
  pipeline?: string | undefined;
  owner?: string | undefined;
  period: Preset;
  /** With `custom`: the first and last day (YYYY-MM-DD), each only when it is a real date. */
  from?: string | undefined;
  to?: string | undefined;
  interval: Interval;
  /** As written; each tab reads the groupings it has (pipelineGrouping, periodGrouping). */
  groupBy?: string | undefined;
  /** The currency and kind the charts show (both or neither). */
  currency?: string | undefined;
  kind?: Kind | undefined;
}

function oneOf<T extends string>(list: readonly T[], value: string | null): T | undefined {
  return list.find((x) => x === value);
}

/** A non-empty value of at most 64 characters: an id, as the server will check it. */
function id(value: string | null): string | undefined {
  return value === null || value === '' || value.length > 64 ? undefined : value;
}

/** A user id: the server types the owner as a UUID, so anything else is read as no owner ("Anyone"). */
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
function userId(value: string | null): string | undefined {
  return value !== null && UUID.test(value) ? value : undefined;
}

/** Whether a text is a calendar date written YYYY-MM-DD (years 0001–9999). */
export function isDay(text: string): boolean {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(text);
  if (m === null) return false;
  const [y, mo, d] = [Number(m[1]), Number(m[2]), Number(m[3])];
  return y >= 1 && mo >= 1 && mo <= 12 && d >= 1 && d <= daysIn(y, mo);
}

/** The filters from the address's query string. */
export function parseFilters(params: URLSearchParams): ReportFilters {
  const period = oneOf(PRESETS, params.get('period')) ?? DEFAULT_PRESET;
  const from = params.get('from');
  const to = params.get('to');
  const currency = params.get('currency');
  const kind = oneOf(KINDS, params.get('kind'));
  const keyed = currency !== null && /^[A-Z]{3}$/.test(currency) && kind !== undefined;
  const groupBy = params.get('groupBy');
  return {
    pipeline: id(params.get('pipeline')),
    owner: userId(params.get('owner')),
    period,
    from: period === 'custom' && from !== null && isDay(from) ? from : undefined,
    to: period === 'custom' && to !== null && isDay(to) ? to : undefined,
    interval: oneOf(INTERVALS, params.get('interval')) ?? DEFAULT_INTERVAL,
    groupBy: oneOf([...PIPELINE_GROUPINGS, ...PERIOD_GROUPINGS], groupBy),
    currency: keyed ? currency : undefined,
    kind: keyed ? kind : undefined,
  };
}

/** The query string's parameters of the filters: the defaults left out, so a plain address stays plain. */
export function filterParams(f: ReportFilters): Record<string, string | undefined> {
  const keyed = f.currency !== undefined && f.kind !== undefined;
  return {
    pipeline: f.pipeline,
    owner: f.owner,
    period: f.period === DEFAULT_PRESET ? undefined : f.period,
    from: f.period === 'custom' ? f.from : undefined,
    to: f.period === 'custom' ? f.to : undefined,
    interval: f.interval === DEFAULT_INTERVAL ? undefined : f.interval,
    groupBy: f.groupBy,
    currency: keyed ? f.currency : undefined,
    kind: keyed ? f.kind : undefined,
  };
}

/** The pipeline report's grouping: the one asked for when it applies, else stage with a pipeline. */
export function pipelineGrouping(f: Pick<ReportFilters, 'groupBy' | 'pipeline'>): PipelineGrouping {
  const asked = oneOf(PIPELINE_GROUPINGS, f.groupBy ?? null);
  if (asked === 'stage' && f.pipeline === undefined) return 'pipeline';
  if (asked !== undefined) return asked;
  return f.pipeline === undefined ? 'pipeline' : 'stage';
}

/** The won/lost report's grouping: the one asked for when it applies, else none. */
export function periodGrouping(f: Pick<ReportFilters, 'groupBy'>): PeriodGrouping {
  return oneOf(PERIOD_GROUPINGS, f.groupBy ?? null) ?? 'none';
}

// ---- Calendar arithmetic on days written YYYY-MM-DD, in no time zone (the server reads them in tz).

function daysIn(year: number, month: number): number {
  return new Date(Date.UTC(year, month, 0)).getUTCDate();
}

function day(year: number, month: number, d: number): string {
  // Months outside 1–12 roll into the next or previous years.
  const at = new Date(Date.UTC(year, month - 1, d));
  const pad = (n: number, w = 2) => String(n).padStart(w, '0');
  return `${pad(at.getUTCFullYear(), 4)}-${pad(at.getUTCMonth() + 1)}-${pad(at.getUTCDate())}`;
}

function lastDay(year: number, month: number): string {
  return day(year, month + 1, 0);
}

function parts(today: string): [number, number] {
  return [Number(today.slice(0, 4)), Number(today.slice(5, 7))];
}

export interface DayRange {
  from: string;
  to: string;
}

/**
 * The days of a preset around today (YYYY-MM-DD in the reader's zone): calendar months, quarters and
 * years (docs/assumptions/reports.md#a5); the last 12 months are this month and the 11 before it, whole
 * (so a monthly chart has twelve whole columns). Custom is the dates given when both are, else this quarter.
 */
export function presetRange(
  preset: Preset,
  today: string,
  custom?: { from?: string | undefined; to?: string | undefined },
): DayRange {
  const [y, m] = parts(today);
  const q = Math.floor((m - 1) / 3) * 3 + 1; // the quarter's first month
  switch (preset) {
    case 'this-month':
      return { from: day(y, m, 1), to: lastDay(y, m) };
    case 'last-month':
      return { from: day(y, m - 1, 1), to: lastDay(y, m - 1) };
    case 'last-quarter':
      return { from: day(y, q - 3, 1), to: lastDay(y, q - 1) };
    case 'this-year':
      return { from: day(y, 1, 1), to: day(y, 12, 31) };
    case 'last-12-months':
      return { from: day(y, m - 11, 1), to: lastDay(y, m) };
    case 'custom':
      if (custom?.from !== undefined && custom.to !== undefined) return { from: custom.from, to: custom.to };
      return presetRange('this-quarter', today);
    case 'this-quarter':
      return { from: day(y, q, 1), to: lastDay(y, q + 2) };
  }
}

/** The quarter (1–4) a day falls in. */
export function quarterOf(isoDay: string): number {
  return Math.floor((Number(isoDay.slice(5, 7)) - 1) / 3) + 1;
}

// ---- The currency and kind the charts show.

export interface MoneyKey {
  currency: string;
  kind: Kind;
}

/** A key with how large its figure is (minor units), to choose the default by. */
export interface SizedKey extends MoneyKey {
  size: number;
}

export const sameKey = (a: MoneyKey, b: MoneyKey): boolean => a.currency === b.currency && a.kind === b.kind;

/** The distinct keys of figures, in the order first met, each with the largest size it was met with. */
export function keysOf(figures: readonly SizedKey[]): SizedKey[] {
  const out: SizedKey[] = [];
  for (const f of figures) {
    const seen = out.find((k) => sameKey(k, f));
    if (seen === undefined) out.push({ currency: f.currency, kind: f.kind, size: f.size });
    else seen.size = Math.max(seen.size, f.size);
  }
  return out;
}

/**
 * The key the charts show: the one asked for when the report has it; else, of the line's default
 * currency, the largest; else the largest of all (the first on a tie). Sizes of different currencies
 * are compared by their minor units, as the deals behind a figure are (docs/assumptions/reports.md#a26):
 * it only picks the default. None when the report has no money.
 */
export function chooseKey(
  keys: readonly SizedKey[],
  wanted: { currency?: string | undefined; kind?: Kind | undefined },
  lineCurrency?: string,
): MoneyKey | undefined {
  const asked = keys.find((k) => k.currency === wanted.currency && k.kind === wanted.kind);
  const largest = (list: readonly SizedKey[]) =>
    list.reduce<SizedKey | undefined>(
      (best, k) => (best === undefined || k.size > best.size ? k : best),
      undefined,
    );
  const chosen = asked ?? largest(keys.filter((k) => k.currency === lineCurrency)) ?? largest(keys);
  return chosen === undefined ? undefined : { currency: chosen.currency, kind: chosen.kind };
}
