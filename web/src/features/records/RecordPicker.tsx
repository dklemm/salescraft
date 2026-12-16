import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useRecordName, useRecordSearch } from '../../api/catalogue';
import { Button, FormField, Icon, Spinner, TextInput } from '../../ui/base';
import { ErrorMessage } from '../../ui/messages';
import { Popover } from '../../ui/overlay';
import styles from './records.module.css';
import { SEARCH_DEBOUNCE_MS, useDebounced } from './useDebounced';

export type RecordKind = 'person' | 'organisation';

interface RecordPickerProps {
  kind: RecordKind;
  label: string;
  /** The chosen record's id, or null. */
  value: string | null;
  onChange: (id: string | null) => void;
  disabled?: boolean;
  /** A required choice cannot be cleared. */
  required?: boolean;
  /** What is wrong with the choice (a required one left empty): said under it. */
  error?: string | undefined;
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
  error,
}: RecordPickerProps) {
  const { t } = useTranslation('common');
  const labelId = useId();
  const errorId = useId();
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
              aria-describedby={error === undefined ? undefined : errorId}
              aria-invalid={error === undefined ? undefined : true}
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
      {error === undefined ? null : (
        <p id={errorId} className={styles['error']}>
          {error}
        </p>
      )}
    </div>
  );
}

function Search({ kind, onPick }: { kind: RecordKind; onPick: (id: string) => void }) {
  const { t } = useTranslation('common');
  const [typed, setTyped] = useState('');
  const term = useDebounced(typed, SEARCH_DEBOUNCE_MS);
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
