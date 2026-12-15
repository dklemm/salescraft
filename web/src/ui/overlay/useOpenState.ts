import { useCallback, useState } from 'react';

export interface OpenStateProps {
  /** Open, when the caller holds the state; leave out to let the overlay hold it. */
  open?: boolean | undefined;
  /** Open at first, when the overlay holds the state. */
  defaultOpen?: boolean | undefined;
  /** Told of every change, whoever holds the state. */
  onOpenChange?: ((open: boolean) => void) | undefined;
}

/**
 * An overlay's open state, held by the caller (`open`) or by the overlay itself (`defaultOpen`), the
 * caller told of every change either way.
 */
export function useOpenState({
  open,
  defaultOpen = false,
  onOpenChange,
}: OpenStateProps): [boolean, (open: boolean) => void] {
  const [own, setOwn] = useState(defaultOpen);
  const controlled = open !== undefined;
  const setOpen = useCallback(
    (next: boolean) => {
      if (!controlled) setOwn(next);
      onOpenChange?.(next);
    },
    [controlled, onOpenChange],
  );
  return [controlled ? open : own, setOpen];
}
