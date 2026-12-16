import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { Schemas } from '../../api/client';
import { useLocale } from '../../i18n/useLocale';
import { Checkbox, FormField, Select, Textarea, TextInput } from '../../ui/base';
import { formatDecimal, MAX_DECIMALS, parseDecimal, type Money, type ParseProblem } from './money';
import { MoneyInput } from './MoneyInput';
import { RecordPicker } from './RecordPicker';
import styles from './records.module.css';

export type CustomField = Schemas['CustomField'];

/** The Select value for "no value": option keys are never "-" (docs/SPEC.md R-3.8.2). */
export const NO_VALUE = '-';

/** A date as the API writes it, and a real one (not 2026-02-30). */
export function isIsoDate(text: string): boolean {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(text);
  if (!match) return false;
  const [, y = 0, m = 0, d = 0] = match.map(Number);
  // setUTCFullYear, not Date.UTC: Date.UTC reads the years 0–99 as 1900–1999.
  const date = new Date(0);
  date.setUTCFullYear(y, m - 1, d);
  return date.getUTCFullYear() === y && date.getUTCMonth() + 1 === m && date.getUTCDate() === d;
}

/** A field's options a record may choose: those in use, and those it holds already (archived since). */
export function offeredOptions(field: CustomField, held: readonly string[]): Schemas['Option'][] {
  return field.options.filter((o) => o.archived !== true || held.includes(o.key));
}

interface CustomFieldInputProps {
  field: CustomField;
  /** The record's value for the field as the API holds it (docs/SPEC.md R-3.8.6), or null/undefined. */
  value: unknown;
  /**
   * The new value as the API takes it, null to clear; `valid` is false while the typed text is no value
   * of the field's type (the field says why), so a form does not send it.
   */
  onChange: (value: unknown, valid: boolean) => void;
  /**
   * The currency a new money value takes: the record's line's default currency, or the workspace's for
   * a record in no line (R-3.2.1). Always the caller's: never a currency chosen here (E4).
   */
  currency: string;
  disabled?: boolean;
  /**
   * The field is required, has no value, and the form was sent without one (a record created without
   * it, R-5.1.10): the input says it must be filled in and is marked invalid.
   */
  missing?: boolean;
}

/**
 * The input for one custom field, by its type (docs/SPEC.md R-3.8.6): text and long text, a decimal
 * number in the person's locale, money, a date, yes or no, one or several options, a web address, a
 * person or an organisation. The server's validator decides; this sends values in the API's form.
 */
export function CustomFieldInput({
  field,
  value,
  onChange,
  currency,
  disabled = false,
  missing = false,
}: CustomFieldInputProps) {
  const { t } = useTranslation('common');
  const hint = field.required ? t('records.field.required') : undefined;
  const error = missing ? t('records.field.missing') : undefined;
  const text = typeof value === 'string' ? value : '';
  const send = (next: string) => {
    onChange(next.trim() === '' ? null : next, true);
  };
  switch (field.type) {
    case 'text':
    case 'url':
      return (
        <FormField label={field.label} hint={hint} error={error}>
          <TextInput
            type={field.type === 'url' ? 'url' : 'text'}
            value={text}
            disabled={disabled}
            required={field.required}
            maxLength={field.type === 'url' ? 2048 : 1000}
            onChange={(e) => {
              send(e.target.value);
            }}
          />
        </FormField>
      );
    case 'long_text':
      return (
        <FormField label={field.label} hint={hint} error={error}>
          <Textarea
            value={text}
            disabled={disabled}
            required={field.required}
            maxLength={20000}
            onChange={(e) => {
              send(e.target.value);
            }}
          />
        </FormField>
      );
    case 'number':
      return (
        <NumberInput
          field={field}
          value={text}
          hint={hint}
          error={error}
          disabled={disabled}
          onChange={onChange}
        />
      );
    case 'date':
      return <DateInput field={field} value={text} error={error} disabled={disabled} onChange={onChange} />;
    case 'money':
      return (
        <MoneyInput
          label={field.label}
          hint={hint}
          value={isMoney(value) ? value : null}
          currency={currency}
          currencyEditable
          negative
          required={field.required}
          disabled={disabled}
          error={error}
          onChange={onChange}
        />
      );
    case 'boolean':
      return (
        <Checkbox
          label={field.label}
          checked={value === true}
          disabled={disabled}
          onCheckedChange={(checked) => {
            onChange(checked === true, true);
          }}
        />
      );
    case 'single_select':
      return (
        <SingleSelect
          field={field}
          value={text}
          hint={hint}
          error={error}
          disabled={disabled}
          onChange={onChange}
        />
      );
    case 'multi_select':
      return (
        <MultiSelect
          field={field}
          value={Array.isArray(value) ? value.filter((v) => typeof v === 'string') : []}
          error={error}
          disabled={disabled}
          onChange={onChange}
        />
      );
    case 'person_ref':
    case 'org_ref':
      return (
        <RecordPicker
          kind={field.type === 'person_ref' ? 'person' : 'organisation'}
          label={field.label}
          value={text === '' ? null : text}
          required={field.required}
          error={error}
          disabled={disabled}
          onChange={(id) => {
            onChange(id, true);
          }}
        />
      );
  }
}

export function isMoney(value: unknown): value is Money {
  return (
    typeof value === 'object' &&
    value !== null &&
    'amountMinor' in value &&
    'currency' in value &&
    typeof value.amountMinor === 'number' &&
    typeof value.currency === 'string'
  );
}

