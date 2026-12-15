import { useTranslation } from 'react-i18next';

import styles from './charts.module.css';

export interface StatTileProps {
  /** What the figure is ("Win rate", "Open deals"). */
  label: string;
  /** The figure, formatted ("42%", "€120,000"). */
  value: string;
  /** Its parts, formatted, where it has them: shown as "12 of 40" (a rate's won and closed deals). */
  numerator?: string | undefined;
  denominator?: string | undefined;
  /** Makes the tile a button (the deals behind the figure). */
  onSelect?: (() => void) | undefined;
}

/** One figure under its label, with its numerator and denominator where it has them. */
export function StatTile({ label, value, numerator, denominator, onSelect }: StatTileProps) {
  const { t } = useTranslation('common');
  const content = (
    <>
      {/* The spaces keep the words of the button's name apart; the flex layout ignores them. */}
      <span className={styles['tileLabel']}>{label}</span>{' '}
      <span className={styles['tileValue']}>{value}</span>{' '}
      {numerator !== undefined && denominator !== undefined && (
        <span className={styles['tileDetail']}>{t('ui.charts.ofTotal', { numerator, denominator })}</span>
      )}
    </>
  );
  return onSelect ? (
    <button type="button" className={styles['tile']} onClick={onSelect}>
      {content}
    </button>
  ) : (
    <div className={styles['tile']}>{content}</div>
  );
}
