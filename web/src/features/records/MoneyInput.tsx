import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCurrencies } from '../../api/catalogue';
import { useLocale } from '../../i18n/useLocale';
import { FormField, Select, TextInput } from '../../ui/base';
import { useErrorText } from '../../ui/messages';
import { currencyName, formatAmount, parseAmount, type Money, type ParseProblem } from './money';
import styles from './records.module.css';

interface MoneyInputProps {
  label: string;
  hint?: string | undefined;
  /** The amount, or null for none. */
  value: Money | null;
  /** The currency of a new amount (and of this one while it has none). */
  currency: string;
  /** Lets the person choose the currency too; otherwise its code stands beside the amount. */
  currencyEditable?: boolean;
  /** Negative amounts allowed (a custom money field); prices and fees are never negative. */
  negative?: boolean;
  required?: boolean;
  disabled?: boolean;
  /** What is wrong besides the typed text (a required amount left empty), or undefined. */
  error?: string | undefined;
  /**
   * The amount typed so far, or null when the field is empty; `valid` is false while the text is no
   * amount of the currency (the field says why), so a form does not send a stale value.
   */
  onChange: (value: Money | null, valid: boolean) => void;
}

/**
 * An amount typed in the person's locale (decimal comma or point, groups as they like) and kept as
 * integer minor units of its currency, whose exponent comes from the server (docs/SPEC.md R-5.2.3).
 */
export function MoneyInput({
  label,
  hint,
  value,
  currency: fallback,
  currencyEditable = false,
  negative = false,
  required = false,
  disabled = false,
  error: given,
  onChange,
}: MoneyInputProps) {
  const { t } = useTranslation('common');
  const { locale } = useLocale();
  const currencies = useCurrencies();
  // The currency the person chose here (also while the amount is not yet one of it).
  const [chosen, setChosen] = useState<string | null>(null);
  const currency = chosen ?? value?.currency ?? fallback;
  const exponentOf = (code: string) => currencies.data?.find((c) => c.code === code)?.exponent;
  const exponent = exponentOf(currency);
  // The text as typed; written from the amount once the currency's exponent is known.
  const [text, setText] = useState<string | null>(null);
  const [problem, setProblem] = useState<ParseProblem | null>(null);
  const shown =
    text ?? (value && exponent !== undefined ? formatAmount(locale, value.amountMinor, exponent) : '');

  const read = (typed: string, code: string) => {
    const e = exponentOf(code);
    if (e === undefined) return;
    if (typed.trim() === '') {
      setProblem(null);
      onChange(null, true);
      return;
    }
    const parsed = parseAmount(locale, typed, e, { negative });
    setProblem(parsed.ok ? null : parsed.problem);
    if (parsed.ok) onChange({ amountMinor: parsed.value, currency: code }, true);
    else onChange(value, false);
  };

  const errorText = useErrorText();
  // Without the currency's exponent no amount can be read: said when the list failed or lacks it.
  const unreadable = currencies.isError
    ? errorText(currencies.error)
    : currencies.isSuccess && exponent === undefined
      ? t('records.money.unknownCurrency', { currency })
      : given;
  const error =
    problem === null
      ? unreadable
      : t(`records.money.${problem}`, {
          example: formatAmount(locale, 123450, exponent ?? 2),
          count: exponent ?? 0,
          currency,
        });

  return (
    <div className={styles['money']}>
      <FormField label={label} hint={hint} error={error} className={styles['grow']}>
        <TextInput
          inputMode="decimal"
          autoComplete="off"
          value={shown}
          required={required}
          disabled={disabled || exponent === undefined}
          onChange={(e) => {
            setText(e.target.value);
            read(e.target.value, currency);
          }}
          onBlur={() => {
            // A readable amount is written back as the locale writes it.
            if (problem === null && value && exponent !== undefined) {
              setText(formatAmount(locale, value.amountMinor, exponent));
            }
          }}
        />
      </FormField>
      {currencyEditable ? (
        <FormField label={t('records.money.currency')} className={styles['currency']}>
          <Select
            value={currency}
            disabled={disabled}
            options={(currencies.data ?? []).map((c) => ({
              value: c.code,
              label: `${c.code} · ${currencyName(locale, c.code)}`,
            }))}
            onValueChange={(code) => {
              setChosen(code);
              read(shown, code);
            }}
          />
        </FormField>
      ) : (
        <span className={styles['code']} title={currencyName(locale, currency)}>
          {currency}
        </span>
      )}
    </div>
  );
}
