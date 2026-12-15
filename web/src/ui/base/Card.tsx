import type { ComponentPropsWithRef } from 'react';

import styles from './Card.module.css';
import { cx } from './cx';

type CardProps = ComponentPropsWithRef<'div'> & {
  /** Inner space on the grid (default); false for content that brings its own (a table). */
  padded?: boolean;
};

/** A raised surface grouping related content. */
export function Card({ padded = true, className, ...props }: CardProps) {
  return <div className={cx(styles['card'], padded && styles['padded'], className)} {...props} />;
}
