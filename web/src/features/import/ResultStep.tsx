// Step 4 of the import (docs/SPEC.md R-5.1.20): what the run did, the rows it could not import, and the
// way to the records it wrote.
import { useTranslation } from 'react-i18next';

import { Link, queryString } from '../../app/router';
import { useLocale } from '../../i18n/useLocale';
import { Card } from '../../ui/base';
import { StatTile } from '../../ui/charts';
import type { ImportDetail } from './api';
import styles from './Import.module.css';
import { IMPORT_PATH, Steps } from './Steps';
import { CountTiles, RowErrors } from './MappingStep';

/** Where the records of an import of the kind are listed: a leads import's own leads in its line. */
export function recordsPath(detail: Pick<ImportDetail, 'kind' | 'businessLineId'>): string {
  switch (detail.kind) {
    case 'leads':
      return `/leads${queryString({ line: detail.businessLineId, status: 'all', source: 'import' })}`;
    case 'people':
      return '/people';
    case 'organisations':
      return '/organisations';
  }
}

export function ImportResult({ detail }: { detail: ImportDetail }) {
  const { t } = useTranslation('import');
  const { locale } = useLocale();
  const n = new Intl.NumberFormat(locale);
  const result = detail.result;
  return (
    <>
      <Steps current="result" />
      <Card className={styles['card']}>
        <h2 className={styles['heading']}>{t('result.title', { name: detail.fileName })}</h2>
        {result === undefined ? null : (
          <>
            <CountTiles counts={result.counts} />
            <div className={styles['tiles']}>
              {(['people', 'organisations', 'leads', 'relationships'] as const).map((k) => (
                <StatTile key={k} label={t(`result.${k}`)} value={n.format(result.counts[k].created)} />
              ))}
            </div>
            <p className={styles['muted']}>
              {t('result.updated', {
                people: result.counts.people.updated,
                organisations: result.counts.organisations.updated,
              })}
            </p>
            {result.errors.length === 0 ? null : (
              <>
                <RowErrors errors={result.errors} header={detail.header} />
                {result.errorsOmitted > 0 ? (
                  <p className={styles['muted']}>{t('result.omitted', { count: result.errorsOmitted })}</p>
                ) : null}
              </>
            )}
          </>
        )}
        <div className={styles['buttons']}>
          <Link to={IMPORT_PATH} className={styles['link']}>
            {t('again')}
          </Link>
          <Link to={recordsPath(detail)} className={styles['link']}>
            {t(`result.open.${detail.kind}`)}
          </Link>
        </div>
      </Card>
    </>
  );
}
