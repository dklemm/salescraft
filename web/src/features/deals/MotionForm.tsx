// The motion form of a deal (docs/proposals/crm-core.md §3.5, docs/SPEC.md §3.4, R-3.4.1): its fields
// change with the pipeline's motion type, and a consulting deal's fee type switches its inputs. The value
// (an ARR for SaaS, with the total contract value) and the weighted value are shown live from the same
// rules as the server's (motionValue.ts). Amounts are typed in the reader's locale in the deal's currency.
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { useCurrencies, useProducts } from '../../api/catalogue';
import { useLocale } from '../../i18n/useLocale';
import { DescriptionList, type Description } from '../../ui/data';
import { FormField, Select, TextInput } from '../../ui/base';
import { isIsoDate } from '../records/CustomFieldInput';
import { MoneyValue } from '../records/CustomFieldValue';
import { MoneyInput } from '../records/MoneyInput';
import { currencyName, parseDecimal } from '../records/money';
import styles from './Deals.module.css';
import {
  AMOUNT_FIELDS,
  motionValue,
  outOfRange,
  rescaleMotion,
  UNITS_SCALE,
  weighted,
  type FeeType,
  type Motion,
  type MotionType,
} from './motionValue';

const FEE_TYPES: readonly FeeType[] = ['fixed', 'time_and_materials', 'retainer'];
const NONE = '-';

/** The bounds of the motion's whole numbers (R-3.4.1). */
const MONTHS_MAX = 600;
const SEATS_MAX = 10_000_000;
/** Estimated units stay below 10^10 (R-3.4.1). */
const UNITS_DIGITS = 10;

type AmountKey = (typeof AMOUNT_FIELDS)[number];
type CountKey = 'retainerMonths' | 'seats' | 'termMonths';
type DateKey = 'expectedStart' | 'trialStart' | 'trialEnd';

interface MotionFormProps {
  type: MotionType;
  motion: Motion;
  currency: string;
  /** The deal's line: the products a SaaS deal may name. */
  line: string;
  /** The stage's win probability, for the weighted value. */
  winProbability: number;
  onChange: (motion: Motion) => void;
  /** Another currency chosen: the amounts typed keep their value in the major unit. */
  onCurrency: (currency: string) => void;
  /** Whether each input holds a value of its kind (an input that does not says why). */
  onValidity: (key: string, valid: boolean) => void;
}

