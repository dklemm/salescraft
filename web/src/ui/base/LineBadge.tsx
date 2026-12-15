import type { ReactNode } from 'react';

import type { LineColour } from '../theme/lineColours';
import { cx } from './cx';
import styles from './LineBadge.module.css';

export type LineBadgeVariant = 'badge' | 'inline';

interface LineBadgeProps {
  /** The line colour (docs/SPEC.md R-3.2.1): the dot's, and the badge's background and text. */
  colour: LineColour;
  /** The line's name (or the colour's own name, in a colour picker): never the colour alone (WCAG 1.4.1). */
  children: ReactNode;
  /**
   * `badge`: a small pill in the line's subtle background and text colour, for tables and cards.
   * `inline`: the dot before text that keeps its surroundings' style, for headings, menus and pickers.
   */
  variant?: LineBadgeVariant;
  className?: string | undefined;
}

/** A business line shown with its colour: a dot of the line's swatch beside its name (R-5.1.12). */
export function LineBadge({ colour, children, variant = 'badge', className }: LineBadgeProps) {
  return (
    <span className={cx(styles['line'], styles[variant], className)} data-colour={colour}>
      <span className={styles['dot']} aria-hidden="true" />
      <span className={styles['name']}>{children}</span>
    </span>
  );
}
