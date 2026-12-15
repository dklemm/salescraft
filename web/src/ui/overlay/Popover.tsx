import * as PopoverPrimitive from '@radix-ui/react-popover';
import type { ReactElement, ReactNode } from 'react';

import { cx } from '../base/cx';
import styles from './Floating.module.css';
import { useInertOutside } from './inertOutside';
import type { OpenStateProps } from './useOpenState';

export type PopoverProps = OpenStateProps & {
  /** Opens and closes it: a Button or IconButton with its own label. */
  trigger: ReactElement;
  /** Names the panel for screen readers (it is a dialog); required. */
  label: string;
  children: ReactNode;
  side?: 'top' | 'right' | 'bottom' | 'left';
  align?: 'start' | 'center' | 'end';
  /** Modal: the page behind is inert and does not scroll, and the focus stays inside. Off by default. */
  modal?: boolean;
};

/**
 * A small panel beside what opened it, for content that is not a menu: a filter, details. Esc and a
 * click outside close it, and the focus returns to the trigger.
 */
export function Popover({
  trigger,
  label,
  children,
  side = 'bottom',
  align = 'start',
  modal = false,
  open,
  defaultOpen,
  onOpenChange,
}: PopoverProps) {
  // Modal: Radix only hides the page with aria-hidden; inert also takes it out of the focus order.
  const inertRef = useInertOutside(modal);
  return (
    <PopoverPrimitive.Root
      modal={modal}
      {...(open !== undefined && { open })}
      {...(defaultOpen !== undefined && { defaultOpen })}
      {...(onOpenChange && { onOpenChange })}
    >
      <PopoverPrimitive.Trigger asChild>{trigger}</PopoverPrimitive.Trigger>
      <PopoverPrimitive.Portal>
        <PopoverPrimitive.Content
          ref={inertRef}
          className={cx(styles['surface'], styles['popover'])}
          aria-label={label}
          side={side}
          align={align}
          sideOffset={6}
          collisionPadding={8}
        >
          {children}
        </PopoverPrimitive.Content>
      </PopoverPrimitive.Portal>
    </PopoverPrimitive.Root>
  );
}
