import type { ReactNode } from 'react';

import { cx } from './cx';
import styles from './Kbd.module.css';

/** A key to press, as on the keyboard: ⌘, K, Esc. One key per Kbd. */
export function Kbd({ children, className }: { children: ReactNode; className?: string | undefined }) {
  return <kbd className={cx(styles['kbd'], className)}>{children}</kbd>;
}
