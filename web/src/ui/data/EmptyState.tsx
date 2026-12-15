import type { ReactNode } from 'react';

import { cx } from '../base/cx';
import type { IconType } from '../base/Icon';
import styles from './EmptyState.module.css';

interface EmptyStateProps {
  /** An icon from ui/base/Icon for what is missing; decorative. */
  icon?: IconType;
  /** What is empty, said plainly ("No members yet"). */
  title: ReactNode;
  /** One sentence on why it matters or what to do. */
  description?: ReactNode;
  /** The first step out of the empty state: one primary Button or link. */
  action?: ReactNode;
  /** The title's heading level: 2 on a page (default), 3 inside a section. */
  headingLevel?: 2 | 3;
  className?: string | undefined;
}

/**
 * Where a list, a page or a search has nothing to show: what is missing and the first action that
 * changes that, so no screen is a dead end (docs/proposals/design-system.md §2).
 */
export function EmptyState({
  icon: IconGlyph,
  title,
  description,
  action,
  headingLevel = 2,
  className,
}: EmptyStateProps) {
  const Heading = headingLevel === 2 ? 'h2' : 'h3';
  return (
    <section className={cx(styles['empty'], className)}>
      {IconGlyph !== undefined && (
        <span className={styles['icon']}>
          <IconGlyph size={20} aria-hidden="true" />
        </span>
      )}
      <Heading className={styles['title']}>{title}</Heading>
      {description !== undefined && <p className={styles['description']}>{description}</p>}
      {action !== undefined && <div className={styles['action']}>{action}</div>}
    </section>
  );
}
