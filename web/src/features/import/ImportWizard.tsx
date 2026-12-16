// The CSV import wizard (docs/proposals/inbound.md §3 "Web", docs/SPEC.md R-5.1.20): 1 the file and what
// it holds, 2 the columns' mapping, 3 the dry run with the choices, 4 the run's result. The upload stays
// on the server (`/import/<id>`), so a reload resumes at the mapping.
import { useTranslation } from 'react-i18next';

import { useBusinessLines } from '../../api/queries';
import { Link } from '../../app/router';
import { EmptyState, PageHeader } from '../../ui/data';
import { ErrorMessage } from '../../ui/messages';
import { useImport } from './api';
import styles from './Import.module.css';
import { useImportErrors } from './labels';
import { ColumnsAndDryRun } from './MappingStep';
import { ImportResult } from './ResultStep';
import { IMPORT_PATH } from './Steps';
import { UploadStep } from './UploadStep';

/** The wizard: a new file without an id, else the upload's mapping, dry run or result by its status. */
export function ImportWizard({ importId }: { importId?: string | undefined }) {
  const { t } = useTranslation('import');
  return (
    <>
      <PageHeader title={t('page.title')} description={t('page.description')} />
      {importId === undefined ? <UploadStep /> : <Upload id={importId} />}
    </>
  );
}

function Upload({ id }: { id: string }) {
  const { t } = useTranslation('import');
  const errors = useImportErrors();
  const detail = useImport(id);
  const lines = useBusinessLines();
  // Neither read has an answer to wait for once it failed: say why, and offer a new file.
  const failed = detail.isError ? detail.error : lines.isError ? lines.error : null;
  if (failed !== null) {
    return (
      <>
        <ErrorMessage error={failed} messages={errors} />
        <Link to={IMPORT_PATH} className={styles['link']}>
          {t('again')}
        </Link>
      </>
    );
  }
  const data = detail.data;
  if (data === undefined || lines.data === undefined) {
    return <p className={styles['muted']}>{t('loading')}</p>;
  }
  if (data.status === 'done') return <ImportResult detail={data} />;
  if (data.status !== 'uploaded') {
    return (
      <EmptyState
        title={t(`gone.${data.status}.title`)}
        description={t(`gone.${data.status}.text`)}
        action={
          <Link to={IMPORT_PATH} className={styles['link']}>
            {t('again')}
          </Link>
        }
      />
    );
  }
  return (
    <ColumnsAndDryRun
      key={data.id}
      detail={data}
      line={lines.data.find((l) => l.id === data.businessLineId)}
    />
  );
}
