// Step 1 of the import (docs/SPEC.md R-5.1.20): what the file holds, the line, and the file itself.
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import { useBusinessLines } from '../../api/queries';
import { useRouter, useSearchParams } from '../../app/router';
import { useLocale } from '../../i18n/useLocale';
import { Button, Card, FormField, RadioGroup, Select } from '../../ui/base';
import { cx } from '../../ui/base/cx';
import { ErrorMessage } from '../../ui/messages';
import { ALL_LINES, useSelectedLine } from '../shell/selectedLine';
import { importChanges, KINDS, MAX_FILE_BYTES, toBase64, type ImportKind } from './api';
import { chooseFile } from './filePicker';
import styles from './Import.module.css';
import { importPath, Steps } from './Steps';
import { useImportErrors } from './labels';

/** The Select's value for "no line" (a Select's values are never empty). */
const NO_LINE = 'none';

/** The files the chooser offers: CSV, and the text and spreadsheet types browsers give CSV files. */
const ACCEPT = '.csv,.tsv,.txt,text/csv,text/plain,text/tab-separated-values,application/vnd.ms-excel';

function isKind(value: string | null): value is ImportKind {
  return KINDS.some((k) => k === value);
}

export function UploadStep() {
  const { t } = useTranslation('import');
  const { locale } = useLocale();
  const { navigate } = useRouter();
  const errors = useImportErrors();
  const [params] = useSearchParams();
  const { line: selected } = useSelectedLine();
  const lines = useBusinessLines();
  const inUse = lines.data ?? [];
  const upload = useCommand('/v1/commands/import.upload', importChanges);
  const asked = params.get('kind');
  const [kind, setKind] = useState<ImportKind>(isKind(asked) ? asked : 'people');
  // The line asked for, else the switcher's, else none (a leads import then asks for one).
  const wanted = params.get('line') ?? (selected === ALL_LINES ? null : selected);
  const [lineChoice, setLine] = useState<string | undefined>(undefined);
  const line = lineChoice ?? (inUse.some((l) => l.id === wanted) ? (wanted ?? NO_LINE) : NO_LINE);
  const [file, setFile] = useState<File | null>(null);
  const [over, setOver] = useState(false);
  const [problem, setProblem] = useState<'file' | 'line' | 'size' | undefined>(undefined);
  const [reading, setReading] = useState(false);
  const dropId = useId();
  const needsLine = kind === 'leads' && line === NO_LINE;
  const take = (f: File | null) => {
    if (f === null) return;
    setFile(f);
    setProblem(f.size > MAX_FILE_BYTES ? 'size' : undefined);
    upload.reset();
  };
  const size = new Intl.NumberFormat(locale, { style: 'unit', unit: 'kilobyte', maximumFractionDigits: 1 });
  const send = async () => {
    if (file === null) {
      setProblem('file');
      return;
    }
    if (needsLine) {
      setProblem('line');
      return;
    }
    if (file.size > MAX_FILE_BYTES) return;
    setReading(true);
    let content: string;
    try {
      content = toBase64(new Uint8Array(await file.arrayBuffer()));
    } finally {
      setReading(false);
    }
    upload.mutate(
      {
        body: { kind, fileName: file.name, content, ...(line !== NO_LINE && { businessLineId: line }) },
      },
      {
        onSuccess: (done) => {
          navigate(importPath(done.id));
        },
      },
    );
  };
  return (
    <>
      <Steps current="file" />
      <Card className={styles['card']}>
        <form
          className={styles['form']}
          onSubmit={(e) => {
            e.preventDefault();
            void send();
          }}
        >
          <RadioGroup
            label={t('upload.kind')}
            value={kind}
            orientation="horizontal"
            options={KINDS.map((k) => ({ value: k, label: t(`kind.${k}`) }))}
            onValueChange={(next) => {
              if (isKind(next)) setKind(next);
            }}
          />
          <FormField
            label={t('upload.line')}
            hint={kind === 'leads' ? t('upload.lineLeads') : t('upload.lineHint')}
            error={problem === 'line' && needsLine ? t('upload.lineRequired') : undefined}
          >
            <Select
              value={line}
              options={[
                ...(kind === 'leads' ? [] : [{ value: NO_LINE, label: t('upload.noLine') }]),
                ...inUse.map((l) => ({ value: l.id, label: l.name })),
              ]}
              placeholder={t('upload.lineChoose')}
              onValueChange={setLine}
            />
          </FormField>
          {/* The drop zone groups the file's controls; dropping a file is a shortcut for "Choose a file". */}
          {/* eslint-disable-next-line jsx-a11y/no-noninteractive-element-interactions -- a drop is a pointer shortcut; "Choose a file" inside is the keyboard's way (R-5.1.20) */}
          <div
            role="group"
            aria-labelledby={dropId}
            className={cx(styles['drop'], over && styles['dropOver'])}
            onDragOver={(e) => {
              e.preventDefault();
              setOver(true);
            }}
            onDragLeave={() => {
              setOver(false);
            }}
            onDrop={(e) => {
              e.preventDefault();
              setOver(false);
              take(e.dataTransfer.files[0] ?? null);
            }}
          >
            <p id={dropId} className={styles['dropText']}>
              {file === null
                ? t('upload.drop')
                : t('upload.chosen', { name: file.name, size: size.format(file.size / 1024) })}
            </p>
            <Button
              onClick={() => {
                void chooseFile(ACCEPT).then(take);
              }}
            >
              {file === null ? t('upload.choose') : t('upload.chooseOther')}
            </Button>
            <p className={styles['muted']}>{t('upload.fileHint')}</p>
          </div>
          {problem === 'file' ? (
            <p role="alert" className="error">
              {t('upload.fileRequired')}
            </p>
          ) : null}
          {problem === 'size' ? (
            <p role="alert" className="error">
              {t('errors.fileTooLarge')}
            </p>
          ) : null}
          {upload.error === null ? null : <ErrorMessage error={upload.error} messages={errors} />}
          <div className={styles['buttons']}>
            <Button type="submit" variant="primary" loading={reading || upload.isPending}>
              {t('upload.submit')}
            </Button>
          </div>
        </form>
      </Card>
    </>
  );
}
