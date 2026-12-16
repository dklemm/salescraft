// Steps 2 and 3 of the import (docs/SPEC.md R-5.1.20): the columns' mapping, suggested by the server and
// shown with sample values; then the dry run with the choices, and the run.
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand, useCustomFields } from '../../api/catalogue';
import type { Schemas } from '../../api/client';
import { useRouter } from '../../app/router';
import { useLocale } from '../../i18n/useLocale';
import { Button, Card, FormField, RadioGroup, Select } from '../../ui/base';
import { StatTile } from '../../ui/charts';
import { Table, type Column } from '../../ui/data';
import { ErrorMessage } from '../../ui/messages';
import { Confirm } from '../../ui/overlay';
import { LineName } from '../records/dialogs';
import {
  BASES,
  DUPLICATES,
  RELATIONSHIP_STATUSES,
  importChanges,
  runChanges,
  samples,
  startingMapping,
  targetsFor,
  usePreview,
  type ImportCounts,
  type ImportDetail,
  type RowErrorCode,
  type RunOptions,
} from './api';
import styles from './Import.module.css';
import { IMPORT_PATH, Steps } from './Steps';
import { useImportErrors, useRowErrorText, useTargetLabel } from './labels';

/** The Select's value for a column left out (a Select's values are never empty). */
const IGNORE = '-';

/** The Select's value for a column: its target, or IGNORE. */
function targetOf(mapping: readonly string[], column: number): string {
  const target = mapping[column] ?? '';
  return target === '' ? IGNORE : target;
}

interface Props {
  detail: ImportDetail;
  line: Schemas['BusinessLine'] | undefined;
}

/** The mapping and the dry run of one upload: the mapping lasts from one to the other and back. */
export function ColumnsAndDryRun({ detail, line }: Props) {
  const fields = useCustomFields(undefined, detail.businessLineId);
  const offered = targetsFor(detail.kind, detail.businessLineId, fields.data ?? []);
  const [mapping, setMapping] = useState<string[] | null>(null);
  const [step, setStep] = useState<'mapping' | 'preview'>('mapping');
  if (fields.data === undefined && !fields.isError) return null;
  const current = mapping ?? startingMapping(detail, offered);
  return step === 'mapping' ? (
    <MappingStep
      detail={detail}
      line={line}
      offered={offered}
      mapping={current}
      onChange={setMapping}
      onNext={() => {
        setStep('preview');
      }}
    />
  ) : (
    <DryRunStep
      detail={detail}
      mapping={current}
      onBack={() => {
        setStep('mapping');
      }}
    />
  );
}

/** What the upload is: its file, its rows, what it holds and its line. */
function Summary({ detail, line }: Props) {
  const { t } = useTranslation('import');
  return (
    <p className={styles['summary']}>
      <span className={styles['data']}>{detail.fileName}</span>
      <span>{t('mapping.rows', { rows: detail.rowCount })}</span>
      <span>{t(`kind.${detail.kind}`)}</span>
      {detail.businessLineId === undefined ? <span>{t('upload.noLine')}</span> : <LineName line={line} />}
    </p>
  );
}

