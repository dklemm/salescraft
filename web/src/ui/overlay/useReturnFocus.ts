import { useRef, type ReactElement } from 'react';

export interface ReturnFocusHandlers {
  onOpenAutoFocus?: () => void;
  onCloseAutoFocus?: (event: Event) => void;
}

/**
 * Where the focus goes when a modal overlay (Dialog, Drawer, Confirm) closes. Radix returns it only to
 * the overlay's own trigger. An overlay opened some other way (held `open`, from a menu item or the
 * command palette) returns it to what had it when the overlay opened, if that is still in the page.
 * With a trigger, Radix's own behaviour stands and this gives no handlers. Spread the result on the
 * Radix Content.
 */
export function useReturnFocus(trigger: ReactElement | undefined): ReturnFocusHandlers {
  const opener = useRef<HTMLElement | null>(null);
  if (trigger) return {};
  return {
    onOpenAutoFocus: () => {
      opener.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    },
    onCloseAutoFocus: (event: Event) => {
      event.preventDefault();
      const back = opener.current;
      opener.current = null;
      if (back?.isConnected) back.focus();
    },
  };
}
