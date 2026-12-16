// The import wizard's paths and its steps in order (docs/SPEC.md R-5.1.20).
import { useTranslation } from 'react-i18next';

import { cx } from '../../ui/base/cx';
import styles from './Import.module.css';

/** The wizard's start: a new file. */
export const IMPORT_PATH = '/import';

/** The wizard at an upload's mapping (or its result, once it ran). */
export function importPath(id: string): string {
  return `${IMPORT_PATH}/${encodeURIComponent(id)}`;
}

export type Step = 'file' | 'mapping' | 'preview' | 'result';
const STEPS: readonly Step[] = ['file', 'mapping', 'preview', 'result'];

/** The steps in order, the current one marked for screen readers too. */
export function Steps({ current }: { current: Step }) {
  const { t } = useTranslation('import');
  const at = STEPS.indexOf(current);
  return (
    <ol className={styles['steps']} aria-label={t('steps.label')}>
      {STEPS.map((s, i) => (
        <li
          key={s}
          className={cx(styles['step'], i < at && styles['stepDone'])}
          aria-current={s === current ? 'step' : undefined}
        >
          <span className={styles['stepNumber']}>{i + 1}</span>
          {t(`steps.${s}`)}
        </li>
      ))}
    </ol>
  );
}
