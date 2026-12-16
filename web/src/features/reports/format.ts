// How the Reports page writes its figures (docs/SPEC.md R-5.1.27, §5.2): money from minor units with the
// currency's exponent (GET /v1/currencies), counts, rates and days per locale through Intl and the
// catalogue, buckets as each market names its months, quarters and weeks. Nothing hand-built.
import { useTranslation } from 'react-i18next';

import { useCurrencies } from '../../api/catalogue';
import { formatDay, formatInteger } from '../../i18n/format';
import type { Locale } from '../../i18n/locales';
import { useLocale } from '../../i18n/useLocale';
import { formatMoney } from '../records/money';
import type { Rate } from './api';
import { quarterOf, type Interval, type Kind, type MoneyKey } from './filters';

/** A rate's value (a decimal string in [0, 1]) as the locale writes a percentage, to one place. */
export function formatRate(locale: Locale, value: string): string {
  // Intl formats a decimal string exactly; the lib types know only numbers and bigints.
  const exact = value as unknown as number;
  return new Intl.NumberFormat(locale, { style: 'percent', maximumFractionDigits: 1 }).format(exact);
}

/** A bucket's first day as its column's name: "Jan 2027", "Q1 2027" (per market), "Jan 4". */
function bucketName(
  locale: Locale,
  from: string,
  interval: Interval,
  quarter: (q: number, year: string) => string,
): string {
  const at = new Date(`${from}T00:00:00Z`);
  switch (interval) {
    case 'quarter':
      return quarter(quarterOf(from), from.slice(0, 4));
    case 'month':
      return new Intl.DateTimeFormat(locale, { month: 'short', year: 'numeric', timeZone: 'UTC' }).format(at);
    case 'week':
      return new Intl.DateTimeFormat(locale, { month: 'short', day: 'numeric', timeZone: 'UTC' }).format(at);
  }
}

/** A money figure as the page reads it: its currency, kind and amount. */
export interface Amount extends MoneyKey {
  amountMinor: number;
}

export interface ReportFormat {
  locale: Locale;
  count: (n: number) => string;
  money: (currency: string, minor: number) => string;
  /** Every key's amount, "€12,000 · CHF 3,000 ARR"; "–" with none. */
  moneyList: (amounts: readonly Amount[]) => string;
  /** A rate as a percentage; "–" when it has none (nothing to divide by). */
  rate: (rate: Rate) => string;
  /** Days to one place ("12.5 days"); "–" when there is nothing to measure. */
  days: (value: string | null) => string;
  /** A key as the picker names it: "EUR · Contract value". */
  key: (key: MoneyKey) => string;
  /** The kind alone: "ARR", "Contract value". */
  kind: (kind: Kind) => string;
  bucket: (from: string, interval: Interval) => string;
  day: (isoDay: string) => string;
  /** Axis ticks of an amount in minor units, compact, with the currency: "€1.5M". */
  tick: (currency: string) => (minor: number) => string;
  none: string;
}

/** The formats of the reader's locale, with the currencies' exponents. */
export function useReportFormat(): ReportFormat {
  const { t } = useTranslation('reports');
  const { locale } = useLocale();
  const currencies = useCurrencies();
  const exponent = (currency: string) =>
    currencies.data?.find((c) => c.code === currency)?.exponent ?? defaultExponent(locale, currency);
  const none = t('none');
  const money = (currency: string, minor: number) =>
    formatMoney(locale, { amountMinor: minor, currency }, exponent(currency));
  const kind = (k: Kind) => t(`kind.${k}`);
  return {
    locale,
    count: (n) => formatInteger(locale, n),
    money,
    moneyList: (amounts) =>
      amounts.length === 0
        ? none
        : amounts
            .map((a) =>
              a.kind === 'arr'
                ? t('arrAmount', { amount: money(a.currency, a.amountMinor) })
                : money(a.currency, a.amountMinor),
            )
            .join(' · '),
    rate: (r) => (r.value === null ? none : formatRate(locale, r.value)),
    days: (value) => (value === null ? none : t('days', { count: Number(value) })),
    key: (k) => t('key', { currency: k.currency, kind: kind(k.kind) }),
    kind,
    bucket: (from, interval) =>
      bucketName(locale, from, interval, (quarter, year) => t('quarter', { quarter, year })),
    day: (isoDay) => formatDay(locale, isoDay),
    tick: (currency) => {
      const compact = new Intl.NumberFormat(locale, {
        style: 'currency',
        currency,
        notation: 'compact',
        maximumFractionDigits: 1,
      });
      // An axis tick is a rounded label, not an amount: dividing by the exponent is exact enough here.
      return (minor) => compact.format(minor / 10 ** exponent(currency));
    },
    none,
  };
}

/** The exponent Intl knows for a currency, while the server's list is still loading. */
function defaultExponent(locale: Locale, currency: string): number {
  try {
    return (
      new Intl.NumberFormat(locale, { style: 'currency', currency }).resolvedOptions()
        .maximumFractionDigits ?? 2
    );
  } catch {
    return 2;
  }
}