function MappingStep({
  detail,
  line,
  offered,
  mapping,
  onChange,
  onNext,
}: Props & {
  /** The targets the import's kind and line take (targetsFor), as the starting mapping was made from. */
  offered: ReturnType<typeof targetsFor>;
  mapping: string[];
  onChange: (m: string[]) => void;
  onNext: () => void;
}) {
  const { t } = useTranslation('import');
  const label = useTargetLabel();
  const [discarding, setDiscarding] = useState(false);
  const columns: Column<{ index: number; name: string }>[] = [
    {
      key: 'column',
      header: t('mapping.column'),
      cell: (c) => <span className={styles['data']}>{c.name}</span>,
    },
    {
      key: 'samples',
      header: t('mapping.samples'),
      cell: (c) => {
        const cells = samples(detail.sample, c.index);
        return cells.length === 0 ? (
          <span className={styles['muted']}>{t('mapping.noSamples')}</span>
        ) : (
          <ul className={styles['samples']}>
            {cells.map((cell, i) => (
              // The same value can sit in two rows; its place tells them apart.
              <li key={`${String(i)}-${cell}`} className={styles['data']}>
                {cell}
              </li>
            ))}
          </ul>
        );
      },
    },
    {
      key: 'target',
      header: t('mapping.target'),
      cell: (c) => (
        <Select
          aria-label={t('mapping.targetFor', { column: c.name })}
          value={targetOf(mapping, c.index)}
          options={[
            { value: IGNORE, label: t('mapping.ignore') },
            ...offered.map((o) => ({
              value: o.target,
              label: label(o),
              // A target goes to one column: another column's is not offered twice (R-3.9.9).
              disabled: mapping.some((m, i) => i !== c.index && m === o.target),
            })),
          ]}
          onValueChange={(value) => {
            onChange(mapping.map((m, i) => (i === c.index ? (value === IGNORE ? '' : value) : m)));
          }}
        />
      ),
    },
  ];
  return (
    <>
      <Steps current="mapping" />
      <Card className={styles['card']}>
        <Summary detail={detail} line={line} />
        <p className={styles['muted']}>{t(`mapping.required.${detail.kind}`)}</p>
        <Table
          caption={t('mapping.caption')}
          columns={columns}
          rows={detail.header.map((name, index) => ({ index, name }))}
          rowKey={(c) => String(c.index)}
        />
        <div className={styles['buttons']}>
          <Button
            variant="ghost"
            onClick={() => {
              setDiscarding(true);
            }}
          >
            {t('discard.open')}
          </Button>
          <Button variant="primary" onClick={onNext}>
            {t('mapping.next')}
          </Button>
        </div>
      </Card>
      <Discard id={detail.id} open={discarding} onOpenChange={setDiscarding} />
    </>
  );
}