export function MotionForm({
  type,
  motion,
  currency,
  line,
  winProbability,
  onChange,
  onCurrency,
  onValidity,
}: MotionFormProps) {
  const { t } = useTranslation('deals');
  const { locale } = useLocale();
  const currencies = useCurrencies();
  const products = useProducts();
  const exponentOf = (code: string) => currencies.data?.find((c) => c.code === code)?.exponent;
  const set = (patch: Motion) => {
    onChange({ ...motion, ...patch });
  };
  const clear = (key: keyof Motion) => {
    const next = { ...motion };
    // eslint-disable-next-line @typescript-eslint/no-dynamic-delete -- a field of the API's Motion, cleared
    delete next[key];
    onChange(next);
  };
  const amount = (key: AmountKey, label: string) => (
    <Tracked
      // Amounts are typed afresh in another currency's places: its input starts again from the value.
      key={`${key}-${currency}`}
      name={key}
      onValidity={onValidity}
    >
      <MoneyInput
        label={label}
        value={motion[key] === undefined ? null : { amountMinor: motion[key], currency }}
        currency={currency}
        onChange={(value, valid) => {
          onValidity(key, valid);
          if (!valid) return;
          if (value === null) clear(key);
          else set({ [key]: value.amountMinor });
        }}
      />
    </Tracked>
  );
  const count = (key: CountKey, label: string, max: number) => (
    <Tracked name={key} onValidity={onValidity}>
      <CountInput
        label={label}
        value={motion[key]}
        max={max}
        onChange={(value, valid) => {
          onValidity(key, valid);
          if (!valid) return;
          if (value === undefined) clear(key);
          else set({ [key]: value });
        }}
      />
    </Tracked>
  );
  const date = (key: DateKey, label: string) => (
    <Tracked name={key} onValidity={onValidity}>
      <DateInput
        label={label}
        value={motion[key]}
        onChange={(value, valid) => {
          onValidity(key, valid);
          if (!valid) return;
          if (value === undefined) clear(key);
          else set({ [key]: value });
        }}
      />
    </Tracked>
  );
  const field = (name: string) => t(`common:timeline.fields.motion.${name}`);
  const fee = motion.feeType;
  const lineProducts = (products.data ?? []).filter(
    (p) => p.businessLineId === line && (p.archivedAt === undefined || p.id === motion.productId),
  );
  return (
    <div className={styles['form']}>
      <FormField label={t('motion.currency')} hint={t('motion.currencyHint')}>
        <Select
          value={currency}
          options={(currencies.data ?? []).map((c) => ({
            value: c.code,
            label: `${c.code} · ${currencyName(locale, c.code)}`,
          }))}
          disabled={currencies.isPending}
          onValueChange={(code) => {
            const from = exponentOf(currency);
            const to = exponentOf(code);
            if (from !== undefined && to !== undefined) onChange(rescaleMotion(motion, from, to));
            onCurrency(code);
          }}
        />
      </FormField>
      {type === 'consulting' ? (
        <>
          <FormField label={field('feeType')}>
            <Select
              value={fee ?? ''}
              placeholder={t('motion.feeChoose')}
              options={FEE_TYPES.map((f) => ({ value: f, label: t(`common:timeline.values.feeType.${f}`) }))}
              onValueChange={(next) => {
                set({ feeType: FEE_TYPES.find((f) => f === next) ?? 'fixed' });
              }}
            />
          </FormField>
          {fee === 'fixed' ? amount('fixedFeeMinor', field('fixedFeeMinor')) : null}
          {fee === 'time_and_materials' ? (
            <>
              <div className={styles['pair']}>
                {amount('rateMinor', field('rateMinor'))}
                <FormField label={field('rateUnit')}>
                  <Select
                    value={motion.rateUnit ?? NONE}
                    options={[
                      { value: NONE, label: t('common:records.option.none') },
                      { value: 'day', label: t('common:timeline.values.rateUnit.day') },
                      { value: 'hour', label: t('common:timeline.values.rateUnit.hour') },
                    ]}
                    onValueChange={(unit) => {
                      if (unit === 'day' || unit === 'hour') set({ rateUnit: unit });
                      else clear('rateUnit');
                    }}
                  />
                </FormField>
              </div>
              <Tracked name="estimatedUnits" onValidity={onValidity}>
                <UnitsInput
                  label={field('estimatedUnits')}
                  value={motion.estimatedUnits}
                  onChange={(value, valid) => {
                    onValidity('estimatedUnits', valid);
                    if (!valid) return;
                    if (value === undefined) clear('estimatedUnits');
                    else set({ estimatedUnits: value });
                  }}
                />
              </Tracked>
            </>
          ) : null}
          {fee === 'retainer' ? (
            <div className={styles['pair']}>
              {amount('monthlyFeeMinor', field('monthlyFeeMinor'))}
              {count('retainerMonths', field('retainerMonths'), MONTHS_MAX)}
            </div>
          ) : null}
          {date('expectedStart', field('expectedStart'))}
        </>
      ) : null}
      {type === 'saas_sales' ? (
        <>
          <FormField label={field('productId')}>
            <Select
              value={motion.productId ?? NONE}
              options={[
                { value: NONE, label: t('common:records.option.none') },
                ...lineProducts.map((p) => ({ value: p.id, label: p.name })),
              ]}
              onValueChange={(id) => {
                if (id === NONE) clear('productId');
                else set({ productId: id });
              }}
            />
          </FormField>
          <FormField label={field('plan')}>
            <TextInput
              value={motion.plan ?? ''}
              maxLength={100}
              onChange={(e) => {
                if (e.target.value.trim() === '') clear('plan');
                else set({ plan: e.target.value });
              }}
            />
          </FormField>
          <div className={styles['pair']}>
            {amount('mrrMinor', field('mrrMinor'))}
            {count('seats', field('seats'), SEATS_MAX)}
          </div>
          {count('termMonths', field('termMonths'), MONTHS_MAX)}
          <div className={styles['pair']}>
            {date('trialStart', field('trialStart'))}
            {date('trialEnd', field('trialEnd'))}
          </div>
        </>
      ) : null}
      {type === 'generic' ? amount('amountMinor', field('amountMinor')) : null}
      <LiveValue type={type} motion={motion} currency={currency} winProbability={winProbability} />
    </div>
  );
}

/**
 * An input of the form that reports itself valid when it leaves the form (another fee type or currency
 * chosen): what was typed in it is gone, so it no longer keeps the form from being sent.
 */
function Tracked({
  name,
  onValidity,
  children,
}: {
  name: string;
  onValidity: (key: string, valid: boolean) => void;
  children: ReactNode;
}) {
  const report = useRef(onValidity);
  useEffect(() => {
    report.current = onValidity;
  });
  useEffect(
    () => () => {
      report.current(name, true);
    },
    [name],
  );
  return children;
}

