import { useEffect, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useRecordName, useRecordSearch } from '../../api/catalogue';
import { Button, FormField, Icon, Spinner, TextInput } from '../../ui/base';
import { ErrorMessage } from '../../ui/messages';
import { Popover } from '../../ui/overlay';
import styles from './records.module.css';

export type RecordKind = 'person' | 'organisation';

/** How long typing pauses before the search runs (docs/proposals/crm-core.md §3.5: 150 ms). */
export const SEARCH_DEBOUNCE_MS = 150;

interface RecordPickerProps {
  kind: RecordKind;
  label: string;
  /** The chosen record's id, or null. */
  value: string | null;
  onChange: (id: string | null) => void;
  disabled?: boolean;
  /** A required choice cannot be cleared. */
  required?: boolean;
}

/**
 * A person or an organisation, found by typing part of a name, email or domain (GET /v1/people or
 * /v1/organisations with `q`): a button naming the choice opens a search with the matches below it.
 */
export function RecordPicker({
  kind,
  label,
  value,
  onChange,
  disabled,
  required = false,
}: RecordPickerProps) {
  const { t } = useTranslation('common');
  const labelId = useId();
  const [open, setOpen] = useState(false);
  const name = useRecordName(kind, value);
  // A reference that cannot be read (deleted since, or out of reach) is said to be not available.
  const current =
    value === null
      ? t(`records.picker.none.${kind}`)
      : (name.data ?? (name.isError ? t('records.unknownRecord') : t('loading')));
  return (
    <div className={styles['picker']}>
      <span id={labelId} className={styles['pickerLabel']}>
        {label}
      </span>
      <div className={styles['pickerRow']}>
        <Popover
          open={open}
          onOpenChange={setOpen}
          label={t(`records.picker.search.${kind}`)}
          align="start"
          trigger={
            <Button
              variant="secondary"
              className={styles['pickerButton']}
              aria-labelledby={`${labelId} ${labelId}-value`}
              disabled={disabled}
            >
              <span id={`${labelId}-value`} className={styles['pickerValue']}>
                {current}
              </span>
              <Icon.ChevronDown size={14} aria-hidden="true" />
            </Button>
          }
        >
          <Search
            kind={kind}
            onPick={(id) => {
              onChange(id);
              setOpen(false);
            }}
          />
        </Popover>
        {value !== null && !required ? (
          <Button
            variant="ghost"
            size="sm"
            disabled={disabled}
            onClick={() => {
              onChange(null);
            }}
          >
            {t('records.picker.clear')}
          </Button>
        ) : null}
      </div>
    </div>
  );
}

function Search({ kind, onPick }: { kind: RecordKind; onPick: (id: string) => void }) {
  const { t } = useTranslation('common');
  const [typed, setTyped] = useState('');
  const [term, setTerm] = useState('');
  useEffect(() => {
    const timer = window.setTimeout(() => {
      setTerm(typed);
    }, SEARCH_DEBOUNCE_MS);
    return () => {
      window.clearTimeout(timer);
    };
  }, [typed]);
  const found = useRecordSearch(kind, term);
  return (
    <div className={styles['search']}>
      <FormField label={t(`records.picker.search.${kind}`)}>
        <TextInput
          type="search"
          autoComplete="off"
          value={typed}
          onChange={(e) => {
            setTyped(e.target.value);
          }}
        />
      </FormField>
      {term.trim() === '' ? null : found.isPending ? (
        <Spinner label={t('loading')} />
      ) : found.isError ? (
        <ErrorMessage error={found.error} />
      ) : (
        <ul className={styles['results']} aria-label={t('records.picker.results')}>
          {found.data.map((record) => (
            <li key={record.id}>
              <Button
                variant="ghost"
                fullWidth
                className={styles['result']}
                onClick={() => {
                  onPick(record.id);
                }}
              >
                {record.name}
              </Button>
            </li>
          ))}
          {found.data.length === 0 ? (
            <li className={styles['muted']}>{t('records.picker.noMatch')}</li>
          ) : null}
        </ul>
      )}
    </div>
  );
}
