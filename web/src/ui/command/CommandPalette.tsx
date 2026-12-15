import { Command, defaultFilter } from 'cmdk';
import { useLayoutEffect, useRef, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';

import { Dialog } from '../overlay';
import styles from './Command.module.css';
import type { CommandGroup, CommandItem } from './registry';
import { ShortcutKeys } from './ShortcutKeys';

export interface CommandPaletteProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  groups: readonly CommandGroup[];
  /** ⌘ rather than Ctrl in the shortcut labels. */
  apple: boolean;
}

/** The value cmdk keeps for an item: unique, never shown, never searched. */
const valueOf = (heading: string, command: CommandItem) => JSON.stringify([heading, command.id]);

/** Search the label and the keywords only (cmdk's own ranking), never the value. */
const filter = (_value: string, search: string, keywords?: string[]) => defaultFilter('', search, keywords);

/** Radix's focus scope asks with this event where the focus goes as a dialog opens. */
const AUTOFOCUS_ON_MOUNT = 'focusScope.autoFocusOnMount';

/**
 * The palette's time on screen. As it opens: the focus starts in the search field, not on the dialog's
 * close button, which comes first (Radix's onOpenAutoFocus, taken over), and what had the focus is
 * kept. As it goes: the focus goes back there (a Dialog without a trigger would leave it on the page),
 * and then the chosen command runs, so a dialog it opens starts from where the person was. Both wait
 * for the tick on which the dialog's focus scope lets go of the focus.
 */
function Session({
  input,
  pending,
}: {
  input: RefObject<HTMLInputElement | null>;
  pending: RefObject<(() => void) | null>;
}) {
  useLayoutEffect(() => {
    const opener = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const field = input.current;
    const scope = field?.closest('[role="dialog"]');
    function onMountAutoFocus(event: Event) {
      event.preventDefault();
      field?.focus();
    }
    scope?.addEventListener(AUTOFOCUS_ON_MOUNT, onMountAutoFocus);
    return () => {
      scope?.removeEventListener(AUTOFOCUS_ON_MOUNT, onMountAutoFocus);
      const run = pending.current;
      pending.current = null;
      setTimeout(() => {
        // Still on the page: not closed, only remounted (React's StrictMode does that in development).
        if (scope?.isConnected === true) return;
        if (opener?.isConnected === true) opener.focus();
        run?.();
      }, 0);
    };
  }, [input, pending]);
  return null;
}

/**
 * The command palette: a search field over the registered commands, grouped under their headings,
 * ranked as you type. Arrows move, Enter runs, Esc closes. It is a Dialog, so the focus stays inside
 * and goes back where it was.
 */
export function CommandPalette({ open, onOpenChange, groups, apple }: CommandPaletteProps) {
  const { t } = useTranslation('common');
  const pending = useRef<(() => void) | null>(null);
  const input = useRef<HTMLInputElement>(null);

  function choose(command: CommandItem) {
    pending.current = command.run;
    onOpenChange(false);
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange} title={t('ui.command.title')} size="lg">
      <Command label={t('ui.command.title')} filter={filter} loop className={styles['palette']}>
        <Command.Input ref={input} placeholder={t('ui.command.placeholder')} className={styles['input']} />
        <Command.List className={styles['list']}>
          <Command.Empty className={styles['empty']}>{t('ui.command.empty')}</Command.Empty>
          {groups.map((group) => (
            <Command.Group key={group.heading} heading={group.heading} className={styles['group']}>
              {group.commands.map((command) => (
                <Command.Item
                  key={command.id}
                  value={valueOf(group.heading, command)}
                  keywords={[command.label, ...(command.keywords ?? [])]}
                  onSelect={() => {
                    choose(command);
                  }}
                  className={styles['item']}
                >
                  {command.icon ? <span className={styles['icon']}>{command.icon}</span> : null}
                  <span className={styles['label']}>{command.label}</span>
                  {command.shortcut ? <ShortcutKeys keys={command.shortcut} apple={apple} /> : null}
                </Command.Item>
              ))}
            </Command.Group>
          ))}
        </Command.List>
      </Command>
      {/* After the field, so its ref is set when this looks for it. */}
      <Session input={input} pending={pending} />
    </Dialog>
  );
}
