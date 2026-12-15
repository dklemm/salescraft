import type { ReactNode } from 'react';

import { cx } from '../base/cx';
import styles from './PageHeader.module.css';

interface PageHeaderProps {
  /** The page's title: its one h1. */
  title: ReactNode;
  /** A sentence under the title saying what the page is for. */
  description?: ReactNode;
  /** The page's actions (its primary button last), at the end of the title's row; below it on a phone. */
  actions?: ReactNode;
  /** What belongs to the header below the title, such as the page's Tabs list. */
  children?: ReactNode;
  className?: string | undefined;
}

/** The top of a page: its title, what it is for and what can be done on it. */
export function PageHeader({ title, description, actions, children, className }: PageHeaderProps) {
  return (
    <header className={cx(styles['header'], className)}>
      <div className={styles['row']}>
        <div className={styles['text']}>
          <h1 className={styles['title']}>{title}</h1>
          {description !== undefined && <p className={styles['description']}>{description}</p>}
        </div>
        {actions !== undefined && <div className={styles['actions']}>{actions}</div>}
      </div>
      {children}
    </header>
  );
}
