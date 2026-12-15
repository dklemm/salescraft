import type { ReactNode } from 'react';

import styles from './Badge.module.css';
import { cx } from './cx';

export type BadgeTone = 'neutral' | 'accent' | 'success' | 'warning' | 'danger';

interface BadgeProps {
  /** The text says what the badge means; the colour only supports it (WCAG 1.4.1). */
  children: ReactNode;
  tone?: BadgeTone;
  className?: string | undefined;
}

/** A short label for a state or a kind: a role, a status. */
export function Badge({ children, tone = 'neutral', className }: BadgeProps) {
  return <span className={cx(styles['badge'], styles[tone], className)}>{children}</span>;
}
