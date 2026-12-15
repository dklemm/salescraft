import type { ReactNode } from 'react';

import { cx } from '../base/cx';
import styles from './DescriptionList.module.css';

export interface Description {
  /** Unique within the list. */
  key: string;
  /** The name of the value ("Email"). */
  term: ReactNode;
  /** The value; an empty value is the caller's to render (a dash, "Not set"). */
  details: ReactNode;
}

interface DescriptionListProps {
  items: readonly Description[];
  /** Terms beside their values (default) or above them; beside becomes above below 40 rem. */
  layout?: 'columns' | 'stacked';
  className?: string | undefined;
}

/** Named values of one record (a <dl>): terms in the muted colour, values in the text colour. */
export function DescriptionList({ items, layout = 'columns', className }: DescriptionListProps) {
  return (
    <dl className={cx(styles['list'], styles[layout], className)}>
      {items.map((item) => (
        <div key={item.key} className={styles['item']}>
          <dt className={styles['term']}>{item.term}</dt>
          <dd className={styles['details']}>{item.details}</dd>
        </div>
      ))}
    </dl>
  );
}
