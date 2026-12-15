// The command palette and the keyboard shortcuts (docs/proposals/design-system.md §3.2, docs/SPEC.md
// §4.2): a CommandProvider in the shell, screens adding their commands with useRegisterCommands.
export { CommandPalette, type CommandPaletteProps } from './CommandPalette';
export {
  CommandProvider,
  useCommandCenter,
  type CommandCenter,
  type CommandProviderProps,
} from './CommandProvider';
export { useRegisterCommands, type CommandGroup, type CommandItem } from './registry';
export { PALETTE_CHORD, ShortcutKeys } from './ShortcutKeys';
export { SEQUENCE_WINDOW_MS, type Shortcut } from './shortcuts';
export {
  ShortcutsDialog,
  type ShortcutRow,
  type ShortcutSection,
  type ShortcutsDialogProps,
} from './ShortcutsDialog';
export { useShortcuts, type ShortcutBinding } from './useShortcuts';
