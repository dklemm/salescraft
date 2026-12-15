// "Merge with…" (docs/SPEC.md R-3.3.8, R-5.1.10): the other person or organisation is found by name; the
// two are shown side by side; the person chooses which one stays and, for each field both have with
// different values, whose value it keeps. Everything else (addresses, phones, domains, links, deals,
// activities, notes, relationships) moves to the one that stays, in one person.merge or
// organisation.merge sent with both versions read.
import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand, useCustomFields } from '../../api/catalogue';
import { useMembers } from '../../api/queries';
import { useRouter } from '../../app/router';
import { countryName } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import { RadioGroup } from '../../ui/base';
import { DescriptionList } from '../../ui/data';
import { useToast } from '../../ui/overlay';
import { displayName } from '../../ui/people';
import type { CustomField } from '../records/CustomFieldInput';
import { CustomFieldValue, isEmptyValue } from '../records/CustomFieldValue';
import { RecordPicker } from '../records/RecordPicker';
import { FormDialog } from '../records/dialogs';
import {
  contactChanges,
  contactPath,
  useContact,
  type ContactKind,
  type Organisation,
  type OrganisationSize,
  type Person,
} from './api';
import styles from './Contacts.module.css';
import { useContactErrors, useContactLabels } from './labels';

type Contact = Person | Organisation;
export type Side = 'this' | 'other';

/** A field the merge may take from either record: its name in `fields` and how to read it. */
export interface MergeField {
  key: string;
  label: string;
  value: (c: Contact) => unknown;
  show: (value: unknown) => ReactNode;
}

/**
 * The fields the person chooses between: those both records have, with different values. A field only
 * one has is the survivor's own or taken from the merged one by the server; one both share is kept.
 */
export function conflicts(fields: readonly MergeField[], a: Contact, b: Contact): MergeField[] {
  return fields.filter((f) => {
    const x = f.value(a);
    const y = f.value(b);
    return !isEmptyValue(x) && !isEmptyValue(y) && JSON.stringify(x) !== JSON.stringify(y);
  });
}

/** The merge's `fields`: the conflicting fields whose chosen value is the merged record's. */
export function takenFromMerged(
  fields: readonly MergeField[],
  choices: Readonly<Record<string, Side>>,
  survivor: Side,
): string[] {
  return fields.filter((f) => (choices[f.key] ?? survivor) !== survivor).map((f) => f.key);
}

const text = (v: unknown) => (typeof v === 'string' ? v : '');

/** The fields of a kind of record a merge compares, the custom ones last. */
function useMergeFields(kind: ContactKind): MergeField[] {
  const { t } = useTranslation('shell');
  const { locale } = useLocale();
  const labels = useContactLabels();
  const members = useMembers();
  const custom = useCustomFields(kind);
  const plain = (key: string, label: string, read: (c: Contact) => string | undefined): MergeField => ({
    key,
    label,
    value: (c) => read(c) ?? '',
    show: (v) => text(v),
  });
  const owner: MergeField = {
    key: 'ownerId',
    label: t('contacts.form.owner'),
    value: (c) => c.ownerId ?? '',
    show: (v) => {
      const m = members.data?.find((x) => x.userId === v);
      return m === undefined ? text(v) : displayName(m);
    },
  };
  const country: MergeField = {
    key: 'country',
    label: t('contacts.form.country'),
    value: (c) => c.country ?? '',
    show: (v) => countryName(locale, text(v)),
  };
  const customs = (custom.data ?? []).map((f: CustomField): MergeField => ({
    key: `custom.${f.key}`,
    label: f.label,
    value: (c) => c.custom[f.key] ?? null,
    show: (v) => <CustomFieldValue field={f} value={v} />,
  }));
  if (kind === 'person') {
    return [
      plain('name', t('contacts.form.personName'), (c) => c.name),
      plain('title', t('contacts.form.title'), (c) => ('title' in c ? c.title : undefined)),
      country,
      owner,
      ...customs,
    ];
  }
  const org = (c: Contact): Partial<Organisation> => ('domains' in c ? c : {});
  return [
    plain('name', t('contacts.form.organisationName'), (c) => c.name),
    {
      key: 'address',
      label: t('contacts.merge.address'),
      value: (c) => {
        const o = org(c);
        return [o.street, o.postalCode, o.city, o.region]
          .filter((p) => p !== undefined && p !== '')
          .join(', ');
      },
      show: (v) => text(v),
    },
    country,
    {
      key: 'size',
      label: t('contacts.form.size'),
      value: (c) => org(c).size ?? '',
      show: (v) => (text(v) === '' ? '' : labels.size(text(v) as OrganisationSize)),
    },
    plain('industry', t('contacts.form.industry'), (c) => org(c).industry),
    owner,
    ...customs,
  ];
}

