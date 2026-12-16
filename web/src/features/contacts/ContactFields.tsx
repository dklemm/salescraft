// The fields of a person's or an organisation's form, shared by the new-record dialog and the editor:
// lists of addresses, numbers and domains a row each, the country by name, the owner, and the custom
// fields of the kind of record (workspace-wide for people and organisations, crm-core#a4).
import { memo, useCallback, useLayoutEffect, useMemo, useRef } from 'react';
import { useTranslation } from 'react-i18next';

import { useCustomFields } from '../../api/catalogue';
import { useLocale } from '../../i18n/useLocale';
import { Button, FormField, Icon, IconButton, Select, TextInput } from '../../ui/base';
import { CustomFieldInput } from '../records/CustomFieldInput';
import { isEmptyValue } from '../records/CustomFieldValue';
import { OwnerPicker } from '../records/OwnerPicker';
import { SIZES } from './api';
import styles from './Contacts.module.css';
import type { OrganisationDraft, PersonDraft, Phone } from './drafts';
import { countries, useContactLabels } from './labels';

/** The Select value for "no country" (codes are two letters). */
const NO_COUNTRY = '-';

/** The country Select itself, memoised with its options. */
const CountryOptions = memo(function CountryOptions({
  label,
  value,
  onChange,
  noneLabel,
}: {
  label: string;
  value: string;
  onChange: (code: string) => void;
  noneLabel: string;
}) {
  const { locale } = useLocale();
  const options = useMemo(
    () => [
      { value: NO_COUNTRY, label: noneLabel },
      ...countries(locale).map((c) => ({ value: c.code, label: c.name })),
    ],
    [locale, noneLabel],
  );
  return (
    <FormField label={label}>
      <Select
        options={options}
        value={value === '' ? NO_COUNTRY : value}
        onValueChange={(next) => {
          onChange(next === NO_COUNTRY ? '' : next);
        }}
      />
    </FormField>
  );
});

/**
 * A country by its name in the reader's language, or none. It holds some 250 options, and a form
 * re-rendering on every keystroke must not re-render them each time: the options sit in a memoised
 * component, which gets a change handler that never changes and calls the caller's latest one, so a
 * caller's fresh arrow on every render (the forms' `set`) does not defeat the memo.
 */
export function CountrySelect({
  label,
  value,
  onChange,
  noneLabel,
}: {
  label: string;
  value: string;
  onChange: (code: string) => void;
  noneLabel: string;
}) {
  const latest = useRef(onChange);
  useLayoutEffect(() => {
    latest.current = onChange;
  });
  const stable = useCallback((code: string) => {
    latest.current(code);
  }, []);
  return <CountryOptions label={label} value={value} onChange={stable} noneLabel={noneLabel} />;
}

/** One text a row, with a button to remove a row and one to add a row. */
function TextRows({
  label,
  rows,
  onChange,
  type,
  add,
  max,
}: {
  label: (n: number) => string;
  rows: readonly string[];
  onChange: (rows: string[]) => void;
  type: 'email' | 'text';
  add: string;
  max: number;
}) {
  const { t } = useTranslation('shell');
  return (
    <div className={styles['rows']}>
      {rows.map((row, i) => (
        // The rows have no identity beyond their place: a key by index keeps focus while typing.
        <div key={i} className={styles['row']}>
          <FormField label={label(i + 1)} className={styles['grow']}>
            <TextInput
              type={type}
              value={row}
              maxLength={320}
              onChange={(e) => {
                onChange(rows.map((r, j) => (j === i ? e.target.value : r)));
              }}
            />
          </FormField>
          {rows.length > 1 ? (
            <IconButton
              label={t('contacts.form.removeRow', { name: label(i + 1) })}
              icon={<Icon.Minus size={16} />}
              onClick={() => {
                onChange(rows.filter((_, j) => j !== i));
              }}
            />
          ) : null}
        </div>
      ))}
      {rows.length < max ? (
        <Button
          size="sm"
          variant="ghost"
          onClick={() => {
            onChange([...rows, '']);
          }}
        >
          {add}
        </Button>
      ) : null}
    </div>
  );
}

/** The phone numbers, each with what it is (mobile, work). */
function PhoneRows({ rows, onChange }: { rows: readonly Phone[]; onChange: (rows: Phone[]) => void }) {
  const { t } = useTranslation('shell');
  const set = (i: number, phone: Phone) => {
    onChange(rows.map((r, j) => (j === i ? phone : r)));
  };
  return (
    <div className={styles['rows']}>
      {rows.map((row, i) => {
        const n = i + 1;
        return (
          <div key={i} className={styles['row']}>
            <FormField label={t('contacts.form.phone', { n })} className={styles['grow']}>
              <TextInput
                type="tel"
                value={row.number}
                maxLength={50}
                onChange={(e) => {
                  set(i, { ...row, number: e.target.value });
                }}
              />
            </FormField>
            <FormField label={t('contacts.form.phoneLabel', { n })} className={styles['narrow']}>
              <TextInput
                value={row.label ?? ''}
                maxLength={50}
                onChange={(e) => {
                  set(i, { ...row, label: e.target.value });
                }}
              />
            </FormField>
            {rows.length > 1 ? (
              <IconButton
                label={t('contacts.form.removeRow', { name: t('contacts.form.phone', { n }) })}
                icon={<Icon.Minus size={16} />}
                onClick={() => {
                  onChange(rows.filter((_, j) => j !== i));
                }}
              />
            ) : null}
          </div>
        );
      })}
      {rows.length < 20 ? (
        <Button
          size="sm"
          variant="ghost"
          onClick={() => {
            onChange([...rows, { number: '' }]);
          }}
        >
          {t('contacts.form.addPhone')}
        </Button>
      ) : null}
    </div>
  );
}