/** The value, weighted value and TCV the motion gives now, and what it still needs. */
function LiveValue({
  type,
  motion,
  currency,
  winProbability,
}: {
  type: MotionType;
  motion: Motion;
  currency: string;
  winProbability: number;
}) {
  const { t } = useTranslation('deals');
  const { locale } = useLocale();
  const v = motionValue(type, motion);
  const items: Description[] = [
    {
      key: 'value',
      term: t(type === 'saas_sales' ? 'motion.arr' : 'motion.value'),
      details: (
        <MoneyValue amountMinor={Math.min(v.valueMinor, Number.MAX_SAFE_INTEGER)} currency={currency} />
      ),
    },
    {
      key: 'weighted',
      term: t('motion.weighted', { probability: winProbability }),
      details: (
        <MoneyValue
          amountMinor={weighted(Math.min(v.valueMinor, Number.MAX_SAFE_INTEGER), winProbability)}
          currency={currency}
        />
      ),
    },
    ...(v.tcvMinor === undefined || !Number.isFinite(v.tcvMinor)
      ? []
      : [
          {
            key: 'tcv',
            term: t('motion.tcv'),
            details: <MoneyValue amountMinor={v.tcvMinor} currency={currency} />,
          },
        ]),
  ];
  const missing = v.incomplete.map((name) => t(`common:timeline.fields.motion.${name}`));
  return (
    <section className={styles['live']} aria-label={t('motion.preview')} aria-live="polite">
      <DescriptionList items={items} />
      {missing.length > 0 ? (
        <p className={styles['muted']}>
          {t('motion.incomplete', {
            fields: new Intl.ListFormat(locale, { type: 'conjunction' }).format(missing),
          })}
        </p>
      ) : null}
      {outOfRange(v) ? (
        <p role="alert" className="error">
          {t('errors.amount')}
        </p>
      ) : null}
    </section>
  );
}

/** A whole number from 1 to `max`, or none. */
function CountInput({
  label,
  value,
  max,
  onChange,
}: {
  label: string;
  value: number | undefined;
  max: number;
  onChange: (value: number | undefined, valid: boolean) => void;
}) {
  const { t } = useTranslation('deals');
  const [text, setText] = useState(value === undefined ? '' : String(value));
  const [bad, setBad] = useState(false);
  return (
    <FormField label={label} error={bad ? t('motion.countInvalid', { max }) : undefined}>
      <TextInput
        inputMode="numeric"
        autoComplete="off"
        value={text}
        onChange={(e) => {
          const typed = e.target.value;
          setText(typed);
          const trimmed = typed.trim();
          if (trimmed === '') {
            setBad(false);
            onChange(undefined, true);
            return;
          }
          const n = /^\d{1,9}$/.test(trimmed) ? Number(trimmed) : NaN;
          const ok = n >= 1 && n <= max;
          setBad(!ok);
          onChange(ok ? n : value, ok);
        }}
      />
    </FormField>
  );
}

/** Estimated days or hours: a decimal in the reader's locale with at most two places (R-3.4.1). */
function UnitsInput({
  label,
  value,
  onChange,
}: {
  label: string;
  value: string | undefined;
  onChange: (value: string | undefined, valid: boolean) => void;
}) {
  const { t } = useTranslation('deals');
  const { locale } = useLocale();
  const [text, setText] = useState(value ?? '');
  const [bad, setBad] = useState(false);
  return (
    <FormField label={label} hint={t('motion.unitsHint')} error={bad ? t('motion.unitsInvalid') : undefined}>
      <TextInput
        inputMode="decimal"
        autoComplete="off"
        value={text}
        onChange={(e) => {
          const typed = e.target.value;
          setText(typed);
          if (typed.trim() === '') {
            setBad(false);
            onChange(undefined, true);
            return;
          }
          const parsed = parseDecimal(locale, typed, { maxDecimals: UNITS_SCALE, negative: false });
          const ok = parsed.ok && (parsed.value.split('.')[0] ?? '').length <= UNITS_DIGITS;
          setBad(!ok);
          onChange(parsed.ok ? parsed.value : value, ok);
        }}
      />
    </FormField>
  );
}

/** A date typed as year-month-day, or none. */
export function DateInput({
  label,
  value,
  onChange,
}: {
  label: string;
  value: string | undefined;
  onChange: (value: string | undefined, valid: boolean) => void;
}) {
  const { t } = useTranslation('common');
  const [text, setText] = useState(value ?? '');
  const [bad, setBad] = useState(false);
  return (
    <FormField
      label={label}
      hint={t('records.date.hint')}
      error={bad ? t('records.date.invalid') : undefined}
    >
      <TextInput
        autoComplete="off"
        placeholder={t('records.date.placeholder')}
        value={text}
        onChange={(e) => {
          const typed = e.target.value.trim();
          setText(e.target.value);
          const ok = typed === '' || isIsoDate(typed);
          setBad(!ok);
          onChange(typed === '' ? undefined : typed, ok);
        }}
      />
    </FormField>
  );
}
