import { useTranslation } from 'react-i18next';

import a11y from './a11y.module.css';
import { cx } from './cx';
import { LoaderCircle } from './Icon';
import styles from './Spinner.module.css';

interface GlyphProps {
  /** Pixels; 16 by default. */
  size?: number;
  className?: string | undefined;
}

/** The turning circle alone, hidden from screen readers: for places that say they are busy already. */
export function SpinnerGlyph({ size = 16, className }: GlyphProps) {
  return (
    <span className={cx(styles['spinner'], className)} aria-hidden="true">
      <LoaderCircle size={size} />
    </span>
  );
}

type SpinnerProps = GlyphProps & {
  /** What is loading, for screen readers; "Loading…" by default. */
  label?: string;
};

/** Something is loading: a turning circle, announced politely as a status. */
export function Spinner({ size = 16, label, className }: SpinnerProps) {
  const { t } = useTranslation('common');
  return (
    <span className={cx(styles['spinner'], className)} role="status">
      <LoaderCircle size={size} />
      <span className={a11y['visuallyHidden']}>{label ?? t('loading')}</span>
    </span>
  );
}
