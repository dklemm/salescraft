import * as TabsPrimitive from '@radix-ui/react-tabs';
import type { ComponentPropsWithRef, ReactNode } from 'react';

import { cx } from '../base/cx';
import styles from './Tabs.module.css';

type TabsProps = ComponentPropsWithRef<typeof TabsPrimitive.Root>;

/**
 * Views of one page, one shown at a time (Radix Tabs, the WAI-ARIA tabs pattern): the arrow keys move
 * between tabs and show the one reached, Home and End go to the first and last, Tab goes into the panel.
 * Controlled (value, onValueChange) or not (defaultValue).
 */
export function Tabs({ className, ...props }: TabsProps) {
  return <TabsPrimitive.Root className={cx(styles['tabs'], className)} {...props} />;
}

type TabListProps = Omit<ComponentPropsWithRef<typeof TabsPrimitive.List>, 'aria-label'> & {
  /** What the tabs choose between, for screen readers ("Member views"). */
  label: string;
};

/** The row of tabs; it scrolls sideways when it does not fit (at phone width). */
export function TabList({ label, className, ...props }: TabListProps) {
  return <TabsPrimitive.List aria-label={label} className={cx(styles['list'], className)} {...props} />;
}

type TabProps = Omit<ComponentPropsWithRef<typeof TabsPrimitive.Trigger>, 'children'> & {
  /** The tab's name. */
  children: ReactNode;
  /** A count or Badge after the name ("3 open"); part of the tab's accessible name. */
  extra?: ReactNode;
};

/** One tab; its value names the TabPanel it shows. */
export function Tab({ children, extra, className, ...props }: TabProps) {
  return (
    <TabsPrimitive.Trigger className={cx(styles['tab'], className)} {...props}>
      {children}
      {/* A space between, so the accessible name reads "Invitations 2", not "Invitations2"; the flex
          layout drops it on screen. */}
      {extra !== undefined && ' '}
      {extra !== undefined && <span className={styles['extra']}>{extra}</span>}
    </TabsPrimitive.Trigger>
  );
}

type TabPanelProps = ComponentPropsWithRef<typeof TabsPrimitive.Content>;

/** The content shown while the tab of the same value is chosen; named by that tab. */
export function TabPanel({ className, ...props }: TabPanelProps) {
  return <TabsPrimitive.Content className={cx(styles['panel'], className)} {...props} />;
}