/** Discards the upload after asking: its file is deleted, and the wizard starts again. */
function Discard({
  id,
  open,
  onOpenChange,
}: {
  id: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation('import');
  const { navigate } = useRouter();
  const errors = useImportErrors();
  const discard = useCommand('/v1/commands/import.discard', importChanges);
  return (
    <Confirm
      open={open}
      onOpenChange={onOpenChange}
      title={t('discard.title')}
      description={t('discard.text')}
      confirmLabel={t('discard.confirm')}
      onConfirm={() =>
        discard.mutateAsync({ body: { importId: id } }).then(() => {
          navigate(IMPORT_PATH);
        })
      }
    >
      {discard.isError ? <ErrorMessage error={discard.error} messages={errors} /> : null}
    </Confirm>
  );
}

/** The counts as tiles: rows to create, update, leave, skip, and the rows in error. */
export function CountTiles({ counts }: { counts: ImportCounts }) {
  const { t } = useTranslation('import');
  const { locale } = useLocale();
  const n = new Intl.NumberFormat(locale);
  return (
    <div className={styles['tiles']}>
      {(['create', 'update', 'unchanged', 'skip', 'error'] as const).map((k) => (
        <StatTile key={k} label={t(`counts.${k}`)} value={n.format(counts[k])} />
      ))}
    </div>
  );
}

export interface RowError {
  row: number;
  column?: number | undefined;
  code: RowErrorCode;
  field?: string | undefined;
}

/** The rows in error: the file's line, the column (or the whole row) and what is wrong, never the value. */
export function RowErrors({ errors, header }: { errors: readonly RowError[]; header: readonly string[] }) {
  const { t } = useTranslation('import');
  const text = useRowErrorText();
  const label = useTargetLabel();
  const columns: Column<RowError & { key: string }>[] = [
    { key: 'row', header: t('errorsTable.row'), numeric: true, cell: (e) => String(e.row) },
    {
      key: 'column',
      header: t('errorsTable.column'),
      cell: (e) =>
        e.column === undefined ? (
          t('errorsTable.wholeRow')
        ) : (
          <span className={styles['data']}>{header[e.column] ?? String(e.column + 1)}</span>
        ),
    },
    {
      key: 'problem',
      header: t('errorsTable.problem'),
      cell: (e) =>
        e.field === undefined
          ? text(e.code)
          : t('errorsTable.withField', { problem: text(e.code), field: label(e.field) }),
    },
  ];
  return (
    <Table
      caption={t('errorsTable.caption')}
      columns={columns}
      rows={errors.map((e, i) => ({
        ...e,
        key: `${String(e.row)}-${String(e.column ?? 'row')}-${String(i)}`,
      }))}
      rowKey={(e) => e.key}
    />
  );
}

function DryRunStep({
  detail,
  mapping,
  onBack,
}: {
  detail: ImportDetail;
  mapping: string[];
  onBack: () => void;
}) {
  const { t } = useTranslation('import');
  const errors = useImportErrors();
  const hasLine = detail.businessLineId !== undefined;
  const [options, setOptions] = useState<RunOptions>({
    duplicates: 'fill_empty',
    ...(hasLine && { contactBasis: 'cold' as const, relationshipStatus: 'prospect' as const }),
  });
  const preview = usePreview(detail.id, mapping, options);
  // The counts on screen are those of the choices made (R-3.9.9): while the dry run of a changed choice
  // is read, the previous counts stay, marked as updating (aria-busy), and the run waits for the new ones.
  const stale = preview.isPlaceholderData || preview.isFetching;
  const run = useCommand('/v1/commands/import.run', runChanges);
  const rowErrors: RowError[] = (preview.data?.rows ?? []).flatMap((r) =>
    (r.errors ?? []).map((e) => ({ row: r.row, column: e.column, code: e.code, field: e.field })),
  );
  return (
    <>
      <Steps current="preview" />
      <Card className={styles['card']}>
        <div className={styles['choices']}>
          <RadioGroup
            label={t('options.duplicates')}
            value={options.duplicates}
            options={DUPLICATES.map((d) => ({ value: d, label: t(`duplicates.${d}`) }))}
            onValueChange={(d) => {
              const duplicates = DUPLICATES.find((x) => x === d);
              if (duplicates !== undefined) setOptions((o) => ({ ...o, duplicates }));
            }}
          />
          {hasLine ? (
            <>
              <div className={styles['stack']}>
                <RadioGroup
                  label={t('options.basis')}
                  value={options.contactBasis ?? 'cold'}
                  options={BASES.map((b) => ({ value: b, label: t(`shell:contacts.bases.${b}`) }))}
                  onValueChange={(b) => {
                    const contactBasis = BASES.find((x) => x === b);
                    if (contactBasis !== undefined) setOptions((o) => ({ ...o, contactBasis }));
                  }}
                />
                <p className={styles['muted']}>{t('options.basisText')}</p>
              </div>
              <FormField label={t('options.status')} hint={t('options.statusHint')}>
                <Select
                  value={options.relationshipStatus ?? 'prospect'}
                  options={RELATIONSHIP_STATUSES.map((s) => ({
                    value: s,
                    label: t(`shell:contacts.statuses.${s}`),
                  }))}
                  onValueChange={(s) => {
                    const relationshipStatus = RELATIONSHIP_STATUSES.find((x) => x === s);
                    if (relationshipStatus !== undefined) setOptions((o) => ({ ...o, relationshipStatus }));
                  }}
                />
              </FormField>
            </>
          ) : null}
        </div>
        <section aria-labelledby="import-dry-run" aria-busy={preview.isFetching} className={styles['stack']}>
          <h2 id="import-dry-run" className={styles['heading']}>
            {t('preview.title')}
          </h2>
          {preview.isError ? (
            <ErrorMessage error={preview.error} messages={errors} />
          ) : preview.data === undefined ? (
            <p className={styles['muted']}>{t('loading')}</p>
          ) : (
            <>
              <CountTiles counts={preview.data.counts} />
              {rowErrors.length === 0 ? (
                <p className={styles['muted']}>{t('preview.noErrors')}</p>
              ) : (
                <>
                  {detail.rowCount > preview.data.rows.length ? (
                    <p className={styles['muted']}>
                      {t('preview.errorsFirst', { rows: preview.data.rows.length })}
                    </p>
                  ) : null}
                  <RowErrors errors={rowErrors} header={detail.header} />
                </>
              )}
            </>
          )}
        </section>
        {run.error === null ? null : <ErrorMessage error={run.error} messages={errors} />}
        <div className={styles['buttons']}>
          <Button onClick={onBack} disabled={run.isPending}>
            {t('preview.back')}
          </Button>
          <Button
            variant="primary"
            loading={run.isPending}
            disabled={preview.data === undefined || preview.isError || stale}
            onClick={() => {
              run.mutate({ body: { importId: detail.id, mapping, ...options } });
            }}
          >
            {t('preview.run', { rows: detail.rowCount })}
          </Button>
        </div>
      </Card>
    </>
  );
}
