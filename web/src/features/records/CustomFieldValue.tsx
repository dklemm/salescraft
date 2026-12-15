import { useTranslation } from 'react-i18next';

import { useCurrencies, useRecordName } from '../../api/catalogue';
import { Link, pathOf } from '../../app/router';
import { formatDay } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import type { Description } from '../../ui/data';
import { isIsoDate, isMoney, type CustomField } from './CustomFieldInput';
import { formatDecimal, formatMoney } from './money';
import styles from './records.module.css';

/** Whether a value counts as none: absent, null, blank, or an empty list. */
export function isEmptyValue(value: unknown): boolean {
  return (
    value === undefined ||
    value === null ||
    (typeof value === 'string' && value.trim() === '') ||
    (Array.isArray(value) && value.length === 0)
  );
}

/** An address shown as a link only when it is http or https (stored text is data; §3.13). */
export function safeUrl(value: string): string | null {
  try {
    const url = new URL(value);
    return url.protocol === 'http:' || url.protocol === 'https:' ? url.href : null;
  } catch {
    return null;
  }
}

/**
 * One custom field's value as people read it, by type (docs/SPEC.md R-3.8.6): numbers, money and dates
 * in the locale, yes or no, options by their labels, web addresses as links, people and organisations
 * by name, linked to their page. A value of another form than the type's is shown as plain text.
 */
export function CustomFieldValue({ field, value }: { field: CustomField; value: unknown }) {
  const { t } = useTranslation('common');
  const { locale } = useLocale();
  if (isEmptyValue(value)) return <span className={styles['muted']}>{t('records.empty')}</span>;
  const label = (key: string) => field.options.find((o) => o.key === key)?.label ?? key;
  switch (field.type) {
    case 'number':
      return typeof value === 'string' ? <>{formatDecimal(locale, value)}</> : <Plain value={value} />;
    case 'money':
      return isMoney(value) ? (
        <MoneyValue amountMinor={value.amountMinor} currency={value.currency} />
      ) : (
        <Plain value={value} />
      );
    case 'date':
      return typeof value === 'string' && isIsoDate(value) ? (
        <>{formatDay(locale, value)}</>
      ) : (
        <Plain value={value} />
      );
    case 'boolean':
      return <>{t('records.boolean', { value: String(value === true) })}</>;
    case 'single_select':
      return typeof value === 'string' ? <>{label(value)}</> : <Plain value={value} />;
    case 'multi_select':
      return Array.isArray(value) ? (
        <>
          {new Intl.ListFormat(locale, { type: 'unit', style: 'short' }).format(
            value.map((v) => label(String(v))),
          )}
        </>
      ) : (
        <Plain value={value} />
      );
    case 'url': {
      const href = typeof value === 'string' ? safeUrl(value) : null;
      return href === null ? (
        <Plain value={value} />
      ) : (
        <a href={href} target="_blank" rel="noopener noreferrer nofollow" className={styles['link']}>
          {String(value)}
        </a>
      );
    }
    case 'person_ref':
    case 'org_ref':
      return typeof value === 'string' ? (
        <RecordLink kind={field.type === 'person_ref' ? 'person' : 'organisation'} id={value} />
      ) : (
        <Plain value={value} />
      );
    case 'text':
    case 'long_text':
      return <span className={styles['text']}>{String(value)}</span>;
  }
}

function Plain({ value }: { value: unknown }) {
  return <span className={styles['text']}>{typeof value === 'string' ? value : JSON.stringify(value)}</span>;
}

/** An amount in its currency, as the locale writes it; the exponent from the server's list. */
/**
 * An amount as text for a message that places it ("weighted {amount}"), and whether it is a stand-in.
 * Minor units mean nothing to a person: no amount is shown without the currency's exponent. While the
 * list loads that is said as loading; when it failed, or does not have the currency, the amount is said
 * to be not available (the list's own failure is reported where it is handled).
 */
export function useMoneyText(amountMinor: number, currency: string): { text: string; known: boolean } {
  const { t } = useTranslation('common');
  const { locale } = useLocale();
  const currencies = useCurrencies();
  if (currencies.isPending) return { text: t('loading'), known: false };
  const exponent = currencies.data?.find((c) => c.code === currency)?.exponent;
  if (exponent === undefined) return { text: t('records.money.unavailable', { currency }), known: false };
  return { text: formatMoney(locale, { amountMinor, currency }, exponent), known: true };
}

export function MoneyValue({ amountMinor, currency }: { amountMinor: number; currency: string }) {
  const { text, known } = useMoneyText(amountMinor, currency);
  return known ? <>{text}</> : <span className={styles['muted']}>{text}</span>;
}

function RecordLink({ kind, id }: { kind: 'person' | 'organisation'; id: string }) {
  const { t } = useTranslation('common');
  const name = useRecordName(kind, id);
  const to = pathOf(kind === 'person' ? '/people/:id' : '/organisations/:id', { id });
  return (
    <Link to={to} className={styles['link']}>
      {name.data ?? (name.isError ? t('records.unknownRecord') : t('loading'))}
    </Link>
  );
}

/** The custom fields of a record as named values, in the fields' order (the workspace's first). */
export function customFieldItems(
  fields: readonly CustomField[],
  values: Readonly<Record<string, unknown>>,
): Description[] {
  return fields.map((field) => ({
    key: field.key,
    term: field.label,
    details: <CustomFieldValue field={field} value={values[field.key]} />,
  }));
}
