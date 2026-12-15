import * as TooltipPrimitive from '@radix-ui/react-tooltip';
import type { ReactElement } from 'react';

import styles from './Floating.module.css';

export interface TooltipProps {
  /**
   * The short text shown on hover and keyboard focus. Never the only place something is said: an
   * IconButton's tooltip repeats its label, which names it for screen readers either way.
   */
  content: string;
  /** What it describes: one element that takes a ref (a Button, an IconButton). */
  children: ReactElement;
  side?: 'top' | 'right' | 'bottom' | 'left';
}

/** A tooltip (Radix Tooltip): shows after a short pause on hover or focus; Esc hides it. */
export function Tooltip({ content, children, side = 'top' }: TooltipProps) {
  return (
    // Its own provider, so a tooltip works wherever it is placed; the pause is short (300 ms).
    <TooltipPrimitive.Provider delayDuration={300}>
      <TooltipPrimitive.Root>
        <TooltipPrimitive.Trigger asChild>{children}</TooltipPrimitive.Trigger>
        <TooltipPrimitive.Portal>
          <TooltipPrimitive.Content
            className={styles['tooltip']}
            side={side}
            sideOffset={6}
            collisionPadding={8}
          >
            {content}
          </TooltipPrimitive.Content>
        </TooltipPrimitive.Portal>
      </TooltipPrimitive.Root>
    </TooltipPrimitive.Provider>
  );
}
