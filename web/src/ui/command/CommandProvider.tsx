import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { CommandPalette } from './CommandPalette';
import { groupsOf, RegistryContext, type CommandItem, type Registration, type Registry } from './registry';
import { PALETTE_CHORD } from './ShortcutKeys';
import { isApplePlatform, isInOverlay, isPaletteChord } from './shortcuts';
import { ShortcutsDialog, type ShortcutSection } from './ShortcutsDialog';
import { useShortcuts, type ShortcutBinding } from './useShortcuts';

export interface CommandCenter {
  openPalette: () => void;
  openShortcuts: () => void;
  /** ⌘ rather than Ctrl: for the shell's "Search or jump to… ⌘K" button (ShortcutKeys). */
  apple: boolean;
}

const CenterContext = createContext<CommandCenter | null>(null);

/** Opens the palette or the shortcut overview, from a button. Needs a CommandProvider above. */
export function useCommandCenter(): CommandCenter {
  const center = useContext(CenterContext);
  if (center === null) throw new Error('useCommandCenter needs a CommandProvider above it');
  return center;
}

export interface CommandProviderProps {
  children: ReactNode;
  /** ⌘ (Apple) or Ctrl; found from the browser when left out. */
  apple?: boolean | undefined;
}

/**
 * The command palette, the shortcuts and their overview for everything inside: ⌘K / Ctrl+K opens and
 * closes the palette from anywhere, even a text field (but not from inside another dialog or menu); `?`
 * opens the overview; every registered command's shortcut runs it.
 */
export function CommandProvider({ children, apple: appleProp }: CommandProviderProps) {
  const { t } = useTranslation('common');
  const apple = appleProp ?? isApplePlatform(navigator.userAgent);
  const [registrations, setRegistrations] = useState<ReadonlyMap<string, Registration>>(new Map());
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [shortcutsOpen, setShortcutsOpen] = useState(false);

  const registry = useMemo<Registry>(
    () => ({
      register(key, registration) {
        // A Map keeps a replaced key in its place.
        setRegistrations((current) => new Map(current).set(key, registration));
      },
      unregister(key) {
        setRegistrations((current) => {
          const next = new Map(current);
          next.delete(key);
          return next;
        });
      },
    }),
    [],
  );

  const general = t('ui.command.general');
  const groups = useMemo(() => {
    const showShortcuts: CommandItem = {
      id: 'shortcuts',
      label: t('ui.command.showShortcuts'),
      shortcut: ['?'],
      run: () => {
        setShortcutsOpen(true);
      },
    };
    // The palette's own group first, so the overview starts with the palette's chord.
    return groupsOf([{ group: general, commands: [showShortcuts] }, ...registrations.values()]);
  }, [t, general, registrations]);

  const bindings = useMemo<ShortcutBinding[]>(
    () =>
      groups.flatMap((group) =>
        group.commands.flatMap((c) => (c.shortcut ? [{ keys: c.shortcut, run: c.run }] : [])),
      ),
    [groups],
  );
  useShortcuts(bindings);

  useEffect(() => {
    function onKeyDown(event: KeyboardEvent) {
      if (!isPaletteChord(event, apple) || event.repeat) return;
      const target = event.target instanceof Element ? event.target : null;
      const inPalette = (target?.closest('[cmdk-root]') ?? null) !== null;
      if (isInOverlay(target) && !inPalette) return;
      event.preventDefault();
      setPaletteOpen((open) => !open);
    }
    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('keydown', onKeyDown);
    };
  }, [apple]);

  const sections = useMemo<ShortcutSection[]>(
    () =>
      groups
        .map((group, i) => ({
          heading: group.heading,
          rows: [
            ...(i === 0 ? [{ label: t('ui.command.title'), keys: [PALETTE_CHORD] }] : []),
            ...group.commands.flatMap((c) => (c.shortcut ? [{ label: c.label, keys: c.shortcut }] : [])),
          ],
        }))
        .filter((section) => section.rows.length > 0),
    [groups, t],
  );

  const center = useMemo<CommandCenter>(
    () => ({
      openPalette: () => {
        setPaletteOpen(true);
      },
      openShortcuts: () => {
        setShortcutsOpen(true);
      },
      apple,
    }),
    [apple],
  );

  return (
    <RegistryContext.Provider value={registry}>
      <CenterContext.Provider value={center}>
        {children}
        <CommandPalette open={paletteOpen} onOpenChange={setPaletteOpen} groups={groups} apple={apple} />
        <ShortcutsDialog
          open={shortcutsOpen}
          onOpenChange={setShortcutsOpen}
          sections={sections}
          apple={apple}
        />
      </CenterContext.Provider>
    </RegistryContext.Provider>
  );
}