interface PartProps<V> {
  field: CustomField;
  value: V;
  hint?: string | undefined;
  /** What is wrong besides the typed text (a required field left empty), or undefined. */
  error?: string | undefined;
  disabled: boolean;
  onChange: (value: unknown, valid: boolean) => void;
}

/**
 * What can be wrong with a typed number: a number field takes negatives and any size (R-3.8.6), so only
 * text that is no number and too many decimal places.
 */
export type NumberProblem = Extract<ParseProblem, 'invalid' | 'precision'>;

/** A parse problem as a number field says it (parseDecimal with its defaults gives no other). */
export const numberProblem = (problem: ParseProblem): NumberProblem =>
  problem === 'precision' ? 'precision' : 'invalid';

/** A decimal typed in the locale, sent as the plain decimal string the API keeps ("1234.5"). */
function NumberInput({ field, value, hint, error, disabled, onChange }: PartProps<string>) {
  const { t } = useTranslation('common');
  const { locale } = useLocale();
  const [typed, setTyped] = useState<string | null>(null);
  const [problem, setProblem] = useState<NumberProblem | null>(null);
  const shown = typed ?? (value === '' ? '' : formatDecimal(locale, value));
  return (
    <FormField
      label={field.label}
      hint={hint}
      error={problem === null ? error : t(`records.number.${problem}`, { max: MAX_DECIMALS })}
    >
      <TextInput
        inputMode="decimal"
        autoComplete="off"
        value={shown}
        disabled={disabled}
        required={field.required}
        onChange={(e) => {
          const next = e.target.value;
          setTyped(next);
          if (next.trim() === '') {
            setProblem(null);
            onChange(null, true);
            return;
          }
          const parsed = parseDecimal(locale, next);
          setProblem(parsed.ok ? null : numberProblem(parsed.problem));
          onChange(parsed.ok ? parsed.value : value, parsed.ok);
        }}
      />
    </FormField>
  );
}

/** A date as year-month-day, the API's form, checked to be a real date before it is sent. */
function DateInput({ field, value, error, disabled, onChange }: PartProps<string>) {
  const { t } = useTranslation('common');
  const [typed, setTyped] = useState<string | null>(null);
  const shown = typed ?? value;
  const wrong = shown.trim() !== '' && !isIsoDate(shown.trim());
  return (
    <FormField
      label={field.label}
      hint={
        field.required ? `${t('records.field.required')} · ${t('records.date.hint')}` : t('records.date.hint')
      }
      error={wrong ? t('records.date.invalid') : error}
    >
      <TextInput
        autoComplete="off"
        placeholder={t('records.date.placeholder')}
        value={shown}
        disabled={disabled}
        required={field.required}
        onChange={(e) => {
          const next = e.target.value;
          setTyped(next);
          const trimmed = next.trim();
          if (trimmed === '') onChange(null, true);
          else onChange(isIsoDate(trimmed) ? trimmed : value, isIsoDate(trimmed));
        }}
      />
    </FormField>
  );
}

/**
 * One option. An archived option the record holds is shown as its value but cannot be chosen: the
 * server takes only options in use (R-3.8.6), so choosing it again would always be refused.
 */
function SingleSelect({ field, value, hint, error, disabled, onChange }: PartProps<string>) {
  const { t } = useTranslation('common');
  const options = offeredOptions(field, value === '' ? [] : [value]).map((o) => ({
    value: o.key,
    label: o.archived === true ? t('records.option.archived', { label: o.label }) : o.label,
    disabled: o.archived === true,
  }));
  return (
    <FormField label={field.label} hint={hint} error={error}>
      <Select
        value={value === '' ? (field.required ? '' : NO_VALUE) : value}
        placeholder={t('records.option.choose')}
        disabled={disabled}
        options={
          field.required ? options : [{ value: NO_VALUE, label: t('records.option.none') }, ...options]
        }
        onValueChange={(next) => {
          onChange(next === NO_VALUE ? null : next, true);
        }}
      />
    </FormField>
  );
}

/**
 * Several options: a checkbox each; the value keeps the options' order (as the server does). An
 * archived option the record holds stays shown, but a changed value is sent without it: the server
 * takes only options in use (R-3.8.6), so keeping it would refuse every change; a hint says so.
 */
function MultiSelect({ field, value, error, disabled, onChange }: PartProps<readonly string[]>) {
  const { t } = useTranslation('common');
  const labelId = useId();
  const errorId = useId();
  const offered = offeredOptions(field, value);
  const inUse = offered.filter((o) => o.archived !== true);
  const holdsArchived = offered.length > inUse.length;
  return (
    <div
      role="group"
      aria-labelledby={labelId}
      aria-describedby={error === undefined ? undefined : errorId}
      className={styles['group']}
    >
      <span id={labelId} className={styles['pickerLabel']}>
        {field.label}
      </span>
      {field.required ? <span className={styles['muted']}>{t('records.field.required')}</span> : null}
      {offered.map((o) => (
        <Checkbox
          key={o.key}
          label={o.archived === true ? t('records.option.archived', { label: o.label }) : o.label}
          checked={value.includes(o.key)}
          disabled={disabled}
          onCheckedChange={(checked) => {
            const keys = inUse
              .map((x) => x.key)
              .filter((k) => (k === o.key ? checked === true : value.includes(k)));
            onChange(keys.length === 0 ? null : keys, true);
          }}
        />
      ))}
      {holdsArchived ? <span className={styles['muted']}>{t('records.option.archivedDropped')}</span> : null}
      {error === undefined ? null : (
        <span id={errorId} className={styles['error']}>
          {error}
        </span>
      )}
    </div>
  );
}
