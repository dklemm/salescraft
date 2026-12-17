// The pieces every tab of the Reports page shares (docs/SPEC.md R-5.1.27): the currency-and-kind picker,
// the row of tiles, the placeholders the size of the charts while a report loads, and its errors.
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import type { Me } from '../../api/client';
import { Button, RadioGroup } from '../../ui/base';
import { Skeleton } from '../../ui/data';
import { ErrorMessage, type Messages } from '../../ui/messages';
import type { Period, RowKey, Scope } from './api';
import type { Drill } from './DealsDrawer';
import { chooseKey, keysOf, sameKey, type MoneyKey, type ReportFilters, type SizedKey } from './filters';
import { useReportFormat } from './format';
import styles from './Reports.module.css';

const keyValue = (k: MoneyKey) => `${k.currency}:${k.kind}`;

/**
 * Which currency and kind the charts show, when the report holds more than one (tables show them all):
 * a row of options under its label. Nothing with one key or none.
 */
export function KeyPicker({
  keys,
  value,
  onChange,
}: {
  keys: readonly MoneyKey[];
  value: MoneyKey | undefined;
  onChange: (key: MoneyKey) => void;
}) {
  const { t } = useTranslation('reports');
  const f = useReportFormat();
  if (keys.length < 2 || value === undefined) return null;
  return (
    <RadioGroup
      label={t('keyPicker')}
      orientation="horizontal"
      value={keyValue(value)}
      options={keys.map((k) => ({ value: keyValue(k), label: f.key(k) }))}
      onValueChange={(next) => {
        const key = keys.find((k) => keyValue(k) === next);
        if (key !== undefined && !sameKey(key, value)) onChange(key);
      }}
    />
  );
}

/** A row of StatTiles; they stack at phone width. */
export function Tiles({ label, children }: { label: string; children: ReactNode }) {
  return (
    <section className={styles['tiles']} aria-label={label}>
      {children}
    </section>
  );
}

/** Placeholders the size of the tiles and a chart, while the report is read. */
export function ReportLoading() {
  const { t } = useTranslation('common');
  return (
    <div className={styles['loading']} aria-busy="true" role="status" aria-label={t('loading')}>
      <div className={styles['tiles']}>
        <Skeleton shape="block" className={styles['tileSkeleton']} />
        <Skeleton shape="block" className={styles['tileSkeleton']} />
        <Skeleton shape="block" className={styles['tileSkeleton']} />
      </div>
      <Skeleton shape="block" className={styles['chartSkeleton']} />
    </div>
  );
}

/** The refusals a report may answer, in words; anything else with its trace id (ui/messages). */
export function useReportErrors(): Messages {
  const { t } = useTranslation('reports');
  return {
    business_line_not_found: t('errors.line'),
    pipeline_not_found: t('errors.pipeline'),
    member_not_found: t('errors.owner'),
    stage_not_found: t('errors.pipeline'),
    lost_reason_not_found: t('errors.gone'),
    invalid_input: t('errors.period'),
    amount_out_of_range: t('errors.tooLarge'),
    report_timeout: t('errors.timeout'),
    analysis_timeout: t('errors.timeout'),
  };
}

export function ReportError({ error }: { error: unknown }) {
  return <ErrorMessage error={error} messages={useReportErrors()} />;
}

/** What the page gives each tab: the scope, the period, the filters and how to change them. */
export interface TabContext {
  me: Me;
  scope: Scope;
  period: Period;
  filters: ReportFilters;
  /** The line's default currency (the pipeline's line, else the switcher's), for the default key. */
  lineCurrency?: string | undefined;
  /** The pipelines are known: the reports may be read. */
  ready: boolean;
  update: (next: Partial<ReportFilters>) => void;
  open: (drill: Drill) => void;
}

/** The key the charts show and its picker, from the report's keys and the address. */
export function useChosenKey(
  ctx: TabContext,
  figures: readonly SizedKey[],
): { key: MoneyKey | undefined; picker: ReactNode } {
  const keys = keysOf(figures);
  const key = chooseKey(keys, ctx.filters, ctx.lineCurrency);
  const picker = (
    <KeyPicker
      keys={keys}
      value={key}
      onChange={(k) => {
        ctx.update({ currency: k.currency, kind: k.kind });
      }}
    />
  );
  return { key, picker };
}

/** The amount of a key among a figure's amounts; 0 when the figure has none of it. */
export function amountOf<T extends MoneyKey>(
  list: readonly T[],
  key: MoneyKey | undefined,
  pick: (figure: T) => number,
): number {
  const found = key === undefined ? undefined : list.find((x) => sameKey(x, key));
  return found === undefined ? 0 : pick(found);
}

/** Nothing closed in the period: the figures stay at zero, and the last 12 months are one click away. */
export function NothingInPeriod({ ctx, text }: { ctx: TabContext; text: string }) {
  const { t } = useTranslation('reports');
  return (
    <div className={styles['nothing']} role="status">
      <p className={styles['muted']}>{text}</p>
      {ctx.filters.period === 'last-12-months' ? null : (
        <Button
          size="sm"
          onClick={() => {
            ctx.update({ period: 'last-12-months', from: undefined, to: undefined });
          }}
        >
          {t('lastYear')}
        </Button>
      )}
    </div>
  );
}

/** A row's name: its stored name, or "No owner" for the deals without one. */
export function useRowName(): (key: RowKey) => string {
  const { t } = useTranslation('reports');
  return (key) => (key.id === undefined ? t('noOwner') : key.name);
}

/**
 * A table row's "Show deals", named "Show deals: <row>" so the name begins with the text shown
 * (WCAG 2.5.3 Label in Name).
 */
export function RowDeals({ name, onOpen }: { name: string; onOpen: () => void }) {
  const { t } = useTranslation('reports');
  return (
    <Button size="sm" variant="ghost" aria-label={t('showDealsOf', { name })} onClick={onOpen}>
      {t('showDeals')}
    </Button>
  );
}
