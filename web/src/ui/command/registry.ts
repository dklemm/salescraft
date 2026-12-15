// The command registry: each screen adds its commands while it is mounted, and the palette, the
// shortcuts and their overview read them from here (docs/proposals/design-system.md §3.2).
import type { ReactNode } from 'react';
import { createContext, useContext, useEffect, useId } from 'react';

import type { Shortcut } from './shortcuts';

/** One thing the palette can do. Labels come translated from the screen that registers them. */
export interface CommandItem {
  /** Unique within its group; never shown. */
  id: string;
  /** What the palette shows and searches: "Go to Members". */
  label: string;
  /** Other words it is found by ("team", "users"), in the reader's language. */
  keywords?: readonly string[] | undefined;
  /** Plain keys pressed one after the other that run it outside the palette (`['g', 'm']`). */
  shortcut?: Shortcut | undefined;
  /** An icon before the label, from ui/base's Icon. */
  icon?: ReactNode;
  /** Runs once the palette has closed and given the focus back. */
  run: () => void;
}

/** The commands under one heading, in the order they were registered. */
export interface CommandGroup {
  heading: string;
  commands: readonly CommandItem[];
}

export interface Registration {
  group: string;
  commands: readonly CommandItem[];
}

export interface Registry {
  /** Adds or replaces (in place) the commands registered under this key. */
  register(key: string, registration: Registration): void;
  unregister(key: string): void;
}

export const RegistryContext = createContext<Registry | null>(null);

/** The registrations in order, folded into groups by heading (the first registration places a group). */
export function groupsOf(registrations: Iterable<Registration>): CommandGroup[] {
  const byHeading = new Map<string, CommandItem[]>();
  for (const { group, commands } of registrations) {
    const list = byHeading.get(group) ?? [];
    list.push(...commands);
    byHeading.set(group, list);
  }
  return [...byHeading].map(([heading, commands]) => ({ heading, commands }));
}

/**
 * Adds the commands to the palette (and their shortcuts to the page) under the heading while the
 * calling component is mounted. Keep `commands` stable (useMemo) so they are not replaced on every
 * render. Needs a CommandProvider above.
 */
export function useRegisterCommands(group: string, commands: readonly CommandItem[]): void {
  const registry = useContext(RegistryContext);
  if (registry === null) throw new Error('useRegisterCommands needs a CommandProvider above it');
  const key = useId();
  useEffect(() => {
    registry.register(key, { group, commands });
  }, [registry, key, group, commands]);
  useEffect(
    () => () => {
      registry.unregister(key);
    },
    [registry, key],
  );
}
