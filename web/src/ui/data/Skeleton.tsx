import { cx } from '../base/cx';
import styles from './Skeleton.module.css';

export type SkeletonShape = 'text' | 'heading' | 'circle' | 'block';
export type SkeletonWidth = 'full' | 'threeQuarters' | 'half' | 'quarter';

interface SkeletonProps {
  /** A line of body text (default), a heading, an avatar-sized circle, or a block that fills its box. */
  shape?: SkeletonShape;
  /** How much of the line it covers; ignored for a circle. Full by default. */
  width?: SkeletonWidth;
  className?: string | undefined;
}

/**
 * A grey placeholder where content is loading, pulsing gently, or still when less motion is asked for. Hidden from
 * screen readers: whatever holds it says it is busy (aria-busy, a Spinner, Table's loading state).
 * Sizes are classes, not inline styles (the CSP, docs/SPEC.md R-4.2.3, refuses style attributes).
 */
export function Skeleton({ shape = 'text', width = 'full', className }: SkeletonProps) {
  return (
    <span
      className={cx(styles['skeleton'], styles[shape], shape !== 'circle' && styles[width], className)}
      aria-hidden="true"
      data-skeleton=""
    />
  );
}