interface MergeDialogProps {
  kind: ContactKind;
  record: Contact;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

export function MergeDialog({ kind, record, open, onOpenChange }: MergeDialogProps) {
  const { t } = useTranslation('shell');
  const errors = useContactErrors();
  const toast = useToast();
  const { navigate } = useRouter();
  const [otherId, setOtherId] = useState<string | null>(null);
  const [survivor, setSurvivor] = useState<Side>('this');
  const [choices, setChoices] = useState<Record<string, Side>>({});
  const [same, setSame] = useState(false);
  const other = useContact(kind, otherId);
  const fields = useMergeFields(kind);
  const mergePeople = useCommand('/v1/commands/person.merge', contactChanges);
  const mergeOrganisations = useCommand('/v1/commands/organisation.merge', contactChanges);
  const merge = kind === 'person' ? mergePeople : mergeOrganisations;
  const b = other.data;
  const differing = b === undefined ? [] : conflicts(fields, record, b);
  const names = { this: record.name, other: b?.name ?? '' };
  const ns = kind === 'person' ? 'people' : 'organisations';
  const listOf = (c: Contact) => ('emails' in c ? c.emails : 'domains' in c ? c.domains : []);
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      size="lg"
      title={t('contacts.merge.title', { name: record.name })}
      description={t(`contacts.merge.${ns}Description`)}
      submitLabel={t('contacts.merge.submit')}
      busy={merge.isPending}
      error={merge.error}
      errors={errors}
      onSubmit={() => {
        if (b === undefined) return;
        const [keep, gone] = survivor === 'this' ? [record, b] : [b, record];
        const body = {
          survivorId: keep.id,
          mergedId: gone.id,
          mergedVersion: gone.version,
          fields: takenFromMerged(differing, choices, survivor),
        };
        const done = {
          onSuccess: () => {
            toast.success(t('contacts.merge.done', { name: keep.name }));
            onOpenChange(false);
            navigate(contactPath(kind, keep.id));
          },
        };
        if (kind === 'person') mergePeople.mutate({ body, version: keep.version }, done);
        else mergeOrganisations.mutate({ body, version: keep.version }, done);
      }}
    >
      <RecordPicker
        kind={kind}
        label={t(`contacts.merge.${ns}Pick`)}
        value={otherId}
        required
        onChange={(id) => {
          setSame(id === record.id);
          setOtherId(id === record.id ? null : id);
          setChoices({});
        }}
      />
      {same ? (
        <p role="alert" className="error">
          {t('contacts.merge.same')}
        </p>
      ) : null}
      {b === undefined ? null : (
        <div className={styles['compare']}>
          <div className={styles['sides']}>
            {[record, b].map((c) => (
              <section key={c.id} className={styles['column']} aria-label={c.name}>
                <h3>{c.name}</h3>
                <DescriptionList
                  layout="stacked"
                  items={[
                    {
                      key: 'list',
                      term: t(kind === 'person' ? 'contacts.merge.emails' : 'contacts.merge.domains'),
                      details: listOf(c).join(', ') || t('common:records.empty'),
                    },
                    {
                      key: 'lines',
                      term: t('contacts.columns.lines'),
                      details: String(c.relationships.length),
                    },
                  ]}
                />
              </section>
            ))}
          </div>
          <RadioGroup
            label={t('contacts.merge.survivor')}
            orientation="horizontal"
            value={survivor}
            onValueChange={(v) => {
              setSurvivor(v === 'other' ? 'other' : 'this');
            }}
            options={[
              { value: 'this', label: t('contacts.merge.keep', { name: names.this }) },
              { value: 'other', label: t('contacts.merge.keep', { name: names.other }) },
            ]}
          />
          {differing.map((f) => (
            <RadioGroup
              key={f.key}
              label={f.label}
              orientation="horizontal"
              value={choices[f.key] ?? survivor}
              onValueChange={(v) => {
                setChoices({ ...choices, [f.key]: v === 'other' ? 'other' : 'this' });
              }}
              options={[
                { value: 'this', label: f.show(f.value(record)) },
                { value: 'other', label: f.show(f.value(b)) },
              ]}
            />
          ))}
          <p className={styles['summary']}>
            {t(`contacts.merge.${ns}Moves`, {
              keep: survivor === 'this' ? names.this : names.other,
              gone: survivor === 'this' ? names.other : names.this,
            })}
          </p>
        </div>
      )}
    </FormDialog>
  );
}