interface CustomProps {
  entity: 'person' | 'organisation' | 'relationship';
  /** For relationship fields: the line, whose own fields come after the workspace's. */
  line?: string;
  values: Record<string, unknown>;
  onChange: (values: Record<string, unknown>, key: string, valid: boolean) => void;
  currency: string;
  /** The keys of the required fields the form was sent without: each says so while it is empty. */
  missing?: ReadonlySet<string> | undefined;
}

/** The custom fields of people, organisations or a line's relationships, in their order. */
export function CustomInputs({ entity, line, values, onChange, currency, missing }: CustomProps) {
  const fields = useCustomFields(entity, line);
  return (
    <>
      {(fields.data ?? []).map((field) => (
        <CustomFieldInput
          key={field.key}
          field={field}
          value={values[field.key] ?? null}
          currency={currency}
          missing={missing?.has(field.key) === true && isEmptyValue(values[field.key])}
          onChange={(value, valid) => {
            onChange({ ...values, [field.key]: value }, field.key, valid);
          }}
        />
      ))}
    </>
  );
}

interface FieldsProps<D> {
  draft: D;
  onChange: (draft: D) => void;
  /** Says which custom values are typed so that they are no value (the form is not sent then). */
  onValidity: (key: string, valid: boolean) => void;
  /** The currency a new custom money value takes. */
  currency: string;
  /** The keys of the required custom fields the form was sent without (an editor's, R-5.1.10). */
  missing?: ReadonlySet<string> | undefined;
}

/** A person's fields. */
export function PersonFields({ draft, onChange, onValidity, currency, missing }: FieldsProps<PersonDraft>) {
  const { t } = useTranslation('shell');
  const set = <K extends keyof PersonDraft>(key: K, value: PersonDraft[K]) => {
    onChange({ ...draft, [key]: value });
  };
  return (
    <>
      <FormField label={t('contacts.form.personName')}>
        <TextInput
          required
          maxLength={200}
          value={draft.name}
          onChange={(e) => {
            set('name', e.target.value);
          }}
        />
      </FormField>
      <FormField label={t('contacts.form.title')}>
        <TextInput
          maxLength={200}
          value={draft.title}
          onChange={(e) => {
            set('title', e.target.value);
          }}
        />
      </FormField>
      <TextRows
        label={(n) => t('contacts.form.email', { n })}
        rows={draft.emails}
        onChange={(emails) => {
          set('emails', emails);
        }}
        type="email"
        add={t('contacts.form.addEmail')}
        max={20}
      />
      <PhoneRows
        rows={draft.phones}
        onChange={(phones) => {
          set('phones', phones);
        }}
      />
      <CountrySelect
        label={t('contacts.form.country')}
        noneLabel={t('contacts.form.noCountry')}
        value={draft.country}
        onChange={(country) => {
          set('country', country);
        }}
      />
      <OwnerPicker
        label={t('contacts.form.owner')}
        value={draft.ownerId}
        onChange={(ownerId) => {
          set('ownerId', ownerId);
        }}
      />
      <CustomInputs
        entity="person"
        values={draft.custom}
        currency={currency}
        missing={missing}
        onChange={(custom, key, valid) => {
          set('custom', custom);
          onValidity(key, valid);
        }}
      />
    </>
  );
}

/** An organisation's fields. */
export function OrganisationFields({
  draft,
  onChange,
  onValidity,
  currency,
  missing,
}: FieldsProps<OrganisationDraft>) {
  const { t } = useTranslation('shell');
  const labels = useContactLabels();
  const set = <K extends keyof OrganisationDraft>(key: K, value: OrganisationDraft[K]) => {
    onChange({ ...draft, [key]: value });
  };
  const text = (key: 'street' | 'postalCode' | 'city' | 'region' | 'industry', max: number) => (
    <FormField label={t(`contacts.form.${key}`)}>
      <TextInput
        maxLength={max}
        value={draft[key]}
        onChange={(e) => {
          set(key, e.target.value);
        }}
      />
    </FormField>
  );
  return (
    <>
      <FormField label={t('contacts.form.organisationName')}>
        <TextInput
          required
          maxLength={200}
          value={draft.name}
          onChange={(e) => {
            set('name', e.target.value);
          }}
        />
      </FormField>
      <TextRows
        label={(n) => t('contacts.form.domain', { n })}
        rows={draft.domains}
        onChange={(domains) => {
          set('domains', domains);
        }}
        type="text"
        add={t('contacts.form.addDomain')}
        max={20}
      />
      {text('street', 200)}
      <div className={styles['pair']}>
        {text('postalCode', 20)}
        {text('city', 200)}
      </div>
      {text('region', 200)}
      <CountrySelect
        label={t('contacts.form.country')}
        noneLabel={t('contacts.form.noCountry')}
        value={draft.country}
        onChange={(country) => {
          set('country', country);
        }}
      />
      <FormField label={t('contacts.form.size')}>
        <Select
          options={[
            { value: '-', label: t('contacts.form.noSize') },
            ...SIZES.map((s) => ({ value: s, label: labels.size(s) })),
          ]}
          value={draft.size === '' ? '-' : draft.size}
          onValueChange={(next) => {
            set('size', SIZES.find((s) => s === next) ?? '');
          }}
        />
      </FormField>
      {text('industry', 100)}
      <OwnerPicker
        label={t('contacts.form.owner')}
        value={draft.ownerId}
        onChange={(ownerId) => {
          set('ownerId', ownerId);
        }}
      />
      <CustomInputs
        entity="organisation"
        values={draft.custom}
        currency={currency}
        missing={missing}
        onChange={(custom, key, valid) => {
          set('custom', custom);
          onValidity(key, valid);
        }}
      />
    </>
  );
}
